package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/browser"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/fetch"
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

// tools are what reads pages for a command.
type tools struct {
	client *fetch.Client
	shown  *browser.Browser
	reader *scrape.Reader
}

func (t *tools) close() {
	if t.shown != nil {
		t.shown.Close()
	}
	t.reader.Close()
	t.client.Close()
}

// reach adds the options of how pages are reached, and returns what makes the tools of
// them once they are parsed: which addresses may be reached, and how many pages the
// browser opens at a time.
func (c *call) reach() func(g *address.Guard, pages int) (*tools, error) {
	path := c.flags.String("browser-path", c.env("WEBB_BROWSER_PATH"), "the `file` of Chrome or Chromium")
	at := c.flags.String("browser-url", c.env("WEBB_BROWSER_URL"), "the DevTools `address` of a browser that runs elsewhere")
	noSandbox := c.flags.Bool("no-sandbox", false, "start the browser without its sandbox, inside a container")
	proxy := c.flags.String("proxy", "", "go out through an http, https or socks5 proxy at this `address`")
	return func(g *address.Guard, pages int) (*tools, error) {
		o := fetch.Options{Version: release(), Guard: g}
		text := *proxy
		if text == "" {
			text = c.env("WEBB_PROXY")
		}
		if text != "" {
			u, err := url.Parse(text)
			if err != nil || u.Host == "" || !strings.Contains(" http https socks5 socks5h ", " "+u.Scheme+" ") {
				return nil, usageError{"--proxy takes an http, https or socks5 address"}
			}
			o.Proxy = u
		}
		t := &tools{client: fetch.New(o)}
		if *path == "" {
			*path = browser.Find()
		}
		var shows scrape.Browser
		if *path != "" || *at != "" {
			t.shown = browser.New(browser.Options{Path: *path, URL: *at, NoSandbox: *noSandbox, Pages: pages, Client: t.client})
			shows = t.shown
		}
		t.reader = scrape.NewReader(t.client, shows)
		t.reader.Sessions = &session.Files{Clock: t.client.Clock()}
		return t, nil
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

// rules reads the fields and entries of a command line. They become the JSON of a
// request, so that both are understood, and refused, by the same code.
func rules(fields []string, entries *string) (extract.Rules, error) {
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
	for _, text := range given {
		name, about, ok := strings.Cut(text, "=")
		windows, wrong := strconv.Atoi(about)
		switch {
		case strings.HasPrefix(text, "{") && !json.Valid([]byte(text)):
			return nil, usageError{"--actions: " + strconv.Quote(text) + " is not valid JSON"}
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

// page adds the options of a page, and returns what makes them of what was parsed.
func (c *call) page() func() (scrape.Options, error) {
	var formats, languages list
	var headers, fields, acts repeated
	var entries *string
	o := scrape.Defaults()
	f := c.flags
	f.Var(&formats, "formats", "give these `formats`: markdown, html, raw, links or screenshot; several with commas (markdown, unless fields or entries are taken)")
	f.Var(&fields, "fields", "take a value, `name=selector`: price=.price, link=a@href, or the API's JSON after the =; may be repeated")
	f.Func("entries", "take a list by these `rules`, the API's JSON; {} takes what a feed or a sitemap lists", func(text string) error {
		entries = &text
		return nil
	})
	f.StringVar(&o.Content, "content", o.Content, "take the page's `part` without header, navigation and footer (main), or all")
	f.Var((*repeated)(&o.Include), "include", "take only the elements this `selector` matches; may be repeated")
	f.Var((*repeated)(&o.Exclude), "exclude", "leave out the elements this `selector` matches; may be repeated")
	f.StringVar((*string)(&o.Browser), "browser", string(o.Browser), "use the browser `when` a page needs it (auto), always or never")
	f.Var(&acts, "actions", "in the browser, do something first, `name=value`: click=.more, press=Enter, scroll=10, or the API's JSON; may be repeated")
	f.StringVar(&o.WaitFor, "wait-for", "", "in the browser, wait for an element that matches this `selector`")
	f.DurationVar(&o.Wait, "wait", 0, "in the browser, wait this `time` once the page is ready")
	f.BoolVar(&o.Mobile, "mobile", false, "in the browser, show the page as a phone does")
	f.Var(window{&o.Viewport}, "viewport", "the `size` of the browser's window, such as 1280x800")
	f.BoolVar(&o.FullPage, "full-page", false, "take the screenshot of the whole page, not of the window")
	f.BoolVar(&o.InlineImages, "inline-images", false, "keep in the Markdown the images whose data the page itself holds")
	f.IntVar(&o.PDFPages, "pdf-pages", 0, "read only this `number` of pages of a PDF")
	f.Var(&headers, "headers", "send a `\"Name: value\"`; may be repeated")
	f.StringVar(&o.Session, "session", "", "read as who is logged in by this `session`: its file, or the name the server has for it with monitor add")
	f.Var(&languages, "languages", "ask for the page in this `language`, such as de-DE; several with commas")
	f.BoolVar(&o.Insecure, "insecure", false, "take the site's certificate as it is")
	f.DurationVar(&o.Timeout, "timeout", o.Timeout, "give up on a page after this `time`")
	return func() (scrape.Options, error) {
		if len(formats) > 0 {
			o.Formats = formats
		}
		o.Languages = languages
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
		if o.Rules, err = rules(fields, entries); err != nil {
			return o, err
		}
		if o.Actions, err = actions(acts); err != nil {
			return o, err
		}
		err = o.Compile()
		return o, err
	}
}

// crawling adds the options of reading a site, but for those of a page.
func (c *call) crawling(o *site.Options) {
	c.choice(&o.Choice)
	f := c.flags
	f.IntVar(&o.Limit, "limit", o.Limit, "read at most this `number` of pages")
	f.IntVar(&o.MaxDepth, "max-depth", o.MaxDepth, "follow links this `number` of steps from the start; -1 for any")
	f.BoolVar(&o.IgnoreRobots, "ignore-robots", false, "do not follow robots.txt, on a site you are responsible for")
	f.DurationVar(&o.Delay, "delay", 0, "wait this `time` between pages")
	f.IntVar(&o.Concurrency, "concurrency", o.Concurrency, "read this `number` of pages at a time")
}

// choice adds the options of which addresses belong to a site.
func (c *call) choice(o *site.Choice) {
	f := c.flags
	f.StringVar(&o.Scope, "scope", o.Scope, "take what is below the start address (path), on its host, or on its domain; the `border` is one of the three")
	f.BoolVar(&o.ExternalLinks, "external-links", false, "take the pages of other sites that this one links to")
	f.Var((*repeated)(&o.IncludePaths), "include-paths", "take only paths that match this `pattern`; may be repeated")
	f.Var((*repeated)(&o.ExcludePaths), "exclude-paths", "leave out paths that match this `pattern`; may be repeated")
	f.BoolVar(&o.MatchFullURL, "match-full-url", false, "compare these patterns with the whole address")
	f.StringVar(&o.Sitemap, "sitemap", o.Sitemap, "`use` the sitemap beside the links (include), only it, or skip it")
	f.BoolVar(&o.IgnoreQuery, "ignore-query", false, "take addresses that differ in their query for one page")
}
