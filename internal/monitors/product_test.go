package monitors

import (
	"fmt"
	"testing"
)

// offered is a page that says for machines what its product costs, in some currency, and
// whether it is there.
func offered(price, currency, availability string) map[string]string {
	return map[string]string{"/a": fmt.Sprintf(`<h1>Arc</h1><script type="application/ld+json">{"@type": "Product", "name": "Arc",
		"offers": {"price": %s, "priceCurrency": %q, "availability": "https://schema.org/%s"}}</script>`, price, currency, availability)}
}

func TestAProduct(t *testing.T) {
	const page = `"schedule": "every 1h", "notify": ["` + chat + `"], "page": {"product": true}`
	b := newBench(t, offered("64", "EUR", "OutOfStock"))
	b.put("m", `{"urls": ["@/a"], `+page+`}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.want("nothing happened", b.comes("m"), "")
	b.show(offered("49.5", "EUR", "InStock"))
	b.want("it is there, and cheaper", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "availability: out of stock → in stock\nprice: 64 → 49.50 EUR")
	b.show(offered("null", "EUR", "SoldOut"))
	b.want("it has gone, and its price", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "availability: in stock → sold out\ncurrency: EUR → nothing\nprice: 49.5 → nothing")
	b.show(map[string]string{"/a": "<h1>Arc</h1>"})
	b.want("a page that says nothing of it", b.comes("m")+b.comes("m")+b.comes("m"), "failed /a empty")
}

func TestConditionsOnAProduct(t *testing.T) {
	const page = `"schedule": "every 1h", "notify": ["` + chat + `"], "page": {"product": true}`
	b := newBench(t, offered("64", "EUR", "OutOfStock"))
	b.put("m", `{"urls": ["@/a"], `+page+`, "notify_when": ["price falls by 5%", "availability has 'in stock'"]}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.want("how they stand", b.judged("m"), "price falls by 5%: 64 EUR; availability has 'in stock': out of stock")
	b.show(offered("63", "EUR", "OutOfStock"))
	b.want("a little cheaper", b.comes("m"), "(changed /a)")
	b.show(offered("48", "EUR", "OutOfStock"))
	b.want("much cheaper", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "price falls by 5%: 64 → 48 EUR")
	b.show(offered("48", "EUR", "LimitedAvailability"))
	b.want("it is back", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "availability has 'in stock': out of stock → in stock, limited")

	// A shop shows its prices by where it thinks who asks is.
	b.show(offered("12", "KWD", "InStock"))
	b.want("another currency", b.comes("m"), "(changed /a)")
	b.want("nothing fell", b.judged("m"), "price falls by 5%: 12 KWD; availability has 'in stock': in stock, limited → in stock")
	b.show(offered("11", "KWD", "InStock"))
	b.want("in that one it does", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "price falls by 5%: 12 → 11 KWD")
	b.show(offered("null", "KWD", "SoldOut"))
	b.want("it has gone, and its price", b.comes("m"), "(changed /a), unclear /a")
	b.show(offered("9", "KWD", "InStock"))
	b.want("it is back, and cheaper than it was", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "price falls by 5%: there is nothing where price was looked for | price falls by 5%: 11 → 9 KWD\navailability has 'in stock': sold out → in stock\ncurrency: nothing → KWD")
}

func TestAConditionOnWhatAShopDoesNotSay(t *testing.T) {
	const page = `"schedule": "every 1h", "notify": ["` + chat + `"], "page": {"product": true}`
	b := newBench(t, offered("64", "EUR", ""))
	b.put("m", `{"urls": ["@/a"], `+page+`, "notify_when": ["availability has 'in stock'", "availability lacks 'in stock'", "price below 50 and availability has 'in stock'"]}`)
	b.want("the first check", b.comes("m"), "initial /a, unclear /a")
	b.tells()
	b.want("it is told", b.reads(), "availability has 'in stock': there is nothing where availability was looked for\navailability lacks 'in stock': there is nothing where availability was looked for")
	b.want("once", b.comes("m"), "")
	b.show(offered("64", "EUR", "InStock"))
	b.want("it says it", b.comes("m"), "changed /a")
	b.show(offered("null", "EUR", "SoldOut"))
	b.want("a price is not missed while it is sold out", b.comes("m"), "changed /a")
	b.want("and why", b.judged("m"), "availability has 'in stock': in stock → sold out; availability lacks 'in stock': in stock → sold out, met; price below 50 and availability has 'in stock': price 64 → nothing, availability in stock → sold out")
}

func TestAFieldInPlaceOfAProductsValue(t *testing.T) {
	b := newBench(t, map[string]string{"/a": offered("64", "EUR", "InStock")["/a"] + `<b>$20</b>`})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "page": {"product": true, "fields": {"price": "b"}}, "notify_when": ["price below 15"]}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.show(map[string]string{"/a": offered("60", "EUR", "InStock")["/a"] + `<b>$12</b>`})
	b.want("the field's", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "price below 15: $20 → $12")
}
