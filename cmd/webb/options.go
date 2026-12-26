package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/browser"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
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
		return t, nil
	}
}

// page adds the options of a page, and returns what makes them of what was parsed.
func (c *call) page() func() (scrape.Options, error) {
	var (
		formats          list
		include, exclude repeated
		headers          repeated
		languages        list
	)
	f := c.flags
	f.Var(&formats, "format", "markdown, html, rawHtml, links or screenshot; several with commas")
	full := f.Bool("full-page", false, "take the page with its header, navigation and footer")
	f.Var(&include, "include-tags", "take only the elements this `selector` matches; may be repeated")
	f.Var(&exclude, "exclude-tags", "leave out the elements this `selector` matches; may be repeated")
	mode := f.String("browser", "auto", "use the browser `when` a page needs it (auto), always or never")
	wait := f.String("wait-for", "", "in the browser, wait for a `selector` or a number of milliseconds")
	mobile := f.Bool("mobile", false, "in the browser, show the page as a phone does")
	f.Var(&headers, "header", "send a `\"Name: value\"`; may be repeated")
	f.Var(&languages, "language", "ask for the page in this `language`, such as de-DE")
	timeout := f.Duration("timeout", time.Minute, "give up on a page after this `time`")
	insecure := f.Bool("insecure", false, "take certificates as they are")
	return func() (scrape.Options, error) {
		o := scrape.Defaults()
		if len(formats) > 0 {
			o.Formats = formats
		}
		o.OnlyMainContent = !*full
		o.IncludeTags, o.ExcludeTags, o.Languages = include, exclude, languages
		o.Browser, o.Mobile, o.Timeout, o.Insecure = scrape.Mode(*mode), *mobile, *timeout, *insecure
		if ms, err := strconv.Atoi(*wait); err == nil {
			o.WaitFor = time.Duration(ms) * time.Millisecond
		} else {
			o.WaitSelector = *wait
		}
		for _, h := range headers {
			name, value, ok := strings.Cut(h, ":")
			if !ok {
				return o, usageError{"--header takes \"Name: value\""}
			}
			if o.Headers == nil {
				o.Headers = map[string]string{}
			}
			o.Headers[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
		return o, o.Compile()
	}
}
