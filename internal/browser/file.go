package browser

import (
	"mime"

	devfetch "github.com/chromedp/cdproto/fetch"
	devio "github.com/chromedp/cdproto/io"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

// A file is what a page's address leads to in place of a page: a PDF, JSON, a table. Under
// webb's name it is asked for without the browser, which would only store it. Under the
// browser's own it is taken from the browser's request.
type file struct {
	response fetch.Response
	err      error // why it could not be taken whole
}

// takesFiles reports whether a file in the page's place is what its reader wants, and not
// something that is to be done with a page.
func (p *page) takesFiles() bool {
	return p.Own && !p.Image && len(p.Options.Actions) == 0 && p.Options.WaitFor == ""
}

// answered lets the answer to a request for a document go on, and takes it when it is a file
// that comes in the place of the page.
func (p *page) answered(e *devfetch.EventRequestPaused) {
	r := fetch.Response{URL: e.Request.URL + e.Request.URLFragment, Status: int(e.ResponseStatusCode), Header: map[string][]string{}}
	for _, h := range e.ResponseHeaders {
		r.Header.Add(h.Name, h.Value)
	}
	r.Type = r.Header.Get("Content-Type")
	p.mu.Lock()
	first := (p.frame == "" || p.frame == e.FrameID) && (p.shown.response == nil || p.shown.response.Status >= 400) && p.file == nil
	p.mu.Unlock()
	if !first || r.Status < 200 || r.Status > 299 || isPage(&r) {
		chromedp.Call(p.ctx, devfetch.ContinueRequest, devfetch.ContinueRequestParams{RequestID: e.RequestID})
		return
	}
	stream, err := chromedp.Call(p.ctx, devfetch.TakeResponseBodyAsStream, devfetch.TakeResponseBodyAsStreamParams{RequestID: e.RequestID})
	for err == nil {
		var part devio.ReadResult
		if part, err = chromedp.Call(p.ctx, devio.Read, devio.ReadParams{Handle: stream.Stream, Size: 1 << 20}); err != nil {
			break
		}
		if r.Body = append(r.Body, part.Data...); len(r.Body) > fetch.MaxBody {
			err = failure.New(failure.TooLarge, "%s sent more than %d MB", p.URL.Hostname(), fetch.MaxBody>>20).WithStatus(r.Status)
		}
		if part.EOF {
			break
		}
	}
	r.At = p.clock.Now()
	p.mu.Lock()
	p.file = &file{r, err}
	p.mu.Unlock()
	// The browser is told that nothing comes, and has no page to show then.
	chromedp.Call(p.ctx, devio.Close, devio.CloseParams{Handle: stream.Stream})
	chromedp.Call(p.ctx, devfetch.FailRequest, devfetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonAborted})
}

// isPage reports whether the browser shows an answer as a page.
func isPage(r *fetch.Response) bool {
	if how, _, _ := mime.ParseMediaType(r.Header.Get("Content-Disposition")); how == "attachment" {
		return false
	}
	kind, _, err := mime.ParseMediaType(r.Type)
	return err != nil || kind == "text/html" || kind == "application/xhtml+xml"
}

// taken is the file that came in the page's place, nil for a page.
func (p *page) taken() (*scrape.Rendering, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file == nil {
		return nil, nil
	}
	if p.file.err != nil {
		return nil, p.file.err
	}
	if err := p.client.Check(&p.file.response); err != nil {
		return nil, err
	}
	return &scrape.Rendering{Response: p.file.response}, nil
}
