package changedetection

import (
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/condition"
)

// looksAt are the switches of a watch that say which lines of a difference it looks at. Each is
// on unless somebody has turned it off.
var looksAt = []string{"filter_text_added", "filter_text_removed", "filter_text_replaced"}

// lines chooses the lines of the page that count.
func (d *draft) lines() {
	taken, parts := d.merged("extract_lines_containing"), d.merged("extract_text")
	switch {
	case !d.whole:
		for _, name := range []string{"extract_lines_containing", "extract_text"} {
			if len(d.merged(name)) > 0 {
				d.leave(name, "webb compares these values whole. A field takes a part of its value by match, as in match: /v([0-9.]+)/")
			}
		}
	case len(taken) > 0:
		d.include("extract_lines_containing", taken, func(text string) (string, bool) { return literally(text, true) })
		if len(parts) > 0 {
			d.leave("extract_text", "webb compares the lines whole that extract_lines_containing takes, and so tells more")
		}
	case len(parts) > 0 && d.include("extract_text", parts, lookedFor):
		d.say("extract_text", "webb compares these lines whole, and so tells more. A field takes only the part, once its element is named, as in page.fields: {version: 'h1 /v([0-9.]+)/'}")
	}
	d.ignore(len(parts) > 0)
}

// include compares only the lines with one of the texts, if webb can look for all of them.
func (d *draft) include(option string, texts []string, as func(string) (string, bool)) bool {
	written, lost := lookedForAll(texts, as)
	if lost != nil {
		d.inexact = true
		d.leave(option, "webb cannot look for %s, so it compares all lines", quoted(lost...))
		return false
	}
	d.Page.IncludeLines = written
	return true
}

// ignore leaves out the lines that say what the watch ignores. Where it takes parts out of
// lines, it ignores what these say, and not the lines.
func (d *draft) ignore(parts bool) {
	all := d.merged("ignore_text")
	for _, one := range d.backup.application.list("global_ignore_text") {
		if !slices.Contains(all, one) {
			all = append(all, one)
		}
	}
	switch {
	case all == nil:
		return
	case !d.whole:
		d.leave("ignore_text", "webb compares these values whole, also with %s in them", quoted(all...))
		return
	case parts:
		d.leave("ignore_text", "beside extract_text it is about the parts, and webb compares whole lines, also with %s in them", quoted(all...))
		return
	case d.Page.Product || d.Page.Fields != nil:
		d.leave("a part of ignore_text", "webb compares the values of fields whole")
	}
	written, lost := lookedForAll(all, lookedFor)
	d.Page.ExcludeLines = written
	if lost != nil {
		d.leave("ignore_text", "webb cannot look for %s, so lines with it are compared", quoted(lost...))
	}
}

// lookedForAll are texts as webb looks for them, and those it cannot look for.
func lookedForAll(texts []string, as func(string) (string, bool)) (written, lost []string) {
	for _, text := range texts {
		if what, ok := as(text); !ok {
			lost = append(lost, text)
		} else if !slices.Contains(written, what) {
			written = append(written, what)
		}
	}
	return written, lost
}

// edits has webb tell only of what is added, or only of what is removed, for a watch that
// does not look at the other. It reports whether it does, since nothing else is waited for
// then.
func (d *draft) edits() bool {
	var off []string
	for _, name := range looksAt {
		if !d.is(name, true) {
			off = append(off, name)
		}
	}
	added, removed := d.is("filter_text_added", true), d.is("filter_text_removed", true)
	switch {
	case off == nil:
		return false
	case !d.whole || d.Page.Product:
		d.leave(strings.Join(off, " and "), "webb tells of every change of these values")
		return false
	case added == removed:
		d.leave(strings.Join(off, " and "), "webb tells of every change. It can tell only of what is added, or only of what is removed, and a line that was replaced is both")
		return false
	case !d.is("filter_text_replaced", true):
		d.leave("filter_text_replaced", "for webb a line that was replaced is one that went and one that came, so it tells of it too")
	}
	about, told := "page adds", "added"
	if removed {
		about, told = "page removes", "removed"
	}
	var values []string
	for _, name := range d.subjects() {
		if name != "page" {
			values = append(values, name+" changes")
		}
	}
	d.NotifyWhen = append([]string{about}, values...)
	if triggers := d.merged("trigger_text"); len(triggers) > 0 {
		written, lost := lookedForAll(triggers, lookedFor)
		for i, what := range written {
			written[i] = about + " " + inQuotes(what)
		}
		written = append(written, values...)
		if _, err := condition.Parse(written, d.known()); lost != nil {
			d.leave("trigger_text", "webb tells of all that is %s, since it cannot look for %s", told, quoted(lost...))
		} else if err != nil {
			d.leave("trigger_text", "webb tells of all that is %s, since the conditions are more or longer than it takes", told)
		} else {
			d.NotifyWhen = written
		}
	}
	const others = "webb tells of what is %s, whatever else is there"
	if len(d.rules()) > 0 {
		d.leave("conditions", others, told)
	}
	if len(d.merged("text_should_not_be_present")) > 0 {
		d.leave("text_should_not_be_present", others, told)
	}
	return true
}

// noLines speaks of the options about lines where none are compared.
func (d *draft) noLines() {
	for _, name := range append([]string{"extract_lines_containing", "extract_text"}, looksAt...) {
		if len(d.merged(name)) > 0 || slices.Contains(looksAt, name) && !d.is(name, true) {
			d.leave(name, "no lines are compared here")
		}
	}
}
