package fetch

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

func TestProxiesOfTheEnvironment(t *testing.T) {
	all, err := ProxiesFrom([]string{"WEBB_PROXY=http://all.example", "WEBB_PROXY_BERLIN=http://user:hush@proxy.example:3128", "WEBB_PROXY_HOME_2=socks5://192.168.1.20:1080", "WEBB_PROXY_HERE=direct", "PATH=/bin"})
	if err != nil || len(all) != 3 || all["berlin"].Host != "proxy.example:3128" || all["home_2"].Scheme != "socks5" {
		t.Errorf("%v, %v", all, err)
	}
	if _, err := all.Named("http://user:hush@other.example"); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "it has berlin, here, home_2") || strings.Contains(err.Error(), "hush") {
		t.Errorf("one that is not there: %v", err)
	}
	if none, err := all.Named("here"); none != nil || err != nil {
		t.Errorf("one that is none: %v, %v", none, err)
	}
	for _, entry := range []string{"WEBB_PROXY_a=http://hush.example", "WEBB_PROXY_=http://hush.example", "WEBB_PROXY_A=ftp://hush.example", "WEBB_PROXY_A=hush", "WEBB_PROXY_A="} {
		if _, err := ProxiesFrom([]string{entry}); !failure.Is(err, failure.InvalidRequest) || strings.Contains(err.Error(), "hush") {
			t.Errorf("%s: %v", entry, err)
		}
	}
}

func TestByAProxyWithAName(t *testing.T) {
	by := func(name string) *url.URL {
		s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.Host, "limited.") {
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			fmt.Fprint(w, "by ", name)
		})
		return at(t, s.URL)
	}
	c := New(Options{Guard: &address.Guard{Lookup: nobody}, Proxy: by("all"), Proxies: Proxies{"a": by("a"), "b": by("b")}, Clock: clock.NewFake(start)})
	defer c.Close()
	for name, want := range map[string]string{"": "by all", "a": "by a", "b": "by b"} {
		one, err := c.By(name, "")
		if err != nil {
			t.Fatal(err)
		}
		resp, err := one.Get(t.Context(), Request{URL: at(t, "http://unknown.example/a")})
		if err != nil || string(resp.Body) != want {
			t.Errorf("%q: %v, %v", name, resp, err)
		}
		if _, err := one.Get(t.Context(), Request{URL: at(t, "http://127.0.0.1:1/")}); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%q: a private address: %v", name, err)
		}
	}
	if _, err := c.By("c", ""); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("a proxy that is not there: %v", err)
	}
	// A host asks to be left alone by the way that it was asked, and is spaced by each.
	a, _ := c.By("a", "")
	b, _ := c.By("b", "")
	limited := Request{URL: at(t, "http://limited.example/")}
	if _, err := a.Get(t.Context(), limited); !failure.Is(err, failure.RateLimited) {
		t.Errorf("%v", err)
	}
	if err := a.Wait(t.Context(), "limited.example"); !failure.Is(err, failure.RateLimited) {
		t.Errorf("by the same proxy: %v", err)
	}
	if err := b.Wait(t.Context(), "limited.example"); err != nil {
		t.Errorf("by another proxy: %v", err)
	}
}

func TestANameForNoProxy(t *testing.T) {
	page := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "straight") })
	all := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "by the proxy") })
	c := New(Options{Guard: &address.Guard{Private: true}, Proxy: at(t, all.URL), Proxies: Proxies{"here": nil}, Spacing: time.Nanosecond})
	defer c.Close()
	for name, want := range map[string]string{"": "by the proxy", "here": "straight"} {
		by, err := c.By(name, "")
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := by.Get(t.Context(), Request{URL: at(t, page.URL)}); err != nil || string(resp.Body) != want {
			t.Errorf("%q: %v, %v", name, resp, err)
		}
	}
}

// What is wrong with a proxy is said of it, by its name and without its address.
func TestAProxyThatFails(t *testing.T) {
	refuses := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") == "" {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	})
	shut := serve(t, nil)
	shut.Close()
	// A SOCKS5 proxy that wants no login, and cannot reach the host.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.Read(make([]byte, 3))
				conn.Write([]byte{5, 0})
				conn.Read(make([]byte, 512))
				conn.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
				io.Copy(io.Discard, conn)
			}()
		}
	}()
	all := Proxies{
		"none": at(t, refuses.URL), "known": {Scheme: "http", User: url.UserPassword("user", "hush"), Host: at(t, refuses.URL).Host}, "shut": at(t, shut.URL),
		"socks": {Scheme: "socks5", Host: l.Addr().String()}, "socks_shut": {Scheme: "socks5", Host: strings.TrimPrefix(shut.URL, "http://")},
	}
	c := New(Options{Guard: &address.Guard{Lookup: nobody}, Proxies: all, Spacing: time.Nanosecond})
	defer c.Close()
	for name, want := range map[string]string{
		"none":       "network: the proxy none wants another login: status 407",
		"known":      "network: the proxy known does not connect to site.example: status 403",
		"shut":       "network: the proxy shut does not answer",
		"socks":      "network: the proxy socks does not connect to site.example: ",
		"socks_shut": "network: the proxy socks_shut does not answer",
	} {
		by, err := c.By(name, "")
		if err != nil {
			t.Fatal(err)
		}
		_, got := by.Get(t.Context(), Request{URL: at(t, "https://site.example/")})
		_, dialed := by.Dial(t.Context(), "site.example:443")
		for _, err := range []error{got, dialed} {
			if err == nil || !strings.HasPrefix(err.Error(), want) || strings.Contains(err.Error(), "hush") || strings.Contains(err.Error(), "127.0.0.1") {
				t.Errorf("%s: %v, want %q", name, err, want)
			}
		}
		if name == "none" {
			if _, err := by.Get(t.Context(), Request{URL: at(t, "http://site.example/")}); err == nil || err.Error() != want {
				t.Errorf("a page by http: %v", err)
			}
		}
	}

	lost := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "hush.example", IsNotFound: true}}
	if err := c.ways["shut"].notBy(t.Context(), "site.example:443", lost); err.Error() != "network: the proxy shut cannot be found" {
		t.Errorf("a proxy whose name leads nowhere: %v", err)
	}

	g, err := c.ways["shut"].Gate(t.Context(), netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("127.0.0.1"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	browser := &http.Transport{Proxy: http.ProxyURL(at(t, g.Address))}
	if _, err := browser.RoundTrip(&http.Request{Method: "GET", URL: at(t, "https://site.example/"), Header: http.Header{}}); err == nil {
		t.Error("a gate before a proxy that is shut lets a page through")
	}
	if err := g.Refused("site.example"); err == nil || err.Error() != "network: the proxy shut does not answer" {
		t.Errorf("the gate says %v", err)
	}
}
