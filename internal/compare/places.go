package compare

import (
	"crypto/sha256"
	"encoding/binary"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// speaks says whether a line says something by itself, wherever it stands under its
// headings: "Not supported" and "$20" do not.
func speaks(said string) bool { return strings.Contains(said, "](") || letters(said) >= 40 }

// A place is what a line says and what it says it of.
type place struct {
	id uint64
	on [2]int // the lines above that say what it speaks of, or none
}

const none = -1

// places gives each line a digest of what it says and what it says it of: the headings
// above it, the head of its table, the item its own belongs to, and the line that leads
// to its list. A line that says little by itself is taken with those before it, back to
// one that says more. Two lines with one digest say the same thing in either place, so a
// line that only moved between such places tells nothing.
func places(lines []line) []place {
	out := make([]place, len(lines))
	type parent struct{ depth, at int }
	var headings, items []parent
	above := func(of []parent, depth int) ([]parent, int) {
		for len(of) > 0 && of[len(of)-1].depth >= depth {
			of = of[:len(of)-1]
		}
		if len(of) == 0 {
			return of, none
		}
		return of, of[len(of)-1].at
	}
	id := func(at int) uint64 {
		if at == none {
			return 0
		}
		return out[at].id
	}
	of := func(said string, on ...int) place {
		said = tight(said)
		if len(on) == 1 {
			return place{digest(id(on[0]), said), [2]int{on[0], none}}
		}
		return place{digest(both(id(on[0]), id(on[1])), said), [2]int(on)}
	}
	var (
		section = none // the heading a line stands under
		label   = none // the last line of text that says of what the next ones speak
		list    = none // what leads to a list or a table, or its head
		last    form
		in      outline
	)
	loose, ends := unordered(lines)
	for i, l := range lines {
		f, before := in.next(l.said), i-1
		out[i] = of(l.said, before) // what says little, and code, goes with what is before it
		if items := ends[before]; f != item && items != nil {
			var all uint64 // the same in any order
			for _, at := range items {
				all += out[at].id
			}
			out[i].id = digest(all, tight(l.said))
		}
		if starts := f != last && (f == item || f == row); starts {
			list, items = label, nil
			if last == prose {
				list = before
			}
		}
		switch f {
		case heading:
			level := levelOf(l.said)
			headings, section = above(headings, level)
			out[i] = of(l.said, section)
			headings = append(headings, parent{level, i})
			section, label = i, i
		case item:
			depth := depthOf(l)
			var owner int
			items, owner = above(items, depth)
			// The place of a numbered item is part of what it says.
			if loose[i] || speaks(l.said) && !numbered.MatchString(l.said) {
				if owner == none {
					out[i] = of(l.said, section, list)
				} else {
					out[i] = of(l.said, owner)
				}
			}
			items = append(items, parent{depth, i})
		case row:
			if last != row {
				out[i] = of(l.said, section, list)
				list = i
			} else if named(l.said) {
				out[i] = of(l.said, list)
			}
		case prose:
			if speaks(l.said) {
				out[i] = of(l.said, section, label)
			}
			if !speaks(l.said) || strings.HasSuffix(l.said, ":") || strings.HasSuffix(l.said, "：") {
				label = i
			}
		}
		last = f
	}
	return out
}

// unordered finds the lists whose order says nothing, such as the tags of a post. These
// have no numbers before their items, each item says another thing, and says it in words:
// where there is an amount, or the same thing twice, an item may speak of the one before
// it, as "$20" does and "Not supported". It marks their items, and gives those of a list
// by the last line of it.
func unordered(lines []line) (loose []bool, ends map[int][]int) {
	type list struct {
		depth  int
		items  []int
		said   map[string]bool
		orders bool
	}
	loose, ends = make([]bool, len(lines)), map[int][]int{}
	var open []list
	end := func(depth, last int) { // of the lists that are deeper than this
		for len(open) > 0 && open[len(open)-1].depth > depth {
			l := open[len(open)-1]
			open = open[:len(open)-1]
			if l.orders || len(l.items) < 2 {
				continue
			}
			for _, i := range l.items {
				loose[i] = true
			}
			if len(open) == 0 {
				ends[last] = l.items
			}
		}
	}
	var in outline
	for i, l := range lines {
		f, depth := in.next(l.said), depthOf(l)
		if f != item {
			if depth == 0 {
				end(-1, i-1)
			}
			continue
		}
		end(depth, i-1)
		if len(open) == 0 || open[len(open)-1].depth < depth {
			open = append(open, list{depth: depth, said: map[string]bool{}})
		}
		in := &open[len(open)-1]
		said := tight(l.said)
		in.orders = in.orders || in.said[said] || amounts(l)
		in.said[said] = true
		in.items = append(in.items, i)
	}
	end(-1, len(lines)-1)
	return loose, ends
}

// coded begins with a currency's code, or with the sign for "times".
var coded = regexp.MustCompile(`^(?:x|` + currencies + `)\d`)

// amounts says whether a line has a number outside of its addresses that may be one of
// something, an amount of money among them. One that goes on from letters is part of a name, as
// in "Signature v3", "GPT-4o" and "Llama-3.1-8B", unless the line has nothing but a letter
// beside it: "v3" may be the version of what stands before.
func amounts(l line) bool {
	if slices.ContainsFunc(l.moments, func(m moment) bool { return m.alone }) {
		return true
	}
	said, named := target.ReplaceAllString(l.said, "]"), false
	if strings.ContainsFunc(said, func(r rune) bool { return unicode.Is(unicode.Sc, r) }) {
		return true
	}
	for word := range strings.FieldsFuncSeq(said, func(r rune) bool { return kindOf(r) != 'w' && !strings.ContainsRune(".,-_", r) }) {
		if !strings.ContainsFunc(word, unicode.IsDigit) {
			continue
		}
		if first, _ := utf8.DecodeRuneInString(word); !unicode.IsLetter(first) || coded.MatchString(word) {
			return true
		}
		named = true
	}
	return named && letters(said) < 3
}

func depthOf(l line) int { return len(l.text) - len(strings.TrimLeft(l.text, " \t")) }

// A mark is what a line is remembered by when it comes and goes.
type mark struct {
	here uint64 // with its context
	near uint64 // anywhere under its heading
}

// marks are kept apart from places so that they outlast most changes of the rest of the
// page.
func marks(lines []line) []mark {
	out := make([]mark, len(lines))
	var in outline
	section := ""
	for i, l := range lines {
		if in.next(l.said) == heading {
			section, _ = head(l.said, longLine)
		}
		said := l.said
		if len(l.moments) > 0 {
			said = plain(l.text) // an incident of another day is another one
		}
		out[i] = mark{digest(0, tight(context(lines, i, said))), digest(1, tight(section+"\n"+said))}
	}
	return out
}

// context is what a line says, with the two lines of words before it where that says
// little by itself.
func context(lines []line, at int, said string) string {
	if speaks(said) {
		return said
	}
	for before, n := at-1, 0; before >= max(0, at-5) && n < 2; before-- {
		if letters(lines[before].said) > 2 {
			said = lines[before].said + "\n" + said
			n++
		}
	}
	return said
}

// A form is what kind of a line of Markdown one is.
type form byte

const (
	prose form = iota
	heading
	item
	row
	fence // around code
	code
)

// An outline goes through a text line by line and says what each is.
type outline struct{ inCode bool }

func (o *outline) next(said string) form {
	mark, _, spaced := strings.Cut(said, " ")
	switch {
	case strings.HasPrefix(said, "```") || strings.HasPrefix(said, "~~~"):
		o.inCode = !o.inCode
		return fence
	case o.inCode:
		return code
	case spaced && len(mark) <= 6 && strings.Trim(mark, "#") == "":
		return heading
	case mark == "-" || mark == "*" || mark == "+" || spaced && mark == "1.":
		return item
	case strings.HasPrefix(said, "|"):
		return row
	}
	return prose
}

// levelOf is the level of a heading.
func levelOf(said string) int { return len(said) - len(strings.TrimLeft(said, "#")) }

// named says whether a table's row names what its values are of.
func named(row string) bool {
	filled := 0
	for cell := range strings.SplitSeq(row, "|") {
		if strings.TrimSpace(cell) != "" {
			filled++
		}
	}
	return filled > 1 && letters(row) >= 3
}

func both(a, b uint64) uint64 { return digest(a, string(binary.BigEndian.AppendUint64(nil, b))) }

func digest(of uint64, what string) uint64 {
	sum := sha256.Sum256(append(binary.BigEndian.AppendUint64(make([]byte, 0, 8+len(what)), of), what...))
	return binary.BigEndian.Uint64(sum[:])
}
