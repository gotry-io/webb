package compare

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// written is a page of so many lines out of a few, where many are the same.
func written(r *rand.Rand, lines int) []string {
	out := make([]string, lines)
	for i := range out {
		out[i] = []string{"## Plan %d", "- Item %d", "- Item %d", "$%d", "| Row %d | $5 |", "Up to %d people"}[r.IntN(6)]
		out[i] = fmt.Sprintf(out[i], r.IntN(1+lines))
	}
	return out
}

func edited(r *rand.Rand, lines []string, edits int) []string {
	out := slices.Clone(lines)
	for range edits {
		at := r.IntN(len(out) + 1)
		switch to := min(len(out), at+r.IntN(4)); r.IntN(3) {
		case 0:
			out = slices.Insert(out, at, written(r, 1+r.IntN(3))...)
		case 1:
			out = slices.Delete(out, at, to)
		case 2:
			out = slices.Replace(out, at, to, written(r, 1+r.IntN(3))...)
		}
	}
	return out
}

// What is held after a change is the page both readings show, and what is held and the
// difference together give it: each part is found in the old text, one behind the other,
// and stands in the new one as it says.
func TestTheDifferenceGivesTheNewText(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	for range 3000 {
		old := written(r, r.IntN(40))
		now := edited(r, old, 1+r.IntN(4))
		if len(old) == 0 || len(now) == 0 {
			continue
		}
		held := Hold(page(strings.Join(old, "\n")))
		held.At = time.Unix(1e9, 0)
		read := page(strings.Join(now, "\n"))
		read.At = held.At.Add(time.Hour)
		got := Confirm(held, read, read)
		if got.Verdict == Same {
			if got.asideFor(Order) == "" && !slices.Equal(old, now) {
				t.Fatalf("%q and then %q are the same, with nothing set aside", old, now)
			}
			continue
		}
		if got.Held.Markdown != read.Markdown {
			t.Fatalf("%q and then %q: held is %q", old, now, got.Held.Markdown)
		}
		if got.asideFor(Order) != "" {
			continue // the difference leaves out what only moved
		}
		if !applies(old, now, got.Difference.Parts) {
			t.Fatalf("%q and then %q: the difference %+v does not lead from one to the other", old, now, got.Difference.Parts)
		}
	}
}

// A difference has a size a program can be sent, whatever changed.
func TestADifferenceIsBounded(t *testing.T) {
	words := func(n int, odd string) string {
		var b strings.Builder
		for i := range n {
			if b.WriteString("a "); i%2 == 1 {
				b.WriteString(odd + " ")
			}
		}
		return b.String()
	}
	lines := func(n int, text func(i int) string) string {
		out := make([]string, n)
		for i := range out {
			out[i] = text(i)
		}
		return strings.Join(out, "\n\n")
	}
	deep := func(price string) Content {
		return page(lines(3000, func(i int) string {
			if i%3 < 2 {
				return strings.Repeat("#", 1+i%3) + strings.Repeat(" of a long name", 100)
			}
			return fmt.Sprintf("%d for %s", i, price)
		}))
	}
	many := func(size int, word string) Content {
		c := Content{Fields: Values{}, Entries: []Entry{}}
		for i := range 1500 {
			c.Fields[fmt.Sprint("field-", i)] = value(strings.Repeat(word+" ", size))
			c.Entries = append(c.Entries, Entry{Key: fmt.Sprint(word, i), Fields: Values{"title": value(strings.Repeat(word+" ", size))}})
		}
		return c
	}
	for name, c := range map[string][2]Content{
		"a word changed here and there": {page(lines(400, func(i int) string { return fmt.Sprint(i, words(300, "b")) })), page(lines(400, func(i int) string { return fmt.Sprint(i, words(300, "c")) }))},
		"long lines":                    {page("a"), page(lines(400, func(i int) string { return fmt.Sprint(i) + strings.Repeat("long ", 1000) }))},
		"headings":                      {deep("$20"), deep("$25")},
		"values and entries":            {many(1, "a"), many(1, "b")},
		"long values and entries":       {many(1000, "a"), many(1000, "b")},
	} {
		d := watching(t, c[0]).check(time.Hour, c[1]).Difference
		if d == nil || d.Cut == 0 {
			t.Fatalf("%s: nothing is left out of %+v", name, d)
		}
		out, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if t.Logf("%s: %d bytes, %d changes left out", name, len(out), d.Cut); len(out) > 80_000 {
			t.Errorf("%s: a difference of %d bytes", name, len(out))
		}
	}
}

// applies looks for a way to put the parts into the old text that gives the new one.
func applies(old, now []string, parts []Part) bool {
	if len(parts) == 0 {
		return slices.Equal(old, now)
	}
	var gone, came []string
	for _, l := range parts[0].Lines {
		if l.Op != Added {
			gone = append(gone, l.Text)
		}
		if l.Op != Removed {
			came = append(came, l.Text)
		}
	}
	for at := 0; at+len(gone) <= len(old) && at+len(came) <= len(now); at++ {
		if slices.Equal(old[at:at+len(gone)], gone) && slices.Equal(now[at:at+len(came)], came) &&
			applies(old[at+len(gone):], now[at+len(came):], parts[1:]) {
			return true
		}
		if at == len(old) || at == len(now) || old[at] != now[at] {
			return false
		}
	}
	return false
}

// Whatever is held and read, comparing ends in a verdict, and what is held afterwards is
// the same as itself.
func FuzzCompare(f *testing.F) {
	f.Add(pricing, strings.Replace(pricing, "$20", "$25", 1), pricing)
	f.Add("a\n3 hours ago\n1. b", "```\n# a\n5 hours ago", "|a|b|\n\n- c\n  - d")
	r := rand.New(rand.NewPCG(13, 14))
	for range 200 {
		text := written(r, 12)
		f.Add(strings.Join(text, "\n"), strings.Join(edited(r, text, 2), "\n"), strings.Join(edited(r, text, 2), "\n"))
	}
	f.Fuzz(func(t *testing.T, was, first, second string) {
		held := Hold(page(was))
		held.At = time.Unix(1e9, 0)
		a, b := page(first), page(second)
		a.At, b.At = held.At.Add(time.Hour), held.At.Add(time.Hour+time.Minute)
		for range 3 {
			r := Confirm(held, a, b)
			if (r.Verdict == Changed) != (r.Difference != nil) || r.Verdict == Unsure {
				t.Fatalf("a verdict %s with the difference %v", r.Verdict, r.Difference)
			}
			if d := r.Difference; d != nil && (d.Added+d.Removed == 0 || d.Text(200) == "" || utf8.RuneCountInString(d.Text(200)) > 200) {
				t.Fatalf("the difference %+v is %q", d, d.Text(200))
			}
			again := r.Held.Content
			again.At = b.At
			if same := Check(r.Held, again); same.Verdict != Same {
				t.Fatalf("what is held, %q, differs from itself", again.Markdown)
			}
			held, a, b = r.Held, b, a
			a.At, b.At = a.At.Add(time.Hour), a.At.Add(time.Hour+time.Minute)
		}
	})
}

func TestJSONOfADifference(t *testing.T) {
	w := watching(t, page(pricing))
	r := w.check(time.Hour, with(pricing, "$20", "$25"))
	got, err := json.Marshal(r.Difference)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"parts":[{"under":["Pricing","Pro"],"lines":[` +
		`{"op":"removed","text":"$20 a month","words":[{"text":"$"},{"text":"20","changed":true},{"text":" a month"}]},` +
		`{"op":"added","text":"$25 a month","words":[{"text":"$"},{"text":"25","changed":true},{"text":" a month"}]},` +
		`{"op":"same","text":"Unlimited projects"}]}],"added":1,"removed":1}`
	if string(got) != want {
		t.Errorf("the difference is\n%s\nwant\n%s", got, want)
	}
}

func TestLongDifferences(t *testing.T) {
	rows := func(price string) Content {
		var b strings.Builder
		for i := range 1000 {
			fmt.Fprintf(&b, "| Plan %d | %s |\n", i, price)
		}
		return page(b.String())
	}
	w := watching(t, rows("$20"))
	d := w.check(time.Hour, rows("$25")).Difference
	if d == nil || d.Added != 1000 || d.Removed != 1000 || d.Cut != 2000-mostLines || len(d.Parts[0].Lines) != mostLines {
		t.Fatalf("a table of 1,000 new prices is told as %+v", d)
	}
	text := d.Text(500)
	if n := utf8.RuneCountInString(text); n > 500 || n < 400 {
		t.Errorf("a text of at most 500 characters has %d", n)
	}
	shown := strings.Count(text, "- | Plan") + strings.Count(text, "+ | Plan")
	if want := fmt.Sprintf("… and %d more changes", 2000-shown); !strings.HasSuffix(text, want) {
		t.Errorf("the text ends with %q, want %q", text[strings.LastIndex(text, "\n")+1:], want)
	}

	// A long line is told around what changed in it.
	long := strings.Repeat("All of this stays as it is. ", 200)
	w = watching(t, page(long+"It costs $20. "+long))
	d = w.check(time.Hour, page(long+"It costs $25. "+long)).Difference
	if d == nil || len(d.Parts[0].Lines) != 2 {
		t.Fatalf("a long line is told as %+v", d)
	}
	if l := d.Parts[0].Lines[1]; !l.Cut || len(l.Text) > 300 || !strings.Contains(l.Text, "It costs $25. All of this") {
		t.Errorf("a long line is told as %q", l.Text)
	}
	if !d.Whole() {
		t.Error("what changed in a long line is there, and is said not to be")
	}
	if text := d.Text(60); utf8.RuneCountInString(text) > 60 || !strings.HasPrefix(text, "- …") {
		t.Errorf("in 60 characters: %q", text)
	}

	// So is a long value.
	w = watching(t, Content{Fields: Values{"terms": value(long + "Until May. " + long)}})
	d = w.check(time.Hour, Content{Fields: Values{"terms": value(long + "Until June. " + long)}}).Difference
	if d == nil || !d.Fields[0].Cut || len(d.Fields[0].New) > 300 || !strings.Contains(string(d.Fields[0].New), "Until June.") {
		t.Errorf("a long value is told as %+v", d)
	}
	if !d.Whole() {
		t.Error("what changed in a long value is there, and is said not to be")
	}

	// What changed may itself be too long to be told.
	for name, now := range map[string]Content{
		"a line":               page(long + long),
		"a line that was long": page(long + strings.Repeat("Some of it is new. ", 200)),
		"a value":              {Fields: Values{"terms": value(strings.Repeat("Some of it is new. ", 200))}},
		"a value of an entry":  {Entries: []Entry{{Key: "a", Fields: Values{"terms": value(long)}}}},
		"many lines":           page(strings.Repeat("One.\n\nTwo.\n\n", 200)),
	} {
		w := watching(t, Content{Markdown: page("Short.").Markdown, Fields: Values{"terms": value(long)}, Entries: []Entry{}})
		if now.Fields == nil {
			now.Fields = Values{"terms": value(long)}
		}
		if now.Markdown == "" {
			now.Markdown = page("Short.").Markdown
		}
		if d := w.check(time.Hour, now).Difference; d == nil || d.Whole() {
			t.Errorf("%s: some of what changed is left out, and %+v does not say so", name, d)
		}
	}

	// Many entries are told as far as there is room.
	w = watching(t, entries("a"))
	var many []string
	for i := range 2000 {
		many = append(many, fmt.Sprint("entry-", i))
	}
	d = w.check(time.Hour, entries(many...)).Difference
	if d == nil || d.Cut == 0 || len(d.Entries)+d.Cut != 2000 {
		t.Errorf("2,000 new entries: %d told and %d left out", len(d.Entries), d.Cut)
	}
}

func TestEntriesThatSomebodyWaitsFor(t *testing.T) {
	w := watching(t, entries("a"))
	var many []string
	for i := range 2000 {
		many = append(many, fmt.Sprint("entry-", i))
	}
	r := w.check(time.Hour, entries(many...))
	left := r.Difference.Cut
	wanted := make([]bool, len(r.New))
	wanted[1998], wanted[3] = true, true
	for range 2 {
		r.Want(wanted)
		d := r.Difference
		if len(r.New) != 2000 || d.Entries[0].Key != "entry-3" || d.Entries[1].Key != "entry-1998" || d.Entries[2].Key != "entry-0" || d.Entries[1].HeldBack || !d.Entries[2].HeldBack || d.Cut != left {
			t.Fatalf("%d are new, %d left out, and the first are %+v", len(r.New), d.Cut, d.Entries[:3])
		}
	}
	r = w.check(time.Hour, entries("x", "y", "z"))
	if news := r.Difference.News(); len(news) != 3 || r.Difference.Others() != "" {
		t.Errorf("all are waited for: %+v, %q", news, r.Difference.Others())
	}
	r.Want([]bool{false, true, false})
	if got, want := r.Difference.Text(4000), "+ About y\n+   url: https://example.com/y\n  and 2 new entries that meet no condition"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestAnEntryIsSaidOnce(t *testing.T) {
	for fields, want := range map[string]string{
		`{"title": "Go 1.27", "id": "https://go.dev/1.27", "url": "https://go.dev/1.27", "author": "a", "by": "a", "summary": null, "name": " Go  1.27"}`: "+ Go 1.27\n+   author: a\n+   by: a\n+   url: https://go.dev/1.27",
		`{"id": "https://go.dev/1.27", "url": "https://go.dev/1.27"}`:                                                                                     "+ https://go.dev/1.27",
		`{"title": "a", "url": "/b", "version": "c"}`:                                                                                                     "+ a\n+   url: /b\n+   version: c",
	} {
		e := Entry{Key: "https://go.dev/1.27"}
		if err := json.Unmarshal([]byte(fields), &e.Fields); err != nil {
			t.Fatal(err)
		}
		if got := (&Difference{Entries: []Entry{e}}).Text(1000); got != want {
			t.Errorf("%s: %q, want %q", fields, got, want)
		}
	}
}

func TestWhatRulesTook(t *testing.T) {
	entry := func(title string) Entry {
		return Entry{Key: title, Fields: Values{"url": jsontext.Value(`"https://example.com/1"`), "title": jsontext.Value(`"` + title + `"`)}}
	}
	for want, c := range map[string]Content{
		"":                           {Markdown: "text"},
		"no entries":                 {Entries: []Entry{}},
		"name: Lamp; price: nothing": {Fields: Values{"price": jsontext.Value("null"), "name": jsontext.Value(`"Lamp\n"`)}},
		"size: [1,2]; 1 entry:;   title: a;   url: https://example.com/1": {Fields: Values{"size": jsontext.Value("[1,2]")}, Entries: []Entry{entry("a")}},
		"2 entries, the first:;   title: b;   url: https://example.com/1": {Entries: []Entry{entry("b"), entry("a")}},
		"price: 5; a screenshot of 1280 × 5630 pixels":                    {Fields: Values{"price": jsontext.Value("5")}, Screenshot: &Screenshot{Width: 1280, Height: 5630}},
		"text: " + strings.Repeat("ä", 199) + "…":                         {Fields: Values{"text": jsontext.Value(`"` + strings.Repeat("ä", 300) + `"`)}},
	} {
		if got := strings.Join(c.Taken(), "; "); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
