// Package scrape reads one page (docs/design/reading.md): it chooses between a request
// and Chromium, and makes the formats asked for of what came.
package scrape

import (
	"context"
	"encoding/base64"
	"net/url"
	"strconv"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// A Document is a page as it was asked for, in the API's shape.
type Document struct {
	Markdown   string   `json:"markdown,omitempty"`
	HTML       string   `json:"html,omitempty"`
	RawHTML    string   `json:"rawHtml,omitempty"`
	Links      []string `json:"links,omitempty"`
	Screenshot string   `json:"screenshot,omitempty"` // a data URL
	Metadata   Metadata `json:"metadata"`
	Warning    string   `json:"warning,omitempty"`
}

// Metadata is what a page says about itself, and how it was read.
type Metadata struct {
	content.Metadata
	SourceURL   string `json:"sourceURL"`
	URL         string `json:"url"`
	StatusCode  int    `json:"statusCode"`
	NumPages    int    `json:"numPages,omitempty"` // of a PDF
	ContentType string `json:"contentType,omitempty"`
}

// A Page is a document and what a crawl needs of it.
type Page struct {
	Document
	Anchors []content.Anchor
}

// A View is a page asked of Chromium.
type View struct {
	URL       *url.URL
	Options   *Options
	Languages []string
	Image     bool // a screenshot is wanted
}

// A Rendering is a page as Chromium shows it.
type Rendering struct {
	fetch.Response        // the page's document, its body as rendered
	Image          []byte // a PNG
}

// A Browser shows pages in Chromium. A page that could not be shown is a failure.
type Browser interface {
	Show(ctx context.Context, v View) (*Rendering, error)
}

// A Reader reads pages.
type Reader struct {
	client    *fetch.Client
	browser   Browser
	documents document.Reader
}

// NewReader returns a Reader. browser is nil when there is no Chromium.
func NewReader(c *fetch.Client, b Browser) *Reader {
	return &Reader{client: c, browser: b}
}

// Close lets go of what reading documents holds.
func (r *Reader) Close() { r.documents.Close() }

const noBrowser = "no Chrome or Chromium was found; install one, or name it with --browser-path"

// Read reads a page with options that were compiled.
func (r *Reader) Read(ctx context.Context, u *url.URL, o Options) (page *Page, err error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	// Pages are anything, and what one of them breaks ends with it.
	defer func() {
		if p := recover(); p != nil {
			page, err = nil, failure.New(failure.Internal, "webb failed on this page: %v", p)
		}
	}()
	if o.Browser == Always || o.needsBrowser() {
		if r.browser == nil {
			return nil, failure.New(failure.Browser, "this needs a browser, and %s", noBrowser)
		}
		return r.show(ctx, u, o)
	}
	resp, err := r.client.Get(ctx, fetch.Request{URL: u, Header: o.header(), Languages: o.Languages, Insecure: o.Insecure})
	if err != nil {
		if o.Browser == Auto && r.browser != nil && failure.Is(err, failure.Refused, failure.Challenge) {
			if page, again := r.show(ctx, u, o); again == nil {
				return page, nil
			}
		}
		return nil, err
	}
	page, shell, err := r.document(ctx, u, resp, nil, o)
	if !shell || o.Browser == Never {
		return page, err
	}
	if r.browser == nil {
		if page != nil {
			page.Warning = "the page seems to need a browser to show its content, and " + noBrowser
		}
		return page, err
	}
	return r.show(ctx, u, o)
}

func (r *Reader) show(ctx context.Context, u *url.URL, o Options) (*Page, error) {
	shown, err := r.browser.Show(ctx, View{URL: u, Options: &o, Languages: o.Languages, Image: o.wants(Screenshot)})
	if err != nil {
		return nil, err
	}
	page, _, err := r.document(ctx, u, &shown.Response, shown.Image, o)
	return page, err
}

// document makes the formats of a response, and reports whether the page is a shell.
func (r *Reader) document(ctx context.Context, asked *url.URL, resp *fetch.Response, image []byte, o Options) (*Page, bool, error) {
	body, contentType, pages, warning := resp.Body, resp.Type, 0, ""
	kind := document.KindOf(body, contentType)
	if kind != "" {
		p, err := r.documents.Read(ctx, body, kind, o.PDFPages)
		if err != nil {
			if f := failure.Of(err); f != nil {
				f.Status = resp.Status
			}
			return nil, false, err
		}
		body, contentType, pages = p.HTML, "text/html; charset=utf-8", p.Pages
		if len(p.Pictures) > 0 {
			warning = "the PDF holds no text on " + ranges(p.Pictures) + "; what is an image is not read"
		}
	}
	c, err := content.Of(body, contentType, resp.URL, o.selection, o.KeepImages)
	if err != nil {
		return nil, false, err
	}
	page := &Page{Anchors: c.Anchors, Document: Document{
		Metadata: Metadata{Metadata: c.Metadata, SourceURL: asked.String(), URL: resp.URL, StatusCode: resp.Status, NumPages: pages, ContentType: resp.Type},
		Warning:  warning,
	}}
	if c.Empty && (o.wants(Markdown) || o.wants(HTML) || o.wants(Links)) {
		what := "the page holds no content"
		if kind == document.PDF {
			what = "the PDF holds no text; its pages may be images, whose text webb does not recognize"
		}
		if len(o.IncludeTags) > 0 {
			what = "no element of the page matches includeTags, or those that do hold nothing"
		}
		return nil, c.Shell, failure.New(failure.Empty, "%s", what).WithStatus(resp.Status)
	}
	if o.wants(Markdown) {
		page.Markdown = c.Markdown
	}
	if o.wants(HTML) {
		page.HTML = c.HTML
	}
	if o.wants(RawHTML) {
		if kind != "" && !kind.Text() {
			page.RawHTML = string(body)
		} else {
			page.RawHTML = content.UTF8(resp.Body, resp.Type)
		}
	}
	if o.wants(Links) {
		page.Links = c.Links
	}
	if o.wants(Screenshot) {
		page.Screenshot = "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	}
	return page, c.Shell, nil
}

// ranges writes page numbers that ascend, as in "pages 1, 3-5".
func ranges(pages []int) string {
	out := "page "
	if len(pages) > 1 {
		out = "pages "
	}
	for i := 0; i < len(pages); {
		end := i
		for end+1 < len(pages) && pages[end+1] == pages[end]+1 {
			end++
		}
		if i > 0 {
			out += ", "
		}
		out += strconv.Itoa(pages[i])
		if end > i {
			out += "-" + strconv.Itoa(pages[end])
		}
		i = end + 1
	}
	return out
}
