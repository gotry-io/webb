package compare

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
)

// speaks says whether a line says something by itself, wherever it stands under its
// headings: "Not supported" and "$20" do not.
func speaks(said string) bool { return strings.Contains(said, "](") || letters(said) >= 40 }

// places gives each line a digest of what it says and what it says it of: the headings
// above it, the head of its table, the item its own belongs to, and the line that leads
// to its list. A line that says little by itself is taken with those before it, back to
// one that says more. Two lines with one digest say the same thing in either place, so a
// line that only moved between such places tells nothing.
func places(lines []line) []uint64 {
	out := make([]uint64, len(lines))
	type parent struct {
		depth int
		id    uint64
	}
	var headings, items []parent
	above := func(of []parent, depth int) ([]parent, uint64) {
		for len(of) > 0 && of[len(of)-1].depth >= depth {
			of = of[:len(of)-1]
		}
		if len(of) == 0 {
			return of, 0
		}
		return of, of[len(of)-1].id
	}
	var (
		section uint64 // the heading a line stands under
		label   uint64 // the last line of text that says of what the next ones speak
		list    uint64 // what leads to a list or a table, or its head
		before  uint64
		last    form
		in      outline
	)
	for i, l := range lines {
		f := in.next(l.said)
		id := digest(before, l.said) // what says little, and code, goes with what is before it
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
			id = digest(section, l.said)
			headings = append(headings, parent{level, id})
			section, label = id, id
		case item:
			depth := len(l.text) - len(strings.TrimLeft(l.text, " \t"))
			var owner uint64
			if items, owner = above(items, depth); owner == 0 {
				owner = both(section, list)
			}
			// The place of a numbered item is part of what it says.
			if speaks(l.said) && !numbered.MatchString(l.said) {
				id = digest(owner, l.said)
			}
			items = append(items, parent{depth, id})
		case row:
			if last != row {
				id = digest(both(section, list), l.said)
				list = id
			} else if named(l.said) {
				id = digest(list, l.said)
			}
		case prose:
			if speaks(l.said) {
				id = digest(both(section, label), l.said)
			}
			if !speaks(l.said) || strings.HasSuffix(l.said, ":") || strings.HasSuffix(l.said, "：") {
				label = id
			}
		}
		out[i], before, last = id, id, f
	}
	return out
}

// A mark is what a line is remembered by when it comes and goes.
type mark struct {
	here uint64 // with the two lines of words before it, where it says little by itself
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
			section = l.said
		}
		said := l.said
		if len(l.moments) > 0 {
			said = plain(l.text) // an incident of another day is another one
		}
		with := said
		if !speaks(said) {
			for before, n := i-1, 0; before >= max(0, i-5) && n < 2; before-- {
				if letters(lines[before].said) > 2 {
					with = lines[before].said + "\n" + with
					n++
				}
			}
		}
		out[i] = mark{digest(0, with), digest(1, section+"\n"+said)}
	}
	return out
}

// A form is what kind of a line of Markdown one is.
type form byte

const (
	prose form = iota
	heading
	item
	row
	code
)

// An outline goes through a text line by line and says what each is.
type outline struct{ inCode bool }

func (o *outline) next(said string) form {
	mark, _, spaced := strings.Cut(said, " ")
	switch {
	case strings.HasPrefix(said, "```") || strings.HasPrefix(said, "~~~"):
		o.inCode = !o.inCode
		return code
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
