// Package browser shows pages in Chromium over the DevTools protocol
// (docs/design/reading.md, Chromium). A page's only way to the network is a gate of
// internal/fetch, and each page has a browser context of its own.
package browser

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	devbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/session"
)

var _ scrape.Browser = (*Browser)(nil)

// Options say which browser is used, and how much of it.
type Options struct {
	Path      string // the executable
	URL       string // or the DevTools address of one that runs elsewhere
	Pages     int    // how many pages are open at a time, 2 when 0
	NoSandbox bool   // for a container whose own walls stand in for the sandbox
	Notes     string // the file that keeps the browser's name for the next webb, none when empty
	Shelf     string // the directory that keeps the scripts and styles of pages for the next ones, none when empty
	Client    *fetch.Client
	Clock     clock.Clock // the system's when nil
}

const (
	idle     = time.Minute      // how long a browser without a page is kept
	silence  = 5 * time.Second  // how long one may take to say that it is there
	starting = 30 * time.Second // how long one may take to start, while every page waits
)

// A Browser shows pages. It starts Chromium for the first and stops it when there is
// nothing to show.
type Browser struct {
	o     Options
	own   *Browser // the one that goes by its own name, nil in that one
	pages *places
	first chan struct{} // held by the page that takes the browser, and starts it when none runs
	large chan struct{} // held while a large picture is taken
	shelf *shelf        // nil when nothing is kept
	heard atomic.Uint64 // how often it told of a page
	most  time.Duration // for a start

	mu      sync.Mutex
	ctx     context.Context // the browser, nil when none runs
	stop    context.CancelFunc
	name    name
	version string // of the browser whose it is
	open    int
	unused  context.CancelFunc // ends the wait to stop it
}

// New returns a Browser. It starts nothing yet.
func New(o Options) *Browser {
	if o.Pages == 0 {
		o.Pages = 2
	}
	if o.Clock == nil {
		o.Clock = clock.System{}
	}
	b := &Browser{o: o, pages: newPlaces(o.Pages), first: make(chan struct{}, 1), large: make(chan struct{}, 1), shelf: newShelf(o.Shelf, o.Clock), most: starting}
	if o.Notes != "" {
		o.Notes = filepath.Join(filepath.Dir(o.Notes), "own-"+filepath.Base(o.Notes))
	}
	b.own = &Browser{o: o, pages: b.pages, first: make(chan struct{}, 1), large: b.large, shelf: b.shelf, most: starting}
	return b
}

// Close stops the browser and the pages it shows.
func (b *Browser) Close() {
	if b.own != nil {
		b.own.Close()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.halt()
}

// halt stops the browser; b.mu is held.
func (b *Browser) halt() {
	if b.unused != nil {
		b.unused()
		b.unused = nil
	}
	if b.stop != nil {
		b.stop()
		b.ctx, b.stop = nil, nil
	}
}

// check stops a browser that answers no more, so that the next page has a new one. One that
// is only slow, and tells of another page meanwhile, is left to that page.
func (b *Browser) check(ctx context.Context) {
	asked, cancel := context.WithTimeout(ctx, silence)
	defer cancel()
	before := b.heard.Load()
	_, err := chromedp.CallBrowser(asked, devbrowser.GetVersion, cdp.Empty{})
	if err == nil || errors.Is(err, context.DeadlineExceeded) && b.heard.Load() != before {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx == ctx {
		b.halt()
	}
}

// take is the running browser, started when there is none, until give.
func (b *Browser) take(ctx context.Context) (context.Context, name, error) {
	select {
	case b.first <- struct{}{}:
		defer func() { <-b.first }()
	case <-ctx.Done():
		return nil, name{}, notStarted(ctx, ctx.Err())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.unused != nil {
		b.unused()
		b.unused = nil
	}
	if b.ctx != nil && b.ctx.Err() != nil {
		b.halt()
	}
	if b.ctx == nil {
		if err := b.start(ctx); err != nil {
			return nil, name{}, notStarted(ctx, err)
		}
	}
	b.open++
	return b.ctx, b.name, nil
}

// notStarted says in one line why the browser did not start: its own words run over many.
func notStarted(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return failure.New(failure.Timeout, "the browser took longer than allowed to answer")
	case ctx.Err() != nil:
		return ctx.Err()
	}
	if f := failure.Of(err); f != nil {
		return f
	}
	text := err.Error()
	if strings.Contains(text, "No usable sandbox") {
		return failure.New(failure.Browser, "the browser may not set up its sandbox on this machine: https://github.com/gotry-io/webb/blob/main/docs/install.md#the-sandbox says what to do")
	}
	lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' })
	return failure.New(failure.Browser, "the browser did not start: %s", strings.TrimSpace(strings.Join(lines[:min(len(lines), 2)], " ")))
}

// give returns the browser taken. The last page to do so has it stopped before long.
func (b *Browser) give() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open--
	if b.open > 0 || b.ctx == nil {
		return
	}
	wait, cancel := context.WithCancel(context.Background())
	b.unused = cancel
	go func() {
		if b.o.Clock.Sleep(wait, idle) != nil {
			return
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if wait.Err() == nil && b.open == 0 {
			b.halt()
		}
	}()
}

// nowhere is the browser's own proxy. Its pages have one each, their gate; what it would ask
// of its maker by itself, such as updates and who is signed in, reaches no one.
const nowhere = "http://127.0.0.1:1"

// unwanted are the features of Chrome that stand between webb and the page it was asked
// for, or send something nobody asked for.
var unwanted = []string{
	"Translate", // offers to translate the page
	// These go out as the page does, by its gate: a connection to the search engine for a
	// search to come, a question whether the user may have its AI mode, and what fields the
	// page's forms have, for Google to say how to fill them in.
	"PreconnectToSearch", "AimEnabled", "AutofillServerCommunication",
	"OptimizationHints", // fetches models of tens of megabytes, or tries to
	// Asks the local network by multicast for a name a page gives it. What it hides, the
	// machine's own address, no page is told: WebRTC knows the gate only.
	"WebRtcHideLocalIpsWithMdns",
	// An address is read as it was given. With these, https is asked for in place of http,
	// and a public site that does not speak it is given up for a warning.
	"HttpsUpgrades", "HttpsFirstBalancedModeAutoEnable",
	// Takes a script in beside the page and tells of it once all of it is there. Until then a
	// slow one could not be told from one that never comes.
	"BackgroundResourceFetch",
}

// start starts or connects to the browser, for as long as ctx allows; b.mu is held.
//
// A page can be given its name when it opens. A window that it opens itself, or a worker that
// several pages may share, has the name the browser was started with, so webb has to know
// the browser's own before. It is asked for by a first start, unless an earlier webb left a note
// of it, and again after an update.
func (b *Browser) start(ctx context.Context) error {
	if b.o.URL != "" {
		var err error
		b.name, _, err = b.run(ctx, func() (context.Context, context.CancelFunc) {
			root, end := remote.NewAllocator(context.Background(), b.o.URL)
			first, shut := chromedp.NewContext(root)
			return first, func() { shut(); end() }
		})
		if err != nil {
			return err
		}
		if err = b.heeds(ctx); err != nil {
			b.halt()
		}
		return err
	}
	if b.name.agent == "" {
		b.recall()
	}
	for {
		options := append(chromedp.DefaultExecAllocatorOptions[:], b.options()...)
		options = append(options, chromedp.Flag("hide-scrollbars", true), chromedp.Flag("mute-audio", true))
		if b.own == nil {
			options = append(options, unmarked...)
		}
		if b.name.agent != "" {
			options = append(options, chromedp.UserAgent(b.name.agent))
		}
		var ended func() string
		is, version, err := b.run(ctx, func() (first context.Context, stop context.CancelFunc) {
			first, stop, ended = launch(context.Background(), false, options...)
			return first, stop
		})
		switch {
		case err != nil && strings.HasPrefix(err.Error(), "chrome failed to start"):
			return fmt.Errorf("%w\n%s", err, ended()) // it may have said nothing itself
		case err != nil:
			return err
		case b.name.agent == "":
			b.name, b.version = is, version
			b.note()
		case b.version == version:
			return nil
		default:
			b.name = name{}
		}
		b.halt()
	}
}

// heeds makes sure that a browser which webb did not start takes what its pages ask for to
// their gates. One that knows of no proxy for a page opens it all the same, and reaches the
// site, and whatever else the page names, past webb. So a first page asks for a place on the
// browser's own machine, which even one that has a proxy may go to by itself, and the gate
// lets nothing through.
func (b *Browser) heeds(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, b.most)
	defer cancel()
	here, there, err := b.place(ctx)
	if err != nil {
		return failure.New(failure.Browser, "the browser cannot be reached: %w", err)
	}
	closed := func(*url.URL) error { return failure.New(failure.Browser, "nothing is asked for here") }
	gate, err := b.o.Client.Gate(ctx, here, there, closed, nil)
	if err != nil {
		return failure.New(failure.Browser, "%w", err)
	}
	defer gate.Close()
	at, err := url.Parse(gate.Address)
	if err != nil {
		return err
	}
	tab, closeTab := chromedp.NewContext(b.ctx, by(gate, false))
	opened := begin(tab)
	defer opened.close(closeTab)
	alive, end := context.WithCancel(tab)
	defer end()
	defer context.AfterFunc(ctx, end)()
	if err := opened.wait(alive); err != nil {
		return err
	}
	const itself = "127.0.0.1"
	to, err := chromedp.Call(alive, devpage.Navigate, devpage.NavigateParams{URL: "http://" + net.JoinHostPort(itself, at.Port()) + "/"})
	switch {
	case gate.Refused(itself) != nil:
		return nil
	case err != nil:
		return err
	case to.ErrorText == "net::ERR_PROXY_CONNECTION_FAILED":
		return failure.New(failure.Browser, "the browser that --browser-url names cannot reach webb at %s, and what its pages ask for has no other way out", at.Hostname())
	}
	return failure.New(failure.Browser, "the browser that --browser-url names would send what its pages ask for past webb, so no page is opened in it: it does not keep to the proxy that each page is given, as Chrome and Chromium do")
}

// by gives a page a browser context of its own, whose way out is a gate. What the page logs
// is not told. ours is whether webb started the browser, which then ends when webb is killed.
func by(gate *fetch.Gate, ours bool) chromedp.ContextOption {
	own := chromedp.WithNewBrowserContext(func(p *target.CreateBrowserContextParams) {
		// One that goes on without webb is to clear away what is left of its pages. One that
		// ends calls that off when it has to do so first.
		p.DisposeOnDetach = new(!ours)
		p.ProxyServer = gate.Address
		p.ProxyBypassList = "<-loopback>" // or the browser would go to this machine directly
	})
	return func(c *chromedp.Context) { own(c); chromedp.WithRuntimeDisabled()(c) }
}

// An opening is a tab that opens. The browser goes on with it when whoever asked for its page
// is gone, and only close ends it then.
type opening struct {
	done chan struct{}
	err  error
}

// begin opens a tab, which answers for as long as its context lasts. It would else answer for
// as long as the context it is first used with, which ends with the page's time, and nothing
// could be taken from it any more.
func begin(tab context.Context) *opening {
	o := &opening{done: make(chan struct{})}
	go func() {
		defer close(o.done)
		o.err = chromedp.Do(tab)
	}()
	return o
}

func (o *opening) wait(ctx context.Context) error {
	select {
	case <-o.done:
		return o.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// close closes the tab once it is open, or the browser has ended. One that takes long to open
// holds up nobody.
func (o *opening) close(closeTab func()) {
	patient, cancel := context.WithTimeout(context.Background(), silence)
	defer cancel()
	if o.wait(patient) != nil && patient.Err() != nil {
		go func() {
			<-o.done
			closeTab()
		}()
		return
	}
	closeTab()
}

// options are those of the browser webb starts: it has no way out but the gates of its pages.
func (b *Browser) options() []chromedp.ExecAllocatorOption {
	options := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(b.o.Path),
		chromedp.ProxyServer(nowhere),
		// The gate looks names up. A page could have the browser ask for one of a mail
		// or call server by itself.
		chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND , EXCLUDE 127.0.0.1"),
		chromedp.Flag("disable-component-update", true),
		// WebRTC would otherwise send UDP past the gate. The first is for Chrome, the
		// second for a headless shell.
		chromedp.Flag("webrtc-ip-handling-policy", "disable_non_proxied_udp"),
		chromedp.Flag("force-webrtc-ip-handling-policy", "disable_non_proxied_udp"),
		chromedp.Flag("disable-features", strings.Join(unwanted, ",")),
		// A large image could be missing in a screenshot while it is unpacked, and be made
		// smaller in another way each time, as the memory of a graphics chip allows.
		chromedp.Flag("disable-checker-imaging", true),
		chromedp.Flag("disable-gpu-rasterization", true),
	}
	if b.o.NoSandbox {
		options = append(options, chromedp.NoSandbox)
	}
	return options
}

// run opens a browser and asks for its name and version.
func (b *Browser) run(ctx context.Context, open func() (context.Context, context.CancelFunc)) (is name, version string, err error) {
	limited, cancel := context.WithTimeout(ctx, b.most)
	defer cancel()
	running, end := open()
	stop := sync.OnceFunc(end) // chromedp waits forever in a second call when no process ran
	started := context.AfterFunc(limited, stop)
	agent, err := chromedp.Run(running, chromedp.Evaluate[string]("navigator.userAgent"))
	is.agent = b.named(agent)
	if err == nil && b.own == nil && (b.name.agent == "" || b.o.URL != "") {
		is.hints, err = hintsOf(running)
	}
	if err == nil {
		var says devbrowser.GetVersionResult
		if says, err = chromedp.CallBrowser(running, devbrowser.GetVersion, cdp.Empty{}); err == nil {
			version = says.Product
		}
	}
	switch {
	case !started():
		stop()
		return name{}, "", fmt.Errorf("it did not answer within %v", b.most)
	case err != nil:
		stop()
		return name{}, "", err
	}
	b.ctx, b.stop = running, stop
	return is, version, nil
}

// place is where webb and the browser reach each other: the two ends of a connection to
// its DevTools address, or this machine for a browser webb started.
func (b *Browser) place(ctx context.Context) (here, browser netip.Addr, err error) {
	if b.o.URL == "" {
		loopback := netip.MustParseAddr("127.0.0.1")
		return loopback, loopback, nil
	}
	u, err := url.Parse(b.o.URL)
	if err != nil {
		return here, browser, err
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), map[string]string{"http": "80", "ws": "80", "https": "443", "wss": "443"}[u.Scheme])
	}
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", host)
	if err != nil {
		return here, browser, err
	}
	defer conn.Close()
	at := func(a net.Addr) netip.Addr { return a.(*net.TCPAddr).AddrPort().Addr().Unmap() }
	return at(conn.LocalAddr()), at(conn.RemoteAddr()), nil
}

// Turn waits until one more page may be open. batch is one of a crawl or a monitor, and takes
// turns with those that somebody waits for.
func (b *Browser) Turn(ctx context.Context, batch bool) (done func(), err error) {
	line := awaited
	if batch {
		line = others
	}
	if err := b.pages.take(ctx, line); err != nil {
		return nil, err
	}
	return b.pages.leave, nil
}

// Spare is a turn when a place is free at once, which is asked back when another page waits.
func (b *Browser) Spare() (done func(), asked <-chan struct{}) {
	if !b.pages.spare() {
		return nil, nil
	}
	return b.pages.leave, b.pages.asks
}

// Show loads a page and returns it as its scripts made it. The caller has a turn.
func (b *Browser) Show(ctx context.Context, v scrape.View) (*scrape.Rendering, error) {
	if v.Own {
		b = b.own
	}
	out, asked, err := b.show(ctx, v)
	if err != nil && !asked && ctx.Err() == nil {
		// The browser ended before it was told of the page, which is not to blame for that.
		out, _, err = b.show(ctx, v)
	}
	return out, err
}

// show is Show in the browser as it is found. asked is whether the browser is up to the
// page, and false when it ended before it knew of it.
func (b *Browser) show(ctx context.Context, v scrape.View) (out *scrape.Rendering, asked bool, err error) {
	host := v.URL.Hostname()
	root, is, err := b.take(ctx)
	if err != nil {
		return nil, true, err
	}
	defer b.give()
	here, there, err := b.place(ctx)
	if err != nil {
		return nil, true, failure.New(failure.Browser, "the browser cannot be reached: %w", err)
	}
	client := cmp.Or(v.Client, b.o.Client)
	kept, err := client.Out(v.Options.Block, v.URL)
	if err != nil {
		return nil, true, err
	}
	gate, err := client.Gate(ctx, here, there, bars(v.Session, v.URL), kept)
	if err != nil {
		return nil, true, failure.New(failure.Browser, "%w", err)
	}
	defer gate.Close()
	measures, err := client.Out([]string{"trackers"}, v.URL)
	if err != nil {
		return nil, true, err
	}

	tab, closeTab := chromedp.NewContext(root, by(gate, b.o.URL == ""))
	opened := begin(tab)
	defer opened.close(closeTab)
	alive, end := context.WithCancel(tab)
	defer end()
	stop := context.AfterFunc(ctx, end)
	defer stop()
	p := b.page(alive, end, v)
	p.client, p.gate = client, gate
	p.apart = func(host string) bool {
		no := gate.Refused(host)
		return measures(host) || no != nil && !failure.Is(no, failure.Network, failure.Timeout, failure.Busy)
	}
	p.may = func() error {
		if err := v.Wait(ctx); err != nil {
			return err
		}
		return client.Wait(ctx, host)
	}
	var given []session.Cookie
	if err = opened.wait(alive); err == nil && v.Session != nil {
		given, err = enter(alive, v.Session)
	}
	entered := err == nil
	if entered {
		out, err = p.show(is)
	}
	// The caller did not end it, so the tab or the browser did, whatever became of what was
	// being done.
	gone := err != nil && ctx.Err() == nil && (alive.Err() != nil || errors.Is(err, context.Canceled))
	if err != nil && (gone || ctx.Err() != nil) {
		b.check(root)
	}
	if v.Session != nil && entered {
		leave(tab, v.Session, given)
	}
	if err == nil {
		out.Unnamed, out.Denied, out.Blocked = p.wanted(), gate.Denied(), gate.Out()
		out.Lack, out.Forget = p.lacks(), p.forget
		return out, true, nil
	}
	p.forget()
	p.lacks().Explain(err)
	if unnamed := p.wanted(); failure.Of(err) != nil && len(unnamed) > 0 {
		failure.Of(err).Add("; " + scrape.Unnamed(unnamed))
	}
	if refused := gate.Refused(p.current().host); refused != nil {
		return nil, true, refused
	}
	switch {
	case gone:
		return nil, p.asked, failure.New(failure.Browser, "the browser gave up on %s, as it does when the machine is short of memory", host)
	case failure.Of(err) != nil:
		return nil, true, err
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		during := ""
		if p.doing != "" {
			during = ", which was at " + p.doing
		}
		return nil, true, failure.New(failure.Timeout, "%s took longer than allowed in the browser%s", host, during)
	case ctx.Err() != nil:
		return nil, true, ctx.Err()
	}
	return nil, true, failure.New(failure.Browser, "the browser could not show %s: %w", host, err)
}
