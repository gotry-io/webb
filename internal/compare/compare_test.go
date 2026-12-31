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
)

// A watch is a page that is checked every hour, as a monitor does it.
type watch struct {
	t    *testing.T
	held Held
	at   time.Time
	read int // how often the page was read
}

func watching(t *testing.T, c Content) *watch {
	c.At = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	return &watch{t: t, held: Hold(c), at: c.At, read: 1}
}

// check reads the page after a while. The last reading is given again when more are asked
// for. What is held goes through its JSON, as a store keeps it.
func (w *watch) check(after time.Duration, readings ...Content) Result {
	w.t.Helper()
	w.at = w.at.Add(after)
	first := readings[0]
	first.At = w.at
	r := Check(w.held, first)
	w.read++
	if r.Verdict == Unsure {
		second := readings[len(readings)-1]
		second.At = w.at.Add(time.Minute)
		r = Confirm(w.held, first, second)
		w.read++
	}
	awaited := w.held.Awaited
	stored, err := json.Marshal(r.Held)
	if err != nil {
		w.t.Fatal(err)
	}
	w.held = Held{Awaited: awaited}
	if err := json.Unmarshal(stored, &w.held); err != nil {
		w.t.Fatal(err)
	}
	return r
}

func page(markdown string) Content { return Content{Markdown: markdown} }

// textOf is the difference as a person reads it, "" for a page that is the same.
func textOf(r Result) string {
	if (r.Verdict == Changed) != (r.Difference != nil) || r.Verdict == Unsure {
		return fmt.Sprintf("a verdict %s with a difference %v", r.Verdict, r.Difference)
	}
	if r.Difference == nil {
		return ""
	}
	return r.Difference.Text(10_000)
}

func (w *watch) tells(r Result, want string) {
	w.t.Helper()
	if got := textOf(r); got != want {
		w.t.Errorf("%s: told\n%s\nwant\n%s\nset aside: %+v", w.at.Format("Jan 2 15:04"), got, want, r.Aside)
	}
}

func (r Result) asideFor(why Reason) string {
	for _, a := range r.Aside {
		if a.Reason == why {
			var out []string
			for _, l := range a.Lines {
				out = append(out, map[Op]string{Kept: "  ", Added: "+ ", Removed: "- ", Moved: "~ "}[l.Op]+l.Text)
			}
			return strings.Join(out, "\n")
		}
	}
	return ""
}

const pricing = `# Pricing

Simple prices for teams of any size.

## Pro

$20 a month

Unlimited projects

## Team

$50 a month

Unlimited people`

func with(text string, changes ...string) Content {
	for i := 0; i < len(changes); i += 2 {
		if !strings.Contains(text, changes[i]) {
			panic("the page does not hold " + changes[i])
		}
	}
	return page(strings.NewReplacer(changes...).Replace(text))
}

func TestAChange(t *testing.T) {
	w := watching(t, page(pricing))
	w.tells(w.check(time.Hour, page(pricing)), "")
	if w.read != 2 {
		t.Errorf("a page that is the same was read %d times, want 2", w.read)
	}
	r := w.check(time.Hour, with(pricing, "$20", "$25"))
	w.tells(r, `Pricing > Pro
- $20 a month
+ $25 a month
  Unlimited projects`)
	if w.read != 4 {
		t.Errorf("the page was read %d times, want 4", w.read)
	}
	if w.held.Markdown != with(pricing, "$20", "$25").Markdown || !w.held.At.Equal(w.at) {
		t.Errorf("held is, of %v, %q", w.held.At, w.held.Markdown)
	}
	w.tells(w.check(time.Hour, with(pricing, "$20", "$25")), "")
	r = w.check(time.Hour, with(pricing, "$20", "$25", "## Team\n", "## Plus\n\n$30 a month\n\nUp to five people\n\n## Team\n"))
	if d := r.Difference; d == nil || d.Added != 3 || d.Removed != 0 || d.CutCount != 0 {
		t.Errorf("a new plan is told as %+v", d)
	}
}

// A site has its pictures at several hosts, and takes them from one or the other.
func TestPicturesFromAnotherHost(t *testing.T) {
	const shop = "# Lamp\n\n[![A lamp \\[red\\]](https://one.example.net/lamp/3.jpg?t=17)](https://example.com/lamp)\n\n![](//one.example.net/lamp/4.jpg)\n\n[Manual](https://one.example.net/lamp.pdf)"
	w := watching(t, page(shop))
	r := w.check(time.Hour, page(strings.NewReplacer("https://one.example.net/lamp/", "https://two.example.net:8443/lamp/", "//one", "//two").Replace(shop[:strings.Index(shop, "[Manual]")])+"[Manual](https://one.example.net/lamp.pdf)"))
	if w.tells(r, ""); len(r.Aside) > 0 {
		t.Errorf("set aside: %+v", r.Aside)
	}
	w.tells(w.check(time.Hour, page(strings.Replace(shop, "3.jpg", "5.jpg", 1))), "Lamp\n- [![A lamp \\[red\\]](https://one.example.net/lamp/3.jpg?t=17)](https://example.com/lamp)\n+ [![A lamp \\[red\\]](https://one.example.net/lamp/5.jpg?t=17)](https://example.com/lamp)\n  ![](//one.example.net/lamp/4.jpg)\n  [Manual](https://one.example.net/lamp.pdf)")
	w.tells(w.check(time.Hour, page(strings.NewReplacer("3.jpg", "5.jpg", "one.example.net/lamp.pdf", "two.example.net/lamp.pdf").Replace(shop))), "Lamp\n  [![A lamp \\[red\\]](https://one.example.net/lamp/5.jpg?t=17)](https://example.com/lamp)\n  ![](//one.example.net/lamp/4.jpg)\n- [Manual](https://one.example.net/lamp.pdf)\n+ [Manual](https://two.example.net/lamp.pdf)")
}

// Whether two texts have a space between them is said by the page's style, which not every
// reading knows. That between two figures parts two numbers.
func TestWordsThatRunTogether(t *testing.T) {
	const apart = "# Plans\n\n## Free $0\n\n$0 Free forever\n\nUp to:\n\n- 3 users Guests are free\n\n| Support | Mail Within 2 days |\n|---|---|\n| Sites | 10 5 more later |"
	together := strings.NewReplacer("Free $0", "Free$0", "$0 Free", "$0Free", "users Guests", "usersGuests", "Mail Within", "MailWithin").Replace(apart)
	for was, is := range map[string]string{apart: together, together: apart} {
		w := watching(t, page(was))
		r := w.check(time.Hour, page(is))
		if w.tells(r, ""); len(r.Aside) > 0 || w.read != 2 {
			t.Errorf("set aside after %d readings: %+v", w.read, r.Aside)
		}
		if got := textOf(w.check(time.Hour, page(strings.Replace(is, "10 5 more", "105 more", 1)))); !strings.HasSuffix(got, "|---|---|\n- | Sites | 10 5 more later |\n+ | Sites | 105 more later |") {
			t.Errorf("of another number it told\n%s", got)
		}
	}
}

// White space, the numbers of a list, and what tracks visitors do not count.
func TestWhatDoesNotCount(t *testing.T) {
	w := watching(t, page("# Steps\n\n1. Install  it\n2. Run it\n\n[Buy](https://example.com/buy?plan=pro&utm_source=a)"))
	w.tells(w.check(time.Hour, page("# Steps\n1. Install it\n1. Run\u00a0it\n\n\n\n[Buy](https://example.com/buy?utm_source=b&plan=pro)\n")), "")
	w.tells(w.check(time.Hour, page("# Steps\n\n1. Read this\n2. Install it\n3. Run it\n\n[Buy](https://example.com/buy?plan=pro)")), "Steps\n+ 1. Read this\n  2. Install it\n  3. Run it")
}

func TestReadingsThatDisagree(t *testing.T) {
	quote := func(who string) Content { return with(pricing, "Simple prices for teams of any size.", who) }
	w := watching(t, quote("“It just works.” Anna"))
	r := w.check(time.Hour, quote("“Best tool I know.” Bob"), quote("“We saved a week.” Carl"))
	w.tells(r, "")
	if got, want := r.asideFor(Unstable), "- “It just works.” Anna\n+ “We saved a week.” Carl"; got != want {
		t.Errorf("set aside as unstable:\n%s\nwant\n%s", got, want)
	}
	// Once known, another quote is nothing new, even if two readings show the same, and
	// the page need not be read twice for it.
	read := w.read
	for _, who := range []string{"Bob", "Dora", "Emil", "Anna", "Fay"} {
		r := w.check(time.Hour, quote("“Great.” "+who))
		w.tells(r, "")
	}
	if w.read != read+5 {
		t.Errorf("a page known to be unstable there was read %d times in 5 checks", w.read-read)
	}
	// What else changes is told at once, and nothing of the quotes with it.
	changed := func(who string) Content {
		c := quote(who)
		return with(c.Markdown, "$20", "$25")
	}
	w.tells(w.check(time.Hour, changed("“Great.” Gus"), changed("“Good.” Hal")), `Pricing > Pro
- $20 a month
+ $25 a month
  Unlimited projects`)
}

func TestACounterInASentence(t *testing.T) {
	line := func(price, readers int) Content {
		return page(fmt.Sprintf("# Pro\n\nPro costs $%d a month and is used by %d teams this very minute.", price, readers))
	}
	w := watching(t, line(20, 1203))
	w.tells(w.check(time.Hour, line(20, 1204), line(20, 1207)), "")
	w.tells(w.check(time.Hour, line(20, 1250)), "") // both readings show 1250
	r := w.check(time.Hour, line(25, 1301), line(25, 1302))
	w.tells(r, "Pro\n- Pro costs $20 a month and is used by 1203 teams this very minute.\n+ Pro costs $25 a month and is used by 1301 teams this very minute.")
	if words := r.Difference.Parts[0].Lines[1].Words; !slices.Equal(words, []Words{{"Pro costs $", false}, {"25", true}, {" a month and is used by ", false}, {"1301", true}, {" teams this very minute.", false}}) {
		t.Errorf("the words of the line are %+v", words)
	}
	w.tells(w.check(time.Hour, line(25, 1350)), "")
	w.tells(w.check(time.Hour, line(30, 1351), line(30, 1351)), "Pro\n- Pro costs $25 a month and is used by 1301 teams this very minute.\n+ Pro costs $30 a month and is used by 1351 teams this very minute.")
}

// A repository's stars grow by the hour. Each number is news at first, and then one a day.
func TestACounter(t *testing.T) {
	repo := func(stars, forks int) Content {
		return page(fmt.Sprintf("# webb\n\nReads pages\n\n%d stars\n\nForks\n\n%d\n\n$20 a month", stars, forks))
	}
	w := watching(t, repo(1900, 7))
	var told []int
	for hour := 1; hour <= 24*10; hour++ {
		r := w.check(time.Hour, repo(1900+hour, 7))
		switch {
		case r.Verdict == Changed:
			told = append(told, hour)
			if got, want := textOf(r), fmt.Sprintf("+ %d stars", 1900+hour); !strings.Contains(got, want) {
				t.Errorf("hour %d: told %q, want %q", hour, got, want)
			}
		case r.asideFor(Counter) != fmt.Sprintf("- %d stars\n+ %d stars", 1900+told[len(told)-1], 1900+hour):
			t.Errorf("hour %d: set aside %+v", hour, r.Aside)
		}
	}
	if want := []int{1, 2, 3, 27, 51, 75, 99, 123, 147, 171, 195, 219}; !slices.Equal(told, want) {
		t.Errorf("told after hours %v, want %v", told, want)
	}
	// Another counter is one of its own, also where a line is nothing but a number.
	for forks := 8; forks < 11; forks++ {
		w.tells(w.check(time.Second, repo(2141, forks)), fmt.Sprintf("webb\n  2119 stars\n  Forks\n- %d\n+ %d\n  $20 a month", forks-1, forks))
	}
	w.tells(w.check(time.Second, repo(2141, 11)), "")
	// What else happens to it is told at once.
	w.tells(w.check(time.Second, repo(2100, 11)), "webb\n  Reads pages\n- 2119 stars\n+ 2100 stars\n  Forks\n  10")
}

// Lines that say the same of nothing in particular count as one, once for each check.
func TestCountersThatLookAlike(t *testing.T) {
	list := func(n int) Content {
		text := "# Talk"
		for i := range 6 {
			text += fmt.Sprintf("\n\nReply\n\n%d likes", n*(i+1))
		}
		return page(text)
	}
	w := watching(t, list(10))
	for n := 11; n < 16; n++ {
		r := w.check(time.Hour, list(n))
		if n < 14 && r.asideFor(Counter) != "" || n >= 14 && r.Verdict != Same {
			t.Errorf("%d likes are %s, set aside %+v", n, r.Verdict, r.Aside)
		}
	}
}

// The words of a link or a picture stay while its address is another one with each version
// of the site: news at first, and then one a day.
func TestAddressesThatChangeAgainAndAgain(t *testing.T) {
	formula := func(version, commit int) Content {
		return page(fmt.Sprintf("# go\n\nVersion %d\n\n[Pull requests](https://example.com/pulls)\n\nFormula code: [`go.rb`](https://example.com/blob/%x/go.rb) on GitHub", version, 0xb75dfda52456+commit*7919))
	}
	w := watching(t, formula(1, 0))
	var told []int
	for hour := 1; hour <= 24*4; hour++ {
		r := w.check(time.Hour, formula(1, hour))
		switch got := r.asideFor(Address); {
		case r.Verdict == Changed:
			told = append(told, hour)
		case !strings.Contains(got, fmt.Sprintf("+ Formula code: [`go.rb`](https://example.com/blob/%x/go.rb)", 0xb75dfda52456+hour*7919)):
			t.Errorf("hour %d: set aside %+v", hour, r.Aside)
		}
	}
	if want := []int{1, 2, 3, 27, 51, 75}; !slices.Equal(told, want) {
		t.Errorf("told after hours %v, want %v", told, want)
	}
	// What else changes is told at once.
	if r := w.check(time.Second, formula(2, 24*4)); !strings.HasPrefix(textOf(r), "go\n- Version 1\n+ Version 2\n") || r.asideFor(Address) == "" {
		t.Errorf("told %q, set aside %+v", textOf(r), r.Aside)
	}
}

// What a site draws for each visitor and hangs on its links says nothing, also when two
// readings have some of it together.
func TestAnExperimentInTheAddresses(t *testing.T) {
	blog := func(variant string) Content {
		return page(fmt.Sprintf("# Blog\n\n## [One](https://example.com/one?at_exp=%[1]s)\n\nRead now\n\n## [Two](https://example.com/two?at_exp=%[1]s)\n\nRead now", variant))
	}
	w := watching(t, blog("DO117.B"))
	for _, now := range [][2]string{{"DO116.A", "DO116.C"}, {"DO117.C", "DO116.C"}, {"DO116.A", "DO116.A"}} {
		w.tells(w.check(time.Hour, blog(now[0]), blog(now[1])), "")
	}
}

// Whoever is told that a line is gone is told what stands there now, though the page has
// said that before.
func TestAHeadingThatWasThereBefore(t *testing.T) {
	names := []string{"Early access", "Early access for teams", "Early access for all"}
	at := func(n int) Content { return page("# Plans\n\n## " + names[n] + "\n\nOne\n\nTwo\n\nThree") }
	w := watching(t, at(0))
	was := 0
	for _, n := range []int{1, 0, 1, 2, 1} {
		w.tells(w.check(time.Hour, at(n)), fmt.Sprintf("Plans\n- ## %s\n+ ## %s\n  One\n  Two", names[was], names[n]))
		was = n
	}
}

// A link with other words is another one, and so is a picture without any.
func TestAddressesThatSaySomething(t *testing.T) {
	for _, line := range []string{"[Post %d](https://example.com/%[1]d)", "![](https://example.com/%d.png)", "[Read it](https://example.com/ \"Post %d\")", "https://example.com/%d"} {
		w := watching(t, page("# News\n\n"+fmt.Sprintf(line, 1)))
		for n := 2; n < 8; n++ {
			if r := w.check(time.Hour, page("# News\n\n"+fmt.Sprintf(line, n))); r.Verdict != Changed {
				t.Errorf("%s is %s the %dth time, set aside %+v", line, r.Verdict, n, r.Aside)
			}
		}
	}
	// What stands beside something new is told with it.
	card := func(n int) Content {
		return page(fmt.Sprintf("# News\n\nPost %c\n\n[Read more](https://example.com/%d)", 'A'+n, n))
	}
	w := watching(t, card(0))
	for n := 1; n < 8; n++ {
		w.tells(w.check(time.Hour, card(n)), fmt.Sprintf("News\n- Post %c\n+ Post %c\n- [Read more](https://example.com/%d)\n+ [Read more](https://example.com/%d)", 'A'+n-1, 'A'+n, n-1, n))
	}
}

func TestACounterBesideNews(t *testing.T) {
	repo := func(stars int, about string) Content {
		return page(fmt.Sprintf("# webb\n\n%d stars\n\n%s", stars, about))
	}
	w := watching(t, repo(1, "Reads pages"))
	for n := 2; n < 6; n++ {
		w.check(time.Hour, repo(n, "Reads pages"))
	}
	w.tells(w.check(time.Hour, repo(6, "Reads sites")), "webb\n- 4 stars\n+ 6 stars\n- Reads pages\n+ Reads sites")
	w.tells(w.check(time.Hour, repo(7, "Reads sites")), "")
	// A page that is checked once a day tells it each time, and so does one whose user
	// waits for it.
	w.check(23*time.Hour, repo(8, "Reads sites"))
	for n := 9; n < 20; n++ {
		if r := w.check(day, repo(n, "Reads sites")); r.Verdict != Changed {
			t.Errorf("%d stars are not told a day later: %+v", n, r.Aside)
		}
	}
	w.held.Awaited.Page = true
	for n := 20; n < 30; n++ {
		if r := w.check(time.Minute, repo(n, "Reads sites")); r.Verdict != Changed {
			t.Errorf("%d stars are not told to somebody who waits for them: %+v", n, r.Aside)
		}
	}
}

func TestGrew(t *testing.T) {
	for _, c := range []struct {
		was, is string
		want    bool
	}{
		{"1,903 stars", "1,950 stars", true},
		{"999 stars", "1,000 stars", true},
		{"1.903 Sterne", "2.001 Sterne", true},
		{"999 stars", "1.2k stars", true},
		{"45.1k", "45.2k", true},
		{"9.9M views, 7 today", "10M views, 9 today", true},
		{"| Posts | 7 |", "| Posts | 8 |", true},
		{"[8 replies](https://example.com/7)", "[9 replies](https://example.com/7)", true},
		{"[8 forks](https://example.com/?of=a%2Fb)", "[9 forks](https://example.com/?of=a%2Fb)", true},
		{"7 replies, 2 hours ago", "8 replies, 3 hours ago", true},
		{"7 replies, 2 hours ago", "8 replies, 1 minute ago", false},
		{"1,950 stars", "1,903 stars", false},
		{"8 replies, 2 likes", "9 replies, 1 likes", false},
		{"3 plans", "4 cheap plans", false},
		{"Pro: $20", "Pro: $25", false},
		{"Pro: 20 USD", "Pro: 25 USD", false},
		{"每月 20 元", "每月 25 元", false},
		{"Save 20%", "Save 25%", false},
		{"Save 20 % on 3 items", "Save 25 % on 3 items", false},
		{"%20 indirim", "%25 indirim", false},
		{"97% of the 1,949 reviews are positive", "97% of the 1,955 reviews are positive", true},
		{"97% 1,949 reviews", "97% 1,955 reviews", true},
		{"97% of the 1,949 reviews are positive", "98% of the 1,955 reviews are positive", false},
		{"Rated 4.5 by readers", "Rated 4.6 by readers", false},
		{"Version 1.2.3", "Version 1.2.4", false},
		{"At 13:45", "At 13:55", false},
		{"[Next](https://example.com/7)", "[Next](https://example.com/8)", false},
		{"Next: https://example.com/7", "Next: https://example.com/8", false},
	} {
		names := table{}
		j := judge{passed: time.Hour}
		if got := j.grew(names.lines(c.was)[0], names.lines(c.is)[0]); got != c.want {
			t.Errorf("%q after %q only counts on: %t, want %t", c.is, c.was, got, c.want)
		}
	}
}

// A block that failed to load once is no news, and neither is its return.
func TestABlockThatFailsToLoad(t *testing.T) {
	without := page(pricing[:strings.Index(pricing, "## Team")])
	w := watching(t, page(pricing))
	w.tells(w.check(time.Hour, without, page(pricing)), "")
	w.tells(w.check(time.Hour, page(pricing)), "")
	if r := w.check(time.Hour, with(pricing, "$50", "$60")); r.Verdict != Changed {
		t.Errorf("a price in that block changed, and the page is %s: %+v", r.Verdict, r.Aside)
	}
}

// The servers of a site take over a change one by one: the first check that finds it may
// read the new page and then the old one. The next check tells it.
func TestAChangeThatIsNotEverywhereYet(t *testing.T) {
	for name, c := range map[string][2]Content{
		"a price":      {page(pricing), with(pricing, "$20", "$25")},
		"a new plan":   {page(pricing), with(pricing, "## Team\n", "## Plus\n\n$30 a month\n\nUp to five people\n\n## Team\n")},
		"another page": {page(pricing), page("# Plans\n\nEverything is new here.\n\nCome back next week.")},
		"a value":      {fields("$20", "In stock"), fields("$25", "Sold out")},
	} {
		old, now := c[0], c[1]
		for _, readings := range [][]Content{{now, old}, {old, now}} {
			w := watching(t, old)
			w.tells(w.check(time.Hour, readings...), "")
			if r := w.check(time.Hour, now); r.Verdict != Changed || r.Difference.CutCount != 0 {
				t.Errorf("%s: the next check finds the page %s, set aside %+v", name, r.Verdict, r.Aside)
			}
			if w.held.Markdown != now.Markdown {
				t.Errorf("%s: held is %q", name, w.held.Markdown)
			}
		}
	}
}

// The tags of a post say the same in any order, and what stands below them does too.
func TestTagsInAnyOrder(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	posts := func(first string) Content {
		var b strings.Builder
		b.WriteString("# Blog\n")
		for i := range 5 {
			tags := []string{"HTML", "CSS", "JavaScript"}
			if i == 0 {
				tags[0] = first
			}
			random.Shuffle(3, func(i, j int) { tags[i], tags[j] = tags[j], tags[i] })
			fmt.Fprintf(&b, "\n### Post %c\n\nWhat is new.\n\n- %s\n\nAnn Bell\n\nMay 3, 2026\n", 'A'+i, strings.Join(tags, "\n- "))
		}
		return page(b.String())
	}
	w := watching(t, posts("HTML"))
	for range 48 {
		w.tells(w.check(time.Hour, posts("HTML"), posts("HTML")), "")
	}
	r := w.check(time.Hour, posts("Tools"), posts("Tools"))
	if got := textOf(r); !strings.Contains(got, "+ - Tools") || !strings.Contains(got, "- - HTML") {
		t.Errorf("told %q, want another tag", got)
	}
}

// Where items speak of those before them, their order says something.
func TestItemsThatBelongTogether(t *testing.T) {
	for was, is := range map[string]string{
		"- Pro\n- $20\n- Team\n- $50":                                      "- Pro\n- $50\n- Team\n- $20",
		"- Login by Google\n- Yes\n- Audit log\n- No\n- Own domain\n- Yes": "- Login by Google\n- No\n- Audit log\n- Yes\n- Own domain\n- Yes",
		"- Pro\n\nIn stock\n\n- Team\n\nSold out":                          "- Pro\n\nSold out\n\n- Team\n\nIn stock",
		"1. Install it\n2. Run it\n3. Read this":                           "1. Read this\n2. Install it\n3. Run it",
		"- Pro\n- Team\n\nIn stock\n\n- Basic\n- Home\n\nSold out":         "- Pro\n- Team\n\nSold out\n\n- Basic\n- Home\n\nIn stock",
		"- Pro\n- up to 20 seats\n- Team\n- Without a limit":               "- Pro\n- Without a limit\n- Team\n- up to 20 seats",
		"- Pro\n- x5 usage\n- Team\n- Usage as you like":                   "- Pro\n- Usage as you like\n- Team\n- x5 usage",
		"- Pro\n- USD20\n- Team\n- Ask us":                                 "- Pro\n- Ask us\n- Team\n- USD20",
		"- Router\n- v3\n- Switch\n- Unknown":                              "- Router\n- Unknown\n- Switch\n- v3",
		"- First talk\n- 1h 20m\n- Second talk\n- To be announced":         "- First talk\n- To be announced\n- Second talk\n- 1h 20m",
	} {
		w := watching(t, page("# Plans\n\n"+was))
		if r := w.check(time.Hour, page("# Plans\n\n"+is)); r.Verdict != Changed {
			t.Errorf("%q after %q is %s: %+v", is, was, r.Verdict, r.Aside)
		}
	}
}

// A number within a name says nothing of the items beside it.
func TestNamesWithNumbersInAnyOrder(t *testing.T) {
	for was, is := range map[string]string{
		"- Overview\n- Signature v3\n- History":             "- Signature v3\n- History\n- Overview",
		"- 概览\n- 签名方法 v3\n- 更新历史":                           "- 更新历史\n- 签名方法 v3\n- 概览",
		"- GPT-4o\n- [Llama-3.1-8B](/llama)\n- `mp3` files": "- `mp3` files\n- GPT-4o\n- [Llama-3.1-8B](/llama)",
	} {
		w := watching(t, page("# Related\n\n"+was))
		w.tells(w.check(time.Hour, page("# Related\n\n"+is)), "")
	}
}

func TestAListInRandomOrder(t *testing.T) {
	list := func(names ...string) Content { return page("# Friends\n\n- " + strings.Join(names, "\n- ")) }
	w := watching(t, list("Ant", "Bee", "Cat", "Dog", "Eel"))
	w.tells(w.check(time.Hour, list("Cat", "Ant", "Eel", "Bee", "Dog"), list("Bee", "Eel", "Dog", "Ant", "Cat")), "")
	r := w.check(time.Hour, list("Cat", "Fox", "Ant", "Eel", "Bee", "Dog"), list("Bee", "Eel", "Dog", "Ant", "Cat", "Fox"))
	if d := r.Difference; d == nil || d.Added != 1 || d.Removed != 0 || !strings.Contains(d.Text(1000), "+ - Fox") {
		t.Errorf("a new entry of a list in random order is told as %q", textOf(r))
	}
}

// A few entries picked at random from many: never news for long.
func TestARandomChoice(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	some := func() Content {
		text := pricing + "\n\n## Related"
		for _, i := range r.Perm(30)[:4] {
			text += fmt.Sprintf("\n\n- [Article number %d](https://example.com/articles/%d)", i, i)
		}
		return page(text)
	}
	w := watching(t, some())
	messages := 0
	for range 24 * 14 {
		if w.check(time.Hour, some(), some()).Verdict == Changed {
			messages++
		}
	}
	if messages > 2 {
		t.Errorf("%d messages in two weeks about a choice that says nothing", messages)
	}
	if r := w.check(time.Hour, with(some().Markdown, "$20", "$25"), with(some().Markdown, "$20", "$25")); r.Difference == nil || !strings.Contains(r.Difference.Text(1000), "+ $25 a month") {
		t.Errorf("a price beside it is told as %q", textOf(r))
	}
}

func TestBackAndForth(t *testing.T) {
	old, sale := page(pricing), with(pricing, "$20", "$15")
	w := watching(t, old)
	// The way back is a change like the first, and so is a second time.
	for range 2 {
		if there := w.check(time.Hour, sale); there.Verdict != Changed || !strings.Contains(there.Difference.Text(1000), "+ $15 a month") {
			t.Fatalf("a sale is told as %q", textOf(there))
		}
		if back := w.check(time.Hour, old); back.Verdict != Changed || !strings.Contains(back.Difference.Text(1000), "+ $20 a month") {
			t.Fatalf("a price put back is told as %q", textOf(back))
		}
	}
	// From then on the page is known to go back and forth.
	for range 5 {
		r := w.check(time.Hour, sale)
		w.tells(r, "")
		if got, want := r.asideFor(Waiting), "- $20 a month\n+ $15 a month"; got != want || !r.Aside[0].Since.Equal(w.at) {
			t.Errorf("waiting: %q since %v, want %q since %v", got, r.Aside[0].Since, want, w.at)
		}
		w.tells(w.check(time.Hour, old), "")
	}
	// What stays for a day is told, once.
	messages := 0
	for range 40 {
		if r := w.check(time.Hour, sale); r.Verdict == Changed {
			messages++
			if got := r.Difference.Text(1000); !strings.Contains(got, "- $20 a month\n+ $15 a month") {
				t.Errorf("told after a day:\n%s", got)
			}
		}
	}
	if messages != 1 {
		t.Errorf("a price that stayed was told %d times, want once", messages)
	}
	// A price it never had is news at once.
	if r := w.check(time.Hour, with(pricing, "$20", "$18")); r.Verdict != Changed {
		t.Error("a new price is no change")
	}
}

// Something else that changes meanwhile is told, without the state the page is in.
func TestWhatSomebodyWaitsFor(t *testing.T) {
	says := func(price, stock string) Content {
		c := page("# Lamp\n\n" + stock + "\n\nIt is a good lamp.")
		c.Fields = Values{"price": value(price), "stock": value(stock)}
		return c
	}
	for name, test := range map[string]struct {
		awaited     Awaited
		back, forth string
	}{
		"nothing":  {Awaited{}, "", ""},
		"the page": {Awaited{Page: true}, "Lamp\n- Sold out\n+ In stock\n  It is a good lamp.", "Lamp\n- In stock\n+ Sold out\n  It is a good lamp."},
		"a field":  {Awaited{Fields: []string{"price", "stock"}}, "stock: Sold out → In stock", "stock: In stock → Sold out"},
	} {
		w := watching(t, says("$20", "In stock"))
		w.held.Awaited = test.awaited
		for i := range 4 {
			forth := w.check(time.Hour, says("$20", "Sold out"))
			back := w.check(time.Hour, says("$20", "In stock"))
			if i < 2 {
				continue // both are told in any case
			}
			if got := textOf(forth); got != test.forth {
				t.Errorf("%s, time %d: %q, want %q", name, i, got, test.forth)
			}
			if got := textOf(back); got != test.back {
				t.Errorf("%s, time %d: %q, want %q", name, i, got, test.back)
			}
		}
	}
}

func TestBackAndForthWithNews(t *testing.T) {
	folded := strings.Replace(pricing, "Unlimited projects", "Show more", 1)
	w := watching(t, page(pricing))
	for range 2 {
		w.check(time.Hour, page(folded))
		w.check(time.Hour, page(pricing))
	}
	r := w.check(time.Hour, with(folded, "$50", "$60"))
	w.tells(r, `Pricing > Team
- $50 a month
+ $60 a month
  Unlimited people`)
	if r.asideFor(Waiting) != "- Unlimited projects\n+ Show more" {
		t.Errorf("waiting: %q", r.asideFor(Waiting))
	}
	w.tells(w.check(time.Hour, with(pricing, "$50", "$60")), "")
}

// What comes and goes is held as the page says it now when something new beside it is told,
// so this is the only time to say it.
func TestBackAndForthBesideNews(t *testing.T) {
	const lamp = "# Shop\n\n## Lamp of the day\n\nA good lamp\n\nMade of brass\n\nA blue shade\n\nWith a cable\n\nIn stock\n\n## Contact\n\nBy mail"
	other := with(lamp, "A good lamp", "A fine lamp", "brass", "steel", "blue", "green", "With a cable", "Without one", "In stock", "Sold out")
	w := watching(t, page(lamp))
	for range 2 {
		w.check(time.Hour, other)
		w.check(time.Hour, page(lamp))
	}
	last := with(other.Markdown, "A fine lamp", "The last lamp, half its price")
	r := w.check(time.Hour, last)
	w.tells(r, `Shop > Lamp of the day
- A good lamp
+ The last lamp, half its price
- Made of brass
+ Made of steel
- A blue shade
+ A green shade
- With a cable
- In stock
+ Without one
+ Sold out`)
	if !r.Difference.Whole() {
		t.Errorf("%d lines are left out", r.Difference.CutCount)
	}
	w.tells(w.check(30*time.Hour, last), "")
}

// An edition of the page that shares nothing with the other, served now and then, in
// which one price changed.
func TestEditions(t *testing.T) {
	edition := func(kind string, price int) Content {
		var b strings.Builder
		for i := range 60 {
			fmt.Fprintf(&b, "%s of plan %d\n\n%s: $%d\n\n", kind, i, kind, 100+i+map[bool]int{i == 30: price}[true])
		}
		return page(b.String())
	}
	w := watching(t, edition("Table", 0))
	for range 2 {
		w.check(time.Hour, edition("Cards", 0))
		w.check(time.Hour, edition("Table", 0))
	}
	r := w.check(time.Hour, edition("Cards", 1000))
	if r.Difference == nil {
		t.Fatalf("a new price in the other edition is not told: %+v", r.Aside)
	}
	if text := r.Difference.Text(2000); !strings.Contains(text, "+ Cards: $1130") || strings.Contains(text, "$150") || r.Difference.CutCount < 200 {
		t.Errorf("told, leaving out %d:\n%s", r.Difference.CutCount, text)
	}
}

func TestWhatOnlyMoved(t *testing.T) {
	sections := "# Plans\n\n## Pro\n\n$20\n\n## Team\n\n$50\n\n## Notes\n\nEvery plan can be cancelled at any time before the month ends.\n\nPrices are without taxes, which depend on where you live."
	for _, c := range []struct {
		name, held, now string
		same            bool
	}{
		{"sections", sections, "# Plans\n\n## Team\n\n$50\n\n## Pro\n\n$20\n\n## Notes\n\nPrices are without taxes, which depend on where you live.\n\nEvery plan can be cancelled at any time before the month ends.", true},
		{"prices that changed places", sections, with(sections, "$20", "$50", "$50", "$20").Markdown, false},
		{"headings above what stays", "# Plans\n\nCheapest first.\n\n## Basic\n\n$10\n\n5 projects\n\n## Pro\n\n$30\n\n50 projects", "# Plans\n\nCheapest first.\n\n## Pro\n\n$10\n\n5 projects\n\n## Basic\n\n$30\n\n50 projects", false},
		{"names above what stays", "# Offers\n\n[Ant, the small one](https://example.com/ant)\n\n$10\n\nin stock\n\n[Bee, the big one](https://example.com/bee)\n\n$30\n\nsold out", "# Offers\n\n[Bee, the big one](https://example.com/bee)\n\n$10\n\nin stock\n\n[Ant, the small one](https://example.com/ant)\n\n$30\n\nsold out", false},
		{"a list of links", "- [Ant](https://example.com/products/ant)\n- [Bee](https://example.com/products/bee)", "- [Bee](https://example.com/products/bee)\n- [Ant](https://example.com/products/ant)", true},
		{"a ranking", "1. [Ant](https://example.com/products/ant)\n2. [Bee](https://example.com/products/bee)", "1. [Bee](https://example.com/products/bee)\n2. [Ant](https://example.com/products/ant)", false},
		{"rows of a table", "| Plan | Price |\n|---|---|\n| Pro | $20 |\n| Team | $50 |", "| Plan | Price |\n|---|---|\n| Team | $50 |\n| Pro | $20 |", true},
		{"a row in another table", "## Current\n\n| Plan | Price |\n|---|---|\n| Pro | $20 |\n| Team | $50 |\n\n## Retired\n\n| Plan | Price |\n|---|---|\n| Old | $10 |", "## Current\n\n| Plan | Price |\n|---|---|\n| Pro | $20 |\n\n## Retired\n\n| Plan | Price |\n|---|---|\n| Old | $10 |\n| Team | $50 |", false},
		{"an item under another line", "Available:\n\n- [Ant](https://example.com/products/ant)\n- [Bee](https://example.com/products/bee)\n\nSold out:\n\n- [Cat](https://example.com/products/cat)", "Available:\n\n- [Ant](https://example.com/products/ant)\n\nSold out:\n\n- [Cat](https://example.com/products/cat)\n- [Bee](https://example.com/products/bee)", false},
		{"an item of another one", "- Pro\n  - Supported in all regions of Europe and in North America\n- Team\n  - Not to be had outside of Europe and of North America yet", "- Pro\n  - Not to be had outside of Europe and of North America yet\n- Team\n  - Supported in all regions of Europe and in North America", false},
		{"lines of code", "```\nremove_everything_that_is_in_the_directory()\nmake_a_copy_of_everything_in_the_directory()\n```", "```\nmake_a_copy_of_everything_in_the_directory()\nremove_everything_that_is_in_the_directory()\n```", false},
		{"one of two equal lines gone", "Pro\n\nSold out\n\nTeam\n\nSold out", "Pro\n\nSold out\n\nTeam", false},
	} {
		w := watching(t, page(c.held))
		r := w.check(time.Hour, page(c.now))
		if (r.Verdict == Same) != c.same || c.same && r.asideFor(Order) == "" {
			t.Errorf("%s: the page is %s, want same to be %t; told %q, set aside %+v", c.name, r.Verdict, c.same, textOf(r), r.Aside)
		}
	}
}

// Two headings that change places are told beside something else, too.
func TestHeadingsThatSwapBesideNews(t *testing.T) {
	w := watching(t, page("# Plans\n\n## Basic\n\n$10\n\n5 projects\n\n## Pro\n\n$30\n\n50 projects\n\n## Notes\n\nSupport by mail"))
	r := w.check(time.Hour, page("# Plans\n\n## Pro\n\n$10\n\n5 projects\n\n## Basic\n\n$30\n\n50 projects\n\n## Notes\n\nSupport by phone"))
	w.tells(r, `Plans
- ## Basic
+ ## Pro
  $10
  5 projects
- ## Pro
+ ## Basic
  $30
  50 projects

Plans > Notes
- Support by mail
+ Support by phone`)
}

// What moved is held in its new order once something is told, and in one piece.
func TestMovedWithNews(t *testing.T) {
	w := watching(t, page("# Plans\n\n## Pro\n\n$20\n\n## Team\n\n$50"))
	now := page("# Plans\n\n## Team\n\n$50\n\n## Pro\n\n$25")
	r := w.check(time.Hour, now)
	if d := r.Difference; d == nil || d.Added != 1 || d.Removed != 1 {
		t.Errorf("a price that changed in a section that moved is told as %q", textOf(r))
	}
	if w.held.Markdown != now.Markdown {
		t.Errorf("held is %q", w.held.Markdown)
	}
}

func TestClocks(t *testing.T) {
	news := func(updated, posted, incident string) Content {
		return page("# News\n\nLast updated: " + updated + "\n\nPosted " + posted + " by Ann\n\nLast incident: " + incident + "\n\n© 2026 Example")
	}
	w := watching(t, news("December 1, 2026", "3 hours ago", "94 days ago"))
	r := w.check(48*time.Hour, news("December 3, 2026", "2 days ago", "96 days ago"))
	w.tells(r, "")
	if w.read != 2 || r.asideFor(Clock) != "  Last updated: December 3, 2026\n  Posted 2 days ago by Ann\n  Last incident: 96 days ago" {
		t.Errorf("read %d times, set aside %q", w.read, r.asideFor(Clock))
	}
	r = w.check(time.Hour, news("December 3, 2026", "2 days ago", "4 minutes ago"))
	if d := r.Difference; d == nil || d.Added != 1 || !strings.Contains(d.Text(1000), "- Last incident: 94 days ago\n+ Last incident: 4 minutes ago") {
		t.Errorf("a new incident is told as %q", textOf(r))
	}
	w.tells(w.check(time.Hour, news("December 3, 2026", "2 days ago", "an hour ago")), "")
}

// A page can say twice when it was updated, below its text and at its foot, and the two can
// change places. The things of a list have a time each, and a new one is told as it stands.
func TestTwoTimesOfAnUpdate(t *testing.T) {
	foot := func(text, first, second string) Content {
		return page(text + "\n\nLast updated on " + first + "\n\nWas this page helpful?\n\nLast updated on " + second)
	}
	text := strings.Replace(pricing, "Simple prices", strings.Repeat("What a plan holds is the same in every country. ", 5)+"Simple prices", 1)
	w := watching(t, foot(text, "December 29, 2026", "December 26, 2026"))
	r := w.check(time.Hour, foot(text, "December 29, 2026", "December 29, 2026"))
	w.tells(r, "")
	if r.asideFor(Clock) != "  Last updated on December 29, 2026" {
		t.Errorf("set aside: %q", r.asideFor(Clock))
	}
	w.tells(w.check(time.Hour, foot(text, "December 26, 2026", "December 30, 2026"), foot(text, "December 30, 2026", "December 26, 2026")), "")
	dearer := strings.Replace(text, "$50", "$60", 1)
	r = w.check(time.Hour, foot(dearer, "December 31, 2026", "December 30, 2026"))
	w.tells(r, "Pricing > Team\n- $50 a month\n+ $60 a month\n  Unlimited people\n  Last updated on December 31, 2026")

	list := func(second string) Content {
		return page("# Models\n\n## Small\n\nFor short texts.\n\nUpdated December 2, 2026\n\n## Large\n\nFor long texts.\n\nUpdated " + second)
	}
	w = watching(t, list("December 1, 2026"))
	w.tells(w.check(time.Hour, list("December 2, 2026")), "Models > Large\n  For long texts.\n- Updated December 1, 2026\n+ Updated December 2, 2026")
}

func value(v any) jsontext.Value {
	out, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return out
}

func fields(price any, stock string) Content {
	return Content{Fields: Values{"price": value(price), "stock": value(stock)}}
}

func TestFields(t *testing.T) {
	w := watching(t, fields("$20", "In stock"))
	w.tells(w.check(time.Hour, fields("$20", "In stock")), "")
	w.tells(w.check(time.Hour, fields("$25", "In stock")), "price: $20 → $25")
	w.tells(w.check(time.Hour, fields(nil, "Sold out")), "price: $25 → nothing\nstock: In stock → Sold out")
	// The two readings disagree about the price only.
	r := w.check(time.Hour, fields("$20", "In stock"), fields("$25", "In stock"))
	w.tells(r, "stock: Sold out → In stock")
	if r.asideFor(Unstable) != "- price: $20\n+ price: $25" {
		t.Errorf("unstable: %q", r.asideFor(Unstable))
	}
	// A price that goes back and forth is told twice, and then once it stays.
	w = watching(t, fields("$20", "In stock"))
	for range 2 {
		w.tells(w.check(time.Hour, fields("$15", "In stock")), "price: $20 → $15")
		w.tells(w.check(time.Hour, fields("$20", "In stock")), "price: $15 → $20")
	}
	r = w.check(time.Hour, fields("$15", "In stock"))
	w.tells(r, "")
	if r.asideFor(Waiting) != "- price: $20\n+ price: $15" {
		t.Errorf("waiting: %q", r.asideFor(Waiting))
	}
	w.tells(w.check(23*time.Hour, fields("$15", "In stock")), "price: $20 → $15")
	// The same value written otherwise.
	w = watching(t, Content{Fields: Values{"offer": jsontext.Value(`{"a": 1, "b": 2.0}`)}})
	w.tells(w.check(time.Hour, Content{Fields: Values{"offer": jsontext.Value(`{"b":2,"a":1}`)}}), "")
}

func TestClocksInFields(t *testing.T) {
	w := watching(t, fields("$20", "Seen 3 hours ago"))
	r := w.check(2*time.Hour, fields("$20", "Seen 5 hours ago"))
	w.tells(r, "")
	if r.asideFor(Clock) != "  stock: Seen 5 hours ago" {
		t.Errorf("set aside: %+v", r.Aside)
	}
	w.tells(w.check(time.Hour, fields("$25", "Seen 6 hours ago"), fields("$25", "Seen 7 hours ago")), "price: $20 → $25")
	w.tells(w.check(time.Hour, fields("$25", "Seen 7 hours ago")), "")
	w.tells(w.check(time.Hour, fields("$25", "Seen 7 minutes ago")), "stock: Seen 6 hours ago → Seen 7 minutes ago")
}

// Whoever asks for the Markdown beside values is told of both.
func TestMarkdownBesideFields(t *testing.T) {
	both := func(price, seen, text string) Content {
		c := fields(price, "In stock")
		c.Markdown = "Seen " + seen + "\n\n" + text
		return c
	}
	w := watching(t, both("$20", "3 hours ago", "A lamp"))
	w.tells(w.check(24*time.Hour, both("$25", "1 day ago", "A lamp")), "price: $20 → $25")
	w.tells(w.check(24*time.Hour, both("$25", "2 days ago", "A lamp")), "")
	w.tells(w.check(time.Hour, both("$30", "2 days ago", "A red lamp")), "price: $25 → $30\n\n  Seen 2 days ago\n- A lamp\n+ A red lamp")
	w.tells(w.check(time.Hour, both("$30", "3 hours ago", "A red lamp")), "- Seen 2 days ago\n+ Seen 3 hours ago\n  A red lamp")
}

func entries(keys ...string) Content {
	c := Content{Entries: []Entry{}}
	for _, k := range keys {
		c.Entries = append(c.Entries, Entry{Key: k, Fields: Values{"title": value("About " + k), "url": value("https://example.com/" + k)}})
	}
	return c
}

func TestEntries(t *testing.T) {
	w := watching(t, entries("b", "a"))
	w.tells(w.check(time.Hour, entries("a", "b")), "")
	w.tells(w.check(time.Hour, entries("d", "c", "b")), "+ About d\n+   url: https://example.com/d\n+ About c\n+   url: https://example.com/c")
	if len(w.held.Entries) != 3 {
		t.Errorf("held are %+v", w.held.Entries)
	}
	// One that left and came back is not new, and neither is a list without entries.
	w.tells(w.check(time.Hour, entries()), "")
	w.tells(w.check(time.Hour, entries("a", "d")), "")
	// One that only one reading has is told when two have it.
	r := w.check(time.Hour, entries("e", "a"), entries("a"))
	w.tells(r, "")
	if r.asideFor(Unstable) != "- About e" {
		t.Errorf("unstable: %q", r.asideFor(Unstable))
	}
	w.tells(w.check(time.Hour, entries("e", "a")), "+ About e\n+   url: https://example.com/e")
	// Something else under a known key is no change.
	c := entries("a")
	c.Entries[0].Fields["title"] = value("Another title")
	w.tells(w.check(time.Hour, c), "")
}

func TestEntriesForgetOnlyWhatIsNotListed(t *testing.T) {
	var m Memory
	many := make([]Entry, maxKeys+10)
	for i := range many {
		many[i].Key = fmt.Sprint(i)
	}
	at := time.Unix(1e9, 0)
	m.list(many, at)
	if len(m.Keys) != len(many) {
		t.Fatalf("%d of %d listed keys are held", len(m.Keys), len(many))
	}
	m.list(many[:5], at.Add(time.Hour))
	if len(m.Keys) != maxKeys+5 {
		t.Errorf("%d keys are held, want %d", len(m.Keys), maxKeys+5)
	}
	for _, e := range many[:5] {
		if _, ok := m.Keys[digest(0, e.Key)]; !ok {
			t.Errorf("the listed key %s is forgotten", e.Key)
		}
	}
}

// What a response gives in another way than before is done to what is held, which has more of
// the page than that response where the two readings of a change differed.
func TestWhatIsHeldBesideItsResponseIsRemade(t *testing.T) {
	for _, c := range []struct{ name, before, held, after, want string }{
		{"nothing is made otherwise", "a b c", "m n a b c", "a b c", "m n a b c"},
		{"what is held is what it gives", "a b c", "a b c", "a B d", "a B d"},
		{"another line", "a b c", "m n a b c", "a b C", "m n a b C"},
		{"the line beside", "a b c", "m n a b c", "A b c", "m n A b c"},
		{"it is left out", "a b c", "m n a b c", "b c", "m n b c"},
		{"a line that is not held", "a b c", "a c", "a b C", "a C"},
		{"it is not held and left out", "a b c", "a c", "a c", "a c"},
		{"between others", "a b c", "a m b c", "A B c", "A B m c"},
		{"more at the same place", "a b", "a m n b", "a n o b", "a m n o b"},
		{"both have another one", "a 5 c", "a 3 c", "a V c", "a V c"},
		{"and one of them two", "a 5 b c", "a 3 c", "a V b c", "a V b c"},
		{"at the end", "a b", "a b m", "a b o", "a b m o"},
		{"no text is made", "a b", "a m b", "", ""},
		{"nothing was there", "", "m", "a", "m a"},
	} {
		lines := func(s string) string { return strings.ReplaceAll(s, " ", "\n") }
		if got := remadeText(lines(c.before), lines(c.held), lines(c.after)); got != lines(c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, lines(c.want))
		}
	}

	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	values := func(price, stock string) Values {
		return Values{"price": jsontext.Value(price), "stock": jsontext.Value(stock)}
	}
	list := func(names ...string) (out []Entry) {
		for _, name := range names {
			out = append(out, Entry{Key: name, Fields: Values{"name": jsontext.Value(`"` + name + `"`)}})
		}
		return out
	}
	before := Content{At: at.Add(time.Minute), Fields: values("25", "3"), Entries: list("a", "b")}
	held := Held{Content: Content{At: at, Fields: values("25", "4"), Entries: list("a", "b", "c")}}
	if held.from(before); held.Source == nil {
		t.Fatal("it is not known that the response says something else")
	}
	after := before
	if got := held.Remade(after); !sameValues(got.Fields, held.Fields) || !sameList(got.Entries, held.Entries) || !got.At.Equal(at) || got.Source == nil {
		t.Errorf("made in the same way: %+v, want what is held", got)
	}
	after.Fields, after.Entries = values(`"$25"`, "3"), list("A", "B")
	got := held.Remade(after)
	if !sameValues(got.Fields, values(`"$25"`, "4")) || !sameList(got.Entries, after.Entries) {
		t.Errorf("made in another way: %+v", got)
	}
	if got := held.Remade(Content{Markdown: "a"}); got.Fields != nil || got.Entries != nil || got.Markdown != "a" {
		t.Errorf("only the text is asked for now: %+v", got)
	}
	before.Fields, before.Entries = nil, []Entry{}
	held.from(before)
	if got := held.Remade(Content{}); got.Fields != nil || got.Entries != nil {
		t.Errorf("nothing is asked for now: %+v", got)
	}
	if held.from(held.Content); held.Source != nil {
		t.Errorf("the response is said to say something else: %+v", held.Source)
	}
}
