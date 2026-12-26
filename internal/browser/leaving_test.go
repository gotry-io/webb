package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/systeminfo"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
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

// waiting shows a page that waits for an element that never comes, and is what becomes of
// it, and what ends the wait.
func waiting(t *testing.T, b *Browser, raw string) (<-chan error, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	o := scrape.Defaults()
	o.WaitFor = "#never"
	ended := make(chan error, 1)
	go func() {
		_, err := b.Show(ctx, view(t, raw, o))
		ended <- err
	}()
	for ctx.Err() == nil {
		b.mu.Lock()
		root := b.ctx
		b.mu.Unlock()
		if root != nil {
			tabs, _ := chromedp.Targets(root)
			if slices.ContainsFunc(tabs, func(at *target.Info) bool { return at.URL == raw }) {
				return ended, cancel
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the page was never opened")
	return nil, nil
}

// A browser that is told to open a tab goes on with it when nobody waits for it any more.
// Each would stay for as long as the browser runs, with a process of its own.
func TestATabThatNobodyWaitsFor(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	if _, err := b.Show(t.Context(), view(t, s.URL+"/tall", scrape.Defaults())); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	root := b.ctx
	b.mu.Unlock()
	for within := range 60 {
		ctx, cancel := context.WithTimeout(t.Context(), time.Duration(2*within)*time.Millisecond)
		if _, err := b.Show(ctx, view(t, s.URL+"/unfinished", scrape.Defaults())); !failure.Is(err, failure.Timeout) {
			t.Errorf("a page that has %d ms: %v, want timeout", 2*within, err)
		}
		cancel()
	}
	tabs, err := chromedp.Targets(root)
	if err != nil {
		t.Fatal(err)
	}
	pages := slices.DeleteFunc(tabs, func(at *target.Info) bool { return at.Type != "page" })
	if len(pages) != 1 { // the browser's own first
		t.Errorf("%d pages are left in the browser, want 1", len(pages))
	}
}

// killed is set for a test's own program that is to be killed, to the page it shows.
const killed = "WEBB_TEST_KILLED"

// Whoever kills webb has not to look for its browser too, which would go on for good.
func TestABrowserEndsWithWebb(t *testing.T) {
	t.Parallel()
	if raw := os.Getenv(killed); raw != "" {
		b := local(t, &address.Guard{Private: true})
		waiting(t, b, raw)
		b.mu.Lock()
		defer b.mu.Unlock()
		fmt.Printf("\nbrowser %d\n", chromedp.FromContext(b.ctx).Browser.Process().Pid)
		select {}
	}
	installed(t)
	files, err := os.MkdirTemp("/tmp", "webb-") // for what nobody is left to remove
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(files)
	for range 3 {
		webb := exec.Command(os.Args[0], "-test.run=^TestABrowserEndsWithWebb$")
		webb.Env = append(os.Environ(), killed+"="+newSite(t).URL+"/app", "TMPDIR="+files)
		out, err := webb.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := webb.Start(); err != nil {
			t.Fatal(err)
		}
		pid := 0
		for lines := bufio.NewScanner(out); pid == 0 && lines.Scan(); {
			fmt.Sscanf(lines.Text(), "browser %d", &pid)
		}
		webb.Process.Kill()
		webb.Wait()
		if pid == 0 {
			t.Fatal("the page was not shown")
		}
		for began := time.Now(); syscall.Kill(pid, 0) == nil; time.Sleep(50 * time.Millisecond) {
			if time.Since(began) > 15*time.Second {
				syscall.Kill(pid, syscall.SIGKILL)
				t.Fatal("the browser goes on without webb")
			}
		}
	}
}

// signal sends the browser's processes of one kind a signal, by the names the browser has
// for them.
func signal(t *testing.T, b *Browser, kind string, what syscall.Signal) {
	t.Helper()
	b.mu.Lock()
	root := b.ctx
	b.mu.Unlock()
	info, err := chromedp.CallBrowser(root, systeminfo.GetProcessInfo, cdp.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range info.ProcessInfo {
		if p.Type == kind {
			if err := syscall.Kill(int(p.ID), what); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Whoever takes more memory than there is gets killed, and tells nothing any more. The page
// has failed then, and not in a minute.
func TestAPageThatIsKilled(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	for i, kind := range []string{"renderer", "renderer", "browser"} {
		b := local(t, &address.Guard{Private: true})
		ended, _ := waiting(t, b, s.URL+[]string{"/tall", "/unfinished", "/tall"}[i])
		began := time.Now()
		signal(t, b, kind, syscall.SIGKILL)
		if err := <-ended; !failure.Is(err, failure.Browser) || time.Since(began) > 10*time.Second {
			t.Errorf("without the %s: %v after %v, want browser at once", kind, err, time.Since(began))
		}
		if _, err := b.Show(t.Context(), view(t, s.URL+"/tall", scrape.Defaults())); err != nil {
			t.Errorf("the next page, after the %s was killed: %v", kind, err)
		}
	}
}

// A browser that hangs, or is a while about to end, keeps its connection and answers
// nothing. That is found out when a page's time is over, or it is given up, and the next one
// has another browser.
func TestABrowserThatAnswersNoMore(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	show := func(most time.Duration) error {
		ctx, cancel := context.WithTimeout(t.Context(), most)
		defer cancel()
		_, err := b.Show(ctx, view(t, s.URL+"/tall", scrape.Defaults()))
		return err
	}
	hang := func() *os.Process {
		t.Helper()
		b.mu.Lock()
		defer b.mu.Unlock()
		process := chromedp.FromContext(b.ctx).Browser.Process()
		if err := process.Signal(syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		return process
	}

	ended, cancel := waiting(t, b, s.URL+"/tall")
	hang()
	cancel()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("a page that was given up in a browser that hangs: %v", err)
	}
	if err := show(time.Minute); err != nil {
		t.Errorf("the page after it: %v", err)
	}
	hang()
	if err := show(2 * time.Second); !failure.Is(err, failure.Timeout) {
		t.Errorf("a page that a browser that hangs is to open: %v, want timeout", err)
	}
	if err := show(time.Minute); err != nil {
		t.Errorf("the page after that: %v", err)
	}
	hang()
	b.mu.Lock()
	root := b.ctx
	b.mu.Unlock()
	time.AfterFunc(time.Second, func() { b.heard.Add(1) })
	if b.check(root); root.Err() != nil {
		t.Error("a browser that is only slow, and still tells of another page, was stopped")
	}
	process := hang()
	time.AfterFunc(2*time.Second, func() { process.Kill() })
	if err := show(time.Minute); err != nil {
		t.Errorf("a page that a browser that is about to end is to open: %v", err)
	}
}

// A browser that takes a connection and never says a word has as long as its page, and no
// longer than one takes to start.
func TestABrowserThatNeverAnswers(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, scheme := range []string{"http://", "ws://"} {
		b := New(Options{URL: scheme + l.Addr().String(), Client: fetch.New(fetch.Options{Version: "1.0"})})
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		started := time.Now()
		_, err := b.Show(ctx, view(t, "https://example.com/", scrape.Defaults()))
		if f := failure.Of(err); f == nil || f.Code != failure.Timeout {
			t.Errorf("%s: %v, want it to be a timeout", scheme, err)
		}
		if took := time.Since(started); took > 5*time.Second {
			t.Errorf("%s: gave up after %v", scheme, took)
		}
		b.most = 100 * time.Millisecond
		if _, err := b.Show(t.Context(), view(t, "https://example.com/", scrape.Defaults())); !failure.Is(err, failure.Browser) || !strings.Contains(err.Error(), "did not start: it did not answer within 100ms") {
			t.Errorf("%s: %v for a page with all the time there is", scheme, err)
		}
	}
	// Nor does one that is asked to start hold up whoever has less time than its first page.
	b := New(Options{URL: "ws://" + l.Addr().String(), Client: fetch.New(fetch.Options{Version: "1.0"})})
	first, leave := context.WithTimeout(t.Context(), 5*time.Second)
	defer leave()
	began := make(chan struct{})
	go func() {
		defer close(began)
		b.Show(first, view(t, "https://example.com/", scrape.Defaults()))
	}()
	for b.mu.TryLock() {
		b.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := b.Show(ctx, view(t, "https://example.org/", scrape.Defaults())); !failure.Is(err, failure.Timeout) || first.Err() != nil {
		t.Errorf("a page beside the one that starts the browser: %v, and it waited for that one: %t", err, first.Err() != nil)
	}
	leave()
	<-began
}
