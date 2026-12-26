package changedetection

import (
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/extract"
)

// available are the words of schema.org for a product that can be had, as
// changedetection.io has them.
var available = []string{"InStock", "InStoreOnly", "LimitedAvailability", "OnlineOnly", "PreSale"}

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
	price := extract.Field{Selector: described, Path: new("offers.price")}
	asked := false // the user has said where the price is
	var lost []string
	for _, filter := range d.merged("include_filters") {
		in, ok := selector{}, false
		if language, expression := jsonFilter(filter); language != "" {
			to, exact := pathOf(language, expression)
			if ok = exact && to != ""; ok && !asked {
				price = extract.Field{Selector: described, Path: &to}
			}
		} else if in, ok = selectorOf(filter); ok && !asked {
			price = extract.Field{Selector: in.css, Attribute: in.attribute}
		}
		if asked = asked || ok; !ok {
			lost = append(lost, filter)
		}
	}
	if lost != nil {
		d.leave("include_filters", "webb has no counterpart of %s. Write it as a CSS selector for the field price", quoted(lost...))
	}
	follows, stock := by.is("follow_price_changes", false), by.text("in_stock_processing")
	var when []string
	switch stock {
	case "in_stock_only", "all_changes":
		d.field("stock", extract.Field{Selector: described, Path: new("offers.availability"), Required: true})
		when = append(when, "stock matches '(?i)"+strings.Join(available, "|")+"'")
		if stock == "all_changes" {
			var gone []string
			for _, word := range available {
				gone = append(gone, "stock lacks '"+word+"'")
			}
			when = append(when, strings.Join(gone, " and "))
		}
	}
	least, most := limit(by, "price_change_min"), limit(by, "price_change_max")
	percent := limit(by, "price_change_threshold_percent")
	if follows || when == nil {
		// Without a condition on it, a price that is not found has to be told of.
		price.Required = when == nil && least+most+percent == ""
		d.field("price", price)
	}
	if follows {
		moves := []string{"price falls", "price rises"}
		if percent != "" {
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
		}
		for _, move := range moves {
			for _, and := range within {
				when = append(when, move+and)
			}
		}
	}
	if !price.Required {
		d.NotifyWhen = when
	}
	if !follows && stock != "in_stock_only" && stock != "all_changes" {
		d.say("processor", "neither the price nor the stock was followed. webb follows the price")
	}
	d.say("processor", "price and stock are read where the page describes its product for search engines. If a check finds none there, the page may say them at the path offers.0.price, @graph.*.offers.price or offers.lowPrice, or in the elements [itemprop=price]@content or meta[property='product:price:amount']@content, and so for availability")
	if least+most != "" {
		d.say("price_change_min and price_change_max", "webb tells of a product that is back whatever its price")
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
