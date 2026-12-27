package document

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// items are the lists of a page whose document has none, only paragraphs that say how deep
// in one they are.
type items struct {
	*page
	open []openList
}

// An openList is a list that is being written.
type openList struct {
	level int
	last  int // the number of its last item
}

// unnumbered is the number of an item in a list without numbers.
const unnumbered = -1

func (l openList) element() string {
	if l.last == unnumbered {
		return "ul"
	}
	return "ol"
}

// goesOn reports whether an item of a number belongs to the list.
func (l openList) goesOn(number int) bool {
	if number == unnumbered || l.last == unnumbered {
		return number == l.last
	}
	return number == l.last+1
}

// item writes an item. One that is deeper than the item before it is in a list within that
// one, however much deeper it is.
func (w *items) item(level, number int, text string) {
	for len(w.open) > 0 {
		if last := w.open[len(w.open)-1]; last.level < level || last.level == level && last.goesOn(number) {
			break
		}
		w.closeLists(len(w.open) - 1)
	}
	if len(w.open) > 0 && w.open[len(w.open)-1].level == level {
		w.tag("</li>\n")
		w.open[len(w.open)-1].last = number
	} else {
		list := openList{level, number}
		w.open = append(w.open, list)
		w.tag("<", list.element())
		if number != 1 && number != unnumbered {
			w.tag(` start="`, strconv.Itoa(number), `"`)
		}
		w.tag(">")
	}
	w.tag("<li>")
	w.move(text)
}

// numbered is the number of the next item of a level by the mark before it, such as "2.1"
// or "b)".
func (w *items) numbered(mark string, level int) int {
	digits := strings.FieldsFunc(mark, func(r rune) bool { return !unicode.IsDigit(r) })
	switch {
	case len(digits) > 0:
		if number, err := strconv.Atoi(digits[len(digits)-1]); err == nil {
			return number
		}
	case mark == "o" || !strings.ContainsFunc(mark, unicode.IsLetter):
		return unnumbered // the letter alone is a circle, as Word has it on the second level
	}
	for _, l := range slices.Backward(w.open) {
		if l.level == level && l.last != unnumbered {
			return l.last + 1
		}
	}
	return 1
}

// closeLists closes lists until so many are open.
func (w *items) closeLists(until int) {
	for len(w.open) > until {
		w.tag("</li></", w.open[len(w.open)-1].element(), ">\n")
		w.open = w.open[:len(w.open)-1]
	}
}

// paragraph ends the lists and writes a paragraph, or a heading when it has a level. One
// of a table of contents leads to other pages of the document, by their numbers.
func (w *items) paragraph(level int, contents bool, text string) {
	w.closeLists(0)
	element, before, after := "p", "", ""
	switch {
	case contents:
		before, after = "<nav>", "</nav>"
	case level > 0:
		element = "h" + strconv.Itoa(min(level, 6))
	}
	w.tag(before, "<", element, ">")
	w.move(text)
	w.tag("</", element, ">", after, "\n")
}

// numeral writes a number the way a heading or a list has it: as 1, a, A, i or I. It is
// empty for any other.
func numeral(format string, n int) string {
	switch {
	case format == "1" || n < 1 && format != "" || n > 1000:
		return strconv.Itoa(n)
	case format == "a" || format == "A":
		// After z comes aa, and then bb.
		return strings.Repeat(string(rune(format[0])+rune((n-1)%26)), (n-1)/26+1)
	case format == "i" || format == "I":
		var b strings.Builder
		for _, r := range []struct {
			value int
			sign  string
		}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
			for ; n >= r.value; n -= r.value {
				b.WriteString(r.sign)
			}
		}
		if format == "I" {
			return strings.ToUpper(b.String())
		}
		return b.String()
	}
	return ""
}
