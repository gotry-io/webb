package monitors

import (
	"encoding/json/v2"
	"maps"
	"slices"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/scrape"
)

// valuesOf are the fields of a page, and with them the values of its product, so that both
// are compared and awaited in the same way. A field stands in the place of a value with its
// name (docs/design/products.md, In a monitor).
func valuesOf(page *scrape.Page) compare.Values {
	if page.Product == nil {
		return page.Fields
	}
	out := page.Product.Values()
	maps.Copy(out, page.Fields)
	return out
}

// ofProduct are the names of the values that are the product's.
func (d *Definition) ofProduct() []string {
	if !d.Page.Product {
		return nil
	}
	var out []string
	for name := range new(extract.Product).Values() {
		if _, taken := d.Page.Fields[name]; !taken {
			out = append(out, name)
		}
	}
	return out
}

// prices are those of them that have a currency.
func (d *Definition) prices() []string {
	return slices.DeleteFunc(d.ofProduct(), func(name string) bool { return name != "price" && name != "price_to" })
}

// inCurrency says beside the prices that changed which currency they are in, for who reads
// of them.
func (d *Definition) inCurrency(now *compare.Content, difference *compare.Difference) {
	var currency string
	if difference == nil || json.Unmarshal(now.Fields["currency"], &currency) != nil {
		return
	}
	prices := d.prices()
	for i := range difference.Fields {
		if f := &difference.Fields[i]; slices.Contains(prices, f.Name) {
			f.Currency = currency
		}
	}
}
