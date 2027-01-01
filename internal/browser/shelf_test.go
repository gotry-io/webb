package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

// A script is kept for as long as its site says, and only where that says so.
func TestWhatMayBeKept(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	const asks = 0 // it is kept, and its site is asked each time
	for _, c := range []struct {
		name    string
		headers string
		until   time.Duration // -1 when it is not to be kept
	}{
		{"for good", "Cache-Control: public, max-age=31536000", trusted},
		{"for good, by another name", "Cache-Control: max-age=86400, immutable", 24 * time.Hour},
		{"for good, by a date", "Expires: Fri, 31 Dec 2027 12:00:00 GMT\nDate: Thu, 31 Dec 2026 12:00:00 GMT", trusted},
		{"for longer than can be counted", "Cache-Control: max-age=99999999999999", trusted},
		{"for good, by a server on the way that has had it for a week", "Cache-Control: max-age=2592000\nAge: 604800", trusted},
		{"for a time that is almost over", "Cache-Control: max-age=31536000, immutable\nAge: 31532400", time.Hour},
		{"for a time that is over", "Cache-Control: max-age=31536000, immutable\nAge: 31536000", -1},
		{"for an hour, with a tag", "Cache-Control: max-age=3600\nETag: \"1\"", asks},
		{"for an hour, without one", "Cache-Control: max-age=3600", -1},
		{"with a date of its last change", "Last-Modified: Thu, 31 Dec 2026 12:00:00 GMT", asks},
		{"to be asked about", "Cache-Control: no-cache, max-age=31536000\nETag: \"1\"", asks},
		{"to be asked about, without a tag", "Cache-Control: no-cache, max-age=31536000", -1},
		{"not to be kept", "Cache-Control: no-store, max-age=31536000\nETag: \"1\"", -1},
		{"for one reader", "Cache-Control: private, max-age=31536000\nETag: \"1\"", -1},
		{"nothing said", "", -1},
		{"what makes no sense", "Cache-Control: max-age=soon\nExpires: 0", -1},
		{"by the encoding and the site that asks", "Cache-Control: max-age=31536000\nVary: accept-encoding, Origin", trusted},
		{"by who is logged in", "Cache-Control: max-age=31536000\nVary: Accept-Encoding\nVary: Cookie", -1},
		{"by anything", "Cache-Control: max-age=31536000\nVary: *", -1},
		{"a page in its place", "Cache-Control: max-age=31536000\nContent-Type: text/html", -1},
	} {
		h := textproto.MIMEHeader{}
		for line := range strings.Lines(c.headers) {
			name, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			h.Add(name, value)
		}
		if h.Get("Content-Type") == "" {
			h.Set("Content-Type", "application/javascript")
		}
		until := time.Duration(-1)
		if k := permits(h, now); k != nil && k.Until.IsZero() {
			until = asks
		} else if k != nil {
			until = k.Until.Sub(now)
		}
		if until != c.until {
			t.Errorf("%s: used for %v, want %v", c.name, until, c.until)
		}
	}
}

func TestShelf(t *testing.T) {
	at, directory := clock.NewFake(time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)), filepath.Join(t.TempDir(), "scripts")
	s := newShelf(directory, at)
	has := func(s *shelf, name string) string {
		t.Helper()
		k := s.find(name)
		if k == nil {
			return ""
		}
		body, err := s.body(k)
		if err != nil {
			return "damaged"
		}
		return string(body)
	}
	if got := has(s, s.name("a")); got != "" {
		t.Errorf("an empty one has %q", got)
	}
	s.keep(s.name("a"), &kept{Tag: `"1"`}, []byte("one"))
	s.keep(s.name("a"), &kept{Tag: `"2"`}, []byte("two"))
	if k := s.find(s.name("a")); k == nil || k.Tag != `"2"` || has(s, s.name("a")) != "two" {
		t.Errorf("the newer one is not there: %+v", k)
	}
	if s.name("a", "b") == s.name("ab") || s.name("a", "b") == s.name(`a","b`) {
		t.Error("what was asked for in two ways has one name")
	}

	t.Run("another webb finds it", func(t *testing.T) {
		if got := has(newShelf(directory, at), s.name("a")); got != "two" {
			t.Errorf("it has %q", got)
		}
	})
	t.Run("only its user reads it", func(t *testing.T) {
		for _, path := range []string{directory, filepath.Join(directory, s.name("a"))} {
			if f, err := os.Stat(path); err != nil || f.Mode().Perm()&0o077 != 0 {
				t.Errorf("%v, %v", f.Mode(), err)
			}
		}
	})
	t.Run("a damaged file is known", func(t *testing.T) {
		path := filepath.Join(directory, s.name("a"))
		text, _ := os.ReadFile(path)
		text[len(text)-1]++
		if err := os.WriteFile(path, text, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := has(s, s.name("a")); got != "damaged" {
			t.Errorf("it has %q", got)
		}
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := has(s, s.name("a")); got != "" {
			t.Errorf("it has %q", got)
		}
	})
	t.Run("what was not used for the longest time makes room", func(t *testing.T) {
		s := newShelf(t.TempDir(), at)
		s.most = 10 << 10
		random, body := rand.New(rand.NewPCG(1, 2)), make([]byte, 1<<10)
		for i := range 30 {
			for j := range body {
				body[j] = byte(random.Uint32())
			}
			at.Advance(time.Minute)
			s.keep(s.name(fmt.Sprint(i)), &kept{}, body)
			if s.find(s.name("0")) == nil {
				t.Fatalf("the one in use is gone after %d others", i)
			}
		}
		var size int64
		files, _ := os.ReadDir(s.directory)
		for _, f := range files {
			if info, err := f.Info(); err == nil {
				size += info.Size()
			}
		}
		if size > s.most || size != s.size || s.find(s.name("29")) == nil || s.find(s.name("1")) != nil {
			t.Errorf("%d files with %d bytes, %d by its own count", len(files), size, s.size)
		}
	})
}

// scripts is a site whose page says what its scripts said, and that counts how it is asked.
type scripts struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
	says  map[string]string // what each script says
	how   map[string]string // and its headers
}

func newScripts(t *testing.T, page func(other string) string) *scripts {
	s := &scripts{says: map[string]string{}, how: map[string]string{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		says, ok := s.says[r.URL.Path]
		if !ok {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if r.URL.Path == "/" {
				fmt.Fprintf(w, `<p id="root"></p><script>const say = text => root.append(text + ".")</script>%s`, page(strings.Replace(s.URL, "127.0.0.1", "localhost", 1)))
			}
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		for line := range strings.Lines(s.how[r.URL.Path]) {
			name, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			w.Header().Add(name, value)
		}
		how := ""
		if tag := r.Header.Get("If-None-Match"); tag != "" {
			if how = "?"; tag == w.Header().Get("ETag") {
				w.WriteHeader(http.StatusNotModified)
			}
		}
		s.asked = append(s.asked, r.URL.Path+how)
		if how == "" || r.Header.Get("If-None-Match") != w.Header().Get("ETag") {
			fmt.Fprint(w, says)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// since are the scripts that the site was asked for since the last time, in alphabetical order.
// One that it was asked whether it is the same has a question mark.
func (s *scripts) since() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := s.asked
	s.asked = nil
	slices.Sort(asked)
	return strings.Join(asked, " ")
}

func (s *scripts) set(path, says, how string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.says[path], s.how[path] = says, how
}

const good, asks = "Cache-Control: max-age=31536000", "Cache-Control: max-age=60\nETag: "

// A page is given the scripts of the one before as far as their site allows, and shows the same.
func TestScriptsAreKept(t *testing.T) {
	t.Parallel()
	integrity := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	}
	marked := "\uFEFFsay('marked')"
	s := newScripts(t, func(other string) string {
		return `<script src="/good.js"></script><script src="/asks.js"></script><script src="/never.js"></script><script src="/cookie.js"></script>
			<script src="/marked.js" integrity="` + integrity(marked) + `"></script><script src="/words.js" integrity="` + integrity("say('Wörter 中文')") + `"></script>
			<script src="` + other + `/other.js"></script><script src="` + other + `/shared.js" crossorigin></script>
			<script type="module" src="` + other + `/module.js"></script><script type="module" src="` + other + `/asks/module.js"></script>
			<script type="module">await import("` + other + `/both.js"); const again = document.createElement("script"); again.src = "` + other + `/both.js"; document.body.append(again);
				await new Promise(loaded => again.onload = loaded);
				for (const at of ["/data.js", "/data"]) await fetch("` + other + `" + at).then(r => r.text()).then(text => new Function("say", text)(say))</script>`
	})
	for path, c := range map[string][2]string{
		"/good.js": {"good", good}, "/asks.js": {"asks", asks + `"1"`}, "/never.js": {"never", "Cache-Control: no-store"},
		"/cookie.js": {"cookie", good + "\nSet-Cookie: a=1"}, "/words.js": {"Wörter 中文", good}, "/other.js": {"other", good + "\nVary: Origin"},
		"/shared.js": {"shared", good + "\nVary: Origin"}, "/module.js": {"module", good}, "/both.js": {"both", good + "\nVary: Origin"}, "/data.js": {"script as data", good}, "/data": {"data", good}, "/asks/module.js": {"asks module", asks + `"1"`},
	} {
		s.set(path, "say('"+c[0]+"')", c[1])
	}
	s.set("/marked.js", marked, good)
	all := []string{"good", "asks", "never", "cookie", "marked", "Wörter 中文", "other", "shared", "module", "asks module", "both", "both", "script as data", "data"}

	path, client := installed(t), fetch.New(fetch.Options{Version: "1.0", Guard: &address.Guard{Private: true}, Spacing: time.Millisecond})
	b := New(Options{Path: path, NoSandbox: os.Getenv("CI") != "", Client: client, Shelf: filepath.Join(t.TempDir(), "scripts")})
	t.Cleanup(b.Close)
	shown := func(t *testing.T, o scrape.Options, want []string) *scrape.Rendering {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		got, err := b.Show(ctx, view(t, s.URL+"/", o))
		if err != nil {
			t.Fatal(err)
		}
		if text := `<p id="root">` + strings.Join(want, ".") + ".</p>"; !bytes.Contains(got.Body, []byte(text)) {
			t.Fatalf("the page does not show %s, and is %s", text, got.Body)
		}
		return got
	}
	const whole = "/asks.js /asks/module.js /both.js /both.js /cookie.js /data /data.js /good.js /marked.js /module.js /never.js /other.js /shared.js /words.js"

	shown(t, scrape.Defaults(), all)
	if got := s.since(); got != whole {
		t.Fatalf("the first page asked for %s", got)
	}
	// They are put on the shelf beside the page's end.
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if files, _ := filepath.Glob(filepath.Join(b.shelf.directory, "[0-9a-f]*")); len(files) == 10 {
			break
		}
	}
	got := shown(t, scrape.Defaults(), all)
	if got := s.since(); got != "/asks.js? /asks/module.js? /cookie.js /data /marked.js /never.js" {
		t.Errorf("the next one asked for %s", got)
	}

	t.Run("one that changed is shown", func(t *testing.T) {
		s.set("/asks.js", "say('changed')", asks+`"2"`)
		now := slices.Clone(all)
		now[1] = "changed"
		shown(t, scrape.Defaults(), now)
		if got := s.since(); !strings.HasPrefix(got, "/asks.js? /asks/module.js? ") {
			t.Errorf("it asked for %s", got)
		}
		s.set("/asks.js", "say('asks')", asks+`"3"`)
		shown(t, scrape.Defaults(), all)
		s.since()
	})
	t.Run("one that is the same still, in an answer with a cookie", func(t *testing.T) {
		s.set("/asks.js", "say('asks')", asks+`"3"`+"\nSet-Cookie: visit=1")
		shown(t, scrape.Defaults(), all)
		if got := s.since(); !strings.HasPrefix(got, "/asks.js? ") {
			t.Errorf("it asked for %s", got)
		}
		s.set("/asks.js", "say('asks')", asks+`"3"`)
	})
	t.Run("a reading that is to have all anew", func(t *testing.T) {
		o := scrape.Defaults()
		o.Anew = true
		shown(t, o, all)
		if got := s.since(); got != whole {
			t.Errorf("it asked for %s", got)
		}
	})
	t.Run("after a page that did not hold what was asked for", func(t *testing.T) {
		got.Forget()
		shown(t, scrape.Defaults(), all)
		if got := s.since(); got != whole {
			t.Errorf("the next one asked for %s", got)
		}
	})
	t.Run("the user's headers go with each request", func(t *testing.T) {
		o := scrape.Defaults()
		o.Headers = map[string]string{"X-Mine": "1"}
		shown(t, o, all)
		if got := s.since(); !strings.Contains(got, "/good.js") || strings.Contains(got, "/asks.js?") || strings.Contains(got, "/other.js") {
			t.Errorf("it asked for %s", got)
		}
	})
	for name, o := range map[string]func(*scrape.Options){
		"in another language": func(o *scrape.Options) { o.Languages = []string{"de"} },
		"on a phone":          func(o *scrape.Options) { o.Mobile = true },
		"without a look at certificates": func(o *scrape.Options) {
			o.Insecure = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			options := scrape.Defaults()
			o(&options)
			shown(t, options, all)
			if got := s.since(); got != whole {
				t.Errorf("it asked for %s", got)
			}
		})
	}
}

// What is seen with a login is its user's.
func TestNothingIsKeptOfAPageWithALogin(t *testing.T) {
	p := &page{shelf: newShelf(t.TempDir(), clock.System{}), View: scrape.View{Options: &scrape.Options{}}}
	if !p.shelves() {
		t.Error("nothing is kept of a page without one")
	}
	if p.Session = visit(t, `"app.example.test"`); p.shelves() {
		t.Error("something is")
	}
}

// A site that answers nothing when it is asked whether a script is still the same has not said
// that it is.
func TestAKeptScriptIsNotUsedWithoutAWord(t *testing.T) {
	t.Parallel()
	s := newScripts(t, func(string) string { return `<script src="/asks.js"></script>` })
	s.set("/asks.js", "say('asks')", asks+`"1"`)
	b := New(Options{Path: installed(t), NoSandbox: os.Getenv("CI") != "", Client: fetch.New(fetch.Options{Version: "1.0", Guard: &address.Guard{Private: true}, Spacing: time.Millisecond}), Shelf: t.TempDir()})
	t.Cleanup(b.Close)
	show := func() *scrape.Rendering {
		t.Helper()
		got, err := b.Show(t.Context(), view(t, s.URL+"/", scrape.Defaults()))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := show(); !strings.Contains(string(got.Body), ">asks.</p>") {
		t.Fatalf("the page is %s", got.Body)
	}
	was := s.Config.Handler
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asks.js" {
			panic(http.ErrAbortHandler)
		}
		was.ServeHTTP(w, r)
	})
	if got := show(); strings.Contains(string(got.Body), "asks.</p>") || len(got.Lack.Lost) != 1 {
		t.Errorf("the page lacks %v, and is %s", got.Lack, got.Body)
	}
}
