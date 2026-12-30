package fetch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

// answers has each way fail with a code, or answer for none, and says which were asked.
func answers(codes map[string]failure.Code, asked *[]string) func(string, int) error {
	return func(name string, _ int) error {
		*asked = append(*asked, name)
		if code := codes[name]; code != "" {
			return failure.New(code, "%s failed", name).WithStatus(map[failure.Code]int{failure.NotFound: 404}[code])
		}
		return nil
	}
}

func twoProxies(t *testing.T, c clock.Clock) *Client {
	some := at(t, "http://proxy.example:3128")
	out := New(Options{Clock: c, Proxies: Proxies{"a": some, "b": some}})
	t.Cleanup(out.Close)
	return out
}

func TestTheNextWayAfterARefusal(t *testing.T) {
	list := []string{"direct", "a", "b"}
	for _, test := range []struct {
		name  string
		codes map[string]failure.Code
		asked []string
		want  string // of the error
	}{
		{"the first is let in", nil, list[:1], ""},
		{"the second is", map[string]failure.Code{"direct": failure.Challenge}, list[:2], ""},
		{"none is", map[string]failure.Code{"direct": failure.Challenge, "a": failure.Network, "b": failure.Refused}, list, "refused: b failed; that was by b, after direct (challenge), a (network)"},
		{"each that may pass", map[string]failure.Code{"direct": failure.RateLimited, "a": failure.Timeout}, list, ""},
		{"webb itself is busy, whatever the way", map[string]failure.Code{"direct": failure.Busy}, list[:1], "busy: direct failed"},
		{"a page that is not there is so everywhere", map[string]failure.Code{"direct": failure.NotFound}, list[:1], "not_found: direct failed"},
		{"and by the second way", map[string]failure.Code{"direct": failure.Refused, "a": failure.Empty}, list[:2], "empty: a failed; that was by a, after direct (refused)"},
	} {
		var asked []string
		tried, err := twoProxies(t, clock.NewFake(start)).Through(t.Context(), "example.com", list, answers(test.codes, &asked))
		if !slices.Equal(asked, test.asked) {
			t.Errorf("%s: asked by %v, want %v", test.name, asked, test.asked)
		}
		if said := fmt.Sprint(err); test.want == "" && err != nil || test.want != "" && said != test.want {
			t.Errorf("%s: %v, want %q", test.name, err, test.want)
		}
		if len(tried) != len(asked) {
			t.Fatalf("%s: told of %v, asked by %v", test.name, tried, asked)
		}
		for i, way := range tried {
			if way.Proxy != test.asked[i] || way.Code != test.codes[way.Proxy] || (way.Message == "") != (way.Code == "") {
				t.Errorf("%s: the way %d is %+v", test.name, i, way)
			}
		}
		if f := failure.Of(err); f != nil && !slices.Equal(f.Ways, tried) {
			t.Errorf("%s: the failure has %v, want %v", test.name, f.Ways, tried)
		}
	}
}

func TestOneWayOrNone(t *testing.T) {
	c := twoProxies(t, clock.NewFake(start))
	for _, list := range [][]string{nil, {"a"}} {
		var asked []string
		tried, err := c.Through(t.Context(), "example.com", list, answers(map[string]failure.Code{"": failure.Refused, "a": failure.Refused}, &asked))
		if len(asked) != 1 || tried != nil || strings.Contains(err.Error(), "that was by") {
			t.Errorf("%v: asked by %q, %v, %v", list, asked, tried, err)
		}
	}
	var asked []string
	if _, err := c.Through(t.Context(), "example.com", []string{"a", "none"}, answers(nil, &asked)); !failure.Is(err, failure.InvalidRequest) || asked != nil {
		t.Errorf("a name that is not there, the first being fine: %v, asked by %v", err, asked)
	}
}

// What a host let in is tried first, for a time, and by itself for each host and list.
func TestTheWayThatWorkedGoesFirst(t *testing.T) {
	now := clock.NewFake(start)
	c := twoProxies(t, now)
	codes := map[string]failure.Code{"direct": failure.Refused}
	by := func(host string, list ...string) string {
		var asked []string
		c.Through(t.Context(), host, list, answers(codes, &asked))
		return strings.Join(asked, " ")
	}
	for _, step := range []struct{ got, want string }{
		{by("example.com", "direct", "a", "b"), "direct a"},
		{by("example.com", "direct", "a", "b"), "a"},
		{by("other.example", "direct", "a", "b"), "direct a"},
		{by("example.com", "direct", "b"), "direct b"},
	} {
		if step.got != step.want {
			t.Errorf("asked by %s, want %s", step.got, step.want)
		}
	}
	codes["a"] = failure.Challenge
	if got := by("example.com", "direct", "a", "b"); got != "a direct b" {
		t.Errorf("when it is refused too, asked by %s", got)
	}
	if got := by("example.com", "direct", "a", "b"); got != "b" {
		t.Errorf("after that, asked by %s", got)
	}
	now.Advance(4 * 24 * time.Hour)
	by("example.com", "direct", "a", "b")
	now.Advance(4 * 24 * time.Hour)
	if got := by("example.com", "direct", "a", "b"); got != "direct a b" {
		t.Errorf("after a week, asked by %s", got)
	}
	// A page that is not there says that the way was let in.
	codes = map[string]failure.Code{"direct": failure.Refused, "a": failure.NotFound}
	by("third.example", "direct", "a", "b")
	if got := by("third.example", "direct", "a", "b"); got != "a" {
		t.Errorf("after a page that is not there, asked by %s", got)
	}
}

func TestNoTimeForAnotherWay(t *testing.T) {
	_, err := twoProxies(t, clock.NewFake(start)).Through(t.Context(), "example.com", []string{"a", "b", "direct"}, func(name string, left int) error {
		if name == "a" && left == 2 {
			return failure.New(failure.Timeout, "too slow")
		}
		return ErrNoTime
	})
	if want := "timeout: too slow; no time was left for b, direct"; err == nil || err.Error() != want {
		t.Errorf("%v, want %s", err, want)
	}
	ctx, cancel := context.WithCancel(t.Context())
	asked := 0
	_, err = twoProxies(t, clock.NewFake(start)).Through(ctx, "example.com", []string{"a", "b"}, func(string, int) error {
		asked++
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) || asked != 1 {
		t.Errorf("when nobody waits any more: %v, asked %d times", err, asked)
	}
}

func TestDirect(t *testing.T) {
	open := New(Options{})
	defer open.Close()
	if by, err := open.By(Direct, ""); by != open || err != nil {
		t.Errorf("where there is no proxy: %v, %v", by, err)
	}
	all := at(t, "http://proxy.example:3128")
	shut := New(Options{Proxy: all})
	defer shut.Close()
	if _, err := shut.By(Direct, ""); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "WEBB_PROXY_DIRECT=direct") {
		t.Errorf("where a proxy is for everything: %v", err)
	}
	named := New(Options{Proxy: all, Proxies: Proxies{Direct: nil}})
	defer named.Close()
	if by, err := named.By(Direct, ""); err != nil || by.proxy != nil {
		t.Errorf("where the environment has it: %v, %v", by, err)
	}
}

// A proxy that leads out in many places is told by its login which connections are to leave by
// the same one.
func TestAProxyThatLeadsOutInManyPlaces(t *testing.T) {
	var mu sync.Mutex
	var logins []string
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", r.Header.Get("Proxy-Authorization"))
		user, password, _ := r.BasicAuth()
		mu.Lock()
		logins = append(logins, user+":"+password)
		mu.Unlock()
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/there", http.StatusFound)
		}
	})
	where, err := ParseProxy(strings.Replace(s.URL, "http://", "http://customer-7-session-{session}:hush@", 1))
	if err != nil {
		t.Fatal(err)
	}
	c := New(Options{Guard: &address.Guard{Lookup: nobody}, Spacing: time.Nanosecond, Proxy: where, Proxies: Proxies{"homes": where}})
	defer c.Close()
	login := func(name, keep string) string {
		by, err := c.By(name, keep)
		if err != nil {
			t.Fatal(err)
		}
		logins = nil
		if _, err := by.Get(t.Context(), Request{URL: at(t, "http://unknown.example/moved")}); err != nil {
			t.Fatal(err)
		}
		if len(logins) != 2 || logins[0] != logins[1] {
			t.Errorf("the requests for a page have the logins %v", logins)
		}
		word, _ := strings.CutPrefix(logins[0], "customer-7-session-")
		if word, _ = strings.CutSuffix(word, ":hush"); len(word) != 8 || strings.Trim(word, "abcdefghijklmnopqrstuvwxyz234567") != "" {
			t.Errorf("the login is %s", logins[0])
		}
		return word
	}
	for _, name := range []string{"", "homes"} {
		if one, other := login(name, ""), login(name, ""); one == other {
			t.Errorf("%q: two pages leave by the same place", name)
		}
		if one, other := login(name, "https://a.example"), login(name, "https://b.example"); one != login(name, "https://a.example") || one == other {
			t.Errorf("%q: what is to stay in its place does not", name)
		}
	}
	if by, _ := c.By("homes", "x"); by.turns != c.ways["homes"].turns {
		t.Error("its places take turns by themselves")
	}
	if password, err := ParseProxy("socks5://user:hush_{session}@proxy.example:1080"); err != nil || many(password) == nil {
		t.Errorf("in the password: %v, %v", password, err)
	}
	if _, err := ParseProxy("http://{session}.proxy.example:1080"); err == nil || strings.Contains(err.Error(), "proxy.example") {
		t.Errorf("in the host: %v", err)
	}
}
