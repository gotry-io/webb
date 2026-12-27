package condition

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

var shop = Names{Page: true, Fields: map[string]bool{"price": false, "stock": false, "old price": false, "data": true}}
var blog = Names{Entries: map[string]bool{"title": false, "price": false}}
var listing = Names{Entries: map[string]bool{"title": false, "price": false}, Key: []string{"title"}}

func parse(t *testing.T, names Names, texts ...string) Conditions {
	t.Helper()
	c, err := Parse(texts, names)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestWhatAConditionIs(t *testing.T) {
	for _, text := range []string{
		"price falls", "price rises", "price falls by 5%", "price falls by 5 %", "price rises by 10", "price falls by 0.5%", "price below 500", "price above -499.90",
		"PRICE below 1", "price BELOW 1", "  price   below  500  ", `stock has "In stock"`, "stock has 'In stock'", "stock lacks 'Sold out'", "stock has '/^In stock$/'",
		"'old price' falls", "page has 'recall'", "page lacks '/recall|gone/i'", "page adds", "page removes", "page adds 'recall'", "page removes '/^Free/'", "page adds and page removes 'a'", "price below 5 and page adds", "price below 500 and stock has 'In stock' and page lacks ' and '", "stock has 'Editor''s choice'",
	} {
		names := shop
		if strings.HasPrefix(text, "PRICE") {
			names = Names{Fields: map[string]bool{"PRICE": false}}
		}
		if _, err := Parse([]string{text}, names); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
	for _, text := range []string{"price falls", "price changes", "entry appears", "ENTRY leaves", "entry changes", "entry leaves and price below 9", "entry changes and title has 'a'"} {
		if _, err := Parse([]string{text}, listing); err != nil {
			t.Errorf("of a list, %q: %v", text, err)
		}
	}
	if _, err := Parse([]string{"price changes", "price changes and stock has 'a'"}, shop); err != nil {
		t.Errorf("a value that changes: %v", err)
	}
	if _, err := Parse([]string{"price falls"}, Names{Page: true}); err == nil || !strings.Contains(err.Error(), `there is no "price": it begins with what it is about: "page", or a value that fields name, as in price=.price`) {
		t.Errorf("a value that no field names: %v", err)
	}
	if c, err := Parse(nil, shop); c != nil || err != nil {
		t.Errorf("none is %v, %v", c, err)
	}
	for text, want := range map[string]string{
		"":                                 `it begins with what it is about: one of "data", "old price", "price", "stock", "page"`,
		"prise falls":                      `there is no "prise": it begins with what it is about: one of`,
		"Price falls":                      `there is no "Price"`,
		"old price falls":                  `there is no "old"`,
		"price":                            "what is asked of price",
		"price drops":                      `"drops" is none of falls, rises, below, above, has, lacks and changes`,
		"price is below 500":               `"is" is none of`,
		"price below":                      "write a number behind below, as in 499.90",
		"price below €500":                 `"€500" is no number here: write it as in 499.90`,
		"price below 1,299":                `"1,299" is no number here`,
		"price below 5%":                   `"5%" is no number here`,
		"price below 1e999999999":          "is no number here",
		"price below '500'":                "is no number here",
		"price falls 5%":                   `"5%" is not understood: falls stands alone or goes on with by`,
		"price falls below 500":            `"below" is not understood: falls stands alone or goes on with by`,
		"price falls by":                   "write a number behind by, as in 5% or 10",
		"price falls by 0":                 "more than 0",
		"price falls by -5%":               "more than 0",
		"price below 500 stock has 'a'":    `"stock" is not understood: conditions that must be so together are joined by and`,
		"price below 500 and":              `it begins with what it is about: one of`,
		"price below 500 or stock has 'a'": `write them as two`,
		"stock has In stock":               "the text behind has stands in quotation marks, as in 'In stock'",
		"stock has":                        "the text behind has stands in quotation marks",
		`stock has /in stock/i`:            "the pattern behind has stands in quotation marks too",
		"stock has ''":                     "the text behind has: it is empty",
		"stock has '  '":                   "it is empty",
		`stock has '^v2\.'`:                "it looks like a pattern, which stands between slashes",
		"stock has 'In stock":              "a quotation mark is not closed",
		"stock has 'a'b":                   "is not understood",
		"stock has '/(/'":                  "the text behind has: /(/ is no regular expression",
		"stock has '" + strings.Repeat("a", 1000) + "'": "1,000 characters",
		"page below 5":      "a number is taken from a field",
		"page falls":        "a number is taken from a field",
		"page changes":      "is told without a condition",
		"page appears":      `"appears" is none of has, lacks, adds and removes`,
		"page adds recall":  "the text behind adds stands in quotation marks",
		"page adds 1":       "the text behind adds stands in quotation marks",
		"page removes ''":   "the text behind removes: it is empty",
		"price adds 'a'":    `"adds" is none of falls, rises, below, above, has, lacks and changes`,
		"price appears":     `"appears" is none of`,
		"entry appears":     `there is no "entry"`,
		"prise falls by 5%": `notify_when: "prise falls by 5%": there is no "prise"`,
	} {
		_, err := Parse([]string{"price falls", text}, shop)
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "notify_when: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want one with %s", text, err, want)
		}
	}
	for name, test := range map[string]struct {
		names      Names
		text, want string
	}{
		"what is asked of one":    {blog, "entry", "what is asked of entry: one of appears, leaves and changes"},
		"an entry's text":         {blog, "entry has 'a'", `"has" is none of appears, leaves and changes`},
		"how to begin":            {blog, "prise falls", `one of "price", "title", "entry"`},
		"the key changes":         {listing, "title changes", `an entry is known by title, so one with another title is another entry; name the field that stays the same`},
		"all is the key":          {Names{Entries: listing.Entries, Key: []string{"title", "price"}}, "price falls", "known by all of its fields, so one with another price is another entry"},
		"nothing can change":      {Names{Entries: listing.Entries, Key: []string{"title", "price"}}, "entry changes", "one with another value is another entry"},
		"two at once":             {listing, "price falls and entry leaves", "an entry that leaves does nothing else at once: write them as two"},
		"neither here nor there":  {listing, "entry appears and entry leaves", "write them as two"},
		"no page":                 {blog, "page has 'a'", "markdown in page.formats"},
		"a name in both":          {Names{Fields: blog.Entries, Entries: blog.Entries}, "title has 'a'", "both the page and its entries"},
		"an entry's and a page's": {Names{Fields: map[string]bool{"stock": false}, Entries: blog.Entries}, "title has 'a' and stock has 'b'", "about the page or about its entries"},
	} {
		if _, err := Parse([]string{test.text}, test.names); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want one with %s", name, err, test.want)
		}
	}
	if _, err := Parse(make([]string, MaxConditions+1), shop); err == nil || !strings.Contains(err.Error(), "at most 20") {
		t.Errorf("too many: %v", err)
	}
	if _, err := Parse([]string{"page has 'a'"}, Names{Fields: map[string]bool{"page": false}}); err != nil {
		t.Errorf("a field that is called page: %v", err)
	}
}
