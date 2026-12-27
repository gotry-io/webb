package session

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

var now = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

type still struct{ clock.System }

func (still) Now() time.Time                             { return now }
func (still) Sleep(context.Context, time.Duration) error { return nil }

func at(t *testing.T, text string) *url.URL {
	t.Helper()
	u, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func held(t *testing.T, text string) *State {
	t.Helper()
	s, err := Read([]byte(text), now)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const work = `{
	"hosts": ["https://app.example.com", "http://nas.local:8080"],
	"cookies": [
		{"name": "sid", "value": "s1", "domain": ".example.com", "path": "/", "expires": -1, "httpOnly": true, "secure": true, "sameSite": "Lax"},
		{"name": "own", "value": "o1", "domain": "app.example.com", "path": "/reports", "expires": 1893456000.5, "httpOnly": false, "secure": false},
		{"name": "nas", "value": "n1", "domain": "nas.local", "path": "/", "expires": 0, "httpOnly": false, "secure": false},
		{"name": "old", "value": "x", "domain": "app.example.com", "path": "/", "expires": 5, "httpOnly": false, "secure": false},
		{"name": "ads", "value": "x", "domain": ".ads.example", "path": "/", "expires": -1, "httpOnly": false, "secure": false}
	],
	"origins": [
		{"origin": "https://app.example.com", "localStorage": [{"name": "token", "value": "t1"}, {"name": "theme", "value": "dark"}]},
		{"origin": "https://ads.example", "localStorage": [{"name": "id", "value": "x"}]}
	]
}`

func TestItIsForItsHostsOnly(t *testing.T) {
	s := held(t, work)
	if len(s.Cookies) != 3 || s.Entries() != 2 {
		t.Errorf("kept %d cookies and %d entries: %+v", len(s.Cookies), s.Entries(), s)
	}
	v := s.Visit("work", 0, still{})
	for text, want := range map[string]string{
		"https://app.example.com":              "sid=s1",
		"https://app.example.com/reports":      "own=o1; sid=s1",
		"https://app.example.com/reports/2026": "own=o1; sid=s1",
		"https://app.example.com/reportsX":     "sid=s1",
		"http://nas.local:8080/":               "nas=n1",
	} {
		if u := at(t, text); !v.For(u) || v.Bars(u) || v.Cookie(u) != want {
			t.Errorf("%s: for %t, barred %t, sends %q, want %q", text, v.For(u), v.Bars(u), v.Cookie(u), want)
		}
	}
	for text, barred := range map[string]bool{
		"http://app.example.com/": true, "https://app.example.com:8443/": true, "https://api.example.com/": true, "https://example.com/": true,
		"http://nas.local/": true, "http://nas.local:9000/": true,
		"https://example.org/": false, "https://app.example.com.evil.test/": false, "https://notexample.com/": false,
	} {
		if u := at(t, text); v.For(u) || v.Bars(u) != barred {
			t.Errorf("%s: for %t, barred %t, want %t", text, v.For(u), v.Bars(u), barred)
		}
	}
	if !v.Stores(at(t, "https://app.example.com/a")) || v.Stores(at(t, "http://nas.local:8080/")) {
		t.Error("local storage is not told by host")
	}
}

func TestAnAnswerRenewsIt(t *testing.T) {
	v := held(t, work).Visit("work", 0, still{})
	v.Answered(at(t, "https://app.example.com/a/b"), http.Header{"Set-Cookie": {
		`sid=s2; Domain=example.com; Path=/; HttpOnly; Secure; Max-Age=60`,
		`own=; Path=/reports; Expires=Thu, 01 Jan 1970 00:00:00 GMT`,
		`json={"a":"b,c"}; path=/`,
		`below=1`,
		`foreign=1; Domain=example.org`,
		`all=1; Domain=com`,
		`never=there; Max-Age=0`,
		`nonsense`,
	}})
	if got, want := v.Cookie(at(t, "https://app.example.com/a/b")), `below=1; json={"a":"b,c"}; sid=s2`; got != want {
		t.Errorf("sends %q, want %q", got, want)
	}
	if got, want := v.Cookie(at(t, "https://app.example.com/reports")), `json={"a":"b,c"}; sid=s2`; got != want {
		t.Errorf("sends %q, want %q", got, want)
	}
	v.Store("https://app.example.com", map[string]string{"token": "t2", "new": "1"})
	// Meanwhile another page renewed something else.
	s := held(t, strings.ReplaceAll(strings.ReplaceAll(work, `"n1"`, `"n2"`), `{"name": "theme"`, `{"name": "seen", "value": "1"}, {"name": "theme"`))
	if err := s.Change(v.Changes(), now); err != nil {
		t.Fatal(err)
	}
	text, err := s.Write()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"hosts":["https://app.example.com","http://nas.local:8080"],"cookies":[` +
		`{"name":"nas","value":"n2","domain":"nas.local","path":"/","expires":0,"httpOnly":false,"secure":false},` +
		`{"name":"below","value":"1","domain":"app.example.com","path":"/a","expires":-1,"httpOnly":false,"secure":false},` +
		`{"name":"json","value":"{\"a\":\"b,c\"}","domain":"app.example.com","path":"/","expires":-1,"httpOnly":false,"secure":false},` +
		`{"name":"sid","value":"s2","domain":".example.com","path":"/","expires":1796112060,"httpOnly":true,"secure":true}],` +
		`"origins":[{"origin":"https://app.example.com","localStorage":[{"name":"new","value":"1"},{"name":"seen","value":"1"},{"name":"token","value":"t2"}]}]}`
	if string(text) != want {
		t.Errorf("kept\n%s\nwant\n%s", text, want)
	}
}

func TestWhatABrowserDid(t *testing.T) {
	v := held(t, work).Visit("work", 0, still{})
	before := v.Cookies()
	for i := range before {
		if before[i].Name == "own" {
			before[i].Expires = 1800000000 // the browser keeps it for less long
		}
	}
	v.Browsed(before, before)
	if !v.Changes().None() {
		t.Errorf("nothing was changed, and is told as %+v", v.Changes())
	}
	var after []Cookie
	for _, c := range before {
		switch c.Name {
		case "sid":
			c.Value = "s2"
			after = append(after, c)
		case "nas":
			after = append(after, c)
		}
	}
	after = append(after, Cookie{Name: "id", Value: "1", Domain: ".ads.example", Path: "/", Expires: -1})
	v.Browsed(before, after)
	if got := v.Cookie(at(t, "https://app.example.com/reports")); got != "sid=s2" {
		t.Errorf("sends %q", got)
	}
	if n := len(v.Changes().cookies); n != 2 {
		t.Errorf("%d changes, want the one renewed and the one cleared", n)
	}
}

func TestImport(t *testing.T) {
	netscape := "# Netscape HTTP Cookie File\r\n\r\n" +
		"#HttpOnly_.example.com\tTRUE\t/\tTRUE\t1893456000\tsid\ts1\r\n" +
		"app.example.com\tFALSE\t/\tFALSE\t0\tempty\r\n" +
		".bank.example\tTRUE\t/\tTRUE\t0\tsecret\tmoney;\r\n"
	playwright := `{"cookies": [
		{"name": "sid", "value": "s1", "domain": ".example.com", "path": "/", "expires": 1893456000, "httpOnly": true, "secure": true, "sameSite": "Lax", "_crHasCrossSiteAncestor": false},
		{"name": "framed", "value": "x", "domain": "app.example.com", "path": "/", "expires": -1, "httpOnly": true, "secure": true, "sameSite": "None", "partitionKey": "https://example.org"},
		{"name": "secret", "value": "money;", "domain": ".bank.example", "path": "/", "expires": -1, "httpOnly": true, "secure": true, "sameSite": "Lax"}
	], "origins": [{"origin": "https://app.example.com", "localStorage": [{"name": "token", "value": "t1"}], "indexedDB": []}]}`
	for name, c := range map[string]struct {
		text, sends string
		entries     int
	}{"cookies.txt": {netscape, "empty=; sid=s1", 0}, "a storage state": {playwright, "sid=s1", 1}} {
		s, err := Import([]byte(c.text), []string{"app.example.com"}, now)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := s.Visit("", 0, still{}).Cookie(at(t, "https://app.example.com/")); got != c.sends || s.Entries() != c.entries {
			t.Errorf("%s: sends %q with %d entries", name, got, s.Entries())
		}
		if text, _ := s.Write(); strings.Contains(string(text), "money") {
			t.Errorf("%s: another site's cookie was kept: %s", name, text)
		}
	}
	for _, text := range []string{"", "a b c", ".example.com\tTRUE\t/\tTRUE\tsoon\tsid\tsecret", `{"cookies": "secret"}`, `{"cookies": [{"name": "secret", "domain": "."}]}`} {
		if _, err := Import([]byte(text), []string{"app.example.com"}, now); !failure.Is(err, failure.InvalidRequest) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestWhatIsNoSession(t *testing.T) {
	cookie := func(members string) string {
		return `{"hosts": ["app.example.com"], "cookies": [{"name": "secret", "value": "secret", "domain": "app.example.com"` + members + `}]}`
	}
	held(t, cookie(""))
	for text, says := range map[string]string{
		`{"cookies": []}`: "hosts: ", `{"hosts": ["https://app.example.com/secret"]}`: "hosts.0: ", `{"hosts": ["ftp://app.example.com"]}`: "hosts.0: ",
		`{"hosts": ["app.example.com"]}`: "holds nothing for https://app.example.com",
		cookie(`, "expires": 5`):         "holds nothing",
		cookie(`, "partitionKey": "x"`):  `no option "cookies.0.partitionKey"`,
		cookie(`, "path": "secret"`):     "cookies.0.path: ",
		cookie(`, "sameSite": "secret"`): "cookies.0.sameSite: ",
		`{"hosts": ["app.example.com"], "cookies": [{"name": "a", "value": "secret\n", "domain": "app.example.com"}]}`: "cookies.0: ",
		`{"hosts": ["app.example.com"], "cookies": [{"name": "a", "value": "secret", "domain": ""}]}`:                  "cookies.0.domain: ",
		`{"hosts": ["app.example.com"], "origins": [{"origin": "ftp://secret", "localStorage": []}]}`:                  "origins.0.origin: ",
	} {
		_, err := Read([]byte(text), now)
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v, want %q", text, err, says)
		}
	}
	s := held(t, work)
	s.Cookies[0].Value = strings.Repeat("a", MaxSize)
	if _, err := s.Write(); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("a session of over 4 MB: %v", err)
	}
}

func TestWhenItEnds(t *testing.T) {
	s := held(t, work)
	if !s.Ends().IsZero() {
		t.Errorf("local storage ends at %s", s.Ends())
	}
	s.Origins = nil
	if !s.Ends().IsZero() {
		t.Errorf("a cookie without an end ends at %s", s.Ends())
	}
	s.Cookies = []Cookie{{Name: "a", Domain: "app.example.com", Path: "/", Expires: float64(now.Unix() + 60)}, {Name: "b", Domain: "app.example.com", Path: "/", Expires: float64(now.Unix() + 30)}}
	if want := now.Add(time.Minute); !s.Ends().Equal(want) {
		t.Errorf("ends at %s, want %s", s.Ends(), want)
	}
	v := s.Visit("", 0, still{})
	if v.Spent() {
		t.Error("it is spent before its end")
	}
	for i := range s.Cookies {
		s.Cookies[i].Expires = float64(now.Unix())
	}
	if v = s.Visit("", 0, still{}); !v.Spent() || v.Cookie(at(t, "https://app.example.com/")) != "" {
		t.Error("it is not spent at its end")
	}
}

func TestFiles(t *testing.T) {
	name := filepath.Join(t.TempDir(), "work.json")
	f := &Files{Clock: still{}}
	if _, err := f.OpenSession(t.Context(), name); !failure.Is(err, failure.Session) {
		t.Errorf("without a file: %v", err)
	}
	if err := os.WriteFile(name, []byte(`{"cookies": [{"name": "a", "value": "secret"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.OpenSession(t.Context(), name); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "webb session import") {
		t.Errorf("a storage state without hosts: %v", err)
	}
	if err := held(t, work).Save(name); err != nil {
		t.Fatal(err)
	}
	// Each page changes something of its own, and all of it is kept.
	var pages sync.WaitGroup
	for _, set := range []string{"a=1", "b=1", "c=1", "sid=s2; Domain=example.com; Secure"} {
		pages.Go(func() {
			v, err := f.OpenSession(t.Context(), name)
			if err != nil {
				t.Error(err)
				return
			}
			v.Answered(at(t, "https://app.example.com/"), http.Header{"Set-Cookie": {set}})
			if err := f.KeepSession(t.Context(), v); err != nil {
				t.Error(err)
			}
		})
	}
	pages.Wait()
	v, err := (&Files{Clock: still{}}).OpenSession(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.Cookie(at(t, "https://app.example.com/")), "a=1; b=1; c=1; sid=s2"; got != want {
		t.Errorf("the file sends %q, want %q", got, want)
	}
	if info, err := os.Stat(name); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the file can be read by others: %v, %v", info.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(name), ".webb*")); left != nil {
		t.Errorf("left behind: %v", left)
	}
}

func TestAddressesThatLogInAndOut(t *testing.T) {
	for route, want := range map[string]bool{
		"/login": true, "/en/sign-in/": true, "/users/sign_in": true, "/account/Login.aspx": true, "/logon": true, "/#/login": true, "/login/sso": true,
		"/": false, "/blog/inside": false, "/logins": false, "/catalog-in": false, "/signing": false, "/login-help": false,
	} {
		if LogsIn(route) != want {
			t.Errorf("%s logs in: want %t", route, want)
		}
	}
	for text, want := range map[string]bool{
		"/logout": true, "/user/sign-out": true, "/wp-login.php?action=logout&_wpnonce=1": true, "/index.php?title=Special:UserLogout": true, "/log_off": true, "/account/signout.do": true,
		"/": false, "/blog-outage": false, "/catalog/output": false, "/blog/out": false, "/design-signoffs": false,
	} {
		if LogsOut(at(t, "https://app.example.com"+text)) != want {
			t.Errorf("%s logs out: want %t", text, want)
		}
	}
}
