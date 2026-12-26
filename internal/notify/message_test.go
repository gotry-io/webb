package notify

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// long is a message of so many changes, the first of which says more than fits anywhere.
func long(n int) Message {
	m := Message{Store: "5f0c93ae", Monitor: "pricing"}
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
	if got := write((Change{URL: "file:///etc", Title: "a", Kind: "new", At: at}).pieces(false), asHTML); got != "<b>a</b> is new · 1 Dec 2026, 09:00 UTC" {
		t.Errorf("%s", got)
	}
}
