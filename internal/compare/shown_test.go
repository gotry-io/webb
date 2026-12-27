package compare

import (
	"encoding/json/jsontext"
	"image"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// drawn is what a picture shows of a page that is written in rows 60 pixels apart, whose
// texts stand 200 pixels apart where a "|" is between them: each 20 pixels high, and 8 wide
// for each letter. A "+" before one has it go on with the word before.
func drawn(rows string) (pieces []Piece, all image.Rectangle) {
	for y, row := range strings.Split(rows, "\n") {
		x := 0
		for _, text := range strings.Split(row, "|") {
			text, on := strings.CutPrefix(text, "+")
			if !on {
				x = (x + 199) / 200 * 200
			}
			if text != "" {
				pieces = append(pieces, Piece{Text: text, On: on, Place: Place{X: x, Y: 60 * y, Width: 8 * len([]rune(text)), Height: 20}})
			}
			x += 8 * len([]rune(text))
		}
	}
	return pieces, image.Rect(0, 0, 1200, 60*(1+strings.Count(rows, "\n")))
}

// marked are the texts that the places hold, row by row: "|" between two in one place, and
// "--" for one where nothing stands, with the row above it.
func marked(places []Place, pieces []Piece) string {
	var out []string
	for _, p := range places {
		if p.Height == 0 {
			out = append(out, "-- after row "+strconv.Itoa((p.Y-1)/60))
			continue
		}
		var in []string
		for _, s := range pieces {
			if s.Rect().In(p.Rect()) {
				in = append(in, s.Text)
			}
		}
		out = append(out, strings.Join(in, "|"))
	}
	return strings.Join(out, "; ")
}

const plans = "# Pricing\n\nSimple prices for teams\n\n## Free\n\n$0 a month\n\n- 1 project\n- 1 user\n\n## Pro\n\n$20 a month\n\n- 10 projects\n- 5 users\n\n## Team\n\n$50 a month\n\n- 100 projects\n- 25 users"

func TestWhereAChangeIsShown(t *testing.T) {
	// The page as people see it: a menu that the text lacks, the plans, and a footer.
	const shows = "Home|Pricing|Blog|Log in\nPricing\nSimple prices for teams\nFree\n$0 a month\n1 project\n1 user\nPro\n$20 a month\n10 projects\n5 users\nTeam\n$50 a month\n100 projects\n25 users\nAbout|Pricing|5 users online"
	for name, test := range map[string]struct {
		before, after string // the page's text
		shows         string // the picture's
		want          string
	}{
		"a price": {plans, strings.Replace(plans, "$20", "$25", 1), strings.Replace(shows, "$20", "$25", 1), "$25 a month"},
		"a price that a picture still has as it was": {plans, strings.Replace(plans, "$20", "$25", 1), shows, ""},
		"a price that is another by now":             {plans, strings.Replace(plans, "$20", "$25", 1), strings.Replace(shows, "$20", "$30", 1), ""},
		"a line like others":                         {plans, strings.Replace(plans, "- 5 users", "- 25 users", 1), strings.Replace(shows, "5 users\nTeam", "25 users\nTeam", 1), "25 users"},
		"a new line": {plans, strings.Replace(plans, "- 5 users\n", "- 5 users\n- Single sign-on with your own provider\n", 1),
			strings.Replace(shows, "5 users\nTeam", "5 users\nSingle sign-on with your own provider\nTeam", 1), "Single sign-on with your own provider"},
		"a new line that the picture lacks":    {plans, strings.Replace(plans, "- 5 users\n", "- 5 users\n- Single sign-on with your own provider\n", 1), shows, ""},
		"a line that is gone":                  {plans, strings.Replace(plans, "- 10 projects\n", "", 1), strings.Replace(shows, "10 projects\n", "", 1), "-- after row 8"},
		"a line that is gone and still shown":  {plans, strings.Replace(plans, "- 10 projects\n", "", 1), shows, ""},
		"the first line is gone":               {plans, strings.Replace(plans, "# Pricing\n\n", "", 1), strings.Replace(shows, "\nPricing\n", "\n", 1), "-- after row 0"},
		"the last line is gone":                {plans, strings.Replace(plans, "\n- 25 users", "", 1), strings.Replace(shows, "\n25 users", "", 1), "-- after row 13"},
		"words that are gone from a line":      {plans, strings.Replace(plans, "Simple prices for teams", "Simple prices", 1), strings.Replace(shows, "Simple prices for teams", "Simple prices", 1), "Simple prices"},
		"words that are gone and still shown":  {plans, strings.Replace(plans, "Simple prices for teams", "Simple prices", 1), shows, ""},
		"two changes, one of them in sight":    {plans, strings.NewReplacer("$20", "$25", "$50", "$60").Replace(plans), strings.Replace(shows, "$50", "$60", 1), "$60 a month"},
		"two changes":                          {plans, strings.NewReplacer("$20", "$25", "$50", "$60").Replace(plans), strings.NewReplacer("$20", "$25", "$50", "$60").Replace(shows), "$25 a month; $60 a month"},
		"nothing of the page":                  {plans, strings.Replace(plans, "$20", "$25", 1), "Checking your browser", ""},
		"a line that took the place of others": {"One\n\nTwo and more\n\nThree", "One\n\nSomething else entirely\n\nThree", "One\nSomething else entirely\nThree", "Something else entirely"},
		"a cell of a table": {"| Plan | Price | Users |\n| --- | --- | --- |\n| Pro | $20 | 5 |\n| Team | $50 | 25 |", "| Plan | Price | Users |\n| --- | --- | --- |\n| Pro | $20 | 5 |\n| Team | $60 | 25 |",
			"Plan|Price|Users\nPro|$20|5\nTeam|$60|25", "$60"},
		"a new row of a table": {"| Plan | Price |\n| --- | --- |\n| Pro | $20 |\n| Team | $50 |", "| Plan | Price |\n| --- | --- |\n| Lite | $5 |\n| Pro | $20 |\n| Team | $50 |",
			"Plan|Price\nLite|$5\nPro|$20\nTeam|$50", "Lite; $5"},
		"words in pieces":         {"Now for **$20** a month", "Now for **$25** a month", "Now for |+$25|+ a month", "$25"},
		"a word in pieces":        {"H2O at 20 °C", "H2O at 25 °C", "H|+2|+O at 2|+5|+ °C", "O at 2"},
		"a numbered item":         {"1. Read\n2. Compare", "1. Read\n2. Compare\n3. Tell the user", "Read\nCompare\nTell the user", "Tell the user"},
		"a link that leads away":  {"See [the terms](https://example.com/a) of use", "See [the terms](https://example.com/b) of use", "Menu\nSee the terms of use", "See the terms of use"},
		"an image by its words":   {"Text\n\n![A map](https://example.com/a.png)", "Text\n\n![A map of the city](https://example.com/b.png)", "Text\nA map of the city", "A map of the city"},
		"code":                    {"Use\n\n```\na := 1\nb := 2\n```", "Use\n\n```\na := 1\nb := 3\n```", "Use\na := 1\nb := 3", "b := 3"},
		"Chinese":                 {"价格\n\n每月二十元", "价格\n\n每月三十元", "首页\n价格\n每月三十元", "每月三十元"},
		"a sign that nobody sees": {"Save now", "Save up to 50 % now", "Sa\u00adve up to 50\u00a0% now", "Sa\u00adve up to 50\u00a0% now"},
	} {
		w := watching(t, page(test.before))
		r := w.check(time.Hour, page(test.after))
		if r.Verdict != Changed {
			t.Errorf("%s: the page is %s", name, r.Verdict)
			continue
		}
		pieces, all := drawn(test.shows)
		if got := marked(r.On(pieces, all), pieces); got != test.want {
			t.Errorf("%s: marked %q, want %q", name, got, test.want)
		}
	}
}

// Words that the menu above a page or the footer below it has too are those of the page.
func TestWordsThatStandAroundThePageToo(t *testing.T) {
	const shows = "Home|Pricing|Blog\nPricing\nSimple prices for teams\nAsk us\nHome|Ask us"
	for name, test := range map[string]struct {
		before, after string
		row           int
	}{
		"in the menu":   {"Simple prices for teams\n\nAsk us", "# Pricing\n\nSimple prices for teams\n\nAsk us", 1},
		"in the footer": {"# Pricing\n\nSimple prices for teams", "# Pricing\n\nSimple prices for teams\n\nAsk us", 3},
	} {
		w := watching(t, page(test.before))
		r := w.check(time.Hour, page(test.after))
		pieces, all := drawn(shows)
		if got := r.On(pieces, all); len(got) != 1 || got[0].Y != 60*test.row {
			t.Errorf("%s: %v, want one in row %d", name, got, test.row)
		}
	}
}

func TestWhereAValueIsShown(t *testing.T) {
	const shows = "Example Laptop\nNow $1,199.00|was $1,299.00\nOnly 3 left\nRelated\nExample Tablet|$399.00"
	for name, test := range map[string]struct {
		before, after Content
		shows, want   string
	}{
		"a price as it is written": {fields("$1,299.00", "In stock"), fields("$1,199.00", "In stock"), shows, "Now $1,199.00"},
		"a number and a text":      {fields(1299, "In stock"), fields(1199, "Only 3 left"), shows, "Now $1,199.00; Only 3 left"},
		"a value nobody sees":      {fields(1299, "InStock"), fields(1299, "LimitedAvailability"), shows, ""},
		"a value that is gone":     {fields(1299, "In stock"), fields(nil, "In stock"), shows, ""},
		"in three places":          {fields("$2", "x"), fields("$1", "x"), "$1\nA\n$1\nB\n$1", "$1; $1; $1"},
		"in four places":           {fields("$2", "x"), fields("$1", "x"), "$1\nA\n$1\nB\n$1\nC\n$1", ""},
	} {
		w := watching(t, test.before)
		r := w.check(time.Hour, test.after)
		if r.Verdict != Changed {
			t.Errorf("%s: the page is %s", name, r.Verdict)
			continue
		}
		pieces, all := drawn(test.shows)
		if got := marked(r.On(pieces, all), pieces); got != test.want {
			t.Errorf("%s: marked %q, want %q", name, got, test.want)
		}
	}
}

func TestWhereAnEntryIsShown(t *testing.T) {
	offer := func(title, price string) Values { return Values{"title": value(title), "price": value(price)} }
	const shows = "Offers\nRed chair|$45\nBlue table|$120\nGreen lamp|$45"
	for name, test := range map[string]struct {
		entry Entry
		want  string
	}{
		"a new one":                      {Entry{Key: "1", Op: Came, Fields: offer("Blue table", "$120")}, "Blue table"},
		"another price":                  {Entry{Key: "1", Op: Turned, Fields: offer("Green lamp", "$45"), Before: Values{"price": value("$50")}}, "Green lamp; $45"},
		"a price that is another by now": {Entry{Key: "1", Op: Turned, Fields: offer("Green lamp", "$40"), Before: Values{"price": value("$50")}}, ""},
		"one that is gone":               {Entry{Key: "1", Op: Gone, Fields: offer("Blue table", "$120")}, ""},
		"one that nobody waits for":      {Entry{Key: "1", Op: Came, Fields: offer("Blue table", "$120"), HeldBack: true}, ""},
		"one that is not there":          {Entry{Key: "1", Op: Came, Fields: offer("White shelf", "$80")}, ""},
	} {
		r := Result{Verdict: Changed, Difference: &Difference{Entries: []Entry{test.entry}}}
		pieces, all := drawn(shows)
		if got := marked(r.On(pieces, all), pieces); got != test.want {
			t.Errorf("%s: marked %q, want %q", name, got, test.want)
		}
	}
}

// Lines that stand close together are one place, and a place lies within the picture.
func TestPlacesAreFewAndWithinThePicture(t *testing.T) {
	w := watching(t, page("One\n\nLast"))
	var said []string
	var pieces []Piece
	for i := range 400 {
		text := "Line " + strconv.Itoa(i) + " is new"
		said = append(said, text)
		pieces = append(pieces, Piece{Text: text, Place: Place{X: -10, Y: 30 * i, Width: 200, Height: 20}})
	}
	r := w.check(time.Hour, page("One\n\n"+strings.Join(said, "\n\n")+"\n\nLast"))
	within := image.Rect(0, 0, 120, 900)
	if got, want := r.On(pieces, within), []Place{{0, 0, 120, 890}}; !slices.Equal(got, want) {
		t.Errorf("close together: %v, want %v", got, want)
	}
	for i := range pieces {
		pieces[i].Y = 100 * i
	}
	got := r.On(pieces, image.Rect(0, 0, 120, 100_000))
	if len(got) != mostAreas || got[0].Y != 0 || got[99].Y != 9900 {
		t.Errorf("apart: %d places, %v", len(got), got)
	}
	// What a picture ends before is not on it, and neither is where something is gone there.
	went := watching(t, page("One\n\nTwo\n\nLast")).check(time.Hour, page("One\n\nLast"))
	around := []Piece{{Text: "One", Place: Place{X: 0, Y: 1000, Width: 50, Height: 20}}, {Text: "Last", Place: Place{X: 0, Y: 1040, Width: 50, Height: 20}}}
	for high, want := range map[int][]Place{900: nil, 2000: {{0, 1030, 120, 0}}} {
		if got := went.On(around, image.Rect(0, 0, 200, high)); !slices.Equal(got, want) {
			t.Errorf("gone from a page whose picture is %d high: %v, want %v", high, got, want)
		}
	}
	// Far from both lines there is nothing to know the place by, so it is beside the one that
	// stood next to what went.
	far := []Piece{{Text: "One", Place: Place{X: 0, Y: 100, Width: 50, Height: 20}}, {Text: "Last", Place: Place{X: 10, Y: 900, Width: 50, Height: 20}}}
	for before, want := range map[string]Place{"One\n\nTwo\n\nA film\n\nLast": {0, 120, 120, 0}, "One\n\nA film\n\nTwo\n\nLast": {10, 900, 120, 0}} {
		went := watching(t, page(before)).check(time.Hour, page(strings.Replace(before, "Two\n\n", "", 1)))
		if got := went.On(far, image.Rect(0, 0, 200, 2000)); !slices.Equal(got, []Place{want}) {
			t.Errorf("gone from %q: %v, want %v", before, got, want)
		}
	}
	if got := r.On(nil, within); got != nil {
		t.Errorf("in a picture without words: %v", got)
	}
}

// Places are one when a line around both holds little else.
func TestWhichPlacesAreOne(t *testing.T) {
	picture := image.Rect(0, 0, 1280, 20_000)
	column, below := image.Rect(1200, 100, 1250, 2000), image.Rect(8, 2010, 1230, 2030)
	for name, test := range map[string]struct{ places, want []image.Rectangle }{
		"words of a line":            {[]image.Rectangle{image.Rect(10, 10, 50, 30), image.Rect(80, 12, 140, 30)}, []image.Rectangle{image.Rect(10, 10, 140, 30)}},
		"the items of a list":        {[]image.Rectangle{image.Rect(10, 10, 50, 30), image.Rect(10, 60, 90, 80), image.Rect(10, 110, 60, 130)}, []image.Rectangle{image.Rect(10, 10, 90, 130)}},
		"a column and what is below": {[]image.Rectangle{column, below}, []image.Rectangle{column, below}},
		"far apart":                  {[]image.Rectangle{image.Rect(10, 10, 50, 30), image.Rect(90, 10, 140, 30)}, []image.Rectangle{image.Rect(10, 10, 50, 30), image.Rect(90, 10, 140, 30)}},
	} {
		var got []image.Rectangle
		for _, p := range joined(test.places, picture) {
			got = append(got, p.Rect())
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
	many := make([]image.Rectangle, 20_000)
	for i := range many {
		many[i] = image.Rect(i%7*180, i/7*7, i%7*180+3, i/7*7+3)
	}
	start := time.Now()
	joined(many, picture)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("%d places took %v", len(many), took)
	}
}

func FuzzShown(f *testing.F) {
	f.Add(plans, strings.Replace(plans, "$20", "$25", 1), "Pricing\n$25 a month")
	f.Add("a\n\nb", "a\n\n|c", "|\nc\n+a")
	f.Fuzz(func(t *testing.T, before, after, shows string) {
		if !utf8.ValidString(before) || !utf8.ValidString(after) {
			return
		}
		w := watching(t, page(before))
		r := w.check(time.Hour, page(after))
		if r.Verdict != Changed {
			return
		}
		pieces, all := drawn(shows)
		for _, p := range r.On(pieces, all) {
			if p.Rect().Intersect(all) != p.Rect() && p.Height > 0 || p.Width <= 0 || p.Height < 0 {
				t.Errorf("a place %v in a picture of %v", p, all)
			}
		}
	})
}

// A long page that has little in common with its picture is looked through in little time.
func TestLongPagesAreLookedThrough(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	line := func() string {
		out := make([]string, 10)
		for i := range out {
			out[i] = "w" + strconv.Itoa(r.IntN(300))
		}
		return strings.Join(out, " ")
	}
	var before, after, shows []string
	for range 5_000 {
		before, after, shows = append(before, line()), append(after, line()), append(shows, line())
	}
	w := watching(t, page(strings.Join(before, "\n\n")))
	came := w.check(time.Hour, page(strings.Join(after, "\n\n")))
	pieces, all := drawn(strings.Join(shows, "\n"))
	start := time.Now()
	came.On(pieces, all)
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
}

// So is one that is made to take long: with as many words as a picture has at most, a list of
// as many new values as a difference holds, and many lines that went beside one of many words.
func TestPagesMadeToTakeLongAreLookedThrough(t *testing.T) {
	var pieces []Piece
	for y := range 5_000 {
		pieces = append(pieces, Piece{Text: strings.Repeat("1 ", 200), On: true, Place: Place{Y: y, Width: 10, Height: 1}})
	}
	r := &Result{Difference: &Difference{}, Held: Held{Content: Content{Markdown: strings.Repeat("1 ", 100_000)}}}
	for i := range 1_000 {
		title := "t" + strconv.Itoa(i)
		pieces[i].Text = title + " " + pieces[i].Text
		r.Difference.Entries = append(r.Difference.Entries, Entry{Key: title, Op: Turned,
			Fields: Values{"title": value(title), "price": jsontext.Value("7")}, Before: Values{"price": jsontext.Value("8")}})
	}
	for range 100_000 {
		r.Edits = append(r.Edits, Edit{Op: Removed, Text: "gone"})
	}
	start := time.Now()
	r.On(pieces, image.Rect(0, 0, 100, 5_000))
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
}
