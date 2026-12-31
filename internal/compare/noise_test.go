package compare

import (
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// A shop is a page that is never the same twice: a stamp, a counter, a quote and some
// articles picked at random, a clock, and in some shops two variants.
type shop struct {
	*rand.Rand
	prices []int
}

func (s *shop) page(hour, variant int) Content {
	var b strings.Builder
	fmt.Fprintf(&b, "# Shop\n\nLast updated: December %d, 2026\n\n%d people are looking at this right now\n", 1+hour/24, 100+s.IntN(20))
	for i, price := range s.prices {
		fmt.Fprintf(&b, "\n## Plan %d\n\n", i)
		if variant == 1 && i == 2 {
			b.WriteString("Try it for a month at no cost\n\n")
		}
		fmt.Fprintf(&b, "$%d\n\nper month\n\n%s\n", price, []string{"Unlimited projects", "Show more"}[variant])
	}
	quotes := []string{"Great", "Super", "Works", "Love it", "Best tool", "Saved us weeks", "No regrets"}
	fmt.Fprintf(&b, "\n“%s”\n\n## Related\n\n", quotes[s.IntN(len(quotes))])
	for _, i := range s.Perm(30)[:4] {
		fmt.Fprintf(&b, "- [Article %d](https://example.com/%d)\n", i, i)
	}
	fmt.Fprintf(&b, "\nPosted %d days ago\n", 5+hour/24)
	return page(b.String())
}

// Two weeks of hourly checks of such pages: each price that changes is told, nearly all
// at once and none later than after a day, with few messages about anything else.
func TestPricesAmongNoise(t *testing.T) {
	for _, c := range []struct {
		variants string
		others   int // messages of three shops that tell no new price
	}{{"none", 6}, {"another one now and then", 30}, {"another one at any time", 9}} {
		changes, atOnce, others := 0, 0, 0
		for seed := range uint64(3) {
			s := &shop{rand.New(rand.NewPCG(seed, 9)), []int{10, 20, 30, 40, 50, 60}}
			variant := func() int {
				if c.variants == "none" {
					return 0
				}
				return s.IntN(2)
			}
			w := watching(t, s.page(0, variant()))
			due, since := "", 0
			for hour := range 24 * 14 {
				if due == "" && s.IntN(30) == 0 {
					i := s.IntN(len(s.prices))
					s.prices[i] += 10 * (1 + s.IntN(5))
					due, since = fmt.Sprintf("+ $%d\n", s.prices[i]), hour
					changes++
				}
				first := variant()
				second := first
				if c.variants == "another one at any time" {
					second = variant()
				}
				r := w.check(time.Hour, s.page(hour, first), s.page(hour, second))
				if due != "" && r.Verdict == Changed && strings.Contains(r.Difference.Text(100_000), due) {
					if hour == since {
						atOnce++
					}
					due = ""
				} else if r.Verdict == Changed {
					others++
				}
				if due != "" && hour-since > 24 {
					t.Fatalf("variants: %s; %q is not told after a day", c.variants, due)
				}
			}
			if most := 24 * 14 * 5 / 4; w.read > most {
				t.Errorf("variants: %s; the page was read %d times in %d checks", c.variants, w.read, 24*14)
			}
		}
		t.Logf("variants: %s; %d of %d prices told at once, %d other messages", c.variants, atOnce, changes, others)
		if atOnce*10 < changes*9 || others > c.others {
			t.Errorf("variants: %s; %d of %d prices were told at once, with %d other messages; want nine of ten, and at most %d", c.variants, atOnce, changes, others, c.others)
		}
	}
}

// What the server sent stands in for a page of which Chromium showed much less. What the page's
// scripts add is not in it, which is no sign that this is gone.
func TestWhatABareReadingLacks(t *testing.T) {
	const menu, text = "Guides\nPrices\nHelp\n", "# Plans\nThe small plan costs $20\nAsk us\n"
	bare := func(markdown string) Content { return Content{Markdown: markdown, Bare: true} }
	const gone = "- Guides\n- Prices\n- Help"

	w := watching(t, page(menu+text))
	w.tells(w.check(time.Hour, bare(text)), "")
	if w.read != 2 {
		t.Errorf("read %d times, want no second time for what a bare reading lacks", w.read)
	}
	w.tells(w.check(time.Hour, page(text), bare(text)), "")
	w.tells(w.check(time.Hour, page(menu+text)), "")
	w.tells(w.check(time.Hour, bare(strings.Replace(text, "$20", "$25", 1))), "Plans\n- The small plan costs $20\n+ The small plan costs $25\n  Ask us")
	w.tells(w.check(time.Hour, page(menu+strings.Replace(text, "$20", "$25", 1))), "")
	w.tells(w.check(time.Hour, page(strings.Replace(text, "$20", "$25", 1))), gone)

	w = watching(t, page(menu+text))
	r := w.check(time.Hour, bare(text))
	if got := r.asideFor(Waiting); got != gone {
		t.Errorf("set aside as waiting: %q", got)
	}
	w.tells(w.check(12*time.Hour, bare(text)), "")
	w.tells(w.check(12*time.Hour, bare(text)), gone)
	w.tells(w.check(time.Hour, bare(strings.Replace(text, "Ask us\n", "", 1))), "Plans\n  The small plan costs $20\n- Ask us")

	w = watching(t, bare(menu+text))
	w.tells(w.check(time.Hour, bare(text)), gone)

	// Beside what is another one, and where a word stands until the scripts have run.
	w = watching(t, page("Ask us\nIt costs $20\n"+menu+"The end\n"))
	w.tells(w.check(time.Hour, bare("Ask us\nIt costs $25\nThe end\n")), "  Ask us\n- It costs $20\n+ It costs $25\n  Guides\n  Prices")
	w.tells(w.check(time.Hour, bare("Ask us\nIt costs $25\nLoading\nThe end\n")), "  Prices\n  Help\n+ Loading\n  The end")

	w = watching(t, page(menu+text))
	w.held.Awaited.Page = true
	w.tells(w.check(time.Hour, bare(text)), "")
	w.tells(w.check(time.Hour, page(text)), gone)
}

func TestValuesThatABareReadingLacks(t *testing.T) {
	with := func(price string, isBare bool) Content {
		return Content{Fields: Values{"price": jsontext.Value(price)}, Bare: isBare}
	}
	w := watching(t, with(`"$20"`, false))
	w.held.Awaited.Fields = []string{"price"}
	w.tells(w.check(time.Hour, with("null", true)), "")
	w.tells(w.check(24*time.Hour, with("null", true)), "price: $20 → nothing")
	w.tells(w.check(time.Hour, with(`"$25"`, false)), "price: nothing → $25")
	w.tells(w.check(time.Hour, with("null", false)), "price: $25 → nothing")
}

// everyone waits for each entry that is gone.
type everyone struct{}

func (everyone) Look(held *Entry, _ time.Time, _ Entry, _ time.Time) Look {
	return Look{Known: held != nil}
}
func (everyone) Misses(Entry, time.Time) bool { return true }

func TestEntriesThatABareReadingLacks(t *testing.T) {
	with := func(isBare bool, names ...string) Content {
		c := Content{Bare: isBare, Entries: []Entry{}}
		for _, name := range names {
			c.Entries = append(c.Entries, Entry{Key: name, Fields: Values{"name": jsontext.Value(`"` + name + `"`)}})
		}
		return c
	}
	w := watching(t, with(false, "a", "b"))
	w.held.Awaited.Entries = everyone{}
	w.tells(w.check(time.Hour, with(true, "a")), "")
	w.tells(w.check(time.Hour, with(false, "a", "b")), "")
	w.tells(w.check(time.Hour, with(true, "a")), "")
	w.tells(w.check(24*time.Hour, with(true, "a")), "- b")
	w.tells(w.check(time.Hour, with(true)), "- a")
}

// A list that says how old each thing is, in days and no word more, grows old by itself.
func TestAgesOfAList(t *testing.T) {
	list := func(ages ...string) Content {
		var b strings.Builder
		for i, age := range ages {
			fmt.Fprintf(&b, "- Model %d\n\n  %dK downloads\n\n  %s\n", i, 10+i, age)
		}
		return page(b.String())
	}
	for _, c := range []struct {
		name     string
		was, is  Content
		after    time.Duration
		lines    int // that are told, gone and new
		asClocks string
	}{
		{"a day later", list("13d", "14d", "20d"), list("14d", "15d", "21d"), day, 0, "    14d\n    15d\n    21d"},
		{"after midnight", list("13d", "14d", "20d"), list("14d", "15d", "21d"), time.Hour, 0, "    14d\n    15d\n    21d"},
		{"five days later", list("1 day", "14 days", "20 days"), list("6 days", "19 days", "25 days"), 5 * day, 0, "    6 days\n    19 days\n    25 days"},
		{"in Chinese", list("3天", "14天", "20天"), list("5天", "16天", "22天"), 2 * day, 0, "    5天\n    16天\n    22天"},
		{"one is new again", list("13d", "14d", "20d", "30d"), list("14d", "15d", "21d", "1d"), day, 2, "    14d\n    15d\n    21d"},
		{"another number beside it", list("13d", "14d", "20d"), page(strings.Replace(list("14d", "15d", "21d").Markdown, "10K", "90K", 1)), day, 2, "    14d\n    15d\n    21d"},
		{"two are how long something takes", list("7 days", "14 days"), list("8 days", "15 days"), day, 4, ""},
		{"more than have passed", list("7 days", "14 days", "30 days"), list("14 days", "21 days", "37 days"), day, 6, ""},
		{"fewer than have passed", list("7 days", "14 days", "30 days"), list("8 days", "15 days", "31 days"), 3 * day, 6, ""},
		{"fewer than before", list("7 days", "14 days", "30 days"), list("6 days", "13 days", "29 days"), day, 6, ""},
		{"millions", list("7M", "14M", "30M"), list("8M", "15M", "31M"), time.Minute, 6, ""},
	} {
		w := watching(t, c.was)
		r := w.check(c.after, c.is)
		lines := 0
		if r.Difference != nil {
			lines = r.Difference.Added + r.Difference.Removed
		}
		if got := r.asideFor(Clock); lines != c.lines || got != c.asClocks {
			t.Errorf("%s: told %d lines, want %d; by themselves changed\n%s\nwant\n%s\n%s", c.name, lines, c.lines, got, c.asClocks, textOf(r))
		}
	}
}
