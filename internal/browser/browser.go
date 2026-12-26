// Package browser shows pages in Chromium over the DevTools protocol
// (docs/design/reading.md, Chromium). A page's only way to the network is a gate of
// internal/fetch, and each page has a browser context of its own.
package browser

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

var _ scrape.Browser = (*Browser)(nil)

// Options say which browser is used, and how much of it.
type Options struct {
	Path      string // the executable
	URL       string // or the DevTools address of one that runs elsewhere
	Pages     int    // how many pages are open at a time, 2 when 0
	NoSandbox bool   // for a container whose own walls stand in for the sandbox
	Client    *fetch.Client
	Clock     clock.Clock // the system's when nil
}

// idle is how long a browser without a page is kept.
const idle = time.Minute

// A Browser shows pages. It starts Chromium for the first and stops it when there is
// nothing to show.
type Browser struct {
	o     Options
	pages chan struct{}

	mu     sync.Mutex
	ctx    context.Context // the browser, nil when none runs
	stop   context.CancelFunc
	agent  string // the browser's own User-Agent, with webb's name
	open   int
	unused context.CancelFunc // ends the wait to stop it
}

// New returns a Browser. It starts nothing yet.
func New(o Options) *Browser {
	if o.Pages == 0 {
		o.Pages = 2
	}
	if o.Clock == nil {
		o.Clock = clock.System{}
	}
	return &Browser{o: o, pages: make(chan struct{}, o.Pages)}
}

// Close stops the browser and the pages it shows.
func (b *Browser) Close() {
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

// take is the running browser, started when there is none, until give.
func (b *Browser) take() (context.Context, string, error) {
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
		if err := b.start(); err != nil {
			return nil, "", notStarted(err)
		}
	}
	b.open++
	return b.ctx, b.agent, nil
}

// notStarted says in one line why the browser did not start: its own words run over many.
func notStarted(err error) error {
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

// unwanted are the features of Chrome that stand between webb and the page it was asked for.
var unwanted = []string{
	"Translate", // offers to translate the page
	// An address is read as it was given. With these, https is asked for in place of http,
	// and a public site that does not speak it is given up for a warning.
	"HttpsUpgrades", "HttpsFirstBalancedModeAutoEnable",
}

// start starts or connects to the browser; b.mu is held.
func (b *Browser) start() error {
	var root context.Context
	var end context.CancelFunc
	if b.o.URL != "" {
		root, end = remote.NewAllocator(context.Background(), b.o.URL)
	} else {
		options := append(chromedp.DefaultExecAllocatorOptions[:],
			chromedp.ExecPath(b.o.Path),
			// WebRTC would otherwise send UDP past the gate.
			chromedp.Flag("force-webrtc-ip-handling-policy", "disable_non_proxied_udp"),
			chromedp.Flag("disable-features", strings.Join(unwanted, ",")),
			chromedp.Flag("hide-scrollbars", true),
			chromedp.Flag("mute-audio", true))
		if b.o.NoSandbox {
			options = append(options, chromedp.NoSandbox)
		}
		root, end = chromedp.NewExecAllocator(context.Background(), options...)
	}
	ctx, stop := chromedp.NewContext(root)
	agent, err := chromedp.Run(ctx, chromedp.Evaluate[string]("navigator.userAgent"))
	if err != nil {
		stop()
		end()
		return err
	}
	b.agent = strings.Replace(agent, "HeadlessChrome/", "Chrome/", 1) + " " + b.o.Client.Product()
	b.ctx, b.stop = ctx, func() { stop(); end() }
	return nil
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

// Turn waits until one more page may be open.
func (b *Browser) Turn(ctx context.Context) (done func(), err error) {
	select {
	case b.pages <- struct{}{}:
		return func() { <-b.pages }, nil
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, failure.New(failure.Timeout, "the browser is busy with other pages")
		}
		return nil, ctx.Err()
	}
}

// Show loads a page and returns it as its scripts made it. The caller has a turn.
func (b *Browser) Show(ctx context.Context, v scrape.View) (*scrape.Rendering, error) {
	host := v.URL.Hostname()
	if err := b.o.Client.Wait(ctx, host); err != nil {
		return nil, err
	}
	root, agent, err := b.take()
	if err != nil {
		return nil, err
	}
	defer b.give()
	here, there, err := b.place(ctx)
	if err != nil {
		return nil, failure.New(failure.Browser, "the browser cannot be reached: %w", err)
	}
	gate, err := b.o.Client.Gate(ctx, here, there)
	if err != nil {
		return nil, failure.New(failure.Browser, "%w", err)
	}
	defer gate.Close()

	tab, closeTab := chromedp.NewContext(root, chromedp.WithNewBrowserContext(func(p *target.CreateBrowserContextParams) {
		p.ProxyServer = gate.Address
		p.ProxyBypassList = "<-loopback>" // or the browser would go to this machine directly
	}))
	defer closeTab()
	stop := context.AfterFunc(ctx, closeTab)
	defer stop()
	alive, end := context.WithCancel(tab)
	defer end()
	p := &page{View: v, ctx: alive, end: end, clock: b.o.Clock, client: b.o.Client}
	out, err := p.show(agent)
	if err == nil {
		return out, nil
	}
	if refused := gate.Refused(p.current().host); refused != nil {
		return nil, refused
	}
	switch {
	case alive.Err() != nil && ctx.Err() == nil: // whatever became of what was being done
		return nil, failure.New(failure.Browser, "the browser gave up on %s, as it does when the machine is short of memory", host)
	case failure.Of(err) != nil:
		return nil, err
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		during := ""
		if p.doing != "" {
			during = ", which was at " + p.doing
		}
		return nil, failure.New(failure.Timeout, "%s took longer than allowed in the browser%s", host, during)
	case ctx.Err() != nil:
		return nil, ctx.Err()
	}
	return nil, failure.New(failure.Browser, "the browser could not show %s: %w", host, err)
}
