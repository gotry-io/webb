package fetch

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

func TestWhoseOutageItIs(t *testing.T) {
	ok := func(http.ResponseWriter, *http.Request) {}
	a, b := serve(t, ok), serve(t, ok)
	c, now := client()
	one, two := at(t, a.URL), at(t, b.URL)
	read := func(u *url.URL) {
		t.Helper()
		if _, err := c.Get(t.Context(), Request{URL: u}); failure.Of(err) != nil && failure.Of(err).Status == 0 {
			t.Fatal(err)
		}
	}
	online := func(what string, u *url.URL, want bool) {
		t.Helper()
		if got := c.Online(t.Context(), u); got != want {
			t.Errorf("%s: online is %t", what, got)
		}
	}
	online("a client that has read nothing", one, true)
	read(one)
	read(one)
	now.Advance(2 * time.Minute)
	online("one that knows no other site", one, true)
	read(two)
	online("another just answered", one, true)

	now.Advance(2 * time.Minute)
	a.Close()
	gone, leave := context.WithCancel(t.Context())
	leave()
	c.Online(gone, one)
	online("another lets it in, and whoever asked before was gone too early", one, true)
	now.Advance(2 * time.Minute)
	b.Close()
	online("no site lets it in", one, false)
	online("nor any later", two, false)
	now.Advance(25 * time.Hour)
	online("after a day", one, true)
}

func TestWhatIsAnotherSite(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"https://example.com/a", "http://www.example.com/", true},
		{"https://example.co.uk/", "https://another.co.uk/", false},
		{"https://one.github.io/", "https://two.github.io/", false},
		{"http://127.0.0.1:1/", "http://127.0.0.1:2/", false},
		{"http://localhost:1/", "http://localhost:1/a", true},
	} {
		if got := placeOf(at(t, c.a)).site == placeOf(at(t, c.b)).site; got != c.same {
			t.Errorf("%s and %s are one site: %t", c.a, c.b, got)
		}
	}
}
