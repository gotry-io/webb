package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

// own is what a person's own command may reach: their networks and machine too.
func own() *address.Guard { return &address.Guard{Private: true} }

// scrapePages reads each address in turn.
func scrapePages(ctx context.Context, c *call) error {
	page, reach := c.page(), c.reach()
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
	to := make([]*url.URL, len(args))
	for i, text := range args {
		if to[i], err = address.Parse(text); err != nil {
			return err
		}
	}
	if *output != "" {
		file, err := os.Create(*output)
		if err != nil {
			return err
		}
		defer file.Close()
		c.out = file
	}
	t, err := reach(own(), 0)
	if err != nil {
		return err
	}
	defer t.close()
	wrong := false
	for i, u := range to {
		got, err := t.reader.Read(ctx, u, o)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			c.tell(u.String(), err)
			wrong = true
			continue
		}
		if got.Warning != "" {
			fmt.Fprintf(c.err, "webb: %s: %s\n", u, got.Warning)
		}
		if *asJSON || len(o.Formats) > 1 {
			err = writeJSON(c.out, got.Document)
		} else {
			if i > 0 && o.Formats[0] != scrape.Screenshot {
				fmt.Fprintln(c.out)
			}
			err = write(c.out, got.Document, o.Formats[0])
		}
		if err != nil {
			return err
		}
	}
	if wrong {
		return errReported
	}
	return nil
}

func (c *call) tell(url string, err error) { fmt.Fprintf(c.err, "webb: %s: %v\n", url, err) }

func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

// write prints one format as itself.
func write(w io.Writer, d scrape.Document, format string) error {
	text := d.Markdown
	switch format {
	case scrape.HTML:
		text = d.HTML
	case scrape.RawHTML:
		text = d.RawHTML
	case scrape.Links:
		text = strings.Join(d.Links, "\n")
	case scrape.Screenshot:
		_, data, _ := strings.Cut(d.Screenshot, ",")
		image, err := base64.StdEncoding.DecodeString(data)
		if err == nil {
			_, err = w.Write(image)
		}
		return err
	}
	_, err := fmt.Fprintln(w, text)
	return err
}

// crawlSite reads a site and prints each page as it is read.
func crawlSite(ctx context.Context, c *call) error {
	page, reach := c.page(), c.reach()
	o := site.Defaults()
	f := c.flags
	f.IntVar(&o.Limit, "limit", 100, "read at most this `number` of pages")
	f.IntVar(&o.MaxDepth, "max-depth", -1, "follow links this `number` of steps from the start; -1 for any")
	f.Var((*repeated)(&o.IncludePaths), "include-paths", "take only paths that match this `pattern`; may be repeated")
	f.Var((*repeated)(&o.ExcludePaths), "exclude-paths", "leave out paths that match this `pattern`; may be repeated")
	f.BoolVar(&o.EntireDomain, "entire-domain", false, "read the whole host, not only what is below the start")
	f.BoolVar(&o.Subdomains, "subdomains", false, "read the domain's other hosts too")
	f.BoolVar(&o.ExternalLinks, "external-links", false, "read the pages of other sites that this one links to")
	f.StringVar(&o.Sitemap, "sitemap", site.Include, "`use` the sitemap (include), only it, or skip it")
	f.BoolVar(&o.IgnoreQuery, "ignore-query", false, "take addresses that differ in their query for one page")
	f.BoolVar(&o.IgnoreRobots, "ignore-robots", false, "do not follow robots.txt, on a site you are responsible for")
	f.DurationVar(&o.Delay, "delay", 0, "wait this `time` between pages")
	f.IntVar(&o.Concurrency, "concurrency", o.Concurrency, "read this `number` of pages at a time")
	output := f.String("output", "", "write a file for each page to this `directory`")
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
	t, err := reach(own(), 0)
	if err != nil {
		return err
	}
	defer t.close()
	p := &printer{call: c, format: o.Page.Formats[0], several: len(o.Page.Formats) > 1, directory: *output, names: map[string]bool{}}
	err = site.Crawler{Client: t.client, Reader: t.reader}.Crawl(ctx, start, o, nil, p)
	p.sum()
	if err == nil && p.failed > 0 || p.toldLast(err) {
		return errReported
	}
	return err
}

// A printer is a crawl's log that prints it.
type printer struct {
	*call
	format       string
	several      bool
	directory    string
	names        map[string]bool
	read, failed int
	last         error
}

func (p *printer) Found([]site.Target) error { return nil }

func (p *printer) Read(r site.Result) error {
	switch {
	case failure.Is(r.Err, failure.Robots):
		// What a site asks to be left alone is no failure of the crawl.
		p.tell(r.URL, r.Err)
		return nil
	case r.Err != nil:
		p.failed, p.last = p.failed+1, r.Err
		p.tell(r.URL, r.Err)
		return nil
	case r.Silent:
		return nil
	}
	p.read++
	if p.directory == "" {
		return writeJSON(p.out, r.Page.Document)
	}
	if w := r.Page.Warning; w != "" {
		fmt.Fprintf(p.err, "webb: %s: %s\n", r.URL, w)
	}
	return p.save(r.Page.Document)
}

// toldLast reports whether an error is the failure that was told last.
func (p *printer) toldLast(err error) bool { return err != nil && err == p.last }

func (p *printer) sum() {
	if p.directory != "" || p.failed > 0 {
		fmt.Fprintf(p.err, "webb: %d pages read, %d could not be\n", p.read, p.failed)
	}
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}._=-]+`)

// save writes a page to the file its address names: a directory for each part of the
// path, below one for the host.
func (p *printer) save(d scrape.Document) error {
	u, err := url.Parse(d.Metadata.URL)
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
		parts[i] = part[:min(len(part), 120)]
	}
	extension := map[string]string{scrape.HTML: ".html", scrape.RawHTML: ".html", scrape.Links: ".txt", scrape.Screenshot: ".png"}[p.format]
	if extension == "" {
		extension = ".md"
	}
	if p.several {
		extension = ".json"
	}
	name := filepath.Join(append([]string{p.directory}, parts...)...)
	for n := 2; p.names[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s-%d", strings.TrimSuffix(name, fmt.Sprintf("-%d", n-1)), n)
	}
	p.names[strings.ToLower(name)] = true
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	file, err := os.Create(name + extension)
	if err != nil {
		return err
	}
	defer file.Close()
	if p.several {
		return writeJSON(file, d)
	}
	return write(file, d, p.format)
}

// mapSite lists the addresses of a site.
func mapSite(ctx context.Context, c *call) error {
	reach := c.reach()
	o := site.MapDefaults()
	f := c.flags
	f.StringVar(&o.Search, "search", "", "list the addresses that hold these `words`, best match first")
	f.IntVar(&o.Limit, "limit", o.Limit, "list at most this `number` of addresses")
	f.StringVar(&o.Sitemap, "sitemap", o.Sitemap, "`use` the sitemap (include), only it, or skip it")
	f.BoolVar(&o.Subdomains, "subdomains", o.Subdomains, "list the domain's other hosts too")
	f.BoolVar(&o.IgnoreQuery, "ignore-query", o.IgnoreQuery, "take addresses that differ in their query for one page")
	timeout := f.Duration("timeout", time.Minute, "give up after this `time`")
	asJSON := f.Bool("json", false, "print the API's JSON")
	args, err := c.parse(1, 1)
	if err != nil {
		return err
	}
	if err := o.Check(); err != nil {
		return err
	}
	start, err := address.Parse(args[0])
	if err != nil {
		return err
	}
	t, err := reach(own(), 0)
	if err != nil {
		return err
	}
	defer t.close()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	links, err := site.Crawler{Client: t.client, Reader: t.reader}.Map(ctx, start, o)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.out, links)
	}
	for _, l := range links {
		if _, err := fmt.Fprintln(c.out, l.URL); err != nil {
			return err
		}
	}
	return nil
}
