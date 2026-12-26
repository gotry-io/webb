package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	devbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/session"
)

func TestAPersonLogsIn(t *testing.T) {
	t.Parallel()
	_, b := newWorld(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "example.test/":
			http.Redirect(w, r, "http://www.example.test/", http.StatusFound)
		case "www.example.test/":
			w.Header().Add("Set-Cookie", "sid=s1; Domain=example.test; HttpOnly")
			w.Header().Add("Set-Cookie", "asks=1; Domain=api.example.test")
			fmt.Fprintf(w, `<script>localStorage.setItem("agent", navigator.userAgent); fetch("http://api.example.test/me", {mode: "no-cors"}).finally(() => document.title = "in")</script>
				<img src="http://other.test/pixel">`)
		case "other.test/pixel":
			w.Header().Add("Set-Cookie", "tracks=1")
		}
	})
	var urls []*url.URL
	for _, at := range []string{"http://example.test/", "http://files.example.test/"} {
		u, err := url.Parse(at)
		if err != nil {
			t.Fatal(err)
		}
		urls = append(urls, u)
	}
	// login starts a browser of its own each time, whose window nobody sees.
	login := func(urls []*url.URL, wait func(context.Context) error) (*Login, error) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		return b.login(ctx, urls, wait, chromedp.Flag("headless", "new"))
	}

	// inside finds the page of the window once it is ready.
	inside := func(ctx context.Context) error {
		for ctx.Err() == nil {
			pages, err := chromedp.Targets(ctx)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(pages, func(p *target.Info) bool { return p.Title == "in" }) {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return ctx.Err()
	}
	got, err := login(urls, inside)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"http://example.test", "http://files.example.test", "http://www.example.test"}; !slices.Equal(got.Hosts, want) {
		t.Errorf("the session is for %v, want %v", got.Hosts, want)
	}
	if want := []string{"http://api.example.test"}; !slices.Equal(got.Beside, want) {
		t.Errorf("beside these, %v were asked, want %v", got.Beside, want)
	}
	if len(got.Cookies) != 1 || got.Cookies[0] != (session.Cookie{Name: "sid", Value: "s1", Domain: ".example.test", Path: "/", Expires: -1, HTTPOnly: true}) {
		t.Errorf("it holds %+v", got.Cookies)
	}
	if len(got.Origins) != 1 || got.Origins[0].Origin != "http://www.example.test" || !strings.Contains(got.Origins[0].LocalStorage[0].Value, "Mozilla/") || strings.Contains(got.Origins[0].LocalStorage[0].Value, "webb") {
		t.Errorf("it holds %+v; want the browser's own name", got.Origins)
	}

	// The page is closed by the person, who logged in in another tab.
	_, err = login(urls, func(ctx context.Context) error {
		if err := inside(ctx); err != nil {
			return err
		}
		pages, err := chromedp.Targets(ctx)
		if err != nil {
			return err
		}
		if _, err := chromedp.CallBrowser(ctx, target.CreateTarget, target.CreateTargetParams{URL: "about:blank"}); err != nil {
			return err
		}
		for _, p := range pages {
			if p.Title == "in" {
				chromedp.CallBrowser(ctx, target.CloseTarget, target.CloseTargetParams{TargetID: p.TargetID})
			}
		}
		time.Sleep(200 * time.Millisecond)
		return nil
	})
	if err != nil {
		t.Errorf("after the first page was closed: %v", err)
	}
	_, err = login(urls, func(ctx context.Context) error {
		go chromedp.CallBrowser(ctx, devbrowser.Crash, cdp.Empty{}) // it is answered by nobody
		<-ctx.Done()
		return ctx.Err()
	})
	if !failure.Is(err, failure.Browser) || !strings.Contains(err.Error(), "browser was closed") {
		t.Errorf("the browser was closed: %v", err)
	}
	no := errors.New("no")
	if _, err := login(urls, func(context.Context) error { return no }); err != no {
		t.Errorf("the person does not go on: %v", err)
	}
	if _, err := login(urls[1:], func(context.Context) error { return nil }); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("nobody logged in: %v", err)
	}
}

// The person sees the site, and the browser's maker nothing of it.
func TestTheWindowSendsNothingOfItsOwn(t *testing.T) {
	t.Parallel()
	b, asked := proxied(t, installed(t), `<form method="post"><input name="user" autocomplete="username"><input type="password"></form><script>document.cookie = "sid=s1"</script>`, public)
	at, err := url.Parse("http://example.net/")
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.login(t.Context(), []*url.URL{at}, func(context.Context) error {
		time.Sleep(5 * time.Second)
		return nil
	}, chromedp.Flag("headless", "new"))
	if err != nil {
		t.Error(err)
	}
	if hosts := asked(); len(hosts) == 0 || slices.ContainsFunc(hosts, func(h string) bool { return h != "CONNECT example.net:80" }) {
		t.Errorf("asked for %v", hosts)
	}
}
