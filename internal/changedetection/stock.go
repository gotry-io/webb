package changedetection

import (
	"strconv"

	"github.com/gotry-io/webb/internal/extract"
)

// available is what an availability says of a product that changedetection.io takes to be
// in stock.
const available = "'in stock|pre-sale'"

// stock follows the price of a product, and whether it can be had.
func (d *draft) stock() {
	by := d.restock
	for _, group := range d.groups {
		if group.is("overrides_watch", false) {
			if by = group.object("processor_config_restock_diff"); by == nil {
				by = group.object("restock_settings")
			}
			break
		}
	}
	var price *extract.Field // where the user has said it is
	var lost []string
	for _, filter := range d.merged("include_filters") {
		var f *extract.Field
		if language, expression := jsonFilter(filter); language != "" {
			if to, exact := pathOf(language, expression); exact && to != "" {
				f = &extract.Field{Selector: described, Path: &to}
			}
		} else if in, ok := selectorOf(filter); ok {
			f = &extract.Field{Selector: in.css, Attribute: in.attribute}
		}
		if f == nil {
			lost = append(lost, filter)
		} else if price == nil {
			price = f
		}
	}
	if lost != nil {
		d.leave("include_filters", "webb has no counterpart of %s. Write it as a CSS selector for the field price", quoted(lost...))
	}
	follows, stock := by.is("follow_price_changes", false), by.text("in_stock_processing")
	switch stock {
	case "in_stock_only", "all_changes":
		d.NotifyWhen = append(d.NotifyWhen, "availability matches "+available)
		if stock == "all_changes" {
			d.NotifyWhen = append(d.NotifyWhen, "availability lacks 'in stock' and availability lacks 'pre-sale'")
		}
	default:
		if stock = ""; !follows {
			follows = true
			d.say("processor", "neither the price nor the stock was followed. webb follows the price")
		}
	}
	if d.Page.Product = stock != "" || price == nil; d.Page.Product {
		d.say("processor", "webb reads what the page says of its product for search engines. If a check finds nothing there, name the elements in place of page.product, under page.fields: price: .price, availability: .stock")
	}
	if !follows {
		return
	}
	if price != nil {
		d.field("price", *price)
	}
	least, most := limit(by, "price_change_min"), limit(by, "price_change_max")
	moves := []string{"price falls", "price rises"}
	if percent := limit(by, "price_change_threshold_percent"); percent != "" {
		moves = []string{"price falls by " + percent + "%", "price rises by " + percent + "%"}
	}
	within := []string{""}
	if least+most != "" {
		within = nil
		if least != "" {
			within = append(within, " and price below "+least)
		}
		if most != "" {
			within = append(within, " and price above "+most)
		}
		if stock != "" {
			d.say("price_change_min and price_change_max", "webb tells of a product that is back whatever its price")
		}
	}
	for _, move := range moves {
		for _, and := range within {
			d.NotifyWhen = append(d.NotifyWhen, move+and)
		}
	}
}

// limit is a number above 0 as a condition has it, empty when there is none.
func limit(o options, name string) string {
	n, ok := o.number(name)
	if !ok || n <= 0 || n > 1e12 {
		return ""
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}
