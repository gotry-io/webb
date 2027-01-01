package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/browser"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/wire"
)

// A list is an option that is given several times, or with commas.
type list []string

func (l *list) String() string { return strings.Join(*l, ",") }

func (l *list) Set(text string) error {
	for part := range strings.SplitSeq(text, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*l = append(*l, part)
		}
	}
	return nil
}

// A repeated is an option that is given several times and may hold commas, as selectors
// and patterns do.
type repeated []string

func (r *repeated) String() string { return strings.Join(*r, " ") }

func (r *repeated) Set(text string) error {
	*r = append(*r, text)
	return nil
}

// A secret is an option that is given several times and may hold a password or a key.
// With "@" and a file's name it is given for each line of the file, and with "@-" for each
// of standard input, so that no command line shows it (docs/design/cli.md, Secrets).
type secret []string

func (s *secret) String() string { return "" }

func (s *secret) Set(text string) error {
	name, ok := strings.CutPrefix(text, "@")
	if !ok {
		*s = append(*s, text)
		return nil
	}
	all, err := held(name)
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(all)) {
		if line = strings.TrimRight(line, "\r\n"); strings.TrimSpace(line) != "" {
			*s = append(*s, line)
		}
	}
	return nil
}

// A whole is an option that may hold a secret, too, and is given once: with "@" and a file's
// name, or "@-", it is all that stands there but for the line break at the end.
type whole string

func (w *whole) String() string { return "" }

func (w *whole) Set(text string) error {
	name, ok := strings.CutPrefix(text, "@")
	if !ok {
		*w = whole(text)
		return nil
	}
	all, err := held(name)
	*w = whole(strings.TrimSuffix(strings.TrimSuffix(string(all), "\n"), "\r"))
	return err
}

// held is what a file holds, or standard input for "-".
func held(name string) (all []byte, err error) {
	if name == "-" {
		all, err = io.ReadAll(os.Stdin)
	} else {
		all, err = os.ReadFile(name)
	}
	return all, plainly(err)
}

// plainly is why a file could not be read, without its name.
func plainly(err error) error {
	if why, ok := errors.AsType[*fs.PathError](err); ok {
		return why.Err
	}
	return err
}

// tools are what reads pages for a command.
type tools struct {
	client *fetch.Client
	proxy  *url.URL // the way out, nil for none
	shown  *browser.Browser
	reader *scrape.Reader
	model  *model.Model // nil when none is named
}

// crawler reads with a reader, which is the tools' own or one made of it.
func (t *tools) crawler(r site.Reader) site.Crawler {
	c := site.Crawler{Client: t.client, Reader: r}
	if t.model != nil {
		c.Model = t.model
	}
	return c
}

func (t *tools) close() {
	if t.shown != nil {
		t.shown.Close()
	}
	if t.model != nil {
		t.model.Close()
	}
	t.reader.Close()
	t.client.Close()
}

// reach adds the options of how pages are reached, and returns what makes the tools of
// them once they are parsed: which addresses may be reached, and how many pages the
// browser opens at a time.
func (c *call) reach() func(g *address.Guard, pages int) (*tools, error) {
	defer c.section(ofWay)()
	path := c.flags.String("browser-path", c.env("WEBB_BROWSER_PATH"), "the `file` of Chrome or Chromium")
	at := c.flags.String("browser-url", c.env("WEBB_BROWSER_URL"), "the DevTools `address` of a browser that runs elsewhere")
	noSandbox := c.flags.Bool("no-sandbox", false, "start the browser without its sandbox, inside a container")
	usage := "go out through this http, https or socks5 `proxy`: its address, or the name of one that WEBB_PROXY_<NAME> holds"
	if c.ways != nil {
		usage += "; of several names with commas, read a page through the next when it is refused by one"
	}
	proxy := c.flags.String("proxy", "", usage)
	return func(g *address.Guard, pages int) (*tools, error) {
		named, err := fetch.ProxiesFrom(c.environ)
		if err != nil {
			return nil, err
		}
		lists, err := fetch.ListsFrom(c.environ)
		if err != nil {
			return nil, err
		}
		o := fetch.Options{Version: release(), Guard: g, Proxies: named, Lists: lists}
		all := *proxy
		if c.ways != nil && strings.Contains(all, ",") {
			all = "" // the page's options have them
		}
		switch text := cmp.Or(all, c.env("WEBB_PROXY")); {
		case text == "", all == fetch.Direct:
		case fetch.IsProxyName(text):
			if o.Proxy, err = named.Named(text); err != nil {
				return nil, err
			}
		default:
			if o.Proxy, err = fetch.ParseProxy(text); err != nil {
				return nil, usageError{"--proxy: " + err.Error()}
			}
		}
		t := &tools{client: fetch.New(o), proxy: o.Proxy}
		if *path == "" {
			*path = browser.Find()
		} else if _, err := exec.LookPath(*path); err != nil {
			return nil, usageError{fmt.Sprintf("--browser-path, or WEBB_BROWSER_PATH, names %s: %v", *path, plainly(err))}
		}
		var shows scrape.Browser
		if *path != "" || *at != "" {
			t.shown = browser.New(browser.Options{Path: *path, URL: *at, NoSandbox: *noSandbox, Pages: pages, Client: t.client, Notes: c.browserNotes(), Shelf: c.shelf})
			shows = t.shown
		}
		t.reader = scrape.NewReader(t.client, shows)
		t.reader.Sessions = &session.Files{Clock: t.client.Clock()}
		return t, nil
	}
}

// browserNotes is the file that keeps the browser's name from one command to the next, none
// when there is no directory for it.
func (c *call) browserNotes() string {
	directory := c.env("XDG_CACHE_HOME")
	if home := c.env("HOME"); directory == "" && home != "" {
		directory = filepath.Join(home, ".cache")
		if runtime.GOOS == "darwin" {
			directory = filepath.Join(home, "Library", "Caches")
		}
	}
	if directory == "" {
		return ""
	}
	return filepath.Join(directory, "webb", "browser.json")
}

// naming adds the options that name a language model, and returns what gives it to the
// tools, when there is one. limit adds what it may use.
func (c *call) naming() func(t *tools, limit func(*model.Options)) error {
	defer c.section(ofModel)()
	at := c.flags.String("model-url", c.env("WEBB_MODEL_URL"), "ask a language model at this `address`: that of its provider's API; its key is WEBB_MODEL_KEY")
	name := c.flags.String("model", c.env("WEBB_MODEL"), "the `name` its provider has for the model")
	input := c.flags.String("model-input", c.env("WEBB_MODEL_INPUT"), "give it at most this `number` of bytes of a page (100000)")
	return func(t *tools, limit func(*model.Options)) error {
		if *at == "" && *name == "" {
			return nil
		}
		o := model.Options{URL: *at, Name: *name, Key: c.env("WEBB_MODEL_KEY"), Proxy: t.proxy, Version: release()}
		if *input != "" {
			n, err := strconv.Atoi(*input)
			if err != nil || n < model.MinInput || n > model.MaxInput {
				return usageError{fmt.Sprintf("--model-input takes a number from %d to %d", model.MinInput, model.MaxInput)}
			}
			o.Input = n
		}
		if limit != nil {
			limit(&o)
		}
		var err error
		t.model, err = model.New(o)
		return err
	}
}

// reading adds the options of the pages of a command that reads them itself, and returns what
// gives them once they are parsed. It comes before reach, whose --proxy may name several.
func (c *call) reading() func() (scrape.Options, error) {
	c.ways = func(o *scrape.Options) error {
		if text := c.flags.Lookup("proxy").Value.String(); strings.Contains(text, ",") {
			(*list)(&o.Proxy).Set(text)
		}
		return nil
	}
	return c.page(c.asking(), c.ways)
}

// asking adds the options of what a language model is to say of a page, and returns what
// takes them over. A question becomes the JSON of a request, as rules do.
func (c *call) asking() func(o *scrape.Options) error {
	defer c.section(ofModel)()
	question := c.flags.String("ask", "", "have a language model answer this `question` about the page, in words or as the API's JSON with a prompt and a schema")
	summary := c.flags.Bool("summary", false, "have a language model summarize the page")
	return func(o *scrape.Options) error {
		o.Summary = *summary
		if *question == "" {
			return nil
		}
		var request any = map[string]string{"ask": *question}
		if strings.HasPrefix(*question, "{") {
			if !json.Valid([]byte(*question)) {
				return usageError{`--ask takes a question in words, or JSON such as '{"prompt": "The price", "schema": {"type": "object"}}'`}
			}
			request = map[string]json.RawMessage{"ask": json.RawMessage(*question)}
		}
		var asked struct {
			Ask *model.Ask `json:"ask"`
		}
		text, err := json.Marshal(request)
		if err == nil {
			err = wire.Read(text, &asked)
		}
		o.Ask = asked.Ask
		return err
	}
}

// A window is a viewport as it is written on the command line.
type window struct{ to **scrape.Viewport }

func (w window) String() string { return "" }

func (w window) Set(text string) error {
	width, height, _ := strings.Cut(text, "x")
	x, err := strconv.Atoi(width)
	y, wrong := strconv.Atoi(height)
	if err != nil || wrong != nil {
		return errors.New("a size is written as 1280x800")
	}
	*w.to = &scrape.Viewport{Width: x, Height: y}
	return nil
}

// rules reads what a command line says to take of a page. They become the JSON of a
// request, so that both are understood, and refused, by the same code.
func rules(product bool, fields []string, entries *string) (extract.Rules, error) {
	var r extract.Rules
	request, named := map[string]any{}, map[string]any{}
	for _, text := range fields {
		name, rule, ok := strings.Cut(text, "=")
		switch {
		case !ok:
			return r, usageError{"--fields takes name=selector, such as price=.price"}
		case named[name] != nil:
			return r, usageError{fmt.Sprintf("--fields has two rules for %q", name)}
		case !strings.HasPrefix(rule, "{"):
			named[name] = rule
		case !json.Valid([]byte(rule)):
			return r, usageError{fmt.Sprintf("--fields: the rule for %q is not valid JSON", name)}
		default:
			named[name] = json.RawMessage(rule)
		}
		request["fields"] = named
	}
	if product {
		request["product"] = true
	}
	if entries != nil {
		if !json.Valid([]byte(*entries)) {
			return r, usageError{`--entries takes JSON, such as '{"selector": ".post", "fields": {"title": "h2"}}'`}
		}
		request["entries"] = json.RawMessage(*entries)
	}
	text, err := json.Marshal(request)
	if err == nil {
		err = wire.Read(text, &r)
	}
	return r, err
}

// actions reads those of a command line in the same way: each a name and what it is about,
// or the API's JSON.
func actions(given []string) ([]scrape.Action, error) {
	var request struct {
		Actions []any `json:"actions"`
	}
	for i, text := range given {
		name, about, ok := strings.Cut(text, "=")
		windows, wrong := strconv.Atoi(about)
		switch {
		case strings.HasPrefix(text, "{") && !json.Valid([]byte(text)):
			return nil, usageError{fmt.Sprintf("--actions: actions.%d is not valid JSON", i)}
		case strings.HasPrefix(text, "{"):
			request.Actions = append(request.Actions, json.RawMessage(text))
		case !ok:
			return nil, usageError{"--actions takes name=value, such as click=.more, or the API's JSON"}
		case name == "scroll" && wrong == nil:
			request.Actions = append(request.Actions, map[string]int{name: windows})
		default:
			request.Actions = append(request.Actions, map[string]string{name: about})
		}
	}
	var o struct {
		Actions []scrape.Action `json:"actions"`
	}
	text, err := json.Marshal(request)
	if err == nil {
		err = wire.Read(text, &o)
	}
	return o.Actions, err
}

// page adds the options of a page, and returns what makes them of what was parsed, with
// what more adds to them.
func (c *call) page(more ...func(*scrape.Options) error) func() (scrape.Options, error) {
	var formats, languages, block list
	var headers, acts secret
	var product bool
	var fields repeated
	var entries *string
	o := scrape.Defaults()
	f := c.flags
	end := c.section(ofPage)
	f.Var(&formats, "formats", "give these `formats`: markdown, html, raw, links or screenshot; several with commas (markdown, unless a product, fields or entries are taken)")
	f.BoolVar(&product, "product", false, "take the name, price, currency and availability of the page's product, as shops say them for machines")
	f.Var(&fields, "fields", "take a value, `name=selector`: price=.price, link=a@href, or with a pattern behind it a part of one, version='h1 /v([0-9.]+)/'; or the API's JSON after the =; may be repeated")
	f.Func("entries", "take a list by these `rules`, the API's JSON; {} takes what a feed or a sitemap lists", func(text string) error {
		entries = &text
		return nil
	})
	f.StringVar(&o.Content, "content", o.Content, "take the page's `part` without header, navigation and footer (main), or all")
	f.Var((*repeated)(&o.Include), "include", "take only the elements this `selector` matches; may be repeated")
	f.Var((*repeated)(&o.Exclude), "exclude", "leave out the elements this `selector` matches; may be repeated")
	f.Var((*repeated)(&o.IncludeLines), "include-lines", "take only the lines of the Markdown that have this `text`, or this /pattern/; may be repeated")
	f.Var((*repeated)(&o.ExcludeLines), "exclude-lines", "leave out the lines of the Markdown that have this `text`, or this /pattern/; may be repeated")
	f.BoolVar(&o.Banners, "consent-banners", false, "read the page with its consent banner, which is left out of it otherwise")
	f.StringVar(&o.Addresses, "addresses", o.Addresses, "`which` addresses the Markdown has: all, links for none of images, or none; what links and images say stays")
	f.BoolVar(&o.InlineImages, "inline-images", false, "keep in the Markdown the images whose data the page itself holds")
	f.StringVar(&o.PDFPages, "pdf-pages", "", "read only these `pages` of a PDF, as in 12, 3-12 or 300-")
	end()
	end = c.section(ofBrowser)
	f.StringVar((*string)(&o.Browser), "browser", string(o.Browser), "use the browser `when` a page needs it (auto), always or never")
	f.StringVar((*string)(&o.Identity), "identity", string(o.Identity), "ask under this `name`: webb, the browser's own (browser), or that one when webb is refused (auto)")
	f.Var(&acts, "actions", "do something first, `name=value`: click=.more, press=Enter, scroll=10, or the API's JSON; may be repeated, and @file gives one a line")
	f.StringVar(&o.WaitFor, "wait-for", "", "wait for an element that matches this `selector`")
	f.DurationVar(&o.Wait, "wait", 0, "wait this `time` once the page is ready")
	f.BoolVar(&o.Mobile, "mobile", false, "show the page as a phone does")
	f.Var(window{&o.Viewport}, "viewport", "the `size` of the browser's window, such as 1280x800")
	f.Var(&block, "block", "keep this `host`, with those below it, out of the page, or those of a list: trackers, or one whose file WEBB_BLOCK_<NAME> holds; several with commas")
	f.BoolVar(&o.FullPage, "full-page", false, "take the screenshot of the whole page, not of the window")
	end()
	end = c.section(ofRequest)
	f.Var((*whole)(&o.Body), "body", "ask with POST and send this `text`, a form's fields as in \"q=lamp&sort=price\" or JSON; @file sends a file. Only for what may be sent again and again, such as a search: a monitor sends it with every check")
	f.StringVar(&o.Method, "method", "", "ask with this `method`: POST, without a body")
	f.Var(&headers, "headers", "send a `\"Name: value\"`; may be repeated, and @file gives one a line")
	f.StringVar(&o.Session, "session", "", "read as who is logged in by this `session`: its file, or the name the server has for it with monitor add")
	f.Var(&languages, "languages", "ask for the page in this `language`, such as de-DE; several with commas")
	f.BoolVar(&o.Insecure, "insecure", false, "take the site's certificate as it is")
	f.DurationVar(&o.Timeout, "timeout", o.Timeout, "give up on a page after this `time`")
	end()
	return func() (scrape.Options, error) {
		if len(formats) > 0 {
			o.Formats = formats
		}
		o.Languages, o.Block = languages, block
		for _, h := range headers {
			name, value, ok := strings.Cut(h, ":")
			if !ok {
				return o, usageError{"--headers takes \"Name: value\""}
			}
			if o.Headers == nil {
				o.Headers = map[string]string{}
			}
			o.Headers[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
		var err error
		if o.Rules, err = rules(product, fields, entries); err != nil {
			return o, err
		}
		if o.Actions, err = actions(acts); err != nil {
			return o, err
		}
		for _, add := range more {
			if err := add(&o); err != nil {
				return o, err
			}
		}
		err = o.Compile()
		return o, err
	}
}

// crawling adds the options of reading a site, but for those of a page.
func (c *call) crawling(o *site.Options) {
	c.choice(&o.Choice)
	defer c.section(ofSite)()
	f := c.flags
	f.IntVar(&o.Limit, "limit", o.Limit, "read at most this `number` of pages")
	f.IntVar(&o.MaxDepth, "max-depth", o.MaxDepth, "follow links this `number` of steps from the start; -1 for any")
	f.BoolVar(&o.IgnoreRobots, "ignore-robots", false, "do not follow robots.txt, on a site you are responsible for")
	f.DurationVar(&o.Delay, "delay", 0, "wait this `time` between pages")
	f.IntVar(&o.Concurrency, "concurrency", o.Concurrency, "read this `number` of pages at a time")
}

// choice adds the options of which addresses belong to a site.
func (c *call) choice(o *site.Choice) {
	defer c.section(ofSite)()
	f := c.flags
	f.StringVar(&o.Scope, "scope", o.Scope, "take what is below the start address (path), on its host, or on its domain; the `border` is one of the three")
	f.BoolVar(&o.ExternalLinks, "external-links", false, "take the pages of other sites that this one links to")
	f.Var((*repeated)(&o.IncludePaths), "include-paths", "take only paths that match this `pattern`; may be repeated")
	f.Var((*repeated)(&o.ExcludePaths), "exclude-paths", "leave out paths that match this `pattern`; may be repeated")
	f.BoolVar(&o.MatchFullURL, "match-full-url", false, "compare these patterns with the whole address")
	f.StringVar(&o.Sitemap, "sitemap", o.Sitemap, "`use` the sitemap beside the links (include), only it, or skip it")
	f.BoolVar(&o.IgnoreQuery, "ignore-query", false, "take addresses that differ in their query for one page")
}
