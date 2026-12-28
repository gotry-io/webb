package browser

import (
	"context"
	"maps"
	"net/netip"
	"net/url"
	"slices"
	"sync"

	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/session"
)

// A Login is what a person did in a window.
type Login struct {
	*session.State
	// Beside are the hosts of the same domains that the pages asked, and that the session is
	// not for.
	Beside []string
}

// Login opens a window for a person, at the first of the pages, and takes the login they
// made there once wait returns, whose context ends with the browser. The session is for the
// hosts of the pages, and for those of the same domains that the window stands on in the
// end.
//
// The person is the site's visitor and not webb: the browser goes by its own name. Its
// profile is new, and deleted when it is closed.
func (b *Browser) Login(ctx context.Context, pages []*url.URL, wait func(context.Context) error) (*Login, error) {
	return b.login(ctx, pages, wait)
}

func (b *Browser) login(ctx context.Context, pages []*url.URL, wait func(context.Context) error, more ...chromedp.ExecAllocatorOption) (*Login, error) {
	if b.o.Path == "" {
		return nil, failure.New(failure.Browser, "a window needs Chrome or Chromium on this machine, and none was found; name it with --browser-path")
	}
	var mu sync.Mutex
	asked := map[string]*url.URL{}
	loopback := netip.MustParseAddr("127.0.0.1")
	out := &Login{State: &session.State{}}
	for _, u := range pages {
		out.Hosts = append(out.Hosts, session.Host(u))
	}
	client, err := b.o.Client.By("", session.Place(out.Hosts))
	if err != nil {
		return nil, err
	}
	gate, err := client.Gate(ctx, loopback, loopback, func(to *url.URL) error {
		mu.Lock()
		defer mu.Unlock()
		asked[session.Host(to)] = to
		return nil
	}, nil)
	if err != nil {
		return nil, failure.New(failure.Browser, "%w", err)
	}
	defer gate.Close()

	options := append([]chromedp.ExecAllocatorOption{
		chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-sync", true),
		// The profile is gone in a moment, and needs no key of the person's keychain.
		chromedp.Flag("password-store", "basic"),
		chromedp.Flag("use-mock-keychain", true),
	}, b.options()...)
	first, end, _ := launch(ctx, true, append(options, more...)...)
	defer end()
	if _, err := chromedp.Run(first, chromedp.Evaluate[bool]("true")); err != nil {
		return nil, notStarted(ctx, err)
	}
	window, closeWindow := chromedp.NewContext(first, by(gate, true))
	defer closeWindow()
	if _, err := chromedp.Run(window, chromedp.Evaluate[bool]("true")); err != nil {
		return nil, notStarted(ctx, err)
	}
	// The browser's first page has no way out, as the browser itself.
	if _, err := chromedp.CallBrowser(first, target.CloseTarget, target.CloseTargetParams{TargetID: chromedp.FromContext(first).Target.TargetID}); err != nil {
		return nil, notStarted(ctx, err)
	}
	// What becomes of the page, the person sees.
	go chromedp.Call(window, devpage.Navigate, devpage.NavigateParams{URL: pages[0].String()})

	if err := wait(window); err != nil {
		if window.Err() != nil && ctx.Err() == nil {
			return nil, failure.New(failure.Browser, "the browser was closed before Enter was pressed, and the login went with it")
		}
		return nil, err
	}

	// The person may have closed the page itself.
	tab, closeTab := chromedp.NewContext(window)
	defer closeTab()
	if err := begin(tab).wait(ctx); err != nil {
		return nil, err
	}
	named := func() *session.Visit { return out.Visit("", 0, b.o.Clock) }
	standing, err := chromedp.Targets(tab)
	if err != nil {
		return nil, err
	}
	for _, at := range standing {
		if u, err := address.Parse(at.URL); err == nil && at.Type == "page" && named().Bars(u) {
			out.Hosts = append(out.Hosts, session.Host(u))
		}
	}
	if out.Cookies, err = cookies(tab); err != nil {
		return nil, err
	}
	for _, host := range out.Hosts {
		entries, err := within[map[string]string](tab, host, stored)
		if err != nil {
			return nil, err
		}
		out.Origins = append(out.Origins, session.OriginOf(host, entries))
	}
	if err := out.Check(b.o.Clock.Now()); err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	for _, host := range slices.Sorted(maps.Keys(asked)) {
		if named().Bars(asked[host]) {
			out.Beside = append(out.Beside, host)
		}
	}
	return out, nil
}
