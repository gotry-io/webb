package changedetection

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/scrape"
)

// described is where a page describes its product for search engines.
const described = "script[type='application/ld+json']"

// compare chooses what is compared.
func (d *draft) compare() {
	own := d.text("processor")
	with := own
	has := func(o options) bool { return o.set("processor") }
	if by := d.decided("processor_group_mode", own != "" && own != "text_json_diff", has); by != nil {
		with = by.text("processor")
	}
	switch with {
	case "restock_diff":
		d.stock()
		for _, name := range []string{"trigger_text", "text_should_not_be_present", "ignore_text", "conditions"} {
			if d.set(name) {
				d.leave(name, "changedetection.io does not use it where it follows prices and stock either")
			}
		}
		d.noLines()
	case "image_ssim_diff":
		d.screenshot()
		d.noLines()
	default:
		if with != "" && with != "text_json_diff" {
			d.stop("processor", "webb has nothing like %s. As it stands here, it compares the text", quoted(with))
		}
		d.whole = true
		d.filters()
		d.remove()
		d.lines()
		if !d.edits() {
			d.conditions()
		}
		if d.Page.ExcludeLines != nil && d.NotifyWhen != nil {
			d.say("ignore_text", "webb leaves these lines out of the page, so notify_when does not find what stands in them")
		}
	}
	switch {
	case !d.whole:
		d.Page.Exclude = nil // what is taken by a path has no elements around it
	case len(d.Page.Include) == 0:
		d.Page.Content = scrape.All
	}
	if d.whole && (d.Page.Product || d.Page.Fields != nil) {
		d.Page.Formats = []string{scrape.Markdown}
	}
}

// screenshot compares what the page looks like, or the element that the first filter names.
func (d *draft) screenshot() {
	d.Page.Formats = []string{scrape.Screenshot}
	d.Page.FullPage = true
	if filters := d.merged("include_filters"); len(filters) > 0 {
		language, _ := jsonFilter(filters[0])
		in, ok := selectorOf(filters[0])
		if ok = ok && language == "" && in.attribute == ""; ok {
			d.Page.Include, d.Page.FullPage = []string{in.css}, false
		} else {
			d.leave("include_filters", "webb has no counterpart of %s, so the whole page is compared. Write it as a CSS selector under page.include", quoted(filters[0]))
		}
	}
	d.say("processor", "webb tells of each place that looks different, and asks for no share of the page. Where a box was drawn in changedetection.io, name an element in it under page.include")
	for _, name := range []string{"trigger_text", "text_should_not_be_present", "ignore_text", "subtractive_selectors", "conditions"} {
		if d.set(name) {
			d.leave(name, "changedetection.io does not use it where it compares screenshots either")
		}
	}
}

// picture has messages show the page. Where screenshots are compared, they do so anyway.
func (d *draft) picture() {
	const name = "notification_screenshot"
	ofJSON := false
	for _, f := range d.Page.Fields {
		ofJSON = ofJSON || f.Selector == ""
	}
	switch kind := d.kind(); {
	case !d.is(name, false) || d.pictured():
	case d.Page.Method != "" || d.Page.Body != "":
		d.leave(name, "webb takes a picture of a page in the browser, which sends no POST")
	case ofJSON || kind == "json" || kind == "feed":
		d.leave(name, "webb takes a picture of a web page, and this is none")
	default:
		d.NotifyScreenshot = true
		d.say(name, "webb's picture is cut to what changed. Its server needs Chrome or Chromium for it, so take notify_screenshot out where there is none")
	}
}

// pictured reports whether screenshots are compared.
func (d *draft) pictured() bool { return slices.Contains(d.Page.Formats, scrape.Screenshot) }

// field adds a field under a name like the one given, and returns its name.
func (d *draft) field(name string, f extract.Field) string {
	name = strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(name), "_"), "_")
	if name == "" || name == "page" || len(name) > 50 {
		name = "value"
	}
	free := name
	for i := 2; ; i++ {
		if _, taken := d.Page.Fields[free]; !taken {
			break
		}
		free = name + "_" + strconv.Itoa(i)
	}
	if d.Page.Fields == nil {
		d.Page.Fields = map[string]extract.Field{}
	}
	d.Page.Fields[free] = f
	return free
}

// kind is what a watch's address answered with when it was last read: json, feed, html,
// or empty for all else.
func (d *draft) kind() string {
	switch kind := strings.ToLower(d.text("content-type")); {
	case strings.Contains(kind, "json"):
		return "json"
	case strings.Contains(kind, "rss"), strings.Contains(kind, "atom"), strings.Contains(kind, "xml") && !strings.Contains(kind, "html"):
		return "feed"
	case strings.Contains(kind, "html"):
		return "html"
	}
	return ""
}

// filters choose the parts of the page. When one of them has no counterpart, all of the
// page is compared.
func (d *draft) filters() {
	filters := d.merged("include_filters")
	if d.text("track_ldjson_price_data") == "accepted" {
		d.Page.Product = true
		d.say("track_ldjson_price_data", "what the page says of its product for search engines is compared: name, price, currency and availability")
	}
	kind := d.kind()
	var lost []string
	for _, filter := range filters {
		if language, expression := jsonFilter(filter); language != "" {
			d.jsonField(language, expression, filter, kind)
			continue
		}
		if kind == "feed" {
			d.inexact = true
			d.leave("include_filters", "webb compares the text of a feed's entries, and not its XML: %s. In place of the page's text, page.entries: {} tells of each new entry and of nothing else", quoted(filter))
			continue
		}
		in, ok := selectorOf(filter)
		if !ok {
			lost = append(lost, filter)
			continue
		}
		if in.attribute != "" {
			d.field(in.attribute, extract.Field{Selector: in.css, Attribute: in.attribute})
			d.say("include_filters", "%s is a field, of the first element that matches", quoted(filter))
			continue
		}
		d.Page.Include = append(d.Page.Include, in.css)
	}
	if lost != nil {
		d.inexact = true
		d.leave("include_filters", "webb has no counterpart of %s, so the whole page is compared. Write it as a CSS selector under page.include", quoted(lost...))
	}
	if d.inexact {
		d.Page.Include = nil
	}
	d.whole = !d.Page.Product && d.Page.Fields == nil || d.Page.Include != nil || lost != nil
}

// jsonField takes a value from JSON, which is the response or stands in the page.
func (d *draft) jsonField(language, expression, filter, kind string) {
	to, exact := pathOf(language, expression)
	f := extract.Field{Path: &to}
	if kind == "html" {
		f.Selector = described
	}
	name := "json"
	if parts := strings.Split(to, "."); to != "" {
		for _, part := range slices.Backward(parts) {
			if strings.ContainsFunc(part, unicode.IsLetter) {
				name = part
				break
			}
		}
	}
	name = d.field(name, f)
	if !exact {
		d.inexact = true
		d.leave("a part of include_filters", "webb takes a value by names and positions only. In place of %s, the field %s is all that it is taken from", quoted(filter), name)
	}
}

// remove takes elements out of what is compared.
func (d *draft) remove() {
	if !d.whole {
		return
	}
	var all []string
	for _, group := range d.groups {
		all = append(all, group.list("subtractive_selectors")...)
	}
	all = append(all, d.list("subtractive_selectors")...)
	all = append(all, d.backup.application.list("global_subtractive_selectors")...)
	var lost, looser []string
	for _, filter := range all {
		out, ok := selectorOf(filter)
		if !ok || out.attribute != "" || out.ofText {
			lost = append(lost, filter)
			continue
		}
		if out.anyCase {
			looser = append(looser, filter)
		}
		d.exclude(out.css)
	}
	if lost != nil {
		d.inexact = true
		d.leave("subtractive_selectors", "webb has no counterpart of %s, so these elements are compared too. Write them as CSS selectors under page.exclude", quoted(lost...))
	}
	if looser != nil {
		d.say("subtractive_selectors", "webb looks for the text of %s in any case of its letters", quoted(looser...))
	}
}

func (d *draft) exclude(css string) {
	if !slices.Contains(d.Page.Exclude, css) {
		d.Page.Exclude = append(d.Page.Exclude, css)
	}
}
