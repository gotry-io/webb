package condition

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/compare"
)

// A watch is a page that is read again and again.
type watch struct {
	t          *testing.T
	conditions Conditions
	named      bool
	held       *compare.Content
	memory     Memory
}

func watching(t *testing.T, names Names, texts ...string) *watch {
	return &watch{t: t, conditions: parse(t, names, texts...), named: true}
}

// says reads the page and compares what came of the conditions: the findings that are met,
// and those that cannot be judged from now on, each on a line.
func (w *watch) says(now compare.Content, want ...string) Judgment {
	w.t.Helper()
	j := w.conditions.Judge(context.Background(), Reading{Before: w.held, Now: now, Entries: now.Entries, Named: w.named, Memory: w.memory})
	var got []string
	for _, f := range append(slices.DeleteFunc(slices.Clone(j.Findings), func(f Finding) bool { return !f.Met }), j.Unclear...) {
		got = append(got, f.String())
	}
	if !slices.Equal(got, want) {
		w.t.Errorf("%s %s: %q, want %q", now.Fields, now.Markdown, got, want)
	}
	if j.Told != slices.ContainsFunc(j.Findings, func(f Finding) bool { return f.Met }) && j.Wanted == nil {
		w.t.Errorf("told is %t, of %+v", j.Told, j.Findings)
	}
	w.held = &now
	// What is known is stored in between.
	text, err := json.Marshal(j.Memory)
	if err != nil {
		w.t.Fatal(err)
	}
	w.memory = Memory{}
	if err := json.Unmarshal(text, &w.memory); err != nil {
		w.t.Fatal(err)
	}
	return j
}

// fields are values by name, as in "price=$20, stock=In stock". One without a sign is of
// the price, and one that is empty is not there.
func fields(text string) compare.Content {
	c := compare.Content{Fields: compare.Values{}}
	for part := range strings.SplitSeq(text, "; ") {
		name, v, named := strings.Cut(part, "=")
		if !named {
			name, v = "price", part
		}
		if c.Fields[name] = jsontext.Value("null"); v != "" {
			c.Fields[name], _ = json.Marshal(v)
		}
	}
	return c
}

func TestALimit(t *testing.T) {
	w := watching(t, shop, "price below 500")
	w.says(fields("$520"))
	w.says(fields("$510"))
	w.says(fields("$500"))
	w.says(fields("$490"), "price below 500: $500 → $490")
	w.says(fields("$480"))
	w.says(fields("$1,480"))
	w.says(fields("$499.99"), "price below 500: $1,480 → $499.99")
	w = watching(t, shop, "price above 1000")
	w.says(fields("$1,100"), "price above 1000: $1,100")
	w.says(fields("$1,200"))
}

func TestFallsAndRises(t *testing.T) {
	w := watching(t, shop, "price falls")
	w.says(fields("$100"))
	w.says(fields("$99"), "price falls: $100 → $99")
	w.says(fields("$120"))
	w.says(fields("$110"), "price falls: $120 → $110")
	w.says(fields("$110.00"))

	w = watching(t, shop, "price rises")
	w.says(fields("$100"))
	w.says(fields("$99"))
	w.says(fields("$100"), "price rises: $99 → $100")

	// Small steps add up, whatever comes in between.
	w = watching(t, shop, "price falls by 5%", "price rises by 5%")
	w.says(fields("$100"))
	for _, price := range []string{"$99", "$98", "$99", "$97", "$96"} {
		w.says(fields(price))
	}
	w.says(fields("$95"), "price falls by 5%: $100 → $95")
	w.says(fields("$91"))
	w.says(fields("$90.25"), "price falls by 5%: $95 → $90.25")
	w.says(fields("$94"))
	w.says(fields("$94.77"), "price rises by 5%: $90.25 → $94.77")
	w.says(fields("$120"), "price rises by 5%: $94.77 → $120")
	w.says(fields("$114"), "price falls by 5%: $120 → $114")

	w = watching(t, shop, "price falls by 10")
	w.says(fields("$100"))
	w.says(fields("$90.01"))
	w.says(fields("$90"), "price falls by 10: $100 → $90")

	// Below zero a share is one of how much it was.
	w = watching(t, shop, "price falls by 50%")
	w.says(fields("-10"))
	w.says(fields("-14"))
	w.says(fields("-15"), "price falls by 50%: -10 → -15")
	w = watching(t, shop, "price rises by 10%")
	w.says(fields("0"))
	w.says(fields("0"))
	w.says(fields("1"), "price rises by 10%: 0 → 1")
}

func TestTexts(t *testing.T) {
	w := watching(t, shop, "stock has 'in  stock'", "stock lacks 'sold out'", `stock has '/^Only \d+ left$/'`)
	w.says(fields("stock=Sold out"))
	w.says(fields("stock=In Stock"), "stock has 'in  stock': Sold out → In Stock", "stock lacks 'sold out': Sold out → In Stock")
	w.says(fields("stock=In stock, 3 left"))
	w.says(fields("stock=Only 3 left"), `stock has '/^Only \d+ left$/': In stock, 3 left → Only 3 left`)
	w.says(fields("stock=Only 2 left"))
	w.says(fields("stock=SOLD OUT"))
	w.says(fields("stock="), "stock lacks 'sold out': SOLD OUT → nothing")
	w.says(fields("stock=In stock"), "stock has 'in  stock': nothing → In stock")

	// A value of JSON is looked at as it is written.
	w = watching(t, shop, "data has 'true'")
	w.says(compare.Content{Fields: compare.Values{"data": jsontext.Value("false")}})
	w.says(compare.Content{Fields: compare.Values{"data": jsontext.Value("true")}}, "data has 'true': false → true")
}

func TestThePage(t *testing.T) {
	page := func(text string) compare.Content { return compare.Content{Markdown: text} }
	w := watching(t, shop, "page has 'Recall of model 5*'", "page lacks 'free'", `page has '/^Version \d/'`)
	w.says(page("# News\n\nAll is [free](https://example.com/recall-of-model-5)"))
	w.says(page("# News\n\n- **Recall** of [model](https://example.com/a_\\(b\\)) 5\\*\n\nAll is free"), "page has 'Recall of model 5*'")
	w.says(page("## Version 2\n\n- **Recall** of model 5\\*\n- More"), "page lacks 'free'", `page has '/^Version \d/'`)
}

// What a page adds is what the difference says of it, and nothing while it stays as it is.
func TestWhatThePageAdds(t *testing.T) {
	c := parse(t, shop, "page adds", "page removes", "page adds 'Engineer'", "page removes '/^Engineer in/'", "page adds 'model_1 * 2'", "page adds 'Engineer' and price below 5", "page has 'Engineer'")
	added := func(lines ...string) (out []compare.Edit) {
		for _, line := range lines {
			out = append(out, compare.Edit{Op: compare.Added, Text: line})
		}
		return out
	}
	was, now := fields("$4"), fields("$4")
	was.Markdown, now.Markdown = "- Engineer in Bonn", "- Engineer in Bonn\n- Engineer in Rome"
	for name, test := range map[string]struct {
		reading Reading
		want    []int // the places of the conditions that are met
	}{
		"from the beginning":   {Reading{Now: now}, []int{6}},
		"a page that came":     {Reading{Now: now, New: true}, []int{0, 2, 5, 6}},
		"nothing changed":      {Reading{Before: &now, Now: now}, nil},
		"another one":          {Reading{Before: &was, Now: now, Edits: added("- **Engi**neer in Rome")}, []int{0, 2, 5}},
		"another thing":        {Reading{Before: &was, Now: now, Edits: added("- Cook")}, []int{0}},
		"what no reader sees":  {Reading{Before: &was, Now: now, Edits: added("![](https://example.com/engineer.png)")}, []int{0}},
		"one that went":        {Reading{Before: &now, Now: was, Edits: []compare.Edit{{Op: compare.Removed, Text: "- Engineer in Rome"}}}, []int{1, 3}},
		"one put differently":  {Reading{Before: &was, Now: now, Edits: append(added("Engineer, Rome"), compare.Edit{Op: compare.Removed, Text: "Engineer in Rome"})}, []int{0, 1, 2, 3, 5}},
		"in a block of code":   {Reading{Before: &was, Now: now, Edits: []compare.Edit{{Op: compare.Added, Text: "x = model_1 *  2 * y", Code: true}}}, []int{0, 4}},
		"the same in the text": {Reading{Before: &was, Now: now, Edits: added(`x = model\_1 \* 2 *y*`)}, []int{0, 4}},
	} {
		var got []int
		for i, f := range c.Judge(t.Context(), test.reading).Findings {
			if f.Met {
				got = append(got, i)
			}
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: %v are met, want %v", name, got, test.want)
		}
	}
	if a := parse(t, shop, "page adds", "page removes").Awaited(t.Context(), Memory{}); a.Page {
		t.Error("nothing is waited for, and what comes and goes is told each time")
	}
	if a := parse(t, shop, "page adds 'Engineer'").Awaited(t.Context(), Memory{}); !a.Page {
		t.Error("what is waited for is not told each time")
	}
}

func TestWhatMustBeSoTogether(t *testing.T) {
	w := watching(t, shop, "price below 500 and stock has 'In stock'")
	w.says(fields("$520; stock=In stock"))
	w.says(fields("$480; stock=Sold out"))
	w.says(fields("$480; stock=In stock"), "price below 500 and stock has 'In stock': price $480, stock Sold out → In stock")
	w.says(fields("$470; stock=In stock"))
	// It does not matter that there is no price for what is sold out.
	w.says(fields("; stock=Sold out"))
	w.says(fields("On request; stock=Sold out"))
	w.says(fields("On request; stock=In stock"), "price below 500 and stock has 'In stock': there is no number in “On request”")

	// Each fall below a limit, and one that waits for the stock.
	w = watching(t, shop, "price falls and price below 500")
	w.says(fields("$520"))
	w.says(fields("$510"))
	w.says(fields("$490"), "price falls and price below 500: $520 → $490")
	w.says(fields("$480"), "price falls and price below 500: $490 → $480")
	w.says(fields("$485"))
	w = watching(t, shop, "stock has 'In stock' and price falls by 5%")
	w.says(fields("$100; stock=Sold out"))
	w.says(fields("$90; stock=Sold out"))
	w.says(fields("$92; stock=In stock"), "stock has 'In stock' and price falls by 5%: stock Sold out → In stock, price $100 → $92")
}

func TestWhatIsNoNumber(t *testing.T) {
	w := watching(t, shop, "price falls by 5%")
	w.says(fields("$100"))
	w.says(fields("Sold out"), "price falls by 5%: there is no number in “Sold out”")
	w.says(fields("Coming soon"))
	w.says(fields("$97"))
	w.says(fields(""), "price falls by 5%: there is nothing where price was looked for")
	w.says(fields(""))
	w.says(fields("$95"), "price falls by 5%: $100 → $95")
	w.says(fields("$90 – $95"), "price falls by 5%: there are several numbers in “$90 – $95”")

	// From the beginning, or without having been one before.
	w = watching(t, shop, "price falls", "price below 20")
	w.says(fields("Contact us"), "price falls: there is no number in “Contact us”", "price below 20: there is no number in “Contact us”")
	w.says(fields("$15"), "price below 20: Contact us → $15")
	w.says(fields("$14"), "price falls: $15 → $14")

	// A page of a site that has no price is none of a shop.
	w = watching(t, shop, "price below 20")
	w.named = false
	w.says(fields("stock=x"))
	w.says(fields("stock=y"))
	w.says(fields("$15"), "price below 20: nothing → $15")
	w.says(fields("stock=y"), "price below 20: there is nothing where price was looked for")
	w = watching(t, shop, "price below 20")
	w.named = false
	w.says(fields("Contact us"), "price below 20: there is no number in “Contact us”")
}

func TestAConditionThatIsNew(t *testing.T) {
	w := watching(t, shop, "price falls")
	w.says(fields("$100"))
	w.says(fields("$90"), "price falls: $100 → $90")
	w.conditions = parse(t, shop, "price falls by 5%", "price below 95")
	w.says(fields("$90"))
	if len(w.memory.Page) != 1 {
		t.Errorf("a condition that is gone is remembered: %v", w.memory)
	}
	w.says(fields("$85"), "price falls by 5%: $90 → $85")
}

func TestNewEntries(t *testing.T) {
	posts := func(titles ...string) compare.Content {
		c := compare.Content{}
		for i, title := range titles {
			title, price, _ := strings.Cut(title, " for ")
			c.Entries = append(c.Entries, compare.Entry{Key: fmt.Sprint(i), Fields: compare.Values{"title": jsontext.Value(`"` + title + `"`), "price": jsontext.Value(`"` + price + `"`)}})
		}
		return c
	}
	w := watching(t, blog, "title has 'lamp' and price below 20", "title has '/^Go/'")
	j := w.says(posts("A lamp for $15", "A lamp for $25", "A chair for $10", "Go 1.27", "A lamp for free"), "title has 'lamp' and price below 20: there is no number in “free”", "title has '/^Go/'")
	if !slices.Equal(j.Wanted, []bool{true, false, false, true, true}) || !j.Told || j.Unclear != nil || j.Findings[0].Unclear == "" {
		t.Errorf("%+v", j)
	}
	if j = w.says(posts("A chair for $10")); j.Told || !slices.Equal(j.Wanted, []bool{false}) {
		t.Errorf("%+v", j)
	}
}

func TestWhatIsSaidOfAFinding(t *testing.T) {
	w := watching(t, shop, "price falls by 5%")
	w.says(fields("$1,299.00"))
	j := w.says(fields("$1,249.00"))
	got, err := json.Marshal(j.Findings)
	if want := `[{"condition":"price falls by 5%","met":false,"values":[{"name":"price","before":"$1,299.00","after":"$1,249.00","number":1249}]}]`; err != nil || string(got) != want {
		t.Errorf("%s, %v, want %s", got, err, want)
	}
	w = watching(t, shop, "stock has 'end'")
	j = w.says(fields("stock="+strings.Repeat("ä", 5000)+" end"), "stock has 'end': "+strings.Repeat("ä", 199)+"…")
	if len(j.Findings[0].Values[0].After) > 500 || j.Findings[0].Values[0].Before != nil {
		t.Errorf("%.600s", j.Findings[0].Values[0].After)
	}
}

func TestAFindingInWords(t *testing.T) {
	number := func(n float64) *float64 { return &n }
	value := func(name, old, is string, n *float64) Value {
		v := Value{Name: name, After: jsontext.Value(is), Number: n}
		if old != "" {
			v.Before = jsontext.Value(old)
		}
		return v
	}
	for _, test := range []struct {
		values       []Value
		text, beside string
	}{
		{[]Value{value("price", "", `"¥1,234,567"`, number(1234567))}, "a: ¥1,234,567", "a: ¥1,234,567 (read as 1234567)"},
		{[]Value{value("price", `"$59"`, `"$1,049"`, number(1049)), value("stock", `"In stock"`, `"In stock"`, nil)},
			"a: price $59 → $1,049, stock In stock", "a: price $59 → $1,049 (read as 1049), stock In stock"},
		{[]Value{value("price", `59`, `"59"`, number(59)), value("old", "null", "null", nil)}, "a: price 59, old nothing", "a: price 59 (read as 59), old nothing"},
		{nil, "a", "a"},
	} {
		f := Finding{Condition: "a", Values: test.values}
		if f.String() != test.text || f.WithNumbers() != test.beside {
			t.Errorf("%q and %q, want %q and %q", f.String(), f.WithNumbers(), test.text, test.beside)
		}
	}
	if f := (Finding{Condition: "a", Unclear: "there is no number", Values: []Value{value("price", "", `"b"`, nil)}}); f.WithNumbers() != "a: there is no number" {
		t.Errorf("%q", f.WithNumbers())
	}
}

// A product's values are asked for on each page, whether it says them or not.
func TestWhatAPageIsAlwaysAskedFor(t *testing.T) {
	names := Names{Fields: map[string]bool{"price": true, "stock": true, "badge": true}, Said: []string{"price", "stock"}}
	w := watching(t, names, "stock has 'in stock'", "stock lacks 'in stock'", "badge has 'new'", "price below 50 and stock has 'in stock'")
	w.says(fields("price=64; stock=; badge="), "stock has 'in stock': there is nothing where stock was looked for", "stock lacks 'in stock': there is nothing where stock was looked for")
	w.says(fields("price=48; stock=; badge="), "price below 50 and stock has 'in stock': there is nothing where stock was looked for")
	w.says(fields("price=48; stock=in stock; badge="), "stock has 'in stock': nothing → in stock", "price below 50 and stock has 'in stock': price 48, stock nothing → in stock")
	w.says(fields("price=; stock=sold out; badge="), "stock lacks 'in stock': in stock → sold out")

	w = watching(t, names, "stock changes")
	w.says(fields("price=64; stock="), "stock changes: there is nothing where stock was looked for")
	w.says(fields("price=48; stock="))
	w.says(fields("price=64; stock=in stock"), "stock changes: nothing → in stock")
	w.says(fields("price=64; stock="), "stock changes: in stock → nothing")
	w.says(fields("price=64; stock="))
}

// A price in another currency is no more and no less than the one before, and what is sold
// out often has neither.
func TestPricesAndTheirCurrency(t *testing.T) {
	names := Names{Fields: map[string]bool{"price": true, "currency": true}, Prices: []string{"price"}}
	w := watching(t, names, "price falls by 5%")
	price := func(amount, currency string) compare.Content {
		c := fields("price=; currency=" + currency)
		if amount != "" {
			c.Fields["price"] = jsontext.Value(amount)
		}
		return c
	}
	w.says(price("64", "EUR"))
	w.says(price("12", "KWD"))
	w.says(price("11", "KWD"), "price falls by 5%: 12 → 11 KWD")
	w.says(price("64", "EUR"))
	w.says(price("", ""), "price falls by 5%: there is nothing where price was looked for")
	w.says(price("48", "EUR"), "price falls by 5%: 64 → 48 EUR")
	w.says(price("", ""), "price falls by 5%: there is nothing where price was looked for")
	w.says(price("12", "KWD"))
	w.says(price("10", ""))
	w.says(price("9", ""), "price falls by 5%: 10 → 9")

	w = watching(t, names, "price changes")
	w.says(price("64", "EUR"))
	w.says(price("64", "USD"), "price changes: 64 USD")
	w.says(price("64", "USD"))
	w.says(price("48", "USD"), "price changes: 64 → 48 USD")
	w.says(price("12", "KWD"), "price changes: 12 KWD")
}

func TestAPriceIsShownWithItsCurrency(t *testing.T) {
	for price, want := range map[string]string{"9": "9 EUR", "12": "12 EUR", "0": "0 EUR", "9.5": "9.50 EUR", "0.99": "0.99 EUR", "1.125": "1.125 EUR", "null": "nothing"} {
		if got := compare.Priced(jsontext.Value(price), "EUR"); got != want {
			t.Errorf("%s: got %s, want %s", price, got, want)
		}
	}
	number := 1299.5
	f := Finding{Condition: "price below 1300", Values: []Value{{Name: "price", Before: jsontext.Value(`1310`), After: jsontext.Value(`1299.5`), Number: &number, Currency: "EUR"}}}
	if got := f.WithNumbers(); got != "price below 1300: 1310 → 1299.50 EUR" {
		t.Errorf("got %s", got)
	}
}
