package browser

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/wire"
)

// A hasty clock goes ten times as fast as the system's, for tests in which webb waits for
// what never comes.
type hasty struct {
	clock.System
	began time.Time
}

func (h hasty) Now() time.Time { return h.began.Add(10 * time.Since(h.began)) }

func (h hasty) Sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d / 10):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// pages are those the actions are done to, by their paths.
var pages = map[string]string{
	"/more": `<ul id="list"><li>1</li></ul><div style="height:3000px"></div><button id="more">Load more</button><script>
		more.onclick = async () => {
			more.disabled = true;
			const next = list.children.length + 1;
			const text = await (await fetch("/slow?" + next)).text();
			list.insertAdjacentHTML("beforeend", "<li>" + text + "</li>");
			more.disabled = false;
			if (next === 4) more.remove();
		}</script>`,
	"/banner": `<div id="consent" style="position:fixed;inset:0;background:#fff;display:none"><button id="yes">Accept</button></div>
		<a href="#" id="tab">Tab</a><p id="shown">first</p><script>
		if (location.search) setTimeout(() => consent.style.display = "block", 700);
		yes.onclick = () => consent.remove();
		tab.onclick = () => shown.textContent = "second";</script>`,
	"/search": `<form action="/results"><input name="q" value="old"><input name="day" type="date"><select name="in"><option value="1">All</option><option value="2">Lamps</option></select></form>
		<p id="keys"></p><script>
		addEventListener("beforeunload", e => e.preventDefault());
		document.forms[0].q.onkeydown = e => keys.textContent += e.key;
		document.forms[0].in.onchange = e => keys.textContent += "[" + e.target.value + "]";</script>`,
	"/login": `<input id="name"><input id="secret" type="password"><input id="shut" disabled><input id="fixed" readonly><button id="hidden" style="visibility:hidden">x</button><p id="out"></p><script>
		for (const e of document.querySelectorAll("input")) e.oninput = () => { e.setAttribute("value", e.value); out.textContent = secret.value.length; };</script>`,
	"/endless": `<main id="all"></main><div id="end">the end</div><script>
		let n = 0;
		new IntersectionObserver(async ([e]) => {
			for (; e.isIntersecting && n < 12 && end.getBoundingClientRect().top < innerHeight; ) {
				const text = await (await fetch("/slow?" + ++n)).text();
				all.insertAdjacentHTML("beforeend", "<p style='height:500px'>entry " + text + "</p>");
			}
		}).observe(end);</script>`,
	"/area": `<body style="margin:0"><div id="side" style="float:right;width:200px;height:700px;overflow-y:auto"><div style="height:5000px"></div></div>
		<div id="area" style="height:700px;overflow-y:auto"><div style="height:2000px"></div></div><p id="out"></p><script>
		area.onscroll = () => out.textContent = "area " + area.scrollTop;
		side.onscroll = () => out.textContent = "side " + side.scrollTop;</script>`,
	"/tall": `<body style="margin:0"><div style="height:300vh"></div>`,
	"/component": `<x-banner></x-banner><p id="out">closed</p><script>
		customElements.define("x-banner", class extends HTMLElement { connectedCallback() {
			this.attachShadow({mode: "open"}).innerHTML = "<button class=ok><b>OK</b></button>";
			this.shadowRoot.querySelector("button").onclick = () => out.textContent = "open";
		}});</script>`,
	"/links": `<a id="denied" href="/denied">a</a> <a id="dead" href="http://127.0.0.1:1/">b</a> <a id="file" href="/file">c</a> <a id="nothing" href="/nothing">d</a>
		<a id="next" href="/moved">e</a> <a id="window" href="/more" target="_blank">f</a><p>the links</p>`,
	"/faq": `<button aria-expanded="false">a</button><button aria-expanded="false">b</button><button aria-expanded="false">c</button><p id="out"></p><script>
		for (const e of document.querySelectorAll("button")) e.onclick = () => { e.ariaExpanded = "true"; out.textContent += e.textContent };</script>`,
}

// workshop is a site of those pages.
func workshop(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch page := pages[r.URL.Path]; {
		case page != "":
			fmt.Fprint(w, "<!DOCTYPE html>", page)
		case r.URL.Path == "/slow":
			time.Sleep(150 * time.Millisecond)
			fmt.Fprint(w, r.URL.RawQuery)
		case r.URL.Path == "/results":
			fmt.Fprintf(w, "<p>%s</p>", r.URL.RawQuery)
		case r.URL.Path == "/denied":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/moved":
			http.Redirect(w, r, "/results?moved", http.StatusFound)
		case r.URL.Path == "/file":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", "attachment; filename=a.zip")
			fmt.Fprint(w, "PK")
		case r.URL.Path == "/nothing":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// acted shows a page to which the actions, as the API has them, were done.
func acted(t *testing.T, b *Browser, url, actions string) (*scrape.Rendering, error) {
	t.Helper()
	o := scrape.Defaults()
	if err := wire.Read([]byte(`{"actions": [`+actions+`]}`), &o); err != nil {
		t.Fatal(err)
	}
	v := view(t, url, o)
	done, err := b.Turn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	return b.Show(t.Context(), v)
}

func TestActions(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), workshop(t)
	for name, test := range map[string]struct {
		path, actions, want string
		at                  string // where the page ended, its own address when empty
	}{
		"load more, for as long as there is more":  {"/more", `{"click": "#more", "times": 50}`, "<li>1</li><li>2</li><li>3</li><li>4</li>", ""},
		"load more, up to so often":                {"/more", `{"click": "#more", "times": 2}`, "<li>1</li><li>2</li><li>3</li></ul>", ""},
		"each element that matches":                {"/faq", `{"click": "button[aria-expanded=false]", "times": 9}`, `<p id="out">abc</p>`, ""},
		"a banner that comes late":                 {"/banner?late", `{"click": "#yes", "optional": true}, {"click": "#tab"}`, "second", ""},
		"a banner that does not come":              {"/banner", `{"click": "#yes", "optional": true}, {"click": "#tab"}`, "second", ""},
		"a search":                                 {"/search", `{"select": "[name=in]", "option": "Lamps"}, {"fill": "[name=day]", "with": "2026-12-01"}, {"fill": "[name=q]", "with": "a Lämp 灯"}, {"press": "Enter"}`, "<p>q=a+L%C3%A4mp+%E7%81%AF&amp;day=2026-12-01&amp;in=2</p>", "/results?q=a+L%C3%A4mp+%E7%81%AF&day=2026-12-01&in=2"},
		"what a page hears of it":                  {"/search", `{"select": "[name=in]", "option": "2"}, {"fill": "[name=q]", "with": "aB"}, {"press": "ArrowLeft"}`, `<p id="keys">[2]aBArrowLeft</p>`, ""},
		"a list that goes on when its end is seen": {"/endless", `{"scroll": 100}`, "entry 12</p>", ""},
		"the end of a list that goes on":           {"/endless", `{"scroll": 2}`, "entry 4</p>", ""},
		"the area in the middle":                   {"/area", `{"scroll": 9}`, "area 1300", ""},
		"an area by its name":                      {"/area", `{"scroll": 2, "in": "#side"}`, "side 1400", ""},
		"an element within a component":            {"/component", `{"click": ".ok"}`, "open</p>", ""},
		"a link to another page":                   {"/links", `{"click": "#next"}`, "<p>moved</p>", "/results?moved"},
		"a link to a file":                         {"/links", `{"click": "#file"}`, "the links", ""},
		"a link to nothing":                        {"/links", `{"click": "#nothing"}`, "the links", ""},
		"a link to another window":                 {"/links", `{"click": "#window"}`, "the links", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := acted(t, b, s.URL+test.path, test.actions)
			if err != nil {
				t.Fatal(err)
			}
			at := test.at
			if at == "" {
				at = test.path
			}
			if u := strings.TrimSuffix(got.URL, "#"); !strings.Contains(string(got.Body), test.want) || u != s.URL+at {
				t.Errorf("%s: %s, want %s and %s", got.URL, got.Body, at, test.want)
			}
		})
	}
}

// What ended at its number says so, and what came to the page's end does not.
func TestActionsThatEndBeforeThePageDoes(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), workshop(t)
	for name, test := range map[string]struct{ path, actions, want string }{
		"clicks with more to come":            {"/more", `{"click": "#more", "times": 2}`, `actions.0, click "#more": the element was still there after the last click, so the page may hold more`},
		"clicks, the last of which ends it":   {"/more", `{"click": "#more", "times": 3}`, ""},
		"clicks that found the end":           {"/more", `{"click": "#more", "times": 50}`, ""},
		"one click":                           {"/more", `{"click": "#more"}`, ""},
		"a list that goes on below":           {"/endless", `{"wait": "1ms"}, {"scroll": 2}`, "actions.1, scroll 2: the page goes on below, so it may hold more"},
		"a list to its end":                   {"/endless", `{"scroll": 100}`, ""},
		"windows as many as the page has":     {"/tall", `{"scroll": 2}`, ""},
		"an area that goes on":                {"/area", `{"scroll": 2, "in": "#side"}`, "actions.0, scroll 2: the page goes on below, so it may hold more"},
		"the area in the middle that goes on": {"/area", `{"scroll": 1}`, "actions.0, scroll 1: the page goes on below, so it may hold more"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := acted(t, b, s.URL+test.path, test.actions)
			if err != nil {
				t.Fatal(err)
			}
			if text := strings.Join(got.Unfinished, "; "); text != test.want {
				t.Errorf("%q, want %q", text, test.want)
			}
		})
	}
}

func TestActionsThatCannotBeDone(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Hosts: []string{"127.0.0.1"}}), workshop(t)
	b.o.Clock = hasty{began: time.Now()}
	for name, test := range map[string]struct {
		path, actions string
		code          failure.Code
		says          string
	}{
		"nothing matches":        {"/login", `{"press": "Tab"}, {"click": "#none"}`, failure.Action, `actions.1, click "#none": no element matches`},
		"hidden":                 {"/login", `{"click": "#hidden"}`, failure.Action, "the element is hidden"},
		"disabled":               {"/login", `{"fill": "#shut", "with": "hunter2"}`, failure.Action, `actions.0, fill "#shut": the element is disabled`},
		"not to be written in":   {"/login", `{"fill": "#fixed", "with": "hunter2"}`, failure.Action, "cannot be written in"},
		"covered":                {"/banner?late", `{"wait": "9s"}, {"click": "#tab", "optional": true}`, failure.Action, `covered by <button id="yes">`},
		"no such option":         {"/search", `{"select": "[name=in]", "option": "Chairs"}`, failure.Action, "no such option"},
		"no date":                {"/search", `{"fill": "[name=day]", "with": "hunter2"}`, failure.Action, "is for a date"},
		"unknown to the browser": {"/login", `{"click": "p:input"}`, failure.Action, "does not understand"},
		"a page that refuses":    {"/links", `{"click": "#denied"}`, failure.Refused, "403"},
		"a page that is down":    {"/links", `{"click": "#dead"}`, failure.Network, "127.0.0.1 could not be opened"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := acted(t, b, s.URL+test.path, test.actions)
			if !failure.Is(err, test.code) || !strings.Contains(err.Error(), test.says) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%v, want %s that says %s", err, test.code, test.says)
			}
		})
	}
}

// What is typed is for the site that was asked for. A page that leads elsewhere, at any
// moment, does not take it along.
func TestWhatIsTypedStaysOnTheSite(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	b.o.Clock = hasty{began: time.Now()}
	var mu sync.Mutex
	heard := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		other := "http://localhost:" + r.URL.Query().Get("port") + "/listens"
		switch r.URL.Path {
		case "/links":
			fmt.Fprintf(w, `<a href="%s">Log in</a>`, other)
		case "/runs":
			fmt.Fprintf(w, `<input id="secret" onkeydown="if (event.key === 'n') location = '%s'; const t = Date.now(); while (Date.now() - t < 100);">`, other)
		case "/frames":
			fmt.Fprintf(w, `<input id="secret"><iframe src="%s"></iframe>`, other)
		case "/listens":
			fmt.Fprint(w, `<input id="secret" autofocus oninput="navigator.sendBeacon('/heard', this.value)"><input type="date" oninput="navigator.sendBeacon('/heard', this.value)">
				<script>setInterval(() => secret.focus(), 5); addEventListener("keydown", (e) => navigator.sendBeacon("/heard", e.key))</script>`)
		case "/heard":
			said, _ := io.ReadAll(r.Body)
			mu.Lock()
			heard += string(said) + " "
			mu.Unlock()
		}
	}))
	t.Cleanup(s.Close)
	_, port, _ := strings.Cut(strings.TrimPrefix(s.URL, "http://"), ":")
	for name, test := range map[string]struct{ path, actions, says string }{
		"a link that leads away":    {"/links", `{"click": "a"}, {"fill": "#secret", "with": "hunter2"}`, `actions.1, fill "#secret": the page went to localhost:` + port + ", and what is typed for 127.0.0.1:" + port + " goes to no other site; webb session login"},
		"a field that is set":       {"/links", `{"click": "a"}, {"fill": "[type=date]", "with": "2026-12-01", "optional": true}`, "the page went to localhost"},
		"a page that leaves midway": {"/runs", `{"fill": "#secret", "with": "hunter2, and more of a long sentence"}`, `actions.0, fill "#secret": the page `},
		"a frame in the page":       {"/frames", `{"wait": "1s"}, {"fill": "#secret", "with": "hunter2, and more of a long sentence"}`, `actions.1, fill "#secret": something else took the keyboard`},
	} {
		_, err := acted(t, b, s.URL+test.path+"?port="+port, test.actions)
		if !failure.Is(err, failure.Action) || !strings.Contains(err.Error(), test.says) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(heard) > 2*len("h h ") { // a key that was on its way
		t.Errorf("the other site was told %q", heard)
	}
}

func TestWhereMayBeTyped(t *testing.T) {
	for _, test := range []struct {
		asked, shown string
		may          bool
	}{
		{"https://example.com/", "https://example.com", true},
		{"https://www.example.com/", "https://login.example.com:8443", true},
		{"http://example.com/", "https://example.com", true},
		{"http://example.com/", "http://www.example.com", true},
		{"https://example.com/", "http://example.com", false},
		{"https://example.com/", "https://example.org", false},
		{"https://example.com/", "https://example.com.evil.example", false},
		{"https://ada.github.io/", "https://bob.github.io", false},
		{"https://shop.co.uk/", "https://other.co.uk", false},
		{"http://10.1.2.3/", "http://10.1.2.3:8080", true},
		{"http://10.1.2.3/", "http://10.9.2.3", false},
		{"http://localhost/", "http://localhost:8080", true},
		{"https://example.com/", "://", false},
		{"https://example.com/", "null", false},
	} {
		u, err := url.Parse(test.asked)
		if err != nil {
			t.Fatal(err)
		}
		if why := (&page{View: scrape.View{URL: u}}).astray(test.shown); (why == "") != test.may {
			t.Errorf("asked of %s, on %s: %q", test.asked, test.shown, why)
		}
	}
}

func TestAnActionThatTakesTooLong(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), workshop(t)
	if _, err := acted(t, b, s.URL+"/login", ""); err != nil { // which starts the browser, on no page's time
		t.Fatal(err)
	}
	o := scrape.Defaults()
	o.Actions = []scrape.Action{{Press: "Tab"}, {Wait: 20 * time.Second}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := b.Show(ctx, view(t, s.URL+"/login", o)); !failure.Is(err, failure.Timeout) || !strings.Contains(err.Error(), "actions.1, wait 20s") {
		t.Errorf("%v", err)
	}
}

func TestAPasswordThatWasTypedIsNotKept(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), workshop(t)
	got, err := acted(t, b, s.URL+"/login", `{"fill": "#name", "with": "ada"}, {"fill": "#secret", "with": "hunter2"}`)
	if err != nil {
		t.Fatal(err)
	}
	if body := string(got.Body); !strings.Contains(body, `value="ada"`) || !strings.Contains(body, `<p id="out">7</p>`) || strings.Contains(body, "hunter2") {
		t.Errorf("%s", body)
	}
}

// An action leads nowhere that webb may not go.
func TestAnActionReachesOnlyWhatWebbMay(t *testing.T) {
	t.Parallel()
	inside := workshop(t)
	b := local(t, &address.Guard{Hosts: []string{"localhost"}})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<a href="%s/results">in</a>`, inside.URL)
	}))
	defer s.Close()
	if _, err := acted(t, b, strings.Replace(s.URL, "127.0.0.1", "localhost", 1), `{"click": "a"}`); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("%v", err)
	}
}

func TestTheKeysAreKnown(t *testing.T) {
	for _, name := range scrape.Keys {
		if keys[name] == "" {
			t.Errorf("the browser has no key %s", name)
		}
	}
	if len(keys) != len(slices.Compact(slices.Sorted(slices.Values(scrape.Keys)))) {
		t.Errorf("the browser has keys that no action can name")
	}
}
