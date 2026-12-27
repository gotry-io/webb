package extract

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/number"
)

// A Product is what a page says of the product it is about (docs/design/products.md), and
// only what it says. Its JSON is the API's.
type Product struct {
	Name         string   `json:"name,omitzero"`
	Price        *float64 `json:"price,omitzero"`
	PriceTo      *float64 `json:"price_to,omitzero"` // the highest, when there is more than one
	Currency     string   `json:"currency,omitzero"`
	Availability string   `json:"availability,omitzero"`
}

// Values are those of a product, by their names in its JSON, and null for what the page
// does not say. Without a product there are none.
func (p *Product) Values() Values {
	if p == nil {
		return nil
	}
	out := Values{"name": quoted(p.Name), "currency": quoted(p.Currency), "availability": quoted(p.Availability)}
	for name, n := range map[string]*float64{"price": p.Price, "price_to": p.PriceTo} {
		if n != nil {
			out[name] = written(*n)
		} else {
			out[name] = nil
		}
	}
	for name, v := range out {
		if v == nil {
			out[name] = null
		}
	}
	return out
}

func written(n float64) jsontext.Value {
	v, _ := json.Marshal(n) // it fails only on what is no number
	return v
}

// availabilities are the words of schema.org, in letters alone, and what is said for them:
// the best for who wants to buy it first.
var availabilities = []struct{ word, said string }{
	{"instock", "in stock"},
	{"limitedavailability", "in stock, limited"},
	{"onlineonly", "in stock, online only"},
	{"instoreonly", "in stock, in stores only"},
	{"presale", "pre-sale"},
	{"preorder", "pre-order"},
	{"madetoorder", "made to order"},
	{"backorder", "back order"},
	{"reserved", "reserved"},
	{"outofstock", "out of stock"},
	{"soldout", "sold out"},
	{"discontinued", "discontinued"},
}

// Places among the availabilities.
const (
	inStores  = 3  // the last in which it can be had now
	backOrder = 7  // the last in which it can be bought
	unsaid    = 99 // it is not said
)

// An offer is what a product, or a variant of it, can be had for, and whether it can be.
type offer struct {
	name         string   // the variant's
	addresses    []string // of the page it is on
	price        *big.Rat
	currency     string
	availability int
	priceNote    string // what a reader should know of how it is written
	stockNote    string
}

// A described is a product as one place on a page describes it.
type described struct {
	*thing
	name      string
	offers    []offer
	addresses []string
	keys      []string // what it has in common with other descriptions of the same product
	groups    []string // of variants, that it is or belongs to
}

// product takes the page's product from what the page says for machines.
func (r *reading) product() error {
	if _, err := r.whole(false); err != nil {
		return err
	}
	page := r.where()
	written, err := r.jsonLD()
	if err != nil {
		return err
	}
	marked, err := r.microdata()
	if err != nil {
		return err
	}
	var all [4][]described
	for i, t := range []*things{written, marked} {
		if all[i], all[i+2], err = t.products(); err != nil {
			return err
		}
	}
	tags := r.openGraph()
	listed := 0
	for i, found := range all {
		own := slices.Clone(found)
		own = slices.DeleteFunc(own, func(d described) bool { return d.listed })
		if listed += len(found) - len(own); len(own) == 0 {
			continue
		}
		if own = page.own(own); own == nil {
			return several(len(found))
		}
		var more []described
		if i == 0 {
			more = alike(own, all[1])
		}
		out, err := page.outcome(own, more)
		if err != nil {
			return err
		}
		if tags != nil {
			out.fill(tags)
		}
		return r.give(out)
	}
	switch {
	case tags != nil:
		return r.give(tags)
	case listed > 0:
		return several(listed)
	}
	why := "the page describes no product for machines, in JSON-LD, microdata or Open Graph"
	if written.broken {
		why += ", and what is there as JSON-LD is no JSON"
	}
	return failure.New(failure.Empty, "%s; fields can name the elements that show its price", why)
}

func several(n int) error {
	return failure.New(failure.Empty, "the page describes %d products and none as its own, as a list of them does", n)
}

// products are what a page describes as such, and whatever else it has offers for.
func (t *things) products() (products, others []described, err error) {
	seen := map[*thing]bool{}
	var found []*thing
	if err := t.find(func(one *thing) {
		if !seen[one] {
			found = append(found, one)
		}
		seen[one] = true
	}); err != nil {
		return nil, nil, err
	}
	for _, one := range found {
		product := one.is("Product", "ProductGroup", "ProductModel", "IndividualProduct", "SomeProducts")
		if !product && !one.has("offers") {
			continue
		}
		d := described{thing: one, name: one.text("name").text}
		if err := t.offers(one, "", nil, &d.offers); err != nil {
			return nil, nil, err
		}
		d.addresses = addressesOf(one)
		for _, o := range d.offers {
			d.addresses = append(d.addresses, o.addresses...)
		}
		if err := t.identify(&d); err != nil {
			return nil, nil, err
		}
		if product {
			products = append(products, d)
		} else {
			others = append(others, d)
		}
	}
	return products, others, nil
}

// addressesOf are those a thing says it has. An id that only names a place on this page is
// none.
func addressesOf(t *thing) []string {
	var out []string
	for _, a := range []string{t.text("url").text, t.id} {
		if a != "" && !strings.HasPrefix(a, "#") {
			out = append(out, a)
		}
	}
	return out
}

// identify says by what a product is known on the page.
func (t *things) identify(d *described) error {
	add := func(kind, text string) {
		if text != "" {
			d.keys = append(d.keys, kind+text)
		}
	}
	add("sku ", d.text("sku").text)
	add("gtin ", gtinOf(d.thing))
	add("mpn ", d.text("mpn").text)
	add("id ", d.id)
	add("name ", strings.ToLower(d.name))
	for _, s := range []string{d.text("productGroupID").text, d.text("inProductGroupWithID").text} {
		if s != "" {
			d.groups = append(d.groups, s)
		}
	}
	if d.is("ProductGroup") && d.id != "" {
		d.groups = append(d.groups, d.id)
	}
	return t.parts(d.thing, "isVariantOf", func(group *thing) error {
		for _, s := range []string{group.text("productGroupID").text, group.id} {
			if s != "" {
				d.groups = append(d.groups, s)
			}
		}
		return nil
	})
}

func gtinOf(t *thing) string {
	return strings.TrimLeft(t.text("gtin", "gtin14", "gtin13", "gtin12", "gtin8").text, "0")
}

// offers collects what a product and its variants can be had for. name and addresses are
// those of the product it is a variant of, for what it does not say itself.
func (t *things) offers(of *thing, name string, addresses []string, out *[]offer) error {
	if of.open {
		return nil
	}
	of.open = true
	defer func() { of.open = false }()
	if own := addressesOf(of); own != nil {
		addresses = own
	}
	if err := t.parts(of, "offers", func(o *thing) error { return t.offer(o, offer{name: name, addresses: addresses}, "", out) }); err != nil {
		return err
	}
	return t.parts(of, "hasVariant", func(v *thing) error { return t.offers(v, v.text("name").text, addresses, out) })
}

// offer collects one offer, or those that are taken together in it. is has what holds for
// it already, and currency is that of the offers it is one of.
func (t *things) offer(o *thing, is offer, currency string, out *[]offer) error {
	if o.open {
		return nil
	}
	o.open = true
	defer func() { o.open = false }()
	if url := o.text("url").text; url != "" {
		is.addresses = []string{url}
	}
	price, code := o.text("price"), o.text("priceCurrency").text
	if price.text == "" {
		var regular bool
		if err := t.parts(o, "priceSpecification", func(s *thing) error {
			kind := strings.ToLower(kindOf(s.text("priceType").text))
			if p := s.text("price"); p.text != "" && !s.has("validForMemberTier") && !notNow[kind] && (price.text == "" || regular) {
				price, code, regular = p, cmp.Or(s.text("priceCurrency").text, code), kind == "regularprice"
			}
			return nil
		}); err != nil {
			return err
		}
	}
	is.currency = cmp.Or(code, currency)
	is.availability, is.stockNote = availabilityOf(o.text("availability").text)
	if price.text != "" {
		is.price, is.currency, is.priceNote = priceOf(price, is.currency)
		*out = append(*out, is)
		return nil
	}
	// The offers that are taken together say more than what they come to.
	var parts []offer
	if err := t.parts(o, "offers", func(part *thing) error {
		return t.offer(part, offer{name: is.name, addresses: is.addresses}, is.currency, &parts)
	}); err != nil {
		return err
	}
	if slices.ContainsFunc(parts, func(p offer) bool { return p.price != nil }) {
		*out = append(*out, parts...)
		return nil
	}
	low, high := is, is
	low.price, low.currency, low.priceNote = priceOf(o.text("lowPrice", "highPrice"), is.currency)
	high.price, high.currency, _ = priceOf(o.text("highPrice", "lowPrice"), is.currency)
	if *out = append(*out, low); low.price != nil && high.price != nil && low.price.Cmp(high.price) != 0 {
		*out = append(*out, high)
	}
	return nil
}

// notNow are the prices that are not what a product costs now, by schema.org's priceType.
var notNow = map[string]bool{"strikethroughprice": true, "listprice": true, "msrp": true, "srp": true, "minimumadvertisedprice": true, "invoiceprice": true}

// availabilityOf is the place of what a page says among the availabilities, and what to
// say when it has none there.
func availabilityOf(text string) (int, string) {
	if text == "" {
		return unsaid, ""
	}
	word := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, kindOf(text))
	if word == "oos" { // Open Graph's
		word = "outofstock"
	}
	for i, a := range availabilities {
		if a.word == word {
			return i, ""
		}
	}
	return unsaid, "the availability is written as " + cited(text) + ", which is no word of schema.org"
}

// cited is a text as a sentence names it.
func cited(text string) string {
	const most = 100
	text = strings.Join(strings.Fields(text), " ")
	if all := []rune(text); len(all) > most {
		text = string(all[:most-1]) + "…"
	}
	return "“" + text + "”"
}

var (
	// currencyCode is a code of ISO 4217.
	currencyCode = regexp.MustCompile(`^[A-Za-z]{3}$`)
	// twofold is a number whose only sign can begin decimals and group thousands.
	twofold = regexp.MustCompile(`^[^\d.,]*[1-9]\d{0,2}[.,]\d{3}[^\d.,]*$`)
	// byThousand are the currencies that have three decimals.
	byThousand = []string{"BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"}
)

// priceOf reads a price and its currency. The note says what is wrong with them, or how
// else they could be read.
func priceOf(price said, currency string) (n *big.Rat, code, note string) {
	if price.text == "" {
		return nil, "", ""
	}
	if currencyCode.MatchString(currency) {
		code = strings.ToUpper(currency)
	} else if currency != "" {
		note = "the currency is written as " + cited(currency) + ", which is no code of ISO 4217"
	}
	thousandths := slices.Contains(byThousand, code)
	value := quoted(price.text)
	if bare := jsontext.Value(price.text); !price.shown && bare.Kind() == '0' && bare.IsValid() {
		value = bare
	}
	n, err := number.Of(value, !price.shown || thousandths)
	if err != nil || n.Sign() < 0 {
		return nil, "", "the price is written as " + cited(price.text) + ", which is none"
	}
	if twofold.MatchString(price.text) && !thousandths {
		other := new(big.Rat).Mul(n, big.NewRat(1000, 1))
		if n.IsInt() {
			other.Quo(n, big.NewRat(1000, 1))
		}
		note = fmt.Sprintf("the price is written as %s and read as %s, though it may be %s", cited(price.text), plainly(n), plainly(other))
	}
	return n, code, note
}

// plainly is a number with the decimals it needs.
func plainly(n *big.Rat) string {
	f, _ := n.Float64()
	return string(written(f))
}

// own are the descriptions of the page's own product among all it describes, nil when
// they are of several and none is said to be the page's.
func (p at) own(all []described) []described {
	fits := func(d described) fit {
		best := elsewhere
		for _, a := range d.addresses {
			how, _ := p.fits(a)
			best = max(best, how)
		}
		return best
	}
	var own []described
	for _, wanted := range []func(described) bool{
		func(d described) bool { return fits(d) == here },
		func(d described) bool { return fits(d) == near },
		func(d described) bool { return len(d.addresses) == 0 },
		func(described) bool { return true },
	} {
		if own = slices.DeleteFunc(slices.Clone(all), func(d described) bool { return !wanted(d) }); len(own) > 0 {
			break
		}
	}
	if len(alike(own[:1], own)) != len(own) {
		return nil
	}
	// The variants of a group can have pages of their own, and belong to it all the same.
	mine, groups := map[*thing]bool{}, map[string]bool{}
	for _, d := range own {
		mine[d.thing] = true
		for _, g := range d.groups {
			groups[g] = groups[g] || d.is("ProductGroup")
		}
	}
	for _, d := range all {
		if !mine[d.thing] && slices.ContainsFunc(d.groups, func(g string) bool { return groups[g] }) {
			own = append(own, d)
		}
	}
	return own
}

// alike are those that are of the same product as the first ones, or as one that is.
func alike(first, all []described) []described {
	known := map[string]bool{}
	learn := func(d described) {
		for _, k := range d.keys {
			known[k] = true
		}
		for _, g := range d.groups {
			known["group "+g] = true
		}
	}
	for _, d := range first {
		learn(d)
	}
	var out []described
	for _, d := range all {
		if slices.ContainsFunc(d.keys, func(k string) bool { return known[k] }) ||
			slices.ContainsFunc(d.groups, func(g string) bool { return known["group "+g] }) || d.thing == first[0].thing {
			learn(d)
			out = append(out, d)
		}
	}
	return out
}

// apart puts the descriptions of the same variant together. Two that give different
// numbers are two variants, and so are two with different names and no number in common.
func apart(all []described) [][]described {
	var out [][]described
	known := map[string]int{} // which of them has a key
	for _, d := range all {
		at := len(out)
		for _, k := range d.keys {
			if i, ok := known[k]; ok && !differ(out[i][0].thing, d.thing) {
				at = i
				break
			}
		}
		if at == len(out) {
			out = append(out, nil)
		}
		out[at] = append(out[at], d)
		for _, k := range d.keys {
			if _, ok := known[k]; !ok {
				known[k] = at
			}
		}
	}
	return out
}

// differ reports whether two products have different numbers of one kind.
func differ(a, b *thing) bool {
	other := func(a, b string) bool { return a != "" && b != "" && a != b }
	return other(a.text("sku").text, b.text("sku").text) || other(gtinOf(a), gtinOf(b))
}

// An outcome is what one description of a product comes to.
type outcome struct {
	name         string
	low, high    *big.Rat // nil when there is no price
	currency     string
	availability int
	chosen       bool // it is of the variants that the page's address names
	priceNote    string
	stockNote    string
	varied       string   // how its offers differ
	currencies   []string // that it is in, when these are several and there is no price for it
}

// fill takes what is missing from another description of the same product. What holds for
// all variants is not said of the one that is meant.
func (o *outcome) fill(more *outcome) {
	o.name = cmp.Or(o.name, more.name)
	if o.chosen && !more.chosen {
		return
	}
	if o.low == nil && more.low != nil {
		o.low, o.high, o.currency, o.priceNote = more.low, more.high, more.currency, more.priceNote
		o.varied = cmp.Or(o.varied, more.varied)
	}
	if o.availability == unsaid {
		o.availability = more.availability
		o.stockNote = cmp.Or(o.stockNote, more.stockNote)
	}
}

// outcome is what the descriptions of the page's product come to. more are such that say
// something only where these do not.
func (p at) outcome(own, more []described) (*outcome, error) {
	var said []*outcome
	if variants := apart(own); len(variants) == 1 {
		for _, d := range slices.Concat(own, more) {
			said = append(said, p.settle(d.offers))
		}
	} else {
		var all []offer
		for _, v := range variants {
			d := v[max(0, slices.IndexFunc(v, func(d described) bool { return priced(d.offers) }))]
			for _, o := range d.offers {
				o.name = cmp.Or(o.name, d.name)
				all = append(all, o)
			}
		}
		said = append(said, p.settle(all))
	}
	// A description with a price is one by the shop. Those of apps that show ratings have
	// none, and less care.
	out := said[max(0, slices.IndexFunc(said, func(o *outcome) bool { return o.low != nil }))]
	for _, s := range said {
		out.fill(s)
	}
	for _, d := range own {
		out.name = cmp.Or(out.name, d.name)
	}
	if out.low == nil {
		for _, s := range said {
			if len(s.currencies) > 1 {
				return nil, failure.New(failure.Empty, "the offers of the product are in several currencies, %s, and none is said to be this page's", strings.Join(s.currencies, " and "))
			}
		}
	}
	return out, nil
}

func priced(all []offer) bool {
	return slices.ContainsFunc(all, func(o offer) bool { return o.price != nil })
}

// choose takes the offers that the page's address names. chosen says that these are not
// all of them.
func (p at) choose(all []offer) (own []offer, chosen bool) {
	most, how, named := 0, make([]fit, len(all)), make([]int, len(all))
	for i, o := range all {
		for _, a := range o.addresses {
			if h, n := p.fits(a); h > how[i] || h == how[i] && n > named[i] {
				how[i], named[i] = h, n
			}
		}
		if how[i] == here {
			most = max(most, named[i])
		}
	}
	for i, o := range all {
		if most > 0 && how[i] == here && named[i] == most || most == 0 && (how[i] != elsewhere || len(o.addresses) == 0) {
			own = append(own, o)
		}
	}
	if len(own) == 0 {
		return all, false
	}
	return own, len(own) < len(all)
}

// settle is what offers come to: the lowest price of those in stock and the highest, and
// the best availability.
func (p at) settle(all []offer) *outcome {
	out := &outcome{availability: unsaid}
	if len(all) == 0 {
		return out
	}
	all, out.chosen = p.choose(all)
	if first := all[0].name; out.chosen && !slices.ContainsFunc(all, func(o offer) bool { return o.name != first }) {
		out.name = first
	}
	silent, best := false, unsaid // no availability is said of one of them
	for _, o := range all {
		silent, best = silent || o.availability == unsaid, min(best, o.availability)
		out.stockNote = cmp.Or(out.stockNote, o.stockNote)
		out.priceNote = cmp.Or(out.priceNote, o.priceNote)
	}
	if best <= backOrder || !silent {
		out.availability = best
	}
	from, codes := all, map[string]bool{}
	if has := slices.DeleteFunc(slices.Clone(all), func(o offer) bool { return o.price == nil || o.availability > inStores }); len(has) > 0 {
		from = has
	}
	for _, o := range all {
		if o.price != nil && o.currency != "" {
			codes[o.currency] = true
		}
	}
	if len(codes) > 1 {
		out.currencies = slices.Sorted(maps.Keys(codes))
		return out
	}
	for code := range codes {
		out.currency = code
	}
	for _, o := range from {
		if o.price == nil {
			continue
		}
		if out.low == nil || o.price.Cmp(out.low) < 0 {
			out.low, out.priceNote = o.price, o.priceNote
		}
		if out.high == nil || o.price.Cmp(out.high) > 0 {
			out.high = o.price
		}
	}
	out.varied = varied(all, len(from) < len(all))
	return out
}

// varied says what the values are of when offers differ, empty when they do not.
func varied(all []offer, stocked bool) string {
	first := all[0]
	if !slices.ContainsFunc(all, func(o offer) bool {
		return o.availability != first.availability || o.price != nil && first.price != nil && o.price.Cmp(first.price) != 0
	}) {
		return ""
	}
	of := ""
	if stocked {
		of = " of those in stock"
	}
	return "its variants or offers differ: price is the lowest" + of + ", price_to the highest, and availability the best of any"
}

// openGraph is what a page says of its product in the tags for social networks, nil when
// that is neither a price nor an availability.
func (r *reading) openGraph() *outcome {
	tags := map[string]string{}
	for n := range r.doc.Descendants() {
		if n.DataAtom != atom.Meta {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(cmp.Or(attribute(n, "property"), attribute(n, "name"))))
		if tags[name] == "" {
			tags[name] = strings.TrimSpace(attribute(n, "content"))
		}
	}
	first := func(names ...string) string {
		for _, name := range names {
			if tags[name] != "" {
				return tags[name]
			}
		}
		return ""
	}
	price := said{text: first("product:sale_price:amount", "product:price:amount", "og:price:amount"), shown: true}
	stock := first("product:availability", "og:availability")
	if price.text == "" && stock == "" {
		return nil
	}
	out := &outcome{name: strings.Join(strings.Fields(tags["og:title"]), " ")}
	out.low, out.currency, out.priceNote = priceOf(price, first("product:price:currency", "og:price:currency", "product:sale_price:currency"))
	out.high = out.low
	out.availability, out.stockNote = availabilityOf(stock)
	return out
}

// give writes what is known of the product into the result.
func (r *reading) give(o *outcome) error {
	if o.low == nil && o.availability == unsaid {
		about, why := failure.Said(""), failure.Said("")
		if o.name != "" {
			about = failure.Said(", " + cited(o.name) + ",")
		}
		if r.warn(failure.WarnProduct, o.priceNote, o.stockNote); r.out.Warnings != nil {
			why = failure.Said(": " + r.out.Warnings.String())
		}
		return failure.New(failure.Empty, "the page names a product%s and says neither its price nor whether it can be had%s", about, why)
	}
	out := &Product{Name: o.name, Currency: o.currency}
	if o.low != nil {
		low, _ := o.low.Float64()
		if out.Price = &low; o.high.Cmp(o.low) != 0 {
			high, _ := o.high.Float64()
			out.PriceTo = &high
		}
	}
	if o.availability != unsaid {
		out.Availability, o.stockNote = availabilities[o.availability].said, ""
	}
	r.out.Product = out
	r.warn(failure.WarnProduct, o.priceNote, o.stockNote, o.varied)
	return nil
}
