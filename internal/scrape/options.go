package scrape

import (
	"encoding/json/jsontext"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/wire"
)

// A Mode says when a page is read in Chromium.
type Mode string

// The modes.
const (
	Auto   Mode = "auto"
	Always Mode = "always"
	Never  Mode = "never"
)

// An Identity is the name under which a page is asked for.
type Identity string

// The identities.
const (
	AsWebb    Identity = "webb"
	AsBrowser Identity = "browser"
	AsEither  Identity = "auto" // webb's, and the browser's when that is refused
)

// The methods a page is asked for with.
const (
	Get  = "GET"
	Post = "POST"
)

// The formats.
const (
	Markdown   = "markdown"
	HTML       = "html"
	Raw        = "raw"
	Links      = "links"
	Screenshot = "screenshot"
)

var formats = []string{Markdown, HTML, Raw, Links, Screenshot}

// How much of a page is its content.
const (
	Main = "main"
	All  = "all"
)

// Which addresses the Markdown has. What links and images say is in it in any case.
const (
	AllAddresses   = "all"
	LinksAddresses = "links" // and none of images
	NoAddresses    = "none"
)

// The limits of the options.
const (
	defaultTimeout = time.Minute
	minTimeout     = time.Second
	maxTimeout     = 5 * time.Minute
	maxWait        = time.Minute
	maxSelectors   = 100
	maxBody        = 64 << 10
	maxBlock       = 100
)

// A Viewport is the size of the browser's window, in CSS pixels.
type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Options say how a page is read and what is wanted of it. Their JSON is the API's
// (docs/design/api.md, Reading a page), and is also how a server stores them.
type Options struct {
	Formats      []string          `json:"formats,omitzero"` // nil when left out
	Content      string            `json:"content"`
	Include      []string          `json:"include"`
	Exclude      []string          `json:"exclude"`
	IncludeLines []string          `json:"include_lines"`
	ExcludeLines []string          `json:"exclude_lines"`
	Browser      Mode              `json:"browser"`
	Identity     Identity          `json:"identity"`
	Actions      []Action          `json:"actions,omitzero"` // done before the page is read
	WaitFor      string            `json:"wait_for"`
	Wait         time.Duration     `json:"wait"`
	Mobile       bool              `json:"mobile"`
	Viewport     *Viewport         `json:"viewport"`
	FullPage     bool              `json:"full_page"`
	Block        []string          `json:"block,omitzero"` // the hosts that the page is kept from in Chromium, and lists of them
	Addresses    string            `json:"addresses"`
	InlineImages bool              `json:"inline_images"`
	Banners      bool              `json:"consent_banners"` // they belong to the page
	PDFPages     string            `json:"pdf_pages"`       // all when empty
	Method       string            `json:"method,omitzero"` // GET when empty, and POST with a body
	Body         string            `json:"body,omitzero"`
	Headers      map[string]string `json:"headers"`
	Session      string            `json:"session,omitzero"` // the login the page is read with
	Proxy        Ways              `json:"proxy,omitzero"`   // those it is read through
	Languages    []string          `json:"languages"`
	Insecure     bool              `json:"insecure"`
	Timeout      time.Duration     `json:"timeout"`
	extract.Rules

	// What a language model is to say of the page, once it was read.
	Ask     *model.Ask `json:"ask,omitzero"`
	Summary bool       `json:"summary"`

	Sites *Sites `json:"-"` // what a crawl has learned
	Sent  string `json:"-"` // Page.Sent of an earlier reading: where the server sends the same, that is the page
	Found bool   `json:"-"` // a crawl came upon the page, and its user did not name it
	Whole bool   `json:"-"` // its main content is all but its frame, whatever it calls main
	Batch bool   `json:"-"` // it is one of the pages of a crawl or of a monitor's check, and nobody waits for it alone
	Anew  bool   `json:"-"` // Chromium has all of it from the sites, and nothing that was kept of an earlier reading
	Lines bool   `json:"-"` // for a comparison: JSON is written in lines, a table in HTML that Markdown has in rows, and a PDF without where its pages begin
	Files bool   `json:"-"` // a file that webb cannot read is described, for a comparison
	Texts bool   `json:"-"` // each text of a screenshot is wanted with its place, to look for some

	Banner string `json:"-"` // the consent banner that another reading of the page had, as a selector

	way        string         // of those in Proxy, the one that it is read through now
	try        *try           // of several of those, nil for one
	client     *fetch.Client  // whose way out that is
	hosts      *fetch.Waited  // for its turns to ask a site
	places     *fetch.Waited  // for its places in the browser
	own        bool           // it is read under the browser's own name now
	visit      *session.Visit // the session as the page uses it, nil when it uses none
	selection  content.Selection
	pages      document.Pages
	choice     *content.Choice     // of lines, nil for all
	extraction *extract.Extraction // nil when there are no rules
}

// Defaults are the options of a request that names none.
func Defaults() Options {
	return Options{Content: Main, Addresses: AllAddresses, Browser: Auto, Identity: AsWebb, Timeout: defaultTimeout}
}

// Asking are the options that say how a site is asked for a page, and what a picture of it
// shows, the others being as by default. Two readings with the same ones differ in what was
// made of the response.
func (o Options) Asking() Options {
	a := Defaults()
	a.Browser, a.Actions, a.WaitFor, a.Wait, a.Mobile, a.Viewport = o.Browser, o.Actions, o.WaitFor, o.Wait, o.Mobile, o.Viewport
	a.Block = o.Block
	a.Identity, a.Method, a.Body = o.Identity, o.Method, o.Body
	a.Headers, a.Session, a.Proxy, a.Languages, a.Insecure = o.Headers, o.Session, o.Proxy, o.Languages, o.Insecure
	if o.wants(Screenshot) {
		a.Formats, a.FullPage, a.Include, a.Exclude, a.Banners = []string{Screenshot}, o.FullPage, o.Include, o.Exclude, o.Banners
	}
	return a
}

// ForFile refuses options that say how a site is asked for a page or how it is shown, of
// which there is nothing with a file.
func (o Options) ForFile() error {
	a := o.Asking()
	if a.Browser == Never {
		a.Browser = Auto // which is what happens
	}
	names, err := wire.Differences(a, Defaults())
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return failure.New(failure.InvalidRequest, "a file is asked of no site and shown in no browser, so these are not for one: %s", strings.Join(slices.Sorted(maps.Keys(names)), ", "))
	}
	return nil
}

// Asks reports whether a language model is to say something of the page.
func (o *Options) Asks() bool { return o.Ask != nil || o.Summary }

// Unasked are the options without what a model is asked, by which the page holds the
// Markdown that it is given.
func (o Options) Unasked() Options {
	if o.Ask, o.Summary = nil, false; !o.wants(Markdown) {
		o.Formats = append(slices.Clip(o.Formats), Markdown)
	}
	return o
}

// Compile checks the options whole and readies them for use.
func (o *Options) Compile() error {
	invalid := func(format string, args ...any) error {
		return failure.New(failure.InvalidRequest, format, args...)
	}
	var err error
	if o.extraction, err = extract.Compile(o.Rules); err != nil {
		return err
	}
	if o.Ask != nil {
		if err := o.Ask.Compile(); err != nil {
			return err
		}
	}
	switch {
	case o.Asks() && o.Formats == nil: // a model is given the Markdown, whatever else there is
	case o.Formats == nil && o.extraction == nil:
		o.Formats = []string{Markdown}
	case o.Formats == nil && (o.Content != Main || len(o.Include)+len(o.Exclude)+len(o.IncludeLines)+len(o.ExcludeLines) > 0 || o.Addresses != AllAddresses || o.InlineImages):
		return invalid("content, include, exclude, include_lines, exclude_lines, addresses and inline_images: these are for formats, and none is named; product, fields and entries look at the whole page")
	case o.Formats != nil && len(o.Formats) == 0:
		return invalid("formats: name at least one of %s", strings.Join(formats, ", "))
	}
	for _, f := range o.Formats {
		if !slices.Contains(formats, f) {
			return invalid("formats: webb has no format %q; it has %s", f, strings.Join(formats, ", "))
		}
	}
	if o.Content != Main && o.Content != All {
		return invalid("content: %q is not main or all", o.Content)
	}
	switch o.Addresses {
	case AllAddresses:
	case LinksAddresses, NoAddresses:
		switch {
		case o.InlineImages:
			return invalid("inline_images: this keeps what images hold in place of an address, and addresses: %s leaves both out", o.Addresses)
		case !o.wants(Markdown) && !o.Asks():
			return invalid("addresses: these are those of the markdown, which formats does not name")
		}
	default:
		return invalid("addresses: %q is not all, links or none", o.Addresses)
	}
	if o.Timeout < minTimeout || o.Timeout > maxTimeout {
		return invalid("timeout: %s is not between %s and %s", wire.Duration(o.Timeout), wire.Duration(minTimeout), wire.Duration(maxTimeout))
	}
	if err := o.act(); err != nil {
		return err
	}
	if v := o.Viewport; v != nil && (v.Width < 240 || v.Width > 7680 || v.Height < 240 || v.Height > 4320) {
		return invalid("viewport: a window is 240 to 7680 pixels wide and 240 to 4320 high")
	}
	if o.FullPage && !o.wants(Screenshot) {
		return invalid("full_page: this is for a screenshot, which formats does not name; the page with its frame is content: all")
	}
	if o.pages, err = document.PagesOf(o.PDFPages); err != nil {
		return invalid("pdf_pages: %v", err)
	}
	if o.Browser != Auto && o.Browser != Always && o.Browser != Never {
		return invalid("browser: %q is not auto, always or never", o.Browser)
	}
	if o.Browser == Never && o.needsBrowser() {
		return invalid("browser: a screenshot, actions, wait_for, wait, mobile and viewport need the browser")
	}
	if o.Identity != AsWebb && o.Identity != AsBrowser && o.Identity != AsEither {
		return invalid("identity: %q is not webb, browser or auto", o.Identity)
	}
	if o.Identity != AsWebb && o.Browser == Never {
		return invalid("identity: under the browser's own name a page is read in the browser, which browser says is never to be")
	}
	if o.Identity != AsWebb && o.Posted() != "" {
		return invalid("identity: under the browser's own name a page is read in the browser, and a POST (%s) is sent without it", o.Posted())
	}
	switch {
	case o.Method != "" && o.Method != Get && o.Method != Post:
		return invalid("method: %q is not GET or POST; webb reads, and others change something or bring no page", o.Method)
	case o.Body != "" && o.Method == Get:
		return invalid("body: this is sent with POST, and method says GET")
	case len(o.Body) > maxBody:
		return invalid("body: at most %d KB", maxBody>>10)
	case o.Posted() != "" && (o.Browser == Always || o.needsBrowser()):
		return invalid("%s: a POST is sent without the browser, which another of the options needs; to send a form in it, read the form's page, with actions that fill it in and click", o.Posted())
	}
	if len(o.Include)+len(o.Exclude) > maxSelectors {
		return invalid("include and exclude: at most %d selectors", maxSelectors)
	}
	for name, value := range o.Headers {
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return invalid("headers: %q is not a header webb can send", name)
		}
		if o.Session != "" && strings.EqualFold(name, "Cookie") {
			return invalid("session: the headers have a Cookie too, and a page is read with one of the two")
		}
	}
	if err := o.Proxy.check(); err != nil {
		return err
	}
	if len(o.Block) > maxBlock {
		return invalid("block: at most %d hosts and lists", maxBlock)
	}
	for _, name := range o.Block {
		if !fetch.IsListName(name) && !fetch.IsHostName(strings.ToLower(name)) {
			return invalid("block: %q is neither a host, such as ads.example.com, nor the name of a list, such as trackers", name)
		}
	}
	if o.Session != "" && o.Insecure {
		return invalid("session: this does not work with insecure, which would send the login to whoever answers")
	}
	if o.selection, err = content.Select(o.Content == Main, o.Include, o.Exclude); err != nil {
		return err
	}
	o.selection.Unlinked, o.selection.Unpictured = o.Addresses == NoAddresses, o.Addresses != AllAddresses
	if o.choice, err = content.ChooseLines(o.IncludeLines, o.ExcludeLines); err != nil {
		return err
	}
	if o.choice != nil && !o.wants(Markdown) && !o.Asks() {
		return invalid("include_lines and exclude_lines: these are lines of the markdown, which formats does not name")
	}
	if o.wants(Screenshot) {
		// The browser looks for these, too.
		for _, s := range o.Include {
			if err := known("include", s); err != nil {
				return err
			}
		}
		for _, s := range o.Exclude {
			if err := known("exclude", s); err != nil {
				return err
			}
		}
	}
	return known("wait_for", o.WaitFor)
}

func (o *Options) wants(format string) bool { return slices.Contains(o.Formats, format) }

// needsBrowser reports whether an option can be done in Chromium only.
func (o *Options) needsBrowser() bool {
	return o.wants(Screenshot) || len(o.Actions) > 0 || o.WaitFor != "" || o.Wait > 0 || o.Mobile || o.Viewport != nil
}

// Posted is the name of the option that has the page asked for with POST, empty for GET.
func (o *Options) Posted() string {
	switch {
	case o.Body != "":
		return "body"
	case o.Method == Post:
		return "method"
	}
	return ""
}

// request is how the page is asked for, without a browser.
func (o *Options) request(u *url.URL) fetch.Request {
	r := fetch.Request{URL: u, Header: http.Header{}, Languages: o.Languages, Insecure: o.Insecure, Answers: o.try.answers}
	if o.Posted() != "" {
		r.Method, r.Body = Post, o.Body
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if text := jsontext.Value(o.Body); (text.Kind() == '{' || text.Kind() == '[') && text.IsValid() {
			r.Header.Set("Content-Type", "application/json")
		}
	}
	for name, value := range o.Headers {
		r.Header.Set(name, value)
	}
	if o.visit != nil {
		r.Session = o.visit
	}
	return r
}
