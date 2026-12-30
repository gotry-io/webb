package changedetection

import (
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/gotry-io/webb/internal/content"
)

func TestSelectorsInCSS(t *testing.T) {
	for filter, want := range map[string]string{
		`.price > b`:                                   `.price > b`,
		`#id > div:nth-child(3) > h4`:                  `#id > div:nth-child(3) > h4`,
		`p:-soup-contains("Pro")`:                      `p:contains("Pro")`,
		`//*[@id="price"]/div[2]/span`:                 `#price > div:nth-of-type(2) > span`,
		`xpath://*[@id='price']/*[2]`:                  `#price > :nth-child(2)`,
		`/html/body//table[last()]`:                    `html > body table:last-of-type`,
		`xpath1:/html/body/div[1]/p`:                   `html > body > div:nth-of-type(1) > p`,
		`//div[contains(@class, "plan") and @data-id]`: `div[class*="plan"][data-id]`,
		`//div[contains(@class,'a')][@id='b']/text()`:  `div[class*="a"]#b`,
		`//div[starts-with(@id, "p-")]`:                `div[id^="p-"]`,
		`//div[@class="a \"b"]`:                        ``,
		`//div[@class='a "b\']`:                        `div[class="a \"b\\"]`,
		`//div[contains(., "Pro")]`:                    `div:contains("Pro")`,
		`//*[contains(text(), "Pro")]`:                 `:contains("Pro"):not(:has(:contains("Pro")))`,
		`//h1 | //h2/text()`:                           `h1, h2`,
		`//meta[@name="price"]/@content`:               `meta[name="price"]@content`,
		`//div[@class="a"][2]`:                         ``,
		`//div[2][@class="a"]`:                         `div:nth-of-type(2)[class="a"]`,
		`//div[@id="1"]`:                               `div[id="1"]`,
		`//div[@id=""]`:                                ``,
		`/div`:                                         ``,
		`(//div)[1]`:                                   ``,
		`//div/..`:                                     ``,
		`//div/following-sibling::p`:                   ``,
		`//re:match(//div, "a")`:                       ``,
		`//div[not(@class)]`:                           ``,
		`//div[count(p)=2]`:                            ``,
		`//div[@a or @b]`:                              ``,
		`//div[normalize-space()="a"]`:                 ``,
		`//a/@href | //b`:                              ``,
		`//`:                                           ``,
		`/`:                                            ``,
		`//div[`:                                       ``,
		`//div]`:                                       ``,
		`//div[contains(@class, "a"`:                   ``,
		"//div[@a=\"b\nc\"]":                           ``,
		`string(//h1)`:                                 ``,
		`div:is(.a, .b)`:                               `div:is(.a, .b)`,
		`//div[` + strings.Repeat("@a and ", 400) + `]`: ``,
	} {
		out, ok := selectorOf(filter)
		got := out.css
		if out.attribute != "" {
			got += "@" + out.attribute
		}
		if !ok {
			got = ""
		}
		if got != want {
			t.Errorf("%s: %s, want %s", filter, got, want)
		}
	}
}

// What the XPath takes, by hand, is what the selector takes.
func TestSelectorsTakeTheSameElements(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<body><div id="price" class="box plans"><div>a</div><p>b</p><div>c <span id="s1">d</span><span>e</span></div></div>
		<div class="plan" data-id="1"><b>Pro</b> f</div><div class="plan">Pro g <i>h</i></div><table><tr><td>i</td></tr></table></body>`))
	if err != nil {
		t.Fatal(err)
	}
	for xpath, want := range map[string]string{
		`//*[@id="price"]/div[2]/span`:                 "d|e",
		`//*[@id="price"]/*[2]`:                        "b",
		`//div[contains(@class, "plan") and @data-id]`: "Pro f",
		`//*[contains(text(), "Pro")]`:                 "Pro|Pro g h",
		`//div[contains(., "Pro")]`:                    "Pro f|Pro g h",
		`//span[last()]`:                               "e",
		`//span[1] | //i`:                              "d|h",
		`//td/text()`:                                  "i",
	} {
		out, ok := selectorOf(xpath)
		if !ok {
			t.Errorf("%s has no counterpart", xpath)
			continue
		}
		s, err := content.ParseSelector(out.css)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for n := range doc.Descendants() {
			if s.Match(t.Context(), n) {
				var text strings.Builder
				for in := range n.Descendants() {
					if in.Type == html.TextNode {
						text.WriteString(in.Data)
					}
				}
				got = append(got, text.String())
			}
		}
		if got := strings.Join(got, "|"); got != want {
			t.Errorf("%s, as %s: %s, want %s", xpath, out.css, got, want)
		}
	}
}

func TestPathsIntoJSON(t *testing.T) {
	type path struct {
		to    string
		exact bool
	}
	for filter, want := range map[string]path{
		`json:$`:                                {"", true},
		`json:$.offers[0].price`:                {"offers.0.price", true},
		`json:$['a.b']["c"].[2]`:                {`a\.b.c.2`, true},
		`json:$..price`:                         {"", false},
		`json:$.a..price`:                       {"a", false},
		`json:$.items[*].price`:                 {"items", false},
		`json:$.address[?(@.use="work")]`:       {"address", false},
		`json:$.a | $.b`:                        {"", false},
		"json:$.a.`parent`":                     {"", false},
		`jq:.`:                                  {"", true},
		`jq:.a.b[0]`:                            {"a.b.0", true},
		`jqraw:.["a b"].c`:                      {"a b.c", true},
		`jq:.items[] | select(.price > 10)`:     {"items", false},
		`jq:.items[].name`:                      {"items", false},
		`jq:.a, .b`:                             {"", false},
		`jq:.a + .b`:                            {"", false},
		`jq:{x: .a}`:                            {"", false},
		`json:$` + strings.Repeat(".a", 10_000): {strings.Repeat("a.", 9_999) + "a", true},
	} {
		language, expression := jsonFilter(filter)
		if to, exact := pathOf(language, expression); to != want.to || exact != want.exact {
			t.Errorf("%.60s: %.60s, %t; want %.60s, %t", filter, to, exact, want.to, want.exact)
		}
	}
	if language, _ := jsonFilter(".price"); language != "" {
		t.Errorf("a selector is taken for a filter on JSON: %s", language)
	}
}
