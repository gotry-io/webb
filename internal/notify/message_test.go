package notify

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/failure"
)

// long is a message of so many changes, the first of which says more than fits anywhere.
func long(n int) Message {
	m := Message{Monitor: "pricing"}
	for i := range n {
		c := Change{ID: int64(i + 1), URL: "https://example.com/", Title: "Page " + string(rune('A'+i)), Kind: "changed", At: now, Text: "+ short"}
		if i == 0 {
			c.Text = strings.Repeat("- <old> ``` @name 😀\n+ new_*~|\n", 20000)
		}
		m.Changes = append(m.Changes, c)
	}
	return m
}

func TestTitles(t *testing.T) {
	one := func(c Change) Message { return Message{Monitor: "pricing", Changes: []Change{c}} }
	for want, m := range map[string]Message{
		"pricing: Plans changed":                                           one(Change{Title: "Plans", Kind: "changed"}),
		"pricing: https://example.com/a is new":                            one(Change{URL: "https://example.com/a", Kind: "new"}),
		"pricing: Plans is gone":                                           one(Change{Title: " Plans\r\n", Kind: "removed"}),
		"pricing: Plans cannot be read":                                    one(Change{Title: "Pl\x00ans", Kind: "failed"}),
		"pricing: Plans can be read again":                                 one(Change{Title: "Plans", Kind: "recovered"}),
		"pricing: Plans cannot be judged":                                  one(Change{Title: "Plans", Kind: "unclear"}),
		"pricing: " + strings.Repeat("ä", 119) + "… changed":               one(Change{Title: strings.Repeat("ä", 300), Kind: "changed"}),
		"pricing: 2 changed, 1 new, 1 cannot be read, 1 can be read again": several(),
	} {
		if got := m.title(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestSeveralChanges(t *testing.T) {
	m := several()
	want := `A (https://example.com/a) changed · 1 Dec 2026, 08:59 UTC
+ a

https://example.com/b changed · 1 Dec 2026, 08:59 UTC
+ b

C (https://example.com/c) is new · 1 Dec 2026, 08:59 UTC

D (https://example.com/d) cannot be read · 1 Dec 2026, 08:59 UTC
example.com refused the request: status 403

E (https://example.com/e) can be read again · 1 Dec 2026, 08:59 UTC`
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != want {
		t.Errorf("%s\n\nwant\n\n%s", got, want)
	}
	if m.id() != "change-5f0c93ae-7-11" {
		t.Errorf("its identity is %s", m.id())
	}
}

func TestWhyAChangeIsTold(t *testing.T) {
	m := Message{Monitor: "laptop", Changes: []Change{{ID: 1, URL: "https://example.com/a", Title: "A", Kind: "changed", At: now, Why: []string{"price falls by 5%: $100 → $95", "stock has '<b>\r\nB': none → <b> B"}, Text: "- a\n+ b"}}}
	want := "https://example.com/a · 1 Dec 2026, 09:00 UTC\nprice falls by 5%: $100 → $95\nstock has '<b> B': none → <b> B\n- a\n+ b"
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != want {
		t.Errorf("%s\n\nwant\n\n%s", got, want)
	}
	if got := write(m.body(bytes(asHTML), ntfyLimit), asHTML); strings.Contains(got, "<b>") || !strings.Contains(got, "95\nstock has") {
		t.Errorf("as HTML: %s", got)
	}
}

// New entries lead where they are.
func TestNewEntries(t *testing.T) {
	one := Change{ID: 1, URL: "https://example.com/jobs", Title: "Jobs", Kind: "changed", At: now, Why: []string{"title has 'engineer'"},
		Entries: []compare.News{{Op: compare.Came, Name: "Frontend <b> engineer", URL: "https://example.com/jobs/127", About: []string{"place: Hamburg\r\n<i>"}}},
		Others:  "and 1 other entry that meets no condition"}
	m := Message{Monitor: "jobs", Changes: []Change{one}}
	if got := m.title(); got != "jobs: Jobs has 1 new entry" {
		t.Error(got)
	}
	want := `https://example.com/jobs · 1 Dec 2026, 09:00 UTC
title has 'engineer'
+ Frontend <b> engineer (https://example.com/jobs/127)
  place: Hamburg <i>
  and 1 other entry that meets no condition`
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != want {
		t.Errorf("%s\n\nwant\n\n%s", got, want)
	}
	if got := write(m.body(bytes(asHTML), ntfyLimit), asHTML); !strings.Contains(got, "\n+ <a href=\"https://example.com/jobs/127\">Frontend &lt;b&gt; engineer</a>\n  place: Hamburg &lt;i&gt;\n") {
		t.Errorf("as HTML: %s", got)
	}
	if got := m.leads(); got != "https://example.com/jobs/127" {
		t.Errorf("it leads to %s", got)
	}

	two := one
	two.Entries = []compare.News{{Op: compare.Came, Name: "https://example.com/a", URL: "https://example.com/a"}, {Op: compare.Came, Name: "b", URL: "https://me:s3cret@example.com/"}}
	two.Why, two.Others = nil, ""
	m.Changes = []Change{two}
	want = "https://example.com/jobs · 1 Dec 2026, 09:00 UTC\n+ https://example.com/a\n+ b"
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != want || m.title() != "jobs: Jobs has 2 new entries" || m.leads() != "https://example.com/jobs" {
		t.Errorf("%s: %s, to %s", m.title(), got, m.leads())
	}
	if m.Changes = append(m.Changes, one); m.title() != "jobs: 2 changed" || m.leads() != "" || !strings.Contains(write(m.body(bytes(asPlain), ntfyLimit), asPlain), "\n\nJobs (https://example.com/jobs) has 1 new entry · 1 Dec") {
		t.Errorf("two pages: %s", write(m.body(bytes(asPlain), ntfyLimit), asPlain))
	}

	// Entries beside another difference are not all that changed.
	one.Text = "price: $1 → $2"
	m.Changes = []Change{one}
	if got := m.title(); got != "jobs: Jobs changed" || m.leads() != "https://example.com/jobs" || !strings.HasSuffix(write(m.body(bytes(asPlain), ntfyLimit), asPlain), "no condition\nprice: $1 → $2") {
		t.Errorf("%s, %s", got, write(m.body(bytes(asPlain), ntfyLimit), asPlain))
	}
}

func TestTheEndOfACrawl(t *testing.T) {
	c := Crawl{ID: "01990a2e", URL: "https://docs.example.com/guide", State: "completed", Read: 337, Failed: 2, Disallowed: 1, Ended: now, Expires: now.Add(24 * time.Hour), Standing: []byte(`{"id":"01990a2e","read":337}`)}
	m := Message{Crawl: &c}
	want := `https://docs.example.com/guide · 1 Dec 2026, 09:00 UTC
337 pages read, 2 could not be read, 1 left out by robots.txt
GET /v1/crawls/01990a2e/pages gives them until 2 Dec 2026, 09:00 UTC`
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != want || m.title() != "crawl of https://docs.example.com/guide: completed" || m.leads() != c.URL || m.mood() != "success" || m.id() != "crawl-01990a2e" {
		t.Errorf("%s: %s", m.title(), got)
	}
	if got, err := event(m); err != nil || string(got) != `{"type":"crawl.ended","timestamp":"2026-12-01T09:00:00Z","data":{"id":"01990a2e","read":337}}` {
		t.Errorf("a program is sent %s, %v", got, err)
	}

	c = Crawl{ID: "01990a2e", URL: "https://example.com/" + strings.Repeat("a", 300), State: "failed", Failed: 1, Left: 4, Ended: now, Expires: now, Failure: failure.New(failure.Refused, "example.com said <b>\x00no")}
	got := write(m.body(bytes(asHTML), ntfyLimit), asHTML)
	if !strings.Contains(got, "\n0 pages read, 1 could not be read, 4 found and not read\nexample.com said &lt;b&gt;no\nGET ") || m.mood() != "failure" || utf8.RuneCountInString(m.title()) > maxTitle || !strings.HasSuffix(m.title(), "…: failed") {
		t.Errorf("%s: %s", m.title(), got)
	}
	c = Crawl{ID: "01990a2e", State: "cancelled", Ended: now}
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != "A list of pages · 1 Dec 2026, 09:00 UTC\n0 pages read" || m.title() != "crawl of a list: cancelled" || m.leads() != "" || m.mood() != "info" {
		t.Errorf("%s: %s", m.title(), got)
	}
}

func TestEntriesThatChangedOrLeft(t *testing.T) {
	was, gone := compare.News{Op: compare.Turned, Name: "Lamp", URL: "https://example.com/lamp", About: []string{"price: $10 → $5"}}, compare.News{Op: compare.Gone, Name: "Desk", URL: "https://example.com/desk"}
	came := compare.News{Op: compare.Came, Name: "Bed"}
	c := Change{ID: 1, URL: "https://example.com/", Title: "Shop", Kind: "changed", At: now, Entries: []compare.News{was}}
	m := Message{Monitor: "shop", Changes: []Change{c}}
	want := "https://example.com/ · 1 Dec 2026, 09:00 UTC\n~ Lamp (https://example.com/lamp)\n  price: $10 → $5"
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); got != want || m.title() != "shop: Shop has 1 changed entry" || m.leads() != "https://example.com/lamp" {
		t.Errorf("%s: %s, to %s", m.title(), got, m.leads())
	}
	m.Changes[0].Entries = []compare.News{gone}
	if got := write(m.body(bytes(asPlain), ntfyLimit), asPlain); !strings.HasSuffix(got, "\n- Desk (https://example.com/desk)") || m.title() != "shop: Shop has 1 entry gone" || m.leads() != "https://example.com/" {
		t.Errorf("%s: %s, to %s", m.title(), got, m.leads())
	}
	m.Changes[0].Entries = []compare.News{came, came, was, gone, gone}
	if got := m.title(); got != "shop: Shop has 2 new entries, 1 changed, 2 gone" {
		t.Error(got)
	}
}

func TestLongMessagesAreShortened(t *testing.T) {
	for name, f := range map[string]struct {
		form  func(piece) string
		size  func(func(piece) string) func(piece) int
		limit int
	}{
		"Telegram": {asTelegram, characters, telegramLimit}, "Discord": {asDiscord, characters, discordLimit},
		"ntfy": {asPlain, bytes, ntfyLimit}, "email": {asHTML, characters, emailLimit},
	} {
		size := f.size(f.form)
		length := func(pieces []piece) (n int) {
			for _, p := range pieces {
				n += size(p)
			}
			return n
		}
		// One long difference ends at the end of a line.
		pieces := long(1).body(size, f.limit)
		text := write(pieces, f.form)
		if n := length(pieces); n > f.limit || n < f.limit*9/10 {
			t.Errorf("%s: %d of %d", name, n, f.limit)
		}
		end := text[strings.LastIndex(strings.TrimSuffix(text, "\n"), "\n")+1:]
		if !strings.Contains(end, "(shortened") || !strings.Contains(end, "…") || !utf8.ValidString(text) {
			t.Errorf("%s ends with %q", name, end)
		}
		for l := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
			if strings.Contains(l, "old") && !strings.Contains(l, "😀") {
				t.Errorf("%s cuts a line: %q", name, l)
			}
		}
		if strings.Count(text, "<pre>") != strings.Count(text, "</code></pre>") || (name == "Discord" && strings.Count(text, "```") != 2) {
			t.Errorf("%s leaves a block open", name)
		}
		// The others are still told of, and whole.
		text = write(long(5).body(size, f.limit), f.form)
		if strings.Count(text, "short") != 5 || !strings.Contains(text, "Page E") {
			t.Errorf("%s: a long difference leaves no room for the others: %s", name, text[max(0, len(text)-300):])
		}
		// Too many are cut at the end.
		c := changed.Changes[0]
		c.Text = strings.Repeat("+ line\n", 100)
		pieces = (Message{Changes: slices.Repeat([]Change{c}, 5000)}).body(size, f.limit)
		if n := length(pieces); n > f.limit || n < f.limit*8/10 || pieces[len(pieces)-1] != shortened {
			t.Errorf("%s: 5,000 changes have %d of %d", name, n, f.limit)
		}
	}
}

func TestLinksLeadToWebPages(t *testing.T) {
	for text, want := range map[string]string{
		"https://example.com/a_b?c=1+2&d=[e]#f":           "https://example.com/a_b?c=1+2&d=[e]#f",
		"https://example.com/a(b)|c>?d=\"e f<g>`\\'\r\nh": "",
		"https://example.com/a(b)|c>?d=\"e f<g>`\\'":      "https://example.com/a%28b%29%7Cc%3E?d=%22e%20f%3Cg%3E%60%5C%27",
		"https://example.com/ä?ö":                         "https://example.com/%C3%A4?%C3%B6",
		"javascript:alert(1)":                             "",
		"file:///etc/passwd":                              "",
		"https://me:s3cret@example.com/":                  "",
	} {
		if got := href(text); got != want {
			t.Errorf("%q leads to %q, want %q", text, got, want)
		}
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if got := write((Change{URL: "file:///etc", Title: "a", Kind: "new", At: at}).pieces(false, false), asHTML); got != "<b>a</b> is new · 1 Dec 2026, 09:00 UTC" {
		t.Errorf("%s", got)
	}
}
