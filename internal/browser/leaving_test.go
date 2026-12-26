package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	devbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// A page's scripts may lead anywhere. What the browser shows when that is nowhere is not
// the page the user asked for, and one that stays is read as it is.
func TestAPageThatLeavesByItself(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Hosts: []string{"127.0.0.1"}})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, `<title>Plans</title><p>Its own text.</p>%s<p>And more.</p>`, r.URL.Query().Get("then"))
		case "/redirects":
			http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
		case "/fails":
			w.WriteHeader(http.StatusInternalServerError)
		case "/denied":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<p>No</p>")
		case "/cut":
			w.Header().Set("Content-Length", "1000")
			fmt.Fprint(w, "<p>The first")
		case "/file":
			w.Header().Set("Content-Type", "application/zip")
			fmt.Fprint(w, "PK")
		case "/nothing":
			w.WriteHeader(http.StatusNoContent)
		case "/other":
			fmt.Fprint(w, "<p>Another page.</p>")
		case "/back":
			fmt.Fprint(w, "<p>Another page.</p><script>setTimeout(() => history.back(), 100)</script>")
		}
	}))
	t.Cleanup(s.Close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	down := "http://" + l.Addr().String() + "/"
	href := func(where string) string {
		text, _ := json.Marshal(where)
		return "location.href = " + string(text)
	}
	for name, test := range map[string]struct {
		script string
		code   failure.Code
		text   string // that the failure or the page has
	}{
		"a host that is down":                  {href(down), failure.Network, "127.0.0.1 could not be opened"},
		"a port no browser asks":               {href("http://127.0.0.1:6000/"), failure.Network, "127.0.0.1 could not be opened"},
		"a redirect to one that is down":       {href("/redirects?to=" + down), failure.Network, "127.0.0.1 could not be opened"},
		"a private address":                    {href("http://10.0.0.1/"), failure.AddressNotAllowed, "10.0.0.1"},
		"a private address over TLS":           {href("https://10.0.0.1/"), failure.AddressNotAllowed, "10.0.0.1"},
		"a name of this machine":               {href(strings.Replace(down, "127.0.0.1", "localhost", 1)), failure.AddressNotAllowed, "localhost"},
		"a redirect to a private address":      {href("/redirects?to=http://10.0.0.1/"), failure.AddressNotAllowed, "10.0.0.1"},
		"an answer that fails without a page":  {href("/fails"), failure.HTTPError, "500"},
		"a refusal":                            {href("/denied"), failure.Refused, "403"},
		"a page that is cut short":             {href("/cut"), failure.Network, "127.0.0.1 could not be opened"},
		"an empty tab":                         {href("about:blank"), failure.Browser, "about:blank"},
		"what it made up itself":               {`location.href = URL.createObjectURL(new Blob(["<p>made up"], {type: "text/html"}))`, failure.Browser, "blob:"},
		"another page":                         {href("/other"), "", "Another page."},
		"there and back":                       {`if (!sessionStorage.gone) { sessionStorage.gone = true; location.href = "/back" }`, "", "Its own text."},
		"a download":                           {href("/file"), "", "Its own text."},
		"an answer that holds nothing":         {href("/nothing"), "", "Its own text."},
		"a mail":                               {href("mailto:someone@example.com"), "", "Its own text."},
		"a file":                               {href("file:///etc/hosts"), "", "Its own text."},
		"a place in it":                        {href("#there"), "", "And more."},
		"nowhere, and it is loaded no further": {"window.stop()", "", "Its own text."},
	} {
		for when, script := range map[string]string{
			"at once":        test.script,
			"a little later": "setTimeout(() => { " + test.script + " }, 300)",
		} {
			if back := name == "there and back"; when == "at once" && back || when != "at once" && !back && test.code == "" {
				continue // only a page that is loaded is one to go back to, and staying is easy for it
			}
			t.Run(name+" "+when, func(t *testing.T) {
				t.Parallel()
				done, err := b.Turn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer done()
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				got, err := b.Show(ctx, view(t, s.URL+"/?then="+url.QueryEscape("<script>"+script+"</script>"), scrape.Defaults()))
				switch {
				case err == nil && (test.code != "" || !strings.Contains(string(got.Body), test.text)):
					t.Errorf("read %s: %.200s; want %s %q", got.URL, got.Body, test.code, test.text)
				case err != nil && (!failure.Is(err, test.code) || !strings.Contains(err.Error(), test.text)):
					t.Errorf("%v; want %s %q", err, test.code, test.text)
				}
			})
		}
	}
}

// A renderer that is killed, as one is that takes more memory than there is, tells nothing
// any more, and neither does a browser. The page has failed then, and not in a minute.
func TestAPageThatIsKilled(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	for name, kill := range map[string]func(tab context.Context) error{
		"alone": func(tab context.Context) error {
			_, err := chromedp.Call(tab, devpage.Crash, cdp.Empty{})
			return err
		},
		"with its browser": func(tab context.Context) error {
			_, err := chromedp.CallBrowser(tab, devbrowser.Crash, cdp.Empty{})
			return err
		},
	} {
		b := local(t, &address.Guard{Private: true})
		o := scrape.Defaults()
		o.WaitFor = "#never"
		v := view(t, s.URL+"/tall", o)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		ended := make(chan error, 1)
		go func() { _, err := b.Show(ctx, v); ended <- err }()
		for killed := false; !killed && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
			b.mu.Lock()
			root := b.ctx
			b.mu.Unlock()
			if root == nil {
				continue
			}
			tabs, _ := chromedp.Targets(root)
			for _, at := range tabs {
				if at.URL == v.URL.String() {
					tab, _ := chromedp.NewContext(root, chromedp.WithTargetID(at.TargetID))
					go kill(tab) // it is answered by nobody
					killed = true
				}
			}
		}
		began := time.Now()
		if err := <-ended; !failure.Is(err, failure.Browser) || time.Since(began) > 5*time.Second {
			t.Errorf("%s: %v after %v, want browser at once", name, err, time.Since(began))
		}
		// The next page is shown.
		if _, err := b.Show(t.Context(), view(t, s.URL+"/tall", scrape.Defaults())); err != nil {
			t.Errorf("after one that was killed %s: %v", name, err)
		}
	}
}
