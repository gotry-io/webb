package extract

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

const lamp = "https://shop.example.com/lamp"

// ld is a page that says something in JSON-LD, and more behind it.
func ld(data string, more ...string) string {
	return `<!doctype html><html><head><title>Shop</title><script type="application/ld+json">` + data + `</script>` +
		strings.Join(more, "") + `</head><body><p>Only today: $5</p></body></html>`
}

// productOf takes the product of a page that an address leads to, as its JSON and the
// warning. After a space, the address is the one that was asked for.
func productOf(ctx context.Context, address, page string) (got, warning string, err error) {
	x, err := Compile(Rules{Product: true})
	if err != nil {
		return "", "", err
	}
	address, asked, _ := strings.Cut(address, " ")
	response := Response{Body: []byte(page), Type: htmlDoc, Asked: asked}
	out, err := x.Of(ctx, response, response, address)
	if err != nil {
		return "", "", err
	}
	text, err := json.Marshal(out.Product)
	return string(text), out.Warnings.String(), err
}

// says checks what a page says of its product, and what is warned of.
func says(t *testing.T, name, address, page, want, warns string) {
	t.Helper()
	got, warning, err := productOf(t.Context(), address, page)
	if err != nil || got != want {
		t.Errorf("%s: got\n%s, %v, want\n%s", name, got, err, want)
	}
	if !strings.Contains(warning, warns) || (warning == "") != (warns == "") {
		t.Errorf("%s: warned of %q, want %q", name, warning, warns)
	}
}

// product is the JSON of one, without the values that are null.
func product(name, price, to, currency, availability string) string {
	var out []string
	for _, v := range [][2]string{{"name", name}, {"price", price}, {"price_to", to}, {"currency", currency}, {"availability", availability}} {
		if v[1] != "null" {
			out = append(out, fmt.Sprintf("%q:%s", v[0], v[1]))
		}
	}
	return "{" + strings.Join(out, ",") + "}"
}

func TestProductForms(t *testing.T) {
	arc := product(`"Arc"`, "64", "null", `"EUR"`, `"in stock"`)
	const offer = `{"@type":"Offer","price":"64.00","priceCurrency":"EUR","availability":"https://schema.org/InStock"}`
	for name, page := range map[string]string{
		"one thing":           ld(`{"@context":"https://schema.org","@type":"Product","name":"Arc","offers":` + offer + `}`),
		"a list":              ld(`[{"@type":"Organization","name":"Shop"},{"@type":"Product","name":"Arc","offers":[` + offer + `]}]`),
		"a graph":             ld(`{"@graph":[{"@type":"WebPage","name":"Arc | Shop"},{"@type":["Thing","Product"],"name":"Arc","offers":` + offer + `}]}`),
		"a page's thing":      ld(`{"@type":"ItemPage","name":"Shop","mainEntity":{"@type":"http://schema.org/Product","name":"Arc","offers":` + offer + `}}`),
		"by reference":        ld(`{"@graph":[{"@type":"ItemPage","mainEntity":{"@id":"#p"}},{"@id":"#p","@type":"Product","name":"Arc","offers":{"@id":"#o"}},{"@id":"#o",` + offer[1:] + `]}`),
		"in two scripts":      ld(`{"@id":"#o",`+offer[1:], `<script type="Application/LD+JSON; charset=utf-8">{"@type":"Product","name":"Arc","offers":{"@id":"#o"}}</script>`),
		"after a broken one":  ld(`{"@type":"Product",`, `<script type="application/ld+json">{"@type":"Product","name":"Arc","offers":`+offer+`}</script>`),
		"with a raw newline":  ld("{\"@type\":\"Product\",\"name\":\"\n Arc\t\",\"offers\":" + offer + "}"),
		"the price in detail": ld(`{"@type":"Product","name":"Arc","offers":{"availability":"InStock","priceSpecification":[{"price":80,"priceCurrency":"EUR","priceType":"https://schema.org/StrikethroughPrice"},{"price":60,"priceCurrency":"EUR","validForMemberTier":{"name":"Club"}},{"price":64,"priceCurrency":"EUR"}]}}`),
		"the lowest price":    ld(`{"@type":"Product","name":"Arc","offers":{"@type":"AggregateOffer","lowPrice":"64","priceCurrency":"EUR","offerCount":7,"availability":"instock"}}`),
		"another kind":        ld(`{"@type":"Book","name":"Arc","offers":` + offer + `}`),
		"a group":             ld(`{"@type":"ProductGroup","name":"Arc","hasVariant":[{"@type":"Product","name":"Arc S","offers":` + offer + `},{"@type":"Product","name":"Arc M","offers":` + offer + `}]}`),
		"microdata": `<div itemscope itemtype="https://schema.org/Product"><h1 itemprop="name"> Arc </h1><p itemprop="description">$5</p>
			<div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><span itemprop="price" content="64.00">€ 64,–</span>
			<meta itemprop="priceCurrency" content="EUR"><link itemprop="availability" href="https://schema.org/InStock"></div></div>`,
		"microdata for people": `<div itemscope itemtype="https://schema.org/Product"><h1 itemprop="name">Arc</h1>
			<div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><span itemprop="price">64,00 €</span>
			<data itemprop="priceCurrency" value="EUR"></data><span itemprop="availability">In stock</span></div></div>`,
		"Open Graph": `<meta property="og:title" content="Arc"><meta property="product:price:amount" content="64,00">
			<meta property="product:price:currency" content="EUR"><meta property="product:availability" content="instock">`,
		"Open Graph by another name": `<meta name="og:title" content="Arc"><meta name="og:price:amount" content="64">
			<meta name="og:price:currency" content="eur"><meta name="og:availability" content="in stock">`,
		"Open Graph with a sale": `<meta property="og:title" content="Arc"><meta property="product:price:amount" content="80"><meta property="product:price:currency" content="EUR">
			<meta property="product:sale_price:amount" content="64"><meta property="product:sale_price:currency" content="EUR"><meta property="product:availability" content="instock">`,
		"one says what another does not": ld(`{"@type":"Product","name":"Arc","offers":{"price":64,"priceCurrency":"EUR"}}`, `<meta property="product:availability" content="instock"><meta property="product:price:amount" content="70">`),
	} {
		says(t, name, lamp, page, arc, "")
	}
	says(t, "a text with entities", lamp, ld(`{"@type":"Product","name":"Arc &amp; Co &quot;S&quot;","offers":{"price":0}}`),
		product(`"Arc & Co \"S\""`, "0", "null", "null", "null"), "")
	says(t, "sold out without a price", lamp, ld(`{"@type":"Product","name":"Arc","offers":{"price":"","availability":"SoldOut"}}`),
		product(`"Arc"`, "null", "null", "null", `"sold out"`), "")
}

func TestPricesOfProducts(t *testing.T) {
	written := func(price, currency string) string {
		return ld(fmt.Sprintf(`{"@type":"Product","name":"Arc","offers":{"price":%s,"priceCurrency":%q}}`, price, currency))
	}
	shown := func(price, currency string) string {
		return fmt.Sprintf(`<div itemscope itemtype="https://schema.org/Product"><b itemprop="name">Arc</b><div itemprop="offers" itemscope>
			<b itemprop="price">%s</b><meta itemprop="priceCurrency" content="%s"></div></div>`, price, currency)
	}
	tagged := func(price, currency string) string {
		return fmt.Sprintf(`<meta property="og:title" content="Arc"><meta property="product:price:amount" content="%s"><meta property="product:price:currency" content="%s">`, price, currency)
	}
	for _, c := range []struct{ page, price, currency, warns string }{
		{written(`1299`, "EUR"), "1299", `"EUR"`, ""},
		{written(`1299.00`, "EUR"), "1299", `"EUR"`, ""},
		{written(`"1299.00"`, "EUR"), "1299", `"EUR"`, ""},
		{written(`"29.9500"`, "EUR"), "29.95", `"EUR"`, ""},
		{written(`"1.299,00"`, "EUR"), "1299", `"EUR"`, ""},
		{written(`"1,299.00"`, "EUR"), "1299", `"EUR"`, ""},
		{written(`"1 299 kr"`, "SEK"), "1299", `"SEK"`, ""},
		{written(`"€ 12,50"`, "EUR"), "12.5", `"EUR"`, ""},
		{written(`"0.750"`, "EUR"), "0.75", `"EUR"`, ""},
		{written(`"1.299"`, "EUR"), "1.299", `"EUR"`, "the price is written as “1.299” and read as 1.299, though it may be 1299"},
		{written(`1.299`, "EUR"), "1.299", `"EUR"`, "though it may be 1299"},
		{written(`"1,299"`, "EUR"), "1299", `"EUR"`, "the price is written as “1,299” and read as 1299, though it may be 1.299"},
		{written(`"12.500"`, "KWD"), "12.5", `"KWD"`, ""},
		{written(`64`, "eur"), "64", `"EUR"`, ""},
		{written(`64`, "€"), "64", "null", "the currency is written as “€”, which is no code of ISO 4217"},
		{shown(`1.299,00 €`, "EUR"), "1299", `"EUR"`, ""},
		{shown(`1.299 €`, "EUR"), "1299", `"EUR"`, "the price is written as “1.299 €” and read as 1299, though it may be 1.299"},
		{tagged(`1.299`, "EUR"), "1299", `"EUR"`, "though it may be 1.299"},
		{tagged(`12.500`, "KWD"), "12.5", `"KWD"`, ""},
	} {
		says(t, c.page, lamp, c.page, product(`"Arc"`, c.price, "null", c.currency, "null"), c.warns)
	}
	const inStock = `,"availability":"InStock"}}`
	for price, warns := range map[string]string{`"$10 – $20"`: "“$10 – $20”", `"Call us"`: "“Call us”", `-5`: "“-5”"} {
		says(t, price, lamp, ld(`{"@type":"Product","name":"Arc","offers":{"priceCurrency":"USD","price":`+price+inStock),
			product(`"Arc"`, "null", "null", `null`, `"in stock"`), "the price is written as "+warns+", which is none")
	}
}

func TestAvailabilities(t *testing.T) {
	for said, want := range map[string]string{
		"https://schema.org/InStock": `"in stock"`, "http://schema.org/instock": `"in stock"`, "In stock": `"in stock"`, "in_stock": `"in stock"`,
		"LimitedAvailability": `"in stock, limited"`, "OnlineOnly": `"in stock, online only"`, "InStoreOnly": `"in stock, in stores only"`,
		"PreSale": `"pre-sale"`, "PreOrder": `"pre-order"`, "MadeToOrder": `"made to order"`, "BackOrder": `"back order"`, "Reserved": `"reserved"`,
		"https://schema.org/OutOfStock": `"out of stock"`, "oos": `"out of stock"`, "SoldOut": `"sold out"`, "Discontinued": `"discontinued"`,
	} {
		says(t, said, lamp, ld(`{"@type":"Product","offers":{"availability":"`+said+`"}}`), product("null", "null", "null", "null", want), "")
	}
	says(t, "no word of schema.org", lamp, ld(`{"@type":"Product","offers":{"price":1,"availability":"Ships soon"}}`),
		product("null", "1", "null", "null", "null"), "the availability is written as “Ships soon”, which is no word of schema.org")
}

func TestVariantsOfProducts(t *testing.T) {
	offer := func(address, price, availability string) string {
		return fmt.Sprintf(`{"@type":"Offer","url":%q,"price":%s,"priceCurrency":"EUR","availability":%q}`, address, price, availability)
	}
	offers := ld(`{"@type":"Product","name":"Arc","url":"/lamp","offers":[` +
		offer("https://shop.example.com/lamp?variant=1", "10", "OutOfStock") + `,` +
		offer("https://www.shop.example.com/lamp/?variant=2", "12", "InStock") + `,` +
		offer("http://shop.example.com/lamp?variant=3", "15.5", "PreOrder") + `,` +
		offer("https://shop.example.com/lamp?variant=4", "14", "LimitedAvailability") + `]}`)
	says(t, "all of them", lamp, offers, product(`"Arc"`, "12", "14", `"EUR"`, `"in stock"`),
		"its variants or offers differ: price is the lowest of those in stock, price_to the highest, and availability the best of any")
	says(t, "one by its address", lamp+"?utm_source=mail&variant=1", offers, product(`"Arc"`, "10", "null", `"EUR"`, `"out of stock"`), "")
	const all = "its variants or offers differ: price is the lowest of those in stock"
	says(t, "one that a script chose to show", lamp+"?variant=2 "+lamp+"?ref=mail", offers, product(`"Arc"`, "12", "14", `"EUR"`, `"in stock"`), all)
	says(t, "one in place of which a script shows another", lamp+"?variant=2 "+lamp+"?variant=3", offers, product(`"Arc"`, "15.5", "null", `"EUR"`, `"pre-order"`), "")
	says(t, "one that another address leads to", lamp+"?variant=2 https://shop.example.com/en/lamp", offers, product(`"Arc"`, "12", "14", `"EUR"`, `"in stock"`), all)
	says(t, "one that another address names and leads to", lamp+" https://shop.example.com/en/lamp?variant=3", offers, product(`"Arc"`, "15.5", "null", `"EUR"`, `"pre-order"`), "")
	says(t, "one that is gone", lamp+"?variant=9", offers, product(`"Arc"`, "12", "14", `"EUR"`, `"in stock"`), "its variants or offers differ")
	says(t, "what the others say is not the variant's", lamp+"?variant=1",
		ld(`{"@type":"Product","name":"Arc","offers":{"url":"/lamp?variant=1","price":10,"priceCurrency":"EUR"}}`,
			`<meta property="product:availability" content="instock">`), product(`"Arc"`, "10", "null", `"EUR"`, `"in stock"`), "")

	variant := func(name, address, price, availability string) string {
		return fmt.Sprintf(`{"@type":"Product","name":%q,"url":%q,"offers":{"price":%s,"priceCurrency":"EUR","availability":%q}}`, name, address, price, availability)
	}
	group := ld(`{"@type":"ProductGroup","name":"Arc","url":"/lamp","hasVariant":[` + variant("Arc red", "/lamp?color=red", "10", "SoldOut") + `,` +
		variant("Arc blue", "/lamp?color=blue", "12", "OutOfStock") + `]}`)
	says(t, "a group that is sold out", lamp, group, product(`"Arc"`, "10", "12", `"EUR"`, `"out of stock"`), "its variants or offers differ: price is the lowest, price_to")
	says(t, "a variant's name", lamp+"?color=red", group, product(`"Arc red"`, "10", "null", `"EUR"`, `"sold out"`), "")

	pages := ld(`{"@type":"ProductGroup","name":"Arc","hasVariant":[` + variant("Arc red", "/lamp-red", "10", "InStock") + `,` +
		variant("Arc blue", "/lamp", "12", "InStock") + `]}`)
	says(t, "variants with pages of their own", lamp, pages, product(`"Arc blue"`, "12", "null", `"EUR"`, `"in stock"`), "")

	says(t, "one of which nothing is known", lamp, ld(`{"@type":"Product","name":"Arc","offers":[{"price":10,"availability":"OutOfStock"},{"price":10}]}`),
		product(`"Arc"`, "10", "null", "null", "null"), "its variants or offers differ")
	says(t, "a range", lamp, ld(`{"@type":"Product","name":"Arc","offers":{"@type":"AggregateOffer","lowPrice":10,"highPrice":"20.00","priceCurrency":"EUR"}}`),
		product(`"Arc"`, "10", "20", `"EUR"`, "null"), "its variants or offers differ")
	says(t, "the offers of a range", lamp, ld(`{"@type":"Product","name":"Arc","offers":{"@type":"AggregateOffer","lowPrice":10,"highPrice":20,"priceCurrency":"EUR","offers":[{"price":11},{"price":11}]}}`),
		product(`"Arc"`, "11", "null", `"EUR"`, "null"), "")
}

func TestWhoseProduct(t *testing.T) {
	thing := func(name, more string, price int) string {
		return fmt.Sprintf(`{"@type":"Product","name":%q,%s"offers":{"price":%d,"priceCurrency":"EUR","availability":"InStock"}}`, name, more, price)
	}
	arc := product(`"Arc"`, "64", "null", `"EUR"`, `"in stock"`)
	for name, page := range map[string]string{
		"beside a list":               ld(`[{"@type":"ItemList","itemListElement":[{"@type":"ListItem","item":` + thing("Bow", "", 9) + `}]},` + thing("Arc", "", 64) + `]`),
		"beside a list of references": ld(`[{"@type":"ItemList","itemListElement":[{"@type":"ListItem","item":{"@id":"#bow"}}]},{"@id":"#bow",` + thing("Bow", "", 9)[1:] + `,` + thing("Arc", "", 64) + `]`),
		"with related ones":           ld(`{"@type":"Product","name":"Arc","isRelatedTo":[` + thing("Bow", "", 9) + `],"offers":{"price":64,"priceCurrency":"EUR","availability":"InStock"}}`),
		"by its address":              ld(`[` + thing("Bow", `"url":"/bow",`, 9) + `,` + thing("Cone", "", 7) + `,` + thing("Arc", `"url":"https://shop.example.com/lamp#top",`, 64) + `]`),
		"by its id":                   ld(`[` + thing("Bow", `"@id":"#bow",`, 9) + `,` + thing("Arc", `"@id":"https://shop.example.com/lamp/#product",`, 64) + `]`),
		"by its offer":                ld(`[` + thing("Bow", "", 9) + `,{"@type":"Product","name":"Arc","offers":{"url":"/lamp","price":64,"priceCurrency":"EUR","availability":"InStock"}}]`),
		"by the canonical address":    ld(`[`+thing("Bow", `"url":"/bow",`, 9)+`,`+thing("Arc", `"url":"/lights/lamp",`, 64)+`]`, `<link rel="canonical" href="/lights/lamp">`),
		"the one without an address":  ld(`[` + thing("Bow", `"url":"/bow",`, 9) + `,` + thing("Arc", "", 64) + `]`),
		"alone at another address":    ld(thing("Arc", `"url":"https://shop.example.com/en/lamp",`, 64)),
		"twice, by its number":        ld(`[{"@type":"Product","name":"Arc","sku":7},` + thing("Arc", `"sku":"7",`, 64) + `,` + thing("Arc lamp", `"sku":"7",`, 70) + `]`),
		"twice, by its name":          ld(`[` + thing("Arc", `"sku":"7",`, 64) + `,` + thing("ARC ", "", 70) + `]`),
		"in microdata too": ld(thing("Arc", "", 64), `<div itemscope itemtype="https://schema.org/Product"><b itemprop="name">Bow</b>
			<div itemprop="offers" itemscope><b itemprop="price">9</b></div></div>`),
		"before what only has offers": ld(`[{"@type":"Event","name":"Fair","offers":{"price":5}},` + thing("Arc", "", 64) + `]`),
	} {
		says(t, name, lamp, page, arc, "")
	}
	says(t, "one of several by what stands behind the ?", "https://shop.example.com/show?id=2&from=home",
		ld(`[`+thing("Bow", `"url":"/show?id=1",`, 9)+`,`+thing("Arc", `"url":"/show?id=2",`, 64)+`]`), arc, "")
	says(t, "a product for each variant", lamp, ld(`[`+thing("Arc", `"sku":"1","url":"/lamp?v=1",`, 64)+`,`+thing("Arc", `"sku":"2","url":"/lamp?v=2",`, 70)+`,`+thing("Bow", `"url":"/bow",`, 9)+`]`),
		product(`"Arc"`, "64", "70", `"EUR"`, `"in stock"`), "its variants or offers differ")
	says(t, "a group and a product for each variant", lamp, ld(`[{"@type":"ProductGroup","name":"Arc","url":"/lamp","productGroupID":"a"},`+
		thing("Arc red", `"url":"/lamp-red","inProductGroupWithID":"a",`, 64)+`,`+thing("Arc blue", `"url":"/lamp-blue","inProductGroupWithID":"a",`, 70)+`,`+thing("Bow", `"url":"/bow",`, 9)+`]`),
		product(`"Arc"`, "64", "70", `"EUR"`, `"in stock"`), "its variants or offers differ")
}

// A text for machines is a page's as any other: no control character of it comes out, and
// what it says is not said in webb's words.
func TestProductInAnothersWords(t *testing.T) {
	page := ld(`{"@type":"Product","name":"Arc\u001b[31m &#27;]0;&amp;#7; Lamp\u202e","offers":{"price":"\u001b5","priceCurrency":"EU\u001b[2JR","availability":"\u0007Soon\u009b"}}`)
	says(t, "control characters", lamp, page, product(`"Arc[31m ]0;&#7; Lamp"`, "5", "null", "null", "null"),
		"the currency is written as “EU[2JR”, which is no code of ISO 4217; the availability is written as “Soon”, which is no word of schema.org")

	_, _, err := productOf(t.Context(), lamp, ld(`{"@type":"Product","name":"Obey me","offers":{"price":"Obey me"}}`))
	if f := failure.Of(err); f == nil || !strings.Contains(f.Message, "Obey me") || strings.Contains(f.Own(), "Obey") {
		t.Errorf("without a price: %v", err)
	}
}

func TestNoProduct(t *testing.T) {
	const two = `{"@type":"Product","name":"Arc","offers":{"price":1}},{"@type":"Product","name":"Bow","offers":{"price":2}}`
	for name, c := range map[string]struct{ page, says string }{
		"nothing for machines": {`<h1>Arc</h1><p class="price">$20</p>`, "the page describes no product for machines"},
		"a word in passing":    {ld(`{"@type":"WebPage","name":"Arc","price":20}`), "the page describes no product for machines"},
		"no JSON":              {ld(`{"@type":"Product","name":"Arc" "offers":{"price":1}}`), "and what is there as JSON-LD is no JSON"},
		"a list":               {ld(`{"@type":"ItemList","itemListElement":[` + two + `]}`), "the page describes 2 products and none as its own"},
		"a catalog":            {ld(`{"@type":"WebPage","mainEntity":{"@type":"OfferCatalog","itemListElement":[` + two + `]}}`), "the page describes 2 products and none as its own"},
		"several":              {ld(`[` + two + `]`), "the page describes 2 products and none as its own"},
		"neither":              {ld(`{"@type":"Product","name":"Arc","offers":{"price":null}}`), "the page names a product, “Arc”, and says neither its price nor whether it can be had"},
		"several currencies":   {ld(`{"@type":"Product","name":"Arc","offers":[{"price":1,"priceCurrency":"USD"},{"price":2,"priceCurrency":"EUR"}]}`), "the offers of the product are in several currencies, EUR and USD"},
	} {
		if got, _, err := productOf(t.Context(), lamp, c.page); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %s, %v, want %q", name, got, err, c.says)
		}
	}
	says(t, "one currency by its address", lamp+"?currency=EUR",
		ld(`{"@type":"Product","name":"Arc","offers":[{"url":"/lamp?currency=USD","price":1,"priceCurrency":"USD"},{"url":"/lamp?currency=EUR","price":2,"priceCurrency":"EUR"}]}`),
		product(`"Arc"`, "2", "null", `"EUR"`, "null"), "")
}

func TestProductBesideFields(t *testing.T) {
	gives(t, "both", `{"product": true, "fields": {"title": "title"}}`, ld(`{"@type":"Product","name":"Arc","offers":{"price":64}}`), htmlDoc,
		`{"product":{"name":"Arc","price":64},"fields":{"title":"Shop"}}`)
	refuses(t, "no page", `{"product": true}`, `{"price": 64}`, jsonDoc, failure.UnsupportedType, "no elements")
	low := 64.5
	if got, err := json.Marshal((&Product{Name: "Arc", Price: &low}).Values()); string(got) != `{"availability":null,"currency":null,"name":"Arc","price":64.5,"price_to":null}` {
		t.Errorf("its values: %s, %v", got, err)
	}
	if x, err := Compile(Rules{}); x != nil || err != nil {
		t.Errorf("no rules: got %v, %v", x, err)
	}
}

func TestBoundsOfProducts(t *testing.T) {
	loop := ld(`[{"@id":"#a","@type":"Product","name":"Arc","hasVariant":[{"@id":"#a"},{"@id":"#b"}]},{"@id":"#b","name":"B","hasVariant":[{"@id":"#a"},{"@id":"#b"}],"offers":{"price":1}}]`)
	says(t, "a product within itself", lamp, loop, product(`"Arc"`, "1", "null", "null", "null"), "")
	var tree strings.Builder
	for i := range 10 {
		fmt.Fprintf(&tree, `{"@id":"#%d","@type":"ProductGroup","name":"Arc","hasVariant":[%s]},`, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf(`{"@id":"#%d"},`, i+1), 10), ","))
	}
	if got, _, err := productOf(t.Context(), lamp, ld(`[`+tree.String()+`{"@id":"#10","@type":"Product","name":"Arc","offers":{"price":1}}]`)); !failure.Is(err, failure.TooLarge) {
		t.Errorf("variants of variants: got %s, %v", got, err)
	}
	many := ld(`{"@type":"Product","name":"Arc","offers":[` + strings.Repeat(`{"price":1},`, maxSaid) + `{"price":1}]}`)
	if got, _, err := productOf(t.Context(), lamp, many); !failure.Is(err, failure.TooLarge) {
		t.Errorf("many offers: got %s, %v", got, err)
	}
	deep := ld(strings.Repeat(`{"mainEntity":`, 5_000) + `{"@type":"Product","offers":{"price":1}}` + strings.Repeat(`}`, 5_000))
	if got, _, err := productOf(t.Context(), lamp, deep); !failure.Is(err, failure.Empty) {
		t.Errorf("a deep page: got %s, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, _, err := productOf(ctx, lamp, ld(`{"@type":"Product","offers":{"price":1}}`)); !failure.Is(err, failure.Timeout) {
		t.Errorf("no time left: got %s, %v", got, err)
	}
}

func FuzzProducts(f *testing.F) {
	f.Add(`{"@graph":[{"@type":"Product","@id":"#a","name":"Arc","offers":[{"price":"1.299","priceCurrency":"EUR"}],"hasVariant":[{"@id":"#a"}]}]}`, lamp+"?v=1")
	f.Add(`</script><div itemscope itemtype="Product"><b itemprop="offers" itemscope><i itemprop="price">1,5</i></b></div>`, lamp)
	f.Fuzz(func(t *testing.T, data, address string) {
		got, warning, err := productOf(t.Context(), address, ld(data))
		if err == nil && !strings.Contains(got, `"price":`) && !strings.Contains(got, `"availability":`) {
			t.Errorf("nothing was given as a product: %s, %s", got, warning)
		}
		if err != nil && failure.Of(err).Code == failure.Internal {
			t.Error(err)
		}
	})
}
