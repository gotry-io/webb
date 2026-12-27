package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

// scrapePages reads each address or file in turn.
func scrapePages(ctx context.Context, c *call) error {
	page, reach, naming := c.page(c.asking()), c.reach(), c.naming()
	asJSON := c.flags.Bool("json", false, "print the API's JSON")
	output := c.flags.String("output", "", "write to this `file`")
	args, err := c.parse(1, 1000)
	if err != nil {
		return err
	}
	o, err := page()
	if err != nil {
		return err
	}
	if *output == "" && !*asJSON && slices.Equal(asked(o), []string{scrape.Screenshot}) && c.toTerminal() {
		return usageError{"a screenshot is a picture, which a terminal does not show: --output page.png writes it to a file"}
	}
	var urls []string
	var named []*url.URL
	shelf := &shelf{files: map[string]bool{}}
	for _, at := range args {
		is, err := isFile(at)
		if err != nil {
			return err
		}
		if is {
			shelf.files[at] = true
			continue
		}
		u, err := address.Parse(at)
		if err != nil {
			return err
		}
		urls, named = append(urls, at), append(named, u)
	}
	if len(shelf.files) > 0 {
		if err := o.ForFile(); err != nil {
			return err
		}
	}
	t, err := reach(address.For(ctx, named), 0)
	if err != nil {
		return err
	}
	defer t.close()
	shelf.Reader = t.reader
	if err := naming(t, nil); err != nil {
		return err
	}
	if o.Asks() && t.model == nil {
		return model.None()
	}
	if err := t.reader.Allows(ctx, o, urls...); err != nil {
		return err
	}
	reads := t.crawler(shelf)
	parts := asked(o)
	if *asJSON {
		parts = nil
	}
	apart := len(parts) == 1 && slices.Contains([]string{scrape.Markdown, scrape.HTML, scrape.Raw, scrape.Links, summaryPart}, parts[0])
	var file *os.File
	var waiting []scrape.Unread // for the file
	wrong, first := false, true
	for _, at := range args {
		got, err := reads.Read(ctx, at, o)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			c.tell(at, err)
			if failure.Is(err, failure.Network) && !strings.Contains(at, ":") {
				fmt.Fprintf(c.err, "There is no file %s here either.\n", at)
			}
			wrong = true
			switch lost := unread(at, err); {
			case !*asJSON:
			case *output != "" && file == nil:
				waiting = append(waiting, lost)
			default:
				if err := writeJSON(c.out, lost); err != nil {
					return err
				}
			}
			continue
		}
		if got.Warnings != nil {
			fmt.Fprintf(c.err, "webb: %s: %s\n", at, got.Warnings)
		}
		if said := got.Model; said != nil {
			c.tellCut(at, said)
			fmt.Fprintf(c.err, "webb: %s: %s\n", at, used(said.Name, said.Use))
		}
		if *output != "" && file == nil {
			// Only now, so that the file stays as it is when no page can be read.
			if file, err = os.Create(*output); err != nil {
				return err
			}
			defer file.Close()
			c.out = file
			for _, lost := range waiting {
				if err := writeJSON(c.out, lost); err != nil {
					return err
				}
			}
		}
		if apart && !first {
			fmt.Fprintln(c.out)
		}
		first = false
		if err := write(c.out, got.Document, parts); err != nil {
			return err
		}
	}
	if file != nil {
		if err := file.Close(); err != nil {
			return err
		}
	}
	if wrong {
		return errReported
	}
	return nil
}

func (c *call) tell(url string, err error) { fmt.Fprintf(c.err, "webb: %s: %v\n", url, err) }

// unread is a page or file that has just failed, for a program.
func unread(at string, err error) scrape.Unread {
	why := failure.Of(err)
	if why == nil { // of a file that cannot be opened
		why = failure.New(failure.InvalidRequest, "%w", err)
	}
	return scrape.Unread{URL: at, ReadAt: clock.System{}.Now().UTC().Truncate(time.Millisecond), Error: why}
}

// tellCut says that a model has not seen all of a page.
func (c *call) tellCut(url string, said *model.Said) {
	if said.Cut {
		fmt.Fprintf(c.err, "webb: %s: %s was given the beginning of the page only; --include takes a part of it, and --model-input gives more\n", url, said.Name)
	}
}

// used says what a model took.
func used(name string, u model.Use) string {
	return fmt.Sprintf("%s read %d tokens and wrote %d", name, u.Input, u.Output)
}

func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

// The parts of an answer that are no formats.
const (
	productPart = "product"
	fieldsPart  = "fields"
	entriesPart = "entries"
	askPart     = "ask"
	summaryPart = "summary"
)

// asked names the parts of an answer that options ask for.
func asked(o scrape.Options) []string {
	parts := slices.Clone(o.Formats)
	if o.Product {
		parts = append(parts, productPart)
	}
	if o.Fields != nil {
		parts = append(parts, fieldsPart)
	}
	if o.Entries != nil {
		parts = append(parts, entriesPart)
	}
	if o.Ask != nil {
		parts = append(parts, askPart)
	}
	if o.Summary {
		parts = append(parts, summaryPart)
	}
	return parts
}

// write prints the one part that was asked for as itself, and else the API's JSON.
func write(w io.Writer, d scrape.Document, parts []string) error {
	if len(parts) != 1 {
		return writeJSON(w, d)
	}
	text := d.Text()
	switch parts[0] {
	case productPart:
		return writeJSON(w, d.Product)
	case fieldsPart:
		return writeJSON(w, d.Fields)
	case entriesPart:
		for _, e := range d.Entries {
			if err := writeJSON(w, e); err != nil {
				return err
			}
		}
		return nil
	case askPart:
		return writeJSON(w, d.Model.Answer)
	case summaryPart:
		text = d.Model.Summary
	case scrape.HTML:
		text = d.HTML
	case scrape.Raw:
		text = d.Raw
	case scrape.Links:
		text = lines(d.Links)
	case scrape.Screenshot:
		_, err := w.Write(d.Screenshot)
		return err
	}
	_, err := fmt.Fprintln(w, text)
	return err
}

// crawlSite reads a site and prints each page as it is read.
func crawlSite(ctx context.Context, c *call) error {
	page, reach, naming := c.page(c.asking()), c.reach(), c.naming()
	o := site.Defaults()
	c.crawling(&o)
	output := c.flags.String("output", "", "write a file for each page to this `directory`, and print its name")
	asJSON := c.flags.Bool("json", false, "write the API's JSON to these files, as is printed without --output")
	args, err := c.parse(1, 1)
	if err != nil {
		return err
	}
	if o.Page, err = page(); err != nil {
		return err
	}
	if err := o.Compile(); err != nil {
		return err
	}
	start, err := address.Parse(args[0])
	if err != nil {
		return err
	}
	t, err := reach(address.For(ctx, []*url.URL{start}), 0)
	if err != nil {
		return err
	}
	defer t.close()
	if err := naming(t, nil); err != nil {
		return err
	}
	if o.Page.Asks() && t.model == nil {
		return model.None()
	}
	if err := t.reader.Allows(ctx, o.Page, args...); err != nil {
		return err
	}
	p := &printer{call: c, parts: asked(o.Page), directory: *output, names: map[string]bool{}}
	if *asJSON {
		p.parts = nil
	}
	err = t.crawler(t.reader).Crawl(ctx, start, o, nil, p)
	p.sum(err == nil)
	if err == nil && p.left == 0 {
		c.narrow(start, p.read+p.failed, p.outside)
	}
	if err == nil && (p.failed > 0 || p.read == 0) || p.toldLast(err) {
		return errReported
	}
	return err
}

// A printer is a crawl's log that prints it.
type printer struct {
	*call
	parts        []string
	directory    string
	names        map[string]bool
	read, failed int
	disallowed   int // by robots.txt
	left         int // found and not read
	outside      int // linked to, and left out by the scope
	last         error
	model        string // that was asked
	use          model.Use
}

func (p *printer) Found(pages []site.Target) error {
	p.left += len(pages)
	return nil
}

func (p *printer) Read(r site.Result) error {
	p.left += len(r.Found) - 1
	p.outside += r.Outside
	switch {
	case failure.Is(r.Err, failure.Robots):
		// What a site asks to be left alone is no failure of the crawl.
		p.disallowed++
		return p.lost(r)
	case r.Err != nil:
		p.failed, p.last = p.failed+1, r.Err
		return p.lost(r)
	case r.Silent:
		return nil
	}
	p.read++
	if said := r.Page.Model; said != nil {
		p.tellCut(r.URL, said)
		p.model = said.Name
		p.use.Add(said.Use)
	}
	if p.directory == "" {
		return writeJSON(p.out, r.Page.Document)
	}
	if w := r.Page.Warnings; w != nil {
		fmt.Fprintf(p.err, "webb: %s: %s\n", r.URL, w)
	}
	return p.save(r.Page.Document)
}

// lost says that a page could not be read.
func (p *printer) lost(r site.Result) error {
	p.tell(r.URL, r.Err)
	if p.directory != "" {
		return nil
	}
	return writeJSON(p.out, unread(r.URL, r.Err))
}

// narrow says that the start address may be a narrower one than was meant, such as that of a
// list whose posts are not below it.
func (c *call) narrow(start *url.URL, pages, outside int) {
	if outside > pages {
		fmt.Fprintf(c.err, "webb: most links lead to pages that are not below %s; --scope host takes them too\n", start.EscapedPath())
	}
}

// toldLast reports whether an error is the failure that was told last.
func (p *printer) toldLast(err error) bool { return err != nil && err == p.last }

// sum says how many pages there were, and how many a crawl that came to its end left out.
func (p *printer) sum(ended bool) {
	if p.directory != "" || p.failed > 0 || p.read == 0 && ended {
		text := fmt.Sprintf("%s read, %d could not be", count(p.read, "page"), p.failed)
		if p.disallowed > 0 {
			text += fmt.Sprintf(", %d left out by robots.txt", p.disallowed)
		}
		fmt.Fprintf(p.err, "webb: %s\n", text)
	}
	if p.read+p.failed+p.disallowed == 0 && ended {
		fmt.Fprintln(p.err, "webb: --include-paths and --exclude-paths leave out every page that was found")
	}
	if p.model != "" {
		fmt.Fprintf(p.err, "webb: %s\n", used(p.model, p.use))
	}
	if ended && p.left > 0 {
		fmt.Fprintf(p.err, "webb: %s found; --limit reads more\n", count(p.left, "more page"))
	}
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{M}\p{N}._=-]+`)

// maxName is how many bytes of a part of an address name a file. File systems take 255,
// with the extension and a number.
const maxName = 120

// maxPath is how many bytes of an address do. Some systems take a path of 1,024.
const maxPath = 600

// save writes a page to the file its address names, a directory for each part of the path
// below one for the host, and prints the file's name.
func (p *printer) save(d scrape.Document) error {
	u, err := url.Parse(d.FinalURL)
	if err != nil {
		return err
	}
	parts := []string{u.Host}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 1 || strings.HasSuffix(u.Path, "/") {
		parts = append(parts, "index")
	}
	if u.RawQuery != "" {
		parts[len(parts)-1] += "_" + u.RawQuery
	}
	for i, part := range parts {
		part = strings.Trim(unsafeName.ReplaceAllString(part, "-"), ".")
		if part == "" {
			part = "-"
		}
		// What is left of a character that was cut is dropped: not every file system takes it.
		parts[i] = strings.ToValidUTF8(part[:min(len(part), maxName)], "")
	}
	extension := ".json"
	if len(p.parts) == 1 {
		extension = map[string]string{
			scrape.Markdown: ".md", scrape.HTML: ".html", scrape.Raw: ".html", scrape.Links: ".txt", scrape.Screenshot: ".png",
			productPart: ".json", fieldsPart: ".json", entriesPart: ".jsonl", askPart: ".json", summaryPart: ".txt",
		}[p.parts[0]]
	}
	last := len(parts) - 1
	room := maxPath - len(parts[last])
	for i, part := range parts[:last] {
		// No directory has the name that the file of another page has. Beside a host's are none.
		if i > 0 && strings.HasSuffix(strings.ToLower(part), extension) {
			parts[i] += "-"
		}
		if room -= len(parts[i]); room < 0 {
			parts = append(parts[:i], parts[last]) // of a very deep one, the innermost are left out
			break
		}
	}
	name := filepath.Join(append([]string{p.directory}, parts...)...)
	for n := 2; p.names[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s-%d", strings.TrimSuffix(name, fmt.Sprintf("-%d", n-1)), n)
	}
	p.names[strings.ToLower(name)] = true
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	name += extension
	file, err := os.Create(name)
	if err != nil {
		return err
	}
	if err := errors.Join(write(file, d, p.parts), file.Close()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(p.out, name)
	return err
}

// mapSite lists the addresses of a site.
func mapSite(ctx context.Context, c *call) error {
	reach := c.reach()
	o := site.MapDefaults()
	c.choice(&o.Choice)
	f := c.flags
	f.StringVar(&o.Search, "search", "", "list the addresses that hold these `words`, best match first")
	f.IntVar(&o.Limit, "limit", o.Limit, "list at most this `number` of addresses")
	f.DurationVar(&o.Timeout, "timeout", o.Timeout, "give up after this `time`")
	asJSON := f.Bool("json", false, "print the API's JSON")
	args, err := c.parse(1, 1)
	if err != nil {
		return err
	}
	if err := o.Compile(); err != nil {
		return err
	}
	start, err := address.Parse(args[0])
	if err != nil {
		return err
	}
	t, err := reach(address.For(ctx, []*url.URL{start}), 0)
	if err != nil {
		return err
	}
	defer t.close()
	found, err := t.crawler(t.reader).Map(ctx, start, o)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.out, found)
	}
	switch {
	case len(found.Links) > 0:
	case o.Search != "":
		fmt.Fprintf(c.err, "webb: no address that was found holds %q, and no title; without --search all are listed\n", o.Search)
	default:
		fmt.Fprintln(c.err, "webb: --include-paths and --exclude-paths leave out every address that was found")
	}
	if found.Left > 0 {
		fmt.Fprintf(c.err, "webb: %s found; --limit lists more\n", count(found.Left, "more address"))
	} else if o.Search == "" {
		c.narrow(start, len(found.Links), found.Outside)
	}
	if len(found.Links) > 0 {
		_, err = fmt.Fprintln(c.out, lines(found.Links))
	}
	return err
}

// lines gives each address a line of its own.
func lines(links []content.Link) string {
	var out []string
	for _, l := range links {
		out = append(out, l.URL)
	}
	return strings.Join(out, "\n")
}
