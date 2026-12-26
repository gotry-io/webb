package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	devfetch "github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/storage"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/session"
)

// goodbye is how long a page has, once it is over, for the session to be taken from it.
const goodbye = 5 * time.Second

// attach has a page answer for as long as tab lasts. It would else answer only for as long
// as the context it is first used with, which ends with the page's time, and the session
// could not be taken from it any more.
func attach(ctx, tab context.Context) error {
	done := make(chan error, 1)
	go func() {
		_, err := chromedp.Run(tab, chromedp.Evaluate[bool]("true"))
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// enter gives a browser context the session, before anything is asked of the site, and
// returns the cookies it then holds. It does not take each: some that a file brings are
// against its rules.
func enter(ctx context.Context, v *session.Visit) ([]session.Cookie, error) {
	for _, c := range v.Cookies() {
		in := &network.CookieParam{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HTTPOnly: c.HTTPOnly, SameSite: network.CookieSameSite(c.SameSite)}
		if !strings.HasPrefix(c.Domain, ".") {
			// By its domain, it would be for the hosts below it too.
			in.Domain, in.URL = "", v.Host(c)+"/"
		}
		if c.Expires > 0 {
			in.Expires = cdp.TimeSinceEpoch(c.Expires)
		}
		if _, err := chromedp.Call(ctx, network.SetCookies, network.SetCookiesParams{Cookies: []*network.CookieParam{in}}); err != nil && ctx.Err() != nil {
			return nil, err
		}
	}
	for _, host := range v.Hosts() {
		if entries := v.Stored(host); len(entries) > 0 {
			text, err := json.Marshal(entries)
			if err != nil {
				return nil, err
			}
			if _, err := within[bool](ctx, host, fmt.Sprintf(`(() => { for (const [name, value] of Object.entries(%s)) localStorage.setItem(name, value); return true })()`, text)); err != nil {
				return nil, err
			}
		}
	}
	return cookies(ctx)
}

// within runs a script on a blank page of a host, which is asked for nothing. The page is
// attached by then.
func within[T any](ctx context.Context, host, script string) (out T, err error) {
	heard, deaf := context.WithCancel(ctx)
	defer deaf()
	err = chromedp.Listen(heard, func(ev any) {
		if e, ok := ev.(*devfetch.EventRequestPaused); ok {
			go chromedp.Call(ctx, devfetch.FulfillRequest, devfetch.FulfillRequestParams{RequestID: e.RequestID, ResponseCode: 200,
				ResponseHeaders: []*devfetch.HeaderEntry{{Name: "Content-Type", Value: "text/html"}},
				Body:            []byte(`<!DOCTYPE html><link rel="icon" href="data:,">`)})
		}
	})
	if err != nil {
		return out, err
	}
	if _, err := chromedp.Call(ctx, devfetch.Enable, devfetch.EnableParams{Patterns: []*devfetch.RequestPattern{{URLPattern: "*"}}}); err != nil {
		return out, err
	}
	defer chromedp.Call(ctx, devfetch.Disable, cdp.Empty{})
	// A worker of the site would answer in its place with a page of its own.
	if _, err := chromedp.Call(ctx, network.SetBypassServiceWorker, network.SetBypassServiceWorkerParams{Bypass: true}); err != nil {
		return out, err
	}
	to, err := chromedp.Call(ctx, devpage.Navigate, devpage.NavigateParams{URL: host + "/"})
	if err == nil && to.ErrorText != "" {
		err = fmt.Errorf("a blank page could not be shown: %s", to.ErrorText)
	}
	if err != nil {
		return out, err
	}
	return chromedp.Run(ctx, chromedp.Evaluate[T](script))
}

const stored = `Object.fromEntries(Object.entries(localStorage))`

// cookies are those of the page's browser context. Without its name, a browser gives those
// of its own profile, which may be a person's.
func cookies(ctx context.Context) (out []session.Cookie, err error) {
	id := chromedp.FromContext(ctx).BrowserContextID
	if id == "" {
		return nil, errors.New("the page has no browser context of its own")
	}
	got, err := chromedp.CallBrowser(ctx, storage.GetCookies, storage.GetCookiesParams{BrowserContextID: id})
	if err != nil {
		return nil, err
	}
	return cookiesOf(got.Cookies), nil
}

func cookiesOf(held []*network.Cookie) (out []session.Cookie) {
	for _, c := range held {
		if c.PartitionKey != nil {
			continue // it is for the page of another site that shows this one
		}
		expires := c.Expires
		if c.Session {
			expires = -1
		}
		out = append(out, session.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Expires: expires, HTTPOnly: c.HTTPOnly, Secure: c.Secure, SameSite: string(c.SameSite)})
	}
	return out
}

// leave takes what the site did to the session, whatever came of the page. before are the
// cookies the browser was given.
func leave(tab context.Context, v *session.Visit, before []session.Cookie) {
	ctx, cancel := context.WithTimeout(tab, goodbye)
	defer cancel()
	if after, err := cookies(ctx); err == nil {
		v.Browsed(before, after)
	}
	at, err := chromedp.Run(ctx, chromedp.Evaluate[string]("document.location.href"))
	if err != nil {
		return
	}
	if u, err := address.Parse(at); err == nil && v.For(u) {
		if now, err := chromedp.Run(ctx, chromedp.Evaluate[map[string]string](stored)); err == nil {
			v.Store(session.Host(u), now)
		}
	}
}

// bars has a page with a session not ask the hosts that the browser would send it to
// although it is not for them.
func bars(v *session.Visit, from *url.URL) func(*url.URL) error {
	if v == nil {
		return nil
	}
	return func(to *url.URL) error {
		if !v.Bars(to) {
			return nil
		}
		return v.LedAway(from, to)
	}
}

// without is the address at which a request goes on without the session: one to a host that
// the browser would send it to although it is not for it. It is empty for others, and for
// the page itself, which is not to be another host's.
func (p *page) without(e *devfetch.EventRequestPaused) string {
	if p.Session == nil {
		return ""
	}
	to, err := address.Parse(e.Request.URL)
	if err != nil || !p.Session.Bars(to) {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch e.ResourceType {
	case network.ResourceTypeDocument:
		if e.FrameID == p.frame {
			return ""
		}
	case network.ResourceTypeScript, network.ResourceTypeStylesheet:
		return p.gate.Bare(to, true)
	case network.ResourceTypeImage, network.ResourceTypeFont, network.ResourceTypeMedia, network.ResourceTypePing:
		return p.gate.Bare(to, false)
	}
	if name := session.Host(to); !slices.Contains(p.unnamed, name) {
		p.unnamed = append(p.unnamed, name)
	}
	return p.gate.Bare(to, true)
}

// wanted are the hosts that the page wants more of than files that are the same for
// everybody, and that the session does not name: it is a stranger there.
func (p *page) wanted() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append(slices.Clone(p.unnamed), p.gate.Barred()...)
}
