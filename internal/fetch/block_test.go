package fetch

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
)

// listed writes a list and returns the environment that names it ads.
func listed(t *testing.T, text string) (environ []string, file string) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "ads.txt")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"WEBB_BLOCK_ADS=" + file, "WEBB_PROXY_ADS=direct"}, file
}

func TestWhichHostsAreKeptOut(t *testing.T) {
	environ, _ := listed(t, `[Adblock Plus 2.0]
! a comment
# another
||ads.example^
||pixel.example^$third-party
||shop.example^
||scripts.example^$script
||path.example/banner^
@@||good.ads.example^
0.0.0.0 count.example # of visits
127.0.0.1 localhost
plain.example
/banner[0-9]+/
example.org##.ad
`)
	lists, err := ListsFrom(environ)
	if err != nil {
		t.Fatal(err)
	}
	c := New(Options{Lists: lists})
	for name, test := range map[string]struct {
		block    []string
		out, may string // hosts
	}{
		"nothing is named":     {nil, "", "google-analytics.com ads.example"},
		"a host":               {[]string{"Chat.example"}, "chat.example eu.chat.example", "example mychat.example ads.example"},
		"one of the same site": {[]string{"live.shop.example"}, "live.shop.example", "shop.example cdn.shop.example"},
		"webb's own list":      {[]string{"trackers"}, "www.google-analytics.com google-analytics.com", "google.com ads.example"},
		"a list of the user's": {[]string{"ads"}, "ads.example a.ads.example pixel.example count.example plain.example", "good.ads.example www.shop.example scripts.example path.example example.org localhost google-analytics.com"},
		"several":              {[]string{"ads", "trackers", "chat.example"}, "ads.example google-analytics.com chat.example", "www.shop.example"},
	} {
		out, err := c.Out(test.block, &url.URL{Scheme: "https", Host: "www.shop.example"})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for host := range strings.FieldsSeq(test.out) {
			if out == nil || !out(host) {
				t.Errorf("%s: %s is let in", name, host)
			}
		}
		for host := range strings.FieldsSeq(test.may) {
			if out != nil && out(host) {
				t.Errorf("%s: %s is kept out", name, host)
			}
		}
	}
}

func TestWhatCannotBeKeptOut(t *testing.T) {
	environ, file := listed(t, "||ads.example^\n")
	lists, err := ListsFrom(environ)
	if err != nil {
		t.Fatal(err)
	}
	c := New(Options{Lists: lists})
	page := &url.URL{Scheme: "https", Host: "www.shop.example"}
	for want, block := range map[string][]string{
		"there is no list easy; it has ads, trackers": {"easy"},
		"shop.example is the page's own host":         {"shop.example"},
	} {
		if _, err := c.Out(block, page); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", block, err, want)
		}
	}
	// A list that is brought up to date is read again.
	if err := os.WriteFile(file, []byte("||new.example^\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, time.Time{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if out, err := c.Out([]string{"ads"}, page); err != nil || !out("new.example") || out("ads.example") {
		t.Errorf("the list as it is now: %v", err)
	}
	os.Remove(file)
	if _, err := c.Out([]string{"ads"}, page); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "WEBB_BLOCK_ADS") {
		t.Errorf("a list that is gone: %v", err)
	}
	none, _ := listed(t, "/banner/\nexample.org##.ad\n")
	if lists, err = ListsFrom(none); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Lists: lists}).Out([]string{"ads"}, page); err == nil || !strings.Contains(err.Error(), "names no host") {
		t.Errorf("a list without a host: %v", err)
	}
	for _, entry := range []string{"WEBB_BLOCK_a=/x", "WEBB_BLOCK_=/x", "WEBB_BLOCK_TRACKERS=/x", "WEBB_BLOCK_A="} {
		if _, err := ListsFrom([]string{entry}); !failure.Is(err, failure.InvalidRequest) {
			t.Errorf("%s: %v", entry, err)
		}
	}
}

// The gate does not connect to a host that is kept out, and says which these were.
func TestAGateKeepsHostsOut(t *testing.T) {
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer s.Close()
	c := New(Options{Guard: &address.Guard{Private: true}, Spacing: time.Nanosecond})
	here := netip.MustParseAddr("127.0.0.1")
	g, err := c.Gate(t.Context(), here, here, nil, func(host string) bool { return host == "127.0.0.1" })
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	way, _ := url.Parse(g.Address)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(way)}}
	for _, at := range []string{s.URL, strings.Replace(s.URL, "http:", "https:", 1)} {
		if resp, err := client.Get(at); err == nil {
			t.Errorf("%s answered with %s", at, resp.Status)
		}
	}
	if asked != 0 || !slices.Equal(g.Out(), []string{"127.0.0.1"}) || !strings.Contains(g.Refused("127.0.0.1").Error(), "block keeps 127.0.0.1 out") {
		t.Errorf("asked %d times, kept out %v, refused for %v", asked, g.Out(), g.Refused("127.0.0.1"))
	}
}
