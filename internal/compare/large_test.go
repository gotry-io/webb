//go:build !race

package compare

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/picture"
)

// Large pages in the forms that are hardest to compare. The largest that are read hold
// 10 MB.
func TestLargePages(t *testing.T) {
	size := 5 << 20
	r := rand.New(rand.NewPCG(9, 10))
	fill := func(line func(i int) string) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			b.WriteString(line(i))
		}
		return b.String()
	}
	sentence := func(i int) string { return fmt.Sprintf("- Entry %d costs $%d a month\n", i, i%90) }
	entries := fill(sentence)
	shuffled := strings.SplitAfter(entries, "\n")
	r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	random := func() string {
		return fill(func(int) string { return fmt.Sprintf("%c%c\n", 'a'+r.IntN(26), 'a'+r.IntN(26)) })
	}
	blob := fill(func(i int) string { return fmt.Sprintf("word%d ", r.IntN(1000)) })
	clock := func(hours int) string {
		return fill(func(i int) string { return fmt.Sprintf("Entry %d was posted %d hours ago\n", i, hours) })
	}
	below := func(line string) string {
		return "# " + blob[:size/2] + "\n" + strings.Repeat(line, size/2/len(line))
	}
	for name, texts := range map[string][3]string{
		"one line of many changed":   {entries, strings.Replace(entries, "Entry 777 ", "Entry 0777 ", 1), strings.Replace(entries, "Entry 777 ", "Entry 0777 ", 1)},
		"every line changed":         {entries, strings.ReplaceAll(entries, " a month", " a year"), strings.ReplaceAll(entries, " a month", " a year")},
		"in another order":           {entries, strings.Join(shuffled, ""), strings.Join(shuffled, "")},
		"short lines without a clue": {random(), random(), random()},
		"one line":                   {blob, "First " + blob[:size/2] + "new " + blob[size/2:], "First " + blob[:size/2] + "new " + blob[size/2:]},
		"below one long heading":     {below("yes\n"), below("no\n"), below("no\n")},
		"a clock on every line":      {clock(3), clock(4), clock(4)},
	} {
		held := Hold(page(texts[0]))
		held.At = time.Unix(1e9, 0)
		read := func(text string) Content { return Content{At: held.At.Add(time.Hour), Markdown: text} }
		start := time.Now()
		checked := Check(held, read(texts[1]))
		middle := time.Now()
		confirmed := Confirm(held, read(texts[1]), read(texts[2]))
		confirmed.Held.Remade(read(texts[0]))
		end := time.Now()
		shown, err := json.Marshal(confirmed.Difference)
		if err != nil {
			t.Fatal(err)
		}
		memory, _ := json.Marshal(confirmed.Held.Memory)
		t.Logf("%s: %s in %v, %s in %v; a difference of %d bytes, a memory of %d", name, checked.Verdict, middle.Sub(start), confirmed.Verdict, end.Sub(middle), len(shown), len(memory))
		if len(shown) > 200_000 || len(memory) > 1<<20 {
			t.Errorf("%s: a difference of %d bytes and a memory of %d", name, len(shown), len(memory))
		}
		if end.Sub(start) > time.Minute {
			t.Errorf("%s: comparing took %v", name, end.Sub(start))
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
		if d == nil || d.CutCount == 0 {
			t.Fatalf("%s: nothing is left out of %+v", name, d)
		}
		out, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if t.Logf("%s: %d bytes, %d changes left out", name, len(out), d.CutCount); len(out) > 80_000 {
			t.Errorf("%s: a difference of %d bytes", name, len(out))
		}
	}
}

// Products picked at random are seldom news, though some of their lines are the same by
// chance, and what changes beside them is told.
func TestRandomProducts(t *testing.T) {
	messages := 0
	for seed := range uint64(10) {
		r := rand.New(rand.NewPCG(seed, 3))
		some := func() Content {
			text := pricing + "\n\n## Others bought"
			for _, i := range r.Perm(60)[:3] {
				text += fmt.Sprintf("\n\n### [Product %d](https://example.com/products/%d)\n\n$%d.99\n\nMade of %d parts\n\n%d reviews", i, i, 10+i*7%50, i*13%90, i%12)
			}
			return page(text)
		}
		w := watching(t, some())
		for range 24 * 7 {
			if r := w.check(time.Hour, some(), some()); r.Verdict == Changed {
				messages++
			}
		}
		if r := w.check(time.Hour, with(some().Markdown, "$20", "$25"), with(some().Markdown, "$20", "$25")); r.Difference == nil || !strings.Contains(r.Difference.Text(1000), "+ $25 a month") {
			t.Errorf("a price beside them is told as %q", textOf(r))
		}
	}
	t.Log(messages, "messages in ten weeks")
	if messages > 30 {
		t.Errorf("%d messages in ten weeks about products that say nothing", messages)
	}
}

// A page is the same when each of its lines says what it said before of the same thing,
// wherever that stands, and only then.
func TestTheSameOnlyWhenEachLineSaysTheSame(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	lines := func() []string {
		out := make([]string, 4+r.IntN(20))
		for i := range out {
			n := r.IntN(4)
			out[i] = []string{"## Plan %d", "$%d", "$%d", "up to %d", "- Item %d", "- [Article %d](https://example.com/)", "[Offer %d](https://example.com/)", "| Row %d | $5 |", "What plan %d gives to each of the people in a team:"}[r.IntN(9)]
			out[i] = fmt.Sprintf(out[i], n)
		}
		return out
	}
	same := 0
	for range 10_000 {
		was := lines()
		is := slices.Clone(was)
		for range 1 + r.IntN(2) {
			i, j := r.IntN(len(is)), r.IntN(len(is))
			if r.IntN(2) == 0 {
				is[i], is[j] = is[j], is[i]
				continue
			}
			moved := is[i]
			is = slices.Insert(slices.Delete(is, i, i+1), min(j, len(is)-1), moved)
		}
		held := Hold(page(strings.Join(was, "\n")))
		held.At = time.Unix(1e9, 0)
		read := page(strings.Join(is, "\n"))
		read.At = held.At.Add(time.Hour)
		names := table{}
		says := func(markdown string) (out []uint64) {
			for _, p := range places(names.lines(markdown)) {
				out = append(out, p.id)
			}
			slices.Sort(out)
			return out
		}
		a, b := says(held.Markdown), says(read.Markdown)
		got := Confirm(held, read, read)
		if want := slices.Equal(a, b); (got.Verdict == Same) != want {
			t.Fatalf("%s\n\nand then\n\n%s\n\nare the same: %t, want %t", held.Markdown, read.Markdown, !want, want)
		}
		if got.Verdict == Same {
			same++
		}
	}
	if same < 500 {
		t.Errorf("only %d pages were the same, which proves little", same)
	}
}

// Thousands of lines can lie upon each other, each like all others but for a number that
// shrank.
func TestLinesInOnePlace(t *testing.T) {
	const count = 4000
	pile := func(least int) (out []Spoken) {
		for i := range count {
			out = append(out, Spoken{fmt.Sprintf("%d of them, one said of the others", least+i), Place{0, 0, 640, 400}})
		}
		return out
	}
	shows := func(price string) *picture.Picture {
		p, err := picture.Read(open.with(func(s *window) { s.price = price }).content(t).Screenshot.PNG)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	of := picture.Compare(shows("$20"), shows("$35"))
	began := time.Now()
	if got := likenesses(pile(count), pile(0), of, time.Hour); len(got) > 1 {
		t.Errorf("%d of them grew", len(got))
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
	if got := likenesses(pile(0), pile(count), of, time.Hour); len(got) != count {
		t.Errorf("%d of %d are found", len(got), count)
	}
}
