package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// served serves pages by their paths. OTHER in one is the address of another site.
func served(t *testing.T, all map[string]string) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, ok := all[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			page = "<p>No such page"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.ReplaceAll(page, "OTHER", strings.Replace("http://"+r.Host, "127.0.0.1", "localhost", 1)))
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// What stands in the frames of a page (docs/design/reading.md, Frames).
func TestFrames(t *testing.T) {
	t.Parallel()
	text := "<p>" + strings.Repeat("The page has a text of its own. ", 20)
	all := map[string]string{
		"/prices":  `<title>Prices</title><p>One costs 5 euros. <a href="more">More</a>`,
		"/scripts": `<body><script>setTimeout(() => document.body.innerHTML = "<p>From a script", 300)</script>`,
		"/deep":    `<p>A page. <iframe src="/prices"></iframe>`,
		"/hidden":  `<p>Within. <iframe src="OTHER/count" style="display:none"></iframe><iframe src="OTHER/map" title="A map"></iframe>`,
		"/moves":   `<script>location.replace("OTHER/count")</script>`,
		"/refuses": `<html style="background:red"><head><title>x</title></head><body>Request unsuccessful. Incapsula incident ID: 1</body></html>`,
	}
	for path, frames := range map[string]string{
		"/own":        `<iframe =odd a"b=c src="/prices" title="Prices"></iframe>`,
		"/built":      `<iframe src="/scripts"></iframe>`,
		"/nested":     `<iframe src="/deep"></iframe>`,
		"/around":     `<iframe src="/hidden"></iframe>`,
		"/late":       `<div style="height:9000px"></div><iframe loading="lazy" src="/prices"></iframe>`,
		"/written":    `<iframe srcdoc="<p>Written &amp;quot;here&amp;quot;. <script>document.body.append('And by a script.')</script>"></iframe>`,
		"/other":      `<iframe src="OTHER/prices" title="Prices"></iframe>`,
		"/sandboxed":  `<iframe sandbox src="/prices" title="Prices"></iframe>`,
		"/left":       `<iframe src="/moves" title="Moves"></iframe>`,
		"/gone":       `<iframe src="/nowhere" title="Gone"></iframe>`,
		"/challenged": `<iframe src="/refuses" title="Refused"></iframe>`,
		"/unseen": `<style>.no{display:none}.off{position:absolute;left:-9999px}</style><iframe class="no" src="OTHER/1"></iframe><iframe class="off" src="OTHER/2"></iframe>
			<iframe style="width:1px;height:1px" src="/prices"></iframe><div style="visibility:hidden"><iframe src="OTHER/3"></iframe></div>
			<div style="visibility:hidden;position:absolute;top:-10000px"><iframe src="OTHER/5" title="Challenge"></iframe></div><iframe style="opacity:0" src="OTHER/4"></iframe>`,
		"/tab": `<div style="display:none"><iframe src="/prices" title="Prices"></iframe><iframe src="OTHER/map" title="Map"></iframe></div>
			<div style="visibility:hidden"><iframe src="OTHER/later" title="Later"></iframe></div>`,
		"/over":   `<div style="position:fixed;inset:0"><iframe src="OTHER/consent" title="Your privacy" style="width:600px;height:400px"></iframe></div>`,
		"/ad":     `<iframe src="OTHER/ad" style="width:300px;height:250px;border:0"></iframe>`,
		"/script": `<iframe id="f" style="width:300px"></iframe><script>f.contentDocument.body.innerHTML = "Buy this"</script>`,
	} {
		all[path] = text + frames
	}
	all["/fixed"] = `<body style="position:fixed;overflow:auto">` + text + `<iframe src="/prices"></iframe>`
	all["/set"] = `<frameset cols="50%,50%"><frame src="/prices"><frame src="OTHER/map" title="Map"></frameset>`
	b, at := local(t, &address.Guard{Private: true}), served(t, all)
	other := strings.Replace(at, "127.0.0.1", "localhost", 1)
	prices := "One costs 5 euros. [More](" + at + "/more)"

	for path, want := range map[string]string{
		"/own":        prices,
		"/built":      "From a script",
		"/nested":     "A page.\n\n" + prices,
		"/around":     "Within.\n\n[A map](" + other + "/map)",
		"/late":       prices,
		"/written":    "Written \"here\".\n\nAnd by a script.",
		"/other":      "[Prices](" + other + "/prices)",
		"/sandboxed":  "[Prices](" + at + "/prices)",
		"/left":       "[Moves](" + at + "/moves)",
		"/gone":       "[Gone](" + at + "/nowhere)",
		"/challenged": "[Refused](" + at + "/refuses)",
		"/unseen":     "",
		"/tab":        prices + "\n\n[Map](" + other + "/map)\n\n[Later](" + other + "/later)",
		"/over":       "",
		"/ad":         "",
		"/script":     "",
		"/fixed":      prices,
		"/set":        prices + "\n\n[Map](" + other + "/map)",
	} {
		t.Run(path[1:], func(t *testing.T) {
			got, err := b.Show(t.Context(), view(t, at+path, scrape.Defaults()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(got.Body), "webb-") {
				t.Errorf("a mark is left in %s", got.Body)
			}
			c, err := content.Of(t.Context(), got.Body, got.Type, got.URL, content.Selection{}, false)
			if err != nil {
				t.Fatal(err)
			}
			_, rest, _ := strings.Cut(c.Markdown, "of its own. \n")
			if path == "/set" {
				rest = c.Markdown
			} else if i := strings.LastIndex(c.Markdown, "of its own."); i >= 0 {
				rest = c.Markdown[i+len("of its own."):]
			}
			if rest = strings.TrimSpace(rest); rest != want {
				t.Errorf("%q, not %q, of %s", rest, want, got.Body)
			}
		})
	}
}

// What text areas show, which is not in the page's HTML.
func TestTextAreas(t *testing.T) {
	t.Parallel()
	b, at := local(t, &address.Guard{Private: true}), served(t, map[string]string{
		"/": `<style>.no{display:none}.thin{width:1px;height:1px;padding:0;border:0;min-width:0}</style>
			<h1>Areas</h1><details><summary>Example</summary><textarea id="a" spellcheck="false"></textarea></details>
			<textarea id="b">old</textarea><textarea id="c" readonly></textarea><textarea id="gone">gone</textarea>
			<textarea id="no" class="no">x1</textarea><textarea id="thin" class="thin"></textarea>
			<div style="position:fixed"><textarea>x2</textarea></div>
			<input id="i" value=""><input type="password" id="p"><p>` + strings.Repeat("The page has a text of its own. ", 20) + `</p>
			<iframe srcdoc="<textarea id=t></textarea><script>t.value = 'framed'</script>"></iframe>
			<script>a.style.height = "9em"; document.querySelector("iframe").style.width = "20em"; a.value = "\nif a < b && c {\n\treturn \"</textarea>\"\n}"; b.value = "new"; c.value = "read"; gone.value = ""; thin.value = "x3"; i.value = "x4"; p.value = "x5"</script>`,
		"/write": `<textarea id="to"></textarea><textarea id="out"></textarea><script>to.oninput = () => out.value = "It has " + to.value.length + " letters"</script>`,
	})
	read := func(o scrape.Options, path string) (string, string) {
		got, err := b.Show(t.Context(), view(t, at+path, o))
		if err != nil {
			t.Fatal(err)
		}
		c, err := content.Of(t.Context(), got.Body, got.Type, got.URL, content.Selection{}, false)
		if err != nil {
			t.Fatal(err)
		}
		return c.Markdown, string(got.Body)
	}
	got, raw := read(scrape.Defaults(), "/")
	const want = "# Areas\n\nExample\n\n```\n\nif a < b && c {\n\treturn \"</textarea>\"\n}\n```\n\n```\nnew\n```\n\n```\nread\n```\n\nThe page"
	if !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "own.\n\n```\nframed\n```") || strings.Contains(got, "gone") {
		t.Errorf("%s\n\nof %s", got, raw)
	}
	o := scrape.Defaults()
	o.Actions = []scrape.Action{{Fill: "#to", With: "one\r\ntwo"}}
	if got, raw := read(o, "/write"); got != "```\nIt has 8 letters\n```" || strings.Contains(raw, "one") {
		t.Errorf("%s\n\nof %s", got, raw)
	}
}

// A page that is itself a challenge is one with a frame too.
func TestAChallengeInAFrame(t *testing.T) {
	t.Parallel()
	b, at := local(t, &address.Guard{Private: true}), served(t, map[string]string{
		"/": `<iframe id="main-iframe" src="/why">Request unsuccessful. Incapsula incident ID: 1</iframe>`, "/why": "<p>Why",
	})
	if _, err := b.Show(t.Context(), view(t, at+"/", scrape.Defaults())); !failure.Is(err, failure.Challenge) {
		t.Errorf("%v", err)
	}
}
