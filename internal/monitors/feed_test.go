package monitors

import (
	"encoding/xml"
	"strings"
	"testing"
)

// feed are the titles in one, as in "m: /a changed; n: /b is new".
func (b *bench) feed(monitor string) string {
	b.t.Helper()
	text, err := b.Feed(b.t.Context(), monitor)
	if err != nil {
		b.t.Fatal(err)
	}
	var f struct {
		Entries []struct {
			Title string `xml:"title"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(text, &f); err != nil {
		b.t.Fatal(err)
	}
	var titles []string
	for _, e := range f.Entries {
		titles = append(titles, e.Title)
	}
	return strings.Join(titles, "; ")
}

// A feed has what a person would be sent, of monitors that send nothing as well.
func TestAFeed(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 6h", "timezone": "Europe/Berlin"}`)
	b.put("n", `{"urls": ["@/b"], "schedule": "every 6h", "notify_when": ["page has 'three'"]}`)
	b.comes("m")
	b.comes("n")
	b.want("of the first checks", b.feed(""), "")
	b.show(map[string]string{"/a": "two <b>bold</b>", "/b": "two"})
	b.comes("m")
	b.want("one that is held back", b.comes("n"), "(changed /b)")
	b.want("beside one that is not", b.feed(""), "m: /a changed")
	b.show(map[string]string{"/a": "404", "/b": "three"})
	b.comes("n")
	b.want("of all", b.feed(""), "n: /b changed; m: /a changed")
	b.want("of one", b.feed("m"), "m: /a changed")
	text, err := b.Feed(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{" CET", " UTC", "page has &amp;#39;three&amp;#39;", "+ two **bold**"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("it has no %q: %s", want, text)
		}
	}
	if err := b.Delete(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	b.want("without the monitor that was deleted", b.feed(""), "n: /b changed")
}
