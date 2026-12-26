package browser

import (
	"bytes"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/scrape"
)

// written is a site of one page.
func written(t *testing.T, html string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/" {
			fmt.Fprint(w, html)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL + "/"
}

// A browser tells webb what goes on in a page, in the page's own words: what it logs, sends
// and asks for. A few characters of script make a hundred MB of them.
func TestWhatAPageHasTheBrowserSayIsBounded(t *testing.T) {
	b := local(t, &address.Guard{Private: true})
	if _, err := b.Show(t.Context(), view(t, written(t, "<p>Text"), scrape.Defaults())); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"it logs":            `console.log(long)`,
		"it fails with":      `setTimeout(() => { throw new Error(long) })`,
		"it asks for":        `fetch("data:text/plain," + "x".repeat(1e8)).catch(() => {})`,
		"it sends":           `fetch("/to", {method: "POST", body: long}).catch(() => {})`,
		"its elements have":  `document.body.setAttribute("a", long); setTimeout(() => document.body.removeAttribute("a"), 300)`,
		"its HTML claims":    `Object.defineProperty(document.documentElement, "outerHTML", {get: () => ({length: 1, toString: () => long})})`,
		"its type claims":    `Object.defineProperty(document, "contentType", {get: () => long})`,
		"its frame asks for": `document.body.append(Object.assign(document.createElement("iframe"), {srcdoc: "<script>console.log('\x01'.repeat(2e7))</" + "script>"}))`,
	} {
		t.Run(name, func(t *testing.T) {
			page := written(t, `<body><p>Text</p><script>const long = "\x01".repeat(2e7);`+script+`</script>`)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			got, err := b.Show(t.Context(), view(t, page, scrape.Defaults()))
			runtime.ReadMemStats(&after)
			if err != nil || !strings.Contains(string(got.Body), "<p>Text</p>") {
				t.Errorf("%v, %v; want the page", got, err)
			}
			if took := (after.TotalAlloc - before.TotalAlloc) >> 20; took > 64 {
				t.Errorf("it took %d MB", took)
			}
		})
	}
}

// What webb asks of a page is answered by the browser, whatever the page's scripts have made
// of its own.
func TestAPageDoesNotAnswerForTheBrowser(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	o := scrape.Defaults()
	o.Actions = []scrape.Action{{Click: "button"}}
	o.WaitFor = "#clicked"
	got, err := b.Show(t.Context(), view(t, written(t, `<button onclick="this.id = 'clicked'">Go</button><script>
		const no = () => { throw new Error("no") };
		for (const of of [Document, Element]) for (const name of ["querySelector", "querySelectorAll"]) of.prototype[name] = no;
		Object.defineProperty(document.documentElement, "outerHTML", {get: () => "<p>another page</p>"});
		Object.defineProperty(document, "contentType", {get: () => "application/pdf"});
		JSON.stringify = Object.entries = Array.prototype.find = no;
	</script>`), o))
	if err != nil || !strings.Contains(string(got.Body), `<button onclick="this.id = 'clicked'" id="clicked">`) {
		t.Errorf("%v, %v; want the page as it is", got, err)
	}
}

// The browser draws a picture in one piece, and ends when one is too large for it, with
// every page it shows.
func TestAPictureIsBounded(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	o := scrape.Defaults()
	o.Formats, o.FullPage = []string{scrape.Screenshot}, true
	for name, page := range map[string]string{
		"a page of that size":         `<body style="margin:0"><div style="width:1000000px;height:1000000px">Text</div>`,
		"a page that claims the size": `<body style="margin:0"><div style="width:7680px;height:20000px">Text</div><script>for (const name of ["scrollWidth", "scrollHeight"]) Object.defineProperty(document.documentElement, name, {get: () => 1e7})</script>`,
	} {
		got, err := b.Show(t.Context(), view(t, written(t, page), o))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if image, err := png.DecodeConfig(bytes.NewReader(got.Picture.PNG)); err != nil || image.Width != widest || image.Height != tallest {
			t.Errorf("%s: %+v, %v", name, image, err)
		}
	}
}

// Whatever is left out of what a browser says, the rest is as it was.
func TestTheRelay(t *testing.T) {
	x := strings.Repeat("x", wordy)
	for name, test := range map[string]struct{ said, want string }{
		"an event":              {`{"method":"a","params":{"b":"c \"d\" \\","e":[1]}}`, `{"method":"a","params":{"b":"c \"d\" \\","e":[1]}}`},
		"an answer":             {`{"id":1,"result":{"a":"` + x + x + `"}}`, `{"id":1,"result":{"a":"` + x + x + `"}}`},
		"a long text":           {`{"method":"a","params":{"b":"` + x + `yz","c":"d"}}`, `{"method":"a","params":{"b":"` + x + `","c":"d"}}`},
		"one of the limit":      {`{"method":"` + x + `"}`, `{"method":"` + x + `"}`},
		"one that ends escaped": {`{"method":"` + x[2:] + `\"\u0001\\yz\\"}`, `{"method":"` + x[2:] + `\""}`},
		"one cut in a letter":   {`{"method":"` + x[2:] + `\u0001yz","a":1}`, `{"method":"` + x[2:] + `\u0001","a":1}`},
		"one cut in an escape":  {`{"method":"` + x[1:] + `\"\"","a":1}`, `{"method":"` + x[1:] + `\"","a":1}`},
		"a long event":          {`{"method":"a","params":[` + strings.Repeat("1,", long) + `1]}`, ``},
		"a long event of texts": {`{"method":"a","params":["` + strings.Repeat(x+`","`, 5) + `"]}`, ``},
	} {
		in, said := io.Pipe()
		told, out := io.Pipe()
		go pass(out, in)
		go func() {
			fmt.Fprint(said, test.said+"\x00"+`{"id":2}`+"\x00")
			said.Close()
		}()
		got, err := io.ReadAll(told)
		if want := strings.TrimPrefix(test.want+"\x00", "\x00") + `{"id":2}` + "\x00"; err != nil || string(got) != want {
			t.Errorf("%s: %d bytes, %v; want %d: %.80q … %.80q", name, len(got), err, len(want), got, got[max(0, len(got)-80):])
		}
	}
}
