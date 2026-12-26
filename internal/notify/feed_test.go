package notify

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
)

// An atom is a feed as a reader sees it.
type atom struct {
	XMLName  xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
	ID       string   `xml:"id"`
	Title    string   `xml:"title"`
	Subtitle string   `xml:"subtitle"`
	Updated  string   `xml:"updated"`
	Author   string   `xml:"author>name"`
	Entries  []struct {
		ID      string `xml:"id"`
		Title   string `xml:"title"`
		Updated string `xml:"updated"`
		Link    []struct {
			To string `xml:"href,attr"`
		} `xml:"link"`
		Category struct {
			Term string `xml:"term,attr"`
		} `xml:"category"`
		Content struct {
			Type string `xml:"type,attr"`
			Text string `xml:",innerxml"`
			HTML string `xml:",chardata"`
		} `xml:"content"`
	} `xml:"entry"`
}

func atomOf(t *testing.T, f Feed) (atom, string) {
	t.Helper()
	text, err := f.Atom()
	if err != nil {
		t.Fatal(err)
	}
	var out atom
	if err := xml.Unmarshal(text, &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return out, string(text)
}

func TestAFeed(t *testing.T) {
	jobs := Message{Monitor: "jobs", Changes: []Change{{ID: 7, URL: "https://example.com/jobs?a=1&b=2", Title: "Jobs", Kind: "changed", At: now.Add(-time.Hour), Why: []string{"title has 'engineer'"},
		Entries: []compare.News{{Op: compare.Came, Name: "Engineer", URL: "https://example.com/jobs/127", About: []string{"place: Hamburg"}}}}}}
	odd := Message{Monitor: "odd", Changes: []Change{{ID: 6, URL: "javascript:alert(1)", Title: "\x00\x1b[2J", Kind: "new", At: now.Add(-time.Hour)}}}
	f := Feed{Store: "5f0c93ae", Entries: []Message{changed, jobs, odd}, More: true}
	got, text := atomOf(t, f)
	if got.Title != "webb" || got.Updated != "2026-12-01T09:00:00Z" || got.Author != "webb" || got.Subtitle != "The newest 3 changes. webb changes lists the older ones, too." || len(got.Entries) != 3 {
		t.Fatalf("%s", text)
	}
	first, second, third := got.Entries[0], got.Entries[1], got.Entries[2]
	if first.Title != "pricing: Plans "+hostile+" changed" || first.Updated != "2026-12-01T09:00:00Z" || first.Category.Term != "pricing" || len(first.Link) != 1 || first.Link[0].To != "https://example.com/pricing" || first.Content.Type != "html" {
		t.Errorf("%+v", first)
	}
	want := `<a href="https://example.com/pricing">https://example.com/pricing</a> · 1 Dec 2026, 10:00 CET` + "\n" + `<pre><code class="language-diff">- $20 &lt;b&gt;` + "\n" + `+ $25 @someone</code></pre>`
	if first.Content.HTML != want {
		t.Errorf("%s\n\nwant\n\n%s", first.Content.HTML, want)
	}
	want = `<a href="https://example.com/jobs?a=1&amp;b=2">https://example.com/jobs?a=1&amp;b=2</a> · 1 Dec 2026, 08:00 UTC<br>` + "\n" + `title has &#39;engineer&#39;<br>` + "\n" + `+ <a href="https://example.com/jobs/127">Engineer</a><br>` + "\n" + `&nbsp;&nbsp;place: Hamburg`
	if second.Title != "jobs: Jobs has 1 new entry" || second.Link[0].To != "https://example.com/jobs/127" || second.Content.HTML != want {
		t.Errorf("%s\n\nwant\n\n%s", second.Content.HTML, want)
	}
	if len(third.Link) != 0 || strings.Contains(third.Content.HTML, "<a") {
		t.Errorf("it leads somewhere: %+v", third)
	}
	// Whoever reads the XML alone finds no element that a page wrote, or that a browser would
	// take for HTML.
	if strings.ContainsAny(first.Content.Text+second.Content.Text+third.Content.Text, "<>") {
		t.Errorf("the content is not escaped: %s", text)
	}

	// What it is known by is that of the data and the change alone.
	pricing, _ := atomOf(t, Feed{Store: "5f0c93ae", Monitor: "pricing", Entries: []Message{changed}})
	if pricing.Title != "webb: pricing" || pricing.ID == got.ID || pricing.Subtitle != "" || pricing.Entries[0].ID != first.ID {
		t.Errorf("that of one monitor: %+v", pricing)
	}
	if again, same := atomOf(t, f); same != text || !strings.HasPrefix(again.ID, "urn:uuid:") || !strings.HasPrefix(first.ID, "urn:uuid:") || first.ID == second.ID {
		t.Errorf("%s\n\nand then\n\n%s", text, same)
	}
	later := changed
	later.Changes = []Change{changed.Changes[0]}
	later.Changes[0].At = now.Add(time.Hour)
	if other, _ := atomOf(t, Feed{Store: "5f0c93ae", Entries: []Message{later}}); other.Entries[0].ID == first.ID {
		t.Error("another change with a number that was used is taken for the first")
	}
	if other, _ := atomOf(t, Feed{Store: "00000000", Entries: []Message{changed}}); other.Entries[0].ID == first.ID || other.ID == got.ID {
		t.Error("another server's is taken for this one's")
	}
	if none, text := atomOf(t, Feed{Store: "5f0c93ae"}); none.ID != got.ID || none.Updated != "1970-01-01T00:00:00Z" || len(none.Entries) != 0 {
		t.Errorf("without changes: %s", text)
	}
}

func TestALongEntryOfAFeed(t *testing.T) {
	got, _ := atomOf(t, Feed{Entries: []Message{long(1)}})
	if text := got.Entries[0].Content.HTML; len(text) > 2*feedLimit || !strings.HasSuffix(text, "</pre><br>\n… (shortened)") {
		t.Errorf("%d characters, that end with %q", len(text), text[len(text)-50:])
	}
}
