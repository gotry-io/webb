package compare

import (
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
