package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/emulation"
	devfetch "github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/inspector"
	"github.com/chromedp/cdproto/network"
	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/security"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

const (
	quiet     = 500 * time.Millisecond // without a request, a page has settled
	stuck     = 4 * time.Second        // a request that brought nothing for this long is not waited for
	settling  = 10 * time.Second       // the longest a page is given to
	arriving  = 30 * time.Second       // and one that shows next to nothing by then, while what can fill it comes
	glance    = time.Second            // the longest its scripts have then to let webb see that
	poll      = 100 * time.Millisecond
	few       = 200 // letters, under which a page shows next to nothing
	mostNamed = 5   // hosts that are named of those that did not bring their part
	mostLost  = 100 // losses that are kept, among which are hosts that are not named
)

// The windows a page is shown in unless its options say otherwise.
var (
	desktop = scrape.Viewport{Width: 1280, Height: 800}
	phone   = scrape.Viewport{Width: 390, Height: 844}
)

// aborted is why a request came to nothing that the browser gave up itself: for a download,
// or because nobody is left to take the answer.
const aborted = "net::ERR_ABORTED"

// skipped are the resources only a picture of the page needs.
var skipped = []network.ResourceType{network.ResourceTypeImage, network.ResourceTypeMedia, network.ResourceTypeFont}

// A page is one page being shown.
type page struct {
	scrape.View
	ctx    context.Context
	end    context.CancelFunc // ends ctx
	heard  *atomic.Uint64     // counts what the browser tells
	large  chan struct{}      // held while a large picture is taken
	clock  clock.Clock
	client *fetch.Client
	doing  string    // the action under way, empty when none is
	asked  bool      // the browser was told the address
	short  []string  // what actions that ended at their number left, for who reads the page
	keeps  []keeping // what actions kept of parts of the page
	kept   int       // of how many tabs
	held   int       // its letters
	gate   *fetch.Gate
	shelf  *shelf                                       // what is kept for the pages to come, nil when nothing is
	packs  chan struct{}                                // held while a script is put there, which the browser hands over once the page's scripts let it
	apart  func(host string) bool                       // whether a host is none that a page lacks: it only measures, or is not to be asked
	may    func() error                                 // waits until the site may be asked
	idle   func(within time.Duration) (rest, bare bool) // waits for the page's scripts: whether they rest, and leave it next to nothing

	mu       sync.Mutex
	unnamed  []string // hosts that were asked for data without the session, which does not name them
	frame    cdp.FrameID
	known    map[cdp.LoaderID]*document        // that the page showed, or meant to
	frames   map[cdp.FrameID]bool              // those within it that show a page of its own host, or are to
	others   map[cdp.FrameID]bool              // those within it that hold a page of another host than the user named, or once did
	file     *file                             // that came in the place of a page
	shown    *document                         // what the browser shows
	coming   *document                         // what is to take its place, nil when nothing is
	acted    time.Time                         // when the last action was done, zero when none was
	sites    map[string]bool                   // that the page is made of: its own, and those its HTML has scripts or styles from
	underWay map[network.RequestID]request     // that can add to it
	asking   map[network.RequestID]cdp.FrameID // the frames within it that ask for some of them
	quietAt  time.Time                         // when the last of those ended that the page is not ready without
	asideAt  time.Time                         // and when the last of the others did
	lost     []loss                            // what did not come of what could have brought the page's text
	late     []string                          // and the hosts of what was not there yet when the page was ready
	busy     bool                              // its scripts were at work when it was taken as ready
	arrivals map[network.RequestID]*arrival    // scripts on their way that may be kept
	used     map[string]bool                   // the names of those it had from the shelf
}

// A request is one that the page or a frame of its own has sent.
type request struct {
	heard time.Time // when it last brought something
	aside bool      // the page is ready without it
	host  string    // that is asked for what can bring the page's text, empty for anything else
}

// A loss is a part of a page that did not come.
type loss struct{ host, why string }

// A document is what the main frame shows, or is about to.
type document struct {
	host     string
	origin   string            // whose it is, as a scheme and a host
	response *network.Response // nil until it came, or when there is none to come
	complete time.Time         // zero until then
	failed   string            // why the browser shows a page of its own in its place
	program  string            // the address that this one stands for, when it is another program's
	banner   string            // the consent banner that was put out of its way
}

// page is a page that is to be shown in a tab, whose context end ends.
func (b *Browser) page(tab context.Context, end context.CancelFunc, v scrape.View) *page {
	p := &page{View: v, ctx: tab, end: end, heard: &b.heard, large: b.large, shelf: b.shelf, packs: make(chan struct{}, 1), arrivals: map[network.RequestID]*arrival{}, used: map[string]bool{}, clock: b.o.Clock, client: b.o.Client, may: func() error { return nil },
		underWay: map[network.RequestID]request{}, asking: map[network.RequestID]cdp.FrameID{},
		sites: map[string]bool{}, known: map[cdp.LoaderID]*document{}, frames: map[cdp.FrameID]bool{}, others: map[cdp.FrameID]bool{}}
	p.shown, p.idle = &document{origin: p.origin()}, p.rests
	return p
}

func (p *page) show(is name) (*scrape.Rendering, error) {
	out, err := p.open(is)
	if file, wrong := p.taken(); file != nil || wrong != nil {
		return file, wrong
	}
	return out, err
}

func (p *page) open(is name) (*scrape.Rendering, error) {
	if err := p.prepare(is); err != nil {
		return nil, err
	}
	if err := p.may(); err != nil {
		return nil, err
	}
	p.asked = true
	// The page's load event waits for each of its parts, and some take for ever.
	to, err := chromedp.Call(p.ctx, devpage.Navigate, devpage.NavigateParams{URL: p.URL.String()})
	if err != nil {
		return nil, err
	}
	if to.ErrorText == aborted {
		if err := p.clock.Sleep(p.ctx, quiet); err != nil { // the page's end, when that is why
			return nil, err
		}
	}
	if to.ErrorText != "" {
		return nil, p.broken(p.current(), to.ErrorText)
	}
	if err := p.settle(quiet); err != nil {
		return nil, err
	}
	if p.Own {
		if err := p.admitted(); err != nil {
			return nil, err
		}
	}
	if err := p.act(); err != nil {
		return nil, err
	}
	if err := p.wait(); err != nil {
		return nil, err
	}
	if err := p.clear(p.Options.Include, false); err != nil {
		return nil, err
	}
	return p.capture()
}

// current is the document that a failure or a refusal is about: the one on its way, or else
// the one that is shown.
func (p *page) current() document {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.coming != nil {
		return *p.coming
	}
	return *p.shown
}

// broken is why the browser shows a page of its own in place of a document. It does so for
// an answer without a body too, whose status then says why.
func (p *page) broken(d document, text string) error {
	if d.program != "" {
		return elsewhere(d.program)
	}
	if d.response != nil {
		if err := p.client.Check(answer(d.response)); err != nil {
			return err
		}
	}
	return failure.New(failure.Network, "%s could not be opened in the browser: %s", d.host, text)
}

// elsewhere is the failure of a page that ended at an address that no page is at.
func elsewhere(at string) error {
	return failure.New(failure.Browser, "the page left for %s, which is not a page of the web", failure.Said(at))
}

// failed is why the page is not there any more, nil while it is.
func (p *page) failed() error {
	d := p.current()
	if d.failed == "" {
		return nil
	}
	return p.broken(d, d.failed)
}

// evaluate asks the page something. When it is known to have failed, that is the answer:
// Chromium is putting a page of its own in its place, of which nothing is asked. A promise is
// waited for.
func evaluate[T any](p *page, expression string) (T, error) {
	var none T
	if err := p.failed(); err != nil {
		return none, err
	}
	out, err := run[T](p.ctx, expression)
	if err := p.failed(); err != nil {
		return none, err
	}
	return out, err
}

// run evaluates an expression in the page that ctx is attached to. It runs beside the page's
// own scripts: it sees the same document, and nothing of what they have put in the place of
// the browser's functions.
func run[T any](ctx context.Context, expression string) (out T, err error) {
	main := cdp.FrameID(chromedp.FromContext(ctx).Target.TargetID)
	for {
		beside, err := chromedp.Call(ctx, devpage.CreateIsolatedWorld, devpage.CreateIsolatedWorldParams{FrameID: main, WorldName: "webb"})
		if err != nil {
			return out, err
		}
		out, err = chromedp.Run(ctx, chromedp.Evaluate[T](expression, func(p *runtime.EvaluateParams) {
			p.ContextID, p.AwaitPromise = beside.ExecutionContextID, new(true)
		}))
		// It is gone when another document took the page's place in the meantime.
		if err == nil || !strings.Contains(err.Error(), "Cannot find context") {
			return out, err
		}
	}
}

// answer is a response as a plain request would have it, but for its body.
func answer(r *network.Response) *fetch.Response {
	out := &fetch.Response{URL: r.URL, Status: int(r.Status), Header: map[string][]string{}}
	for name, value := range r.Headers {
		out.Header.Set(name, fmt.Sprint(value))
	}
	return out
}

// prepare sets the page's window, name and requests before it loads.
func (p *page) prepare(is name) error {
	if err := chromedp.Listen(p.ctx, p.listen); err != nil {
		return err
	}
	// chromedp keeps a copy of the page's elements, for functions that webb does not use.
	if _, err := chromedp.Call(p.ctx, dom.Disable, cdp.Empty{}); err != nil {
		return err
	}
	window := desktop
	var emulate []chromedp.EmulateViewportOption
	if p.Options.Mobile {
		window = phone
		emulate = append(emulate, chromedp.EmulateMobile, chromedp.EmulateTouch, chromedp.EmulatePortrait)
		is = is.ofPhone()
	}
	if p.Options.Viewport != nil {
		window = *p.Options.Viewport
	}
	if err := chromedp.Do(p.ctx, chromedp.EmulateViewport(int64(window.Width), int64(window.Height), emulate...)); err != nil {
		return err
	}
	if _, err := chromedp.Call(p.ctx, emulation.SetUserAgentOverride, emulation.SetUserAgentOverrideParams{
		UserAgent: is.agent, UserAgentMetadata: is.hints, AcceptLanguage: strings.Join(p.Languages, ","),
	}); err != nil {
		return err
	}
	if p.Options.Insecure {
		if _, err := chromedp.Call(p.ctx, security.SetIgnoreCertificateErrors, security.SetIgnoreCertificateErrorsParams{Ignore: true}); err != nil {
			return err
		}
	}
	if _, err := chromedp.Call(p.ctx, network.Enable, network.EnableParams{}); err != nil {
		return err
	}
	if p.Image {
		if err := p.still(); err != nil {
			return err
		}
	}
	var patterns []*devfetch.RequestPattern
	if !p.Image {
		for _, kind := range skipped {
			patterns = append(patterns, &devfetch.RequestPattern{ResourceType: kind})
		}
	}
	if p.shelves() {
		patterns = append(patterns, shelved...)
	}
	if len(p.Options.Headers) > 0 {
		patterns = append(patterns, &devfetch.RequestPattern{URLPattern: p.origin() + "/*"})
	}
	if p.Session != nil {
		patterns = []*devfetch.RequestPattern{{URLPattern: "*"}}
	}
	if p.takesFiles() {
		patterns = append(patterns, &devfetch.RequestPattern{URLPattern: "*", ResourceType: network.ResourceTypeDocument, RequestStage: devfetch.RequestStageResponse})
	}
	if len(patterns) == 0 {
		return nil
	}
	_, err := chromedp.Call(p.ctx, devfetch.Enable, devfetch.EnableParams{Patterns: patterns})
	return err
}

func (p *page) origin() string { return p.URL.Scheme + "://" + p.URL.Host }

// listen is told each event of the page, and must not wait.
func (p *page) listen(ev any) {
	p.heard.Add(1)
	switch e := ev.(type) {
	case *devfetch.EventRequestPaused:
		if e.ResponseStatusCode != 0 || e.ResponseErrorReason != "" {
			if e.ResourceType == network.ResourceTypeDocument {
				go p.answered(e)
			} else {
				go p.confirmed(e)
			}
			return
		}
		go p.passed(e, len(p.Options.Headers) > 0 && p.mine(e))
		return
	case *inspector.EventTargetCrashed:
		p.end() // nothing answers any more
		return
	case *devpage.EventJavascriptDialogOpening:
		// A page waits for its dialog, which nobody will answer. Only the question whether
		// to leave a page that was typed in is answered with yes.
		go chromedp.Call(p.ctx, devpage.HandleJavaScriptDialog, devpage.HandleJavaScriptDialogParams{Accept: e.Type == devpage.DialogTypeBeforeunload})
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch e := ev.(type) {
	case *devpage.EventFrameNavigated:
		if e.Frame.ParentID == "" {
			p.shows(e.Frame, e.Type)
		}
	case *devpage.EventDomContentEventFired:
		p.shown.complete = p.clock.Now()
	case *devpage.EventFrameStoppedLoading:
		// Leaving a page before it is complete ends its loading, even when what it was left
		// for never takes its place.
		if e.FrameID == p.frame && p.coming == nil && p.shown.complete.IsZero() {
			p.shown.complete = p.clock.Now()
		}
	case *network.EventRequestWillBeSent:
		if e.Type == network.ResourceTypeDocument && (p.frame == "" || p.frame == e.FrameID) {
			p.frame, p.coming = e.FrameID, &document{} // or the same one, redirected
			if to, err := url.Parse(e.Request.URL); err == nil {
				p.coming.host, p.coming.origin = to.Hostname(), to.Scheme+"://"+to.Host
				p.sites[address.Site(to.Hostname())] = true
			}
			p.known[e.LoaderID] = p.coming
		} else if e.Type == network.ResourceTypeDocument {
			to, err := url.Parse(e.Request.URL)
			p.frames[e.FrameID] = err == nil && to.Scheme+"://"+to.Host == p.shown.origin
			if err != nil || to.Scheme+"://"+to.Host != p.origin() {
				p.others[e.FrameID] = true
			}
		}
		if p.awaits(e) {
			if e.Initiator != nil && e.Initiator.Type == network.InitiatorTypeParser && e.Type != network.ResourceTypeDocument {
				p.sites[siteOf(e.Request.URL)] = true
			}
			p.underWay[e.RequestID] = request{heard: p.clock.Now(), aside: p.aside(e), host: p.brings(e)}
			if p.frames[e.FrameID] {
				p.asking[e.RequestID] = e.FrameID
			}
		}
	case *devpage.EventFrameAttached:
		if p.others[e.ParentFrameID] {
			p.others[e.FrameID] = true
		}
	case *devpage.EventFrameDetached:
		// It is gone, or it is shown by a process of its own, as one is that may do nothing in
		// the page's name. What became of its requests is told to nobody here.
		for id, frame := range p.asking {
			if frame == e.FrameID && !p.Image {
				p.done(id)
			}
		}
		delete(p.frames, e.FrameID)
	case *network.EventResponseReceivedExtraInfo:
		if a := p.arrivals[e.RequestID]; a != nil {
			for name := range e.Headers {
				a.cookie = a.cookie || strings.EqualFold(name, "Set-Cookie")
			}
		}
	case *network.EventResponseReceived:
		if a := p.arrivals[e.RequestID]; a != nil {
			a.response = e.Response
		}
		if d := p.known[e.LoaderID]; d != nil && e.Type == network.ResourceTypeDocument && e.FrameID == p.frame {
			if d.response = e.Response; p.Answers != nil {
				p.Answers()
			}
		}
		if status := e.Response.Status; status >= 400 {
			if status == 429 || status >= 500 {
				p.loses(e.RequestID, fmt.Sprintf("status %d", status))
			}
			// A script that has seen this often leaves the rest unread, and it never ends.
			p.done(e.RequestID)
		}
	case *network.EventDataReceived:
		if a := p.arrivals[e.RequestID]; a != nil {
			a.came += e.DataLength
		}
		if r, ok := p.underWay[e.RequestID]; ok {
			r.heard = p.clock.Now()
			p.underWay[e.RequestID] = r
		}
	case *network.EventLoadingFinished:
		p.done(e.RequestID)
		if a := p.arrivals[e.RequestID]; a != nil {
			delete(p.arrivals, e.RequestID)
			go p.arrived(e.RequestID, a)
		}
	case *network.EventLoadingFailed:
		delete(p.arrivals, e.RequestID)
		switch d := p.known[cdp.LoaderID(e.RequestID)]; { // a document's request has its name
		case d == nil:
		case !e.Canceled && e.ErrorText != aborted:
			d.failed = e.ErrorText
		case d == p.coming:
			p.coming = nil // what is downloaded, or holds nothing, takes no page's place
		}
		if !e.Canceled && e.ErrorText != aborted && e.BlockedReason == "" && e.CorsErrorStatus == nil {
			p.loses(e.RequestID, e.ErrorText)
		}
		p.done(e.RequestID)
	}
}

// shows takes note of the document the main frame shows now.
func (p *page) shows(f *cdp.Frame, how devpage.NavigationType) {
	d := p.known[f.LoaderID]
	if d == nil { // about:blank and the like are not requested
		d = &document{origin: f.SecurityOrigin}
		p.known[f.LoaderID] = d
	}
	if d == p.coming {
		p.coming = nil
	}
	p.lost = nil
	if p.frame, p.shown = f.ID, d; how == devpage.NavigationTypeBackForwardCacheRestore {
		d.complete = p.clock.Now() // it is as it was left
	}
	if f.UnreachableURL != "" && d.failed == "" {
		d.failed = "it shows a page of its own"
		if at, err := url.Parse(f.UnreachableURL); err == nil && at.Opaque != "" {
			d.program = f.UnreachableURL
		}
	}
}

// awaits reports whether a request can add to what is read of the page. What a frame of
// another site asks for cannot, unless a picture is taken; and its end is told to nobody here.
func (p *page) awaits(e *network.EventRequestWillBeSent) bool {
	switch e.Type {
	case network.ResourceTypeDocument, network.ResourceTypeScript, network.ResourceTypeStylesheet, network.ResourceTypeXHR, network.ResourceTypeFetch:
		return p.Image || e.FrameID == "" || e.FrameID == p.frame || p.frames[e.FrameID]
	case network.ResourceTypeImage, network.ResourceTypeFont, network.ResourceTypeMedia:
		return p.Image
	}
	return false
}

// aside reports whether the page is ready without what it asks for here (docs/design/reading.md,
// When a page is ready): something it says itself is of low priority, or what a script of
// somebody else's asks of others for its own ends. After an action all of it counts, since that
// can have been done to such a part of the page.
func (p *page) aside(e *network.EventRequestWillBeSent) bool {
	if p.Image || !p.acted.IsZero() {
		return false
	}
	switch e.Request.InitialPriority {
	case network.ResourcePriorityVeryLow: // a style for print, or a worker's script, whose end is told to nobody here
		return true
	case network.ResourcePriorityLow:
		if e.Type == network.ResourceTypeFetch {
			return true
		}
	}
	if e.Initiator == nil || e.Initiator.Stack == nil || p.sites[siteOf(e.Request.URL)] {
		return false
	}
	others := false
	for _, f := range e.Initiator.Stack.CallFrames {
		if f.URL == "" { // the browser's own functions, and what a script made up
			continue
		}
		if by := siteOf(f.URL); by == "" || p.sites[by] {
			return false
		}
		others = true
	}
	return others
}

// siteOf is the site of an address in the page, empty when it is of none.
func siteOf(at string) string {
	u, err := url.Parse(strings.TrimPrefix(at, "blob:"))
	if err != nil {
		return ""
	}
	return address.Site(u.Hostname())
}

// brings is the host that is asked for something that can bring the page's text: a script, data
// or a frame's page, which the page is not ready without. It is empty for anything else.
func (p *page) brings(e *network.EventRequestWillBeSent) string {
	switch e.Type {
	case network.ResourceTypeScript, network.ResourceTypeXHR, network.ResourceTypeFetch:
	case network.ResourceTypeDocument:
		if e.FrameID == p.frame {
			return ""
		}
	default:
		return ""
	}
	to, err := url.Parse(e.Request.URL)
	if err != nil || p.aside(e) {
		return ""
	}
	return to.Hostname()
}

// loses takes note of why something did not come that could have brought the page's text.
func (p *page) loses(id network.RequestID, why string) {
	l := loss{p.underWay[id].host, why}
	if l.host != "" && len(p.lost) < mostLost && !slices.Contains(p.lost, l) {
		p.lost = append(p.lost, l)
	}
}

// lacks is what was not there when the page was read, each host once and few of them. A host
// that only measures, advertises or chats is left out, and one that webb does not ask: it is
// kept out, stands in a private network, or is a stranger to the session.
func (p *page) lacks() scrape.Lack {
	p.mu.Lock()
	defer p.mu.Unlock()
	out, told := scrape.Lack{Busy: p.busy}, map[string]bool{}
	names := func(host string) bool {
		if told[host] || len(told) == mostNamed || p.apart != nil && p.apart(host) {
			return false
		}
		told[host] = true
		return true
	}
	for _, l := range p.lost {
		if names(l.host) {
			out.Lost = append(out.Lost, l.host+" ("+l.why+")")
		}
	}
	for _, host := range p.late {
		if names(host) {
			out.Late = append(out.Late, host)
		}
	}
	return out
}

func (p *page) done(id network.RequestID) {
	r, ok := p.underWay[id]
	if !ok {
		return
	}
	delete(p.underWay, id)
	delete(p.asking, id)
	if r.aside {
		p.asideAt = p.clock.Now()
	} else {
		p.quietAt = p.clock.Now()
	}
}

// mine reports whether a request gets the user's headers: one to the host that they named,
// when the page goes there or a page of that host asks. A page of another one, that it led to
// or has in a frame, could else do there in the user's name what it likes.
func (p *page) mine(e *devfetch.EventRequestPaused) bool {
	to, err := url.Parse(e.Request.URL)
	if err != nil || to.Scheme+"://"+to.Host != p.origin() {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.ResourceType == network.ResourceTypeDocument && e.Request.Method == "GET" && (p.frame == "" || p.frame == e.FrameID) {
		return true
	}
	// Who asks is said in most requests. A page can have it left out of the others, and then
	// it is the page's own host that asks when no other had a say in the frame.
	for _, name := range []string{"Origin", "Referer"} {
		if by, said := e.Request.Headers[name].(string); said {
			return by == p.origin() || strings.HasPrefix(by, p.origin()+"/")
		}
	}
	return p.shown.origin == p.origin() && (p.coming == nil || p.coming.origin == p.origin()) && !p.others[e.FrameID]
}

// passed lets a request go on, with the user's headers when it gets them, or skips it.
func (p *page) passed(e *devfetch.EventRequestPaused, mine bool) {
	if !p.Image {
		for _, kind := range skipped {
			if e.ResourceType == kind {
				chromedp.Call(p.ctx, devfetch.FailRequest, devfetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
				return
			}
		}
	}
	if !mine && p.serves(e) {
		return
	}
	on := devfetch.ContinueRequestParams{RequestID: e.RequestID, URL: p.without(e)}
	if mine {
		headers := map[string]string{}
		for name, value := range e.Request.Headers {
			headers[strings.ToLower(name)] = fmt.Sprint(value)
		}
		own := map[string]string{}
		for name, value := range p.Options.Headers {
			own[strings.ToLower(name)] = value
		}
		maps.Copy(headers, own)
		for name, value := range headers {
			on.Headers = append(on.Headers, &devfetch.HeaderEntry{Name: name, Value: value})
		}
	}
	chromedp.Call(p.ctx, devfetch.ContinueRequest, on)
}

// settle waits until the page's document is complete, no request that it is not ready without
// was under way for a time, which is counted from the last action, and its scripts rest. A
// request that brings nothing, as those do that a page keeps open to be told news, does not
// hold it up. A page that shows next to nothing waits for every request that can add to it, and
// for longer while something comes that can bring its text.
func (p *page) settle(still time.Duration) error {
	most, looked := settling, false
	for rest, bare, busy := false, false, false; ; {
		if err := p.failed(); err != nil {
			return err
		}
		p.mu.Lock()
		now, complete := p.clock.Now(), p.coming == nil && !p.shown.complete.IsZero()
		waits, comes, quietAt := false, false, p.quietAt
		for _, r := range p.underWay {
			if (bare || !r.aside) && now.Sub(r.heard) < stuck {
				waits, comes = true, comes || r.host != ""
			}
		}
		if bare && p.asideAt.After(quietAt) {
			quietAt = p.asideAt
		}
		since := now.Sub(p.shown.complete)
		if !p.acted.IsZero() {
			since = min(since, now.Sub(p.acted))
		}
		quietFor := min(now.Sub(quietAt), since)
		settled := complete && !waits && quietFor >= still
		over := complete && since >= most
		if over && comes && !looked {
			p.mu.Unlock()
			looked = true
			if _, bare = p.idle(glance); bare {
				most = arriving
			}
			continue
		}
		ready := settled && rest || over
		if ready {
			p.late, p.busy = nil, busy
			for _, r := range p.underWay {
				if r.host != "" {
					p.late = append(p.late, r.host)
				}
			}
			slices.Sort(p.late)
		}
		p.mu.Unlock()
		if ready {
			return nil
		}
		if !settled {
			rest = false
			nap := poll
			if complete && !waits {
				nap = min(poll, still-quietFor)
			}
			if err := p.clock.Sleep(p.ctx, nap); err != nil {
				return err
			}
			continue
		}
		// They may ask for something as they end, which is seen above.
		was := bare
		rest, bare = p.idle(most - since)
		if busy = !rest; bare && !was {
			rest = false
			continue
		}
		if then := p.clock.Now(); !rest || then.Sub(now) >= poll {
			rest = false
			p.mu.Lock()
			p.quietAt = then // they were at work until now
			p.mu.Unlock()
		}
	}
}

// atRest is the promise of what a page shows once its scripts rest: how many letters, as far
// as few. It asks for a frame too: Chromium calls a page idle after it has drawn one, and one
// that has nothing more to draw may wait for that until its time is over.
var atRest = fmt.Sprintf(`new Promise((done) => {
	requestAnimationFrame(() => {});
	requestIdleCallback(() => {
		const texts = document.createTreeWalker(document.body ?? document, NodeFilter.SHOW_TEXT);
		let letters = 0;
		while (letters < %d && texts.nextNode()) {
			const {data, parentNode: within} = texts.currentNode;
			if (!/^(script|style|noscript|template)$/i.test(within.nodeName)) letters += data.replace(/\s+/g, "").length;
		}
		done(letters);
	});
})`, few)

// rests waits until the page's scripts leave its browser something else to do, for a time at
// most. Those that came last can be at work for seconds without a request: a framework builds
// the whole page then, in pieces between which the page would answer anything it is asked.
func (p *page) rests(within time.Duration) (rest, bare bool) {
	ctx, end := context.WithTimeout(p.ctx, within)
	defer end()
	letters, err := run[int](ctx, atRest)
	return err == nil, err == nil && letters < few
}

// wait waits for the element and then for the time the options name.
func (p *page) wait() error {
	if p.Options.WaitFor != "" {
		if err := p.appears(p.Options.WaitFor); err != nil {
			return err
		}
	}
	return p.clock.Sleep(p.ctx, p.Options.Wait)
}

// appears waits until an element matches a selector and the page is ready again.
func (p *page) appears(selector string) error {
	quoted, err := json.Marshal(selector)
	if err != nil {
		return err
	}
	for {
		found, err := evaluate[bool](p, fmt.Sprintf("document.querySelector(%s) !== null", quoted))
		if failure.Of(err) != nil {
			return err
		}
		if err != nil && p.ctx.Err() != nil {
			return failure.New(failure.Timeout, "no element matched wait_for %q in time", selector)
		}
		if found {
			return p.settle(quiet)
		}
		if err := p.clock.Sleep(p.ctx, poll); err != nil {
			return failure.New(failure.Timeout, "no element matched wait_for %q in time", selector)
		}
	}
}

func (p *page) showing() *document {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.shown
}

// looking is how long a page may be a challenge before that is the answer.
const looking = 30 * time.Second

// admitted waits while the page is a challenge. Some let a browser in by themselves, once
// they have looked at it for some seconds.
func (p *page) admitted() error {
	for until := p.clock.Now().Add(looking); ; {
		before := p.showing()
		now, err := p.look("")
		if err != nil || now.response == nil {
			return err
		}
		r := answer(now.response)
		r.URL, r.Type, r.Body = now.URL, now.Type, []byte(now.HTML)
		refusal := p.check(r)
		if !failure.Is(refusal, failure.Challenge) {
			return nil
		}
		if p.clock.Now().After(until) || p.clock.Sleep(p.ctx, time.Second) != nil {
			return refusal
		}
		if p.showing() != before {
			if err := p.settle(quiet); err != nil {
				return err
			}
		}
	}
}

// capture reads the page as it is now.
func (p *page) capture() (*scrape.Rendering, error) {
	now, err := p.look("")
	if err == nil && now.Gone != "" {
		err = failure.New(failure.Action, "what was kept has no place, since no element matches %q any more", now.Gone)
	}
	if err != nil {
		return nil, err
	}
	if at, err := url.Parse(now.URL); err != nil || at.Scheme != "http" && at.Scheme != "https" {
		return nil, elsewhere(now.URL)
	}
	document := now.response
	if document == nil {
		return nil, failure.New(failure.Network, "%s gave the browser no answer", p.URL.Hostname())
	}
	out := &scrape.Rendering{Response: *answer(document)}
	out.URL, out.Type, out.Body, out.At = now.URL, "text/html; charset=utf-8", []byte(now.HTML), p.clock.Now()
	out.Unfinished = p.short
	if err := p.check(&out.Response); err != nil {
		return nil, err
	}
	if now.Type != "text/html" && now.Type != "application/xhtml+xml" {
		return nil, failure.New(failure.UnsupportedType, "the browser shows web pages, and this one is of type %s", failure.Said(document.MimeType)).WithStatus(out.Status)
	}
	if now.Empty {
		return nil, failure.New(failure.Empty, "the page's scripts left nothing of it").WithStatus(out.Status)
	}
	if now.HTML == "" {
		return nil, failure.New(failure.TooLarge, "the page's HTML is larger than %d MB", content.MaxHTML>>20).WithStatus(out.Status)
	}
	if p.Image {
		out.Picture, err = p.picture()
	}
	out.Banner = p.showing().banner
	return out, err
}
