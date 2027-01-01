package browser

import (
	"fmt"
	"maps"
	"net/textproto"
	"slices"
	"strings"

	devfetch "github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// shelved are the requests for what may be kept for the pages to come: scripts and styles, also
// those that a page asks for as data and runs itself, as one does that is put together from
// several applications. The browser calls both ways to ask for data by either name.
var shelved = []*devfetch.RequestPattern{
	{ResourceType: network.ResourceTypeScript}, {ResourceType: network.ResourceTypeStylesheet},
	{ResourceType: network.ResourceTypeXHR, URLPattern: "*.js"}, {ResourceType: network.ResourceTypeXHR, URLPattern: "*.css"},
	{ResourceType: network.ResourceTypeFetch, URLPattern: "*.js"}, {ResourceType: network.ResourceTypeFetch, URLPattern: "*.css"},
}

// isShelved reports whether a request is one of them. Others are looked at for other reasons.
func isShelved(e *devfetch.EventRequestPaused) bool {
	return e.Request.Method == "GET" && strings.HasPrefix(e.Request.URL, "http") && slices.ContainsFunc(shelved, func(p *devfetch.RequestPattern) bool {
		return p.ResourceType == e.ResourceType && strings.HasSuffix(e.Request.URL, strings.TrimPrefix(p.URLPattern, "*"))
	})
}

// notModified is the status of an answer that has no script in it: the one that is there is the
// site's still.
const notModified = 304

// An arrival is a script or a style that was asked of its site, and may be kept once it is here.
type arrival struct {
	name     string // that it is kept under
	url      string
	had      *kept             // what was there of it, when the site is asked whether it is still the same
	response *network.Response // nil until it came
	came     int64             // bytes of it, unpacked
	cookie   bool              // one came with it, which is for this visit
}

// shelves reports whether the page takes scripts from the shelf and leaves some there. What is
// seen with a login is its user's, and what came without a look at the certificate anybody's.
func (p *page) shelves() bool { return p.shelf != nil && p.Session == nil && !p.Options.Insecure }

// name is the name on the shelf of what a request asks for. Two requests have the same one when
// they are answered alike: for a page of the same site, that goes the same way out and says the
// same of its reader.
func (p *page) name(e *devfetch.EventRequestPaused) string {
	says := func(header string) string { return fmt.Sprint(e.Request.Headers[header]) }
	return p.shelf.name(p.origin(), p.client.Way(), fmt.Sprint(p.Own, p.Options.Mobile), strings.Join(p.Languages, ","), says("Accept"), says("Origin"), e.Request.URL)
}

// serves answers a request for a script or a style from the shelf, or has its site asked whether
// what is there is still the same. It is false when the request is to go on as it is.
func (p *page) serves(e *devfetch.EventRequestPaused) bool {
	if !p.shelves() || !isShelved(e) {
		return false
	}
	a := &arrival{name: p.name(e), url: e.Request.URL}
	if !p.Options.Anew {
		a.had = p.shelf.find(a.name)
	}
	if a.had != nil && p.clock.Now().Before(a.had.Until) {
		if p.hand(e, a) {
			return true
		}
		a.had = nil
	}
	if a.had != nil && a.had.Tag == "" && a.had.Changed == "" {
		a.had = nil // there is nothing to ask by
	}
	p.mu.Lock()
	p.arrivals[e.NetworkID] = a
	p.mu.Unlock()
	if a.had == nil {
		return false
	}
	on := devfetch.ContinueRequestParams{RequestID: e.RequestID, InterceptResponse: new(true)}
	for name, value := range e.Request.Headers {
		on.Headers = append(on.Headers, &devfetch.HeaderEntry{Name: name, Value: fmt.Sprint(value)})
	}
	if a.had.Tag != "" {
		on.Headers = append(on.Headers, &devfetch.HeaderEntry{Name: "If-None-Match", Value: a.had.Tag})
	}
	if a.had.Changed != "" {
		on.Headers = append(on.Headers, &devfetch.HeaderEntry{Name: "If-Modified-Since", Value: a.had.Changed})
	}
	chromedp.Call(p.ctx, devfetch.ContinueRequest, on)
	return true
}

// confirmed takes the answer of a site that was asked whether a script is still the same.
func (p *page) confirmed(e *devfetch.EventRequestPaused) {
	p.mu.Lock()
	a := p.arrivals[e.NetworkID]
	p.mu.Unlock()
	if e.ResponseStatusCode == notModified && a != nil && a.had != nil {
		if p.hand(e, a) {
			return
		}
		// The site sends it to the next page, which finds nothing on the shelf.
		chromedp.Call(p.ctx, devfetch.FailRequest, devfetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonFailed})
		return
	}
	chromedp.Call(p.ctx, devfetch.ContinueRequest, devfetch.ContinueRequestParams{RequestID: e.RequestID})
}

// hand gives the browser what is kept of a script as the answer to its request, and is false
// when that is damaged or not taken.
func (p *page) hand(e *devfetch.EventRequestPaused, a *arrival) bool {
	if !p.takes(p.shelf.hands) {
		return false
	}
	defer func() { <-p.shelf.hands }()
	body, err := p.shelf.body(a.had)
	if err != nil {
		p.shelf.forget(a.name)
		return false
	}
	p.mu.Lock()
	p.used[a.name] = true
	delete(p.arrivals, e.NetworkID) // it is not new
	p.mu.Unlock()
	answer := devfetch.FulfillRequestParams{RequestID: e.RequestID, ResponseCode: 200, Body: body}
	for _, h := range a.had.Headers {
		answer.ResponseHeaders = append(answer.ResponseHeaders, &devfetch.HeaderEntry{Name: h[0], Value: h[1]})
	}
	_, err = chromedp.Call(p.ctx, devfetch.FulfillRequest, answer)
	return err == nil
}

// takes waits until one more script may be in memory, and is false when the page ends before.
func (p *page) takes(one chan struct{}) bool {
	select {
	case one <- struct{}{}:
		return true
	case <-p.ctx.Done():
		return false
	}
}

// arrived keeps a script that is here whole, when its site allows it.
func (p *page) arrived(id network.RequestID, a *arrival) {
	if a.response == nil || a.response.Status != 200 || a.response.FromServiceWorker || a.response.URL != a.url || a.cookie || a.came > mostOfOne {
		return
	}
	k := permits(headers(a.response.Headers), p.clock.Now())
	if k == nil || !p.takes(p.packs) {
		return
	}
	defer func() { <-p.packs }()
	// The browser gives it as text. Where that has as many bytes as came, it is what came: a
	// mark at the beginning is left out of it, and other encodings have other lengths.
	got, err := chromedp.Call(p.ctx, network.GetResponseBody, network.GetResponseBodyParams{RequestID: id})
	if err == nil && len(got.Body) > 0 && int64(len(got.Body)) == a.came {
		p.shelf.keep(a.name, k, got.Body)
	}
}

// headers are those of an answer as the browser tells them: one that came several times has its
// values in lines.
func headers(told network.Headers) textproto.MIMEHeader {
	h := textproto.MIMEHeader{}
	for name, value := range told {
		for line := range strings.SplitSeq(fmt.Sprint(value), "\n") {
			h.Add(name, line)
		}
	}
	return h
}

// forget lets go of what the page was given from the shelf. It may be why the page is not what
// was asked for, and the next reading has it from the site.
func (p *page) forget() {
	p.mu.Lock()
	used := slices.Collect(maps.Keys(p.used))
	p.mu.Unlock()
	if len(used) > 0 {
		p.shelf.forget(used...)
	}
}
