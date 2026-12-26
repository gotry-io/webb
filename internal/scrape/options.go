package scrape

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

// A Mode says when a page is read in Chromium.
type Mode string

// The modes.
const (
	Auto   Mode = "auto"
	Always Mode = "always"
	Never  Mode = "never"
)

// The formats.
const (
	Markdown   = "markdown"
	HTML       = "html"
	RawHTML    = "rawHtml"
	Links      = "links"
	Screenshot = "screenshot"
)

var formats = []string{Markdown, HTML, RawHTML, Links, Screenshot}

// The limits of the options.
const (
	defaultTimeout = 60 * time.Second
	minTimeout     = time.Second
	maxTimeout     = 5 * time.Minute
	maxWait        = time.Minute
	maxSelectors   = 100
)

// A Viewport is the size of the browser's window, in CSS pixels.
type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Options say how a page is read and what is wanted of it. Their JSON is the API's
// (docs/design/api.md, Options of a page), and is also how they are stored.
type Options struct {
	Formats         []string
	FullPage        bool // the screenshot is of the whole page
	OnlyMainContent bool
	IncludeTags     []string
	ExcludeTags     []string
	WaitSelector    string
	WaitFor         time.Duration
	Mobile          bool
	Viewport        *Viewport
	Headers         map[string]string
	Languages       []string
	Timeout         time.Duration
	Insecure        bool
	KeepImages      bool // images held in the page itself stay in the Markdown
	PDFPages        int  // how many pages of a PDF are read, all when 0
	Browser         Mode
	Sites           *Sites // what a crawl or a batch has learned

	selection content.Selection
}

// Defaults are the options of a request that names none.
func Defaults() Options {
	return Options{Formats: []string{Markdown}, OnlyMainContent: true, Timeout: defaultTimeout, Browser: Auto}
}

// noEffect are options of the API that are taken and change nothing one could see in
// the result: webb reads the page itself every time.
var noEffect = map[string]bool{"maxAge": true, "storeInCache": true, "blockAds": true, "origin": true, "integration": true}

// A Fields is a JSON object whose fields are taken one by one, so that what is left is
// what nobody knows.
type Fields map[string]json.RawMessage

// ParseFields reads one JSON object.
func ParseFields(data []byte) (Fields, error) {
	var f Fields
	if err := json.Unmarshal(data, &f); err != nil || f == nil {
		return nil, failure.New(failure.InvalidRequest, "the request is not a JSON object")
	}
	return f, nil
}

// Take reads a field into a value and removes it. A field that is absent or null leaves
// the value as it is.
func (f Fields) Take(name string, into any) error {
	raw, ok := f[name]
	delete(f, name)
	if !ok || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return failure.New(failure.InvalidRequest, "%s: %s is not what this option takes", name, short(raw))
	}
	return nil
}

func short(raw []byte) string {
	if len(raw) > 60 {
		return string(raw[:60]) + "…"
	}
	return string(raw)
}

// Rest fails when a field is left, naming it. One that is false or null asks for
// nothing: clients send their own defaults along.
func (f Fields) Rest(ignored map[string]bool) error {
	for _, name := range slices.Sorted(maps.Keys(f)) {
		if value := string(f[name]); !ignored[name] && value != "false" && value != "null" {
			return failure.New(failure.InvalidRequest, "webb has no option %q", name)
		}
	}
	return nil
}

// TakeOptions reads a page's options out of the fields and leaves the others.
func (f Fields) TakeOptions() (Options, error) {
	o := Defaults()
	var (
		asked    []json.RawMessage
		parsers  []json.RawMessage
		wait     json.RawMessage
		timeout  = int64(o.Timeout / time.Millisecond)
		location struct {
			Languages []string `json:"languages"`
		}
		proxy      string
		keepImages = true
		window     *Viewport
	)
	for name, into := range map[string]any{
		"formats": &asked, "onlyMainContent": &o.OnlyMainContent, "includeTags": &o.IncludeTags, "excludeTags": &o.ExcludeTags,
		"waitFor": &wait, "mobile": &o.Mobile, "viewport": &window, "headers": &o.Headers, "location": &location, "timeout": &timeout,
		"skipTlsVerification": &o.Insecure, "removeBase64Images": &keepImages, "browser": &o.Browser, "proxy": &proxy, "parsers": &parsers,
	} {
		if err := f.Take(name, into); err != nil {
			return o, err
		}
	}
	for name := range noEffect {
		delete(f, name)
	}
	o.Viewport, o.Languages, o.KeepImages = window, location.Languages, !keepImages
	o.Timeout = time.Duration(timeout) * time.Millisecond
	if proxy != "" && proxy != "auto" && proxy != "basic" {
		return o, failure.New(failure.InvalidRequest, "proxy: webb has no %q proxies; it goes out through the proxy it was started with", proxy)
	}
	if parsers != nil {
		if err := o.parsers(parsers); err != nil {
			return o, err
		}
	}
	if len(asked) > 0 {
		o.Formats = nil
	}
	for _, raw := range asked {
		if err := o.format(raw); err != nil {
			return o, err
		}
	}
	if len(wait) > 0 {
		var ms int64
		if json.Unmarshal(wait, &ms) == nil {
			o.WaitFor = time.Duration(ms) * time.Millisecond
		} else if json.Unmarshal(wait, &o.WaitSelector) != nil {
			return o, failure.New(failure.InvalidRequest, "waitFor: %s is neither a number of milliseconds nor a selector", short(wait))
		}
	}
	return o, nil
}

// format adds one format, given as its name or as an object with its type.
func (o *Options) format(raw json.RawMessage) error {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		if name == "screenshot@fullPage" {
			name, o.FullPage = Screenshot, true
		}
		o.Formats = append(o.Formats, name)
		return nil
	}
	f, err := ParseFields(raw)
	if err != nil {
		return failure.New(failure.InvalidRequest, "formats: %s is not a format", short(raw))
	}
	if err := f.Take("type", &name); err != nil {
		return err
	}
	if name == Screenshot {
		if err := f.Take("fullPage", &o.FullPage); err != nil {
			return err
		}
		if err := f.Take("viewport", &o.Viewport); err != nil {
			return err
		}
	}
	o.Formats = append(o.Formats, name)
	for left := range f {
		return failure.New(failure.InvalidRequest, "formats: webb's %s has no option %q", name, left)
	}
	return nil
}

// parsers takes the API's list of how files are read, each given as its name or as an
// object with its type. webb always reads a PDF's text and never that of an image.
func (o *Options) parsers(list []json.RawMessage) error {
	pdf := false
	for _, raw := range list {
		var name, mode string
		if json.Unmarshal(raw, &name) != nil {
			f, err := ParseFields(raw)
			if err != nil {
				return failure.New(failure.InvalidRequest, "parsers: %s is not a parser", short(raw))
			}
			for field, into := range map[string]any{"type": &name, "mode": &mode, "maxPages": &o.PDFPages} {
				if err := f.Take(field, into); err != nil {
					return err
				}
			}
			if err := f.Rest(nil); err != nil {
				return err
			}
		}
		if name != "pdf" && name != "image" || mode != "" && mode != "fast" && mode != "auto" {
			return failure.New(failure.InvalidRequest, "parsers: webb does not have what %s asks for", short(raw))
		}
		pdf = pdf || name == "pdf"
	}
	if !pdf {
		return failure.New(failure.InvalidRequest, "parsers: webb always reads a PDF as text; name \"pdf\" or leave the option out")
	}
	return nil
}

// Compile checks the options whole and readies them for use.
func (o *Options) Compile() error {
	invalid := func(format string, args ...any) error {
		return failure.New(failure.InvalidRequest, format, args...)
	}
	if len(o.Formats) == 0 {
		o.Formats = []string{Markdown}
	}
	for _, f := range o.Formats {
		if !slices.Contains(formats, f) {
			return invalid("formats: webb has no format %q; it has %s", f, strings.Join(formats, ", "))
		}
	}
	if o.Timeout < minTimeout || o.Timeout > maxTimeout {
		return invalid("timeout: %d is not between %d and %d milliseconds", o.Timeout.Milliseconds(), minTimeout.Milliseconds(), maxTimeout.Milliseconds())
	}
	if o.WaitFor < 0 || o.WaitFor > maxWait || o.WaitFor >= o.Timeout {
		return invalid("waitFor: %d is not between 0 and %d milliseconds, and less than the timeout", o.WaitFor.Milliseconds(), maxWait.Milliseconds())
	}
	if v := o.Viewport; v != nil && (v.Width < 240 || v.Width > 7680 || v.Height < 240 || v.Height > 4320) {
		return invalid("viewport: a window is 240 to 7680 pixels wide and 240 to 4320 high")
	}
	if o.PDFPages < 0 {
		return invalid("maxPages: %d is no number of pages", o.PDFPages)
	}
	if o.Browser == "" {
		o.Browser = Auto
	}
	if o.Browser != Auto && o.Browser != Always && o.Browser != Never {
		return invalid("browser: %q is not auto, always or never", o.Browser)
	}
	if o.Browser == Never && o.needsBrowser() {
		return invalid("browser: a screenshot, waitFor, mobile and viewport need the browser")
	}
	if len(o.IncludeTags)+len(o.ExcludeTags) > maxSelectors {
		return invalid("includeTags and excludeTags: at most %d selectors", maxSelectors)
	}
	for name, value := range o.Headers {
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return invalid("headers: %q is not a header webb can send", name)
		}
	}
	var err error
	if o.selection, err = content.Select(o.OnlyMainContent, o.IncludeTags, o.ExcludeTags); err != nil {
		return err
	}
	if o.WaitSelector != "" {
		if _, err := content.Select(false, []string{o.WaitSelector}, nil); err != nil {
			return invalid("waitFor: %q is not a selector", o.WaitSelector)
		}
	}
	return nil
}

func (o *Options) wants(format string) bool { return slices.Contains(o.Formats, format) }

// needsBrowser reports whether an option can be done in Chromium only.
func (o *Options) needsBrowser() bool {
	return o.wants(Screenshot) || o.WaitSelector != "" || o.WaitFor > 0 || o.Mobile || o.Viewport != nil
}

func (o *Options) header() http.Header {
	h := http.Header{}
	for name, value := range o.Headers {
		h.Set(name, value)
	}
	return h
}
