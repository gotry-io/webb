package compare

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
)

// from takes note of what the response says that is kept with what is held.
func (h *Held) from(source Content) {
	h.Source = nil
	source.Screenshot, source.Proxy = nil, ""
	names := table{}
	if !sameLines(names, h.Markdown, source.Markdown) || !sameValues(h.Fields, source.Fields) || !sameList(h.Entries, source.Entries) {
		h.Source = &source
	}
}

// Remade is what is held when c is made of the response that is kept with it, by other
// options or another webb. Where that response said something else than what is held, only
// what is made of it in another way than before becomes another. What was learned about the
// page stays, and so does what it looked like, which no response shows.
func (h Held) Remade(c Content) Held {
	was, before := h.Content, h.Source
	h.Content = c
	if before != nil {
		h.At = was.At
		h.Markdown = remadeText(before.Markdown, was.Markdown, c.Markdown)
		h.Fields = remadeValues(before.Fields, was.Fields, c.Fields)
		if before.Entries != nil && c.Entries != nil && sameList(before.Entries, c.Entries) {
			h.Entries = was.Entries
		}
		h.from(c)
	}
	h.Screenshot, h.Proxy = was.Screenshot, was.Proxy
	h.Memory.list(h.Entries, h.At)
	return h
}

// remadeText does to a held text what leads from before to after. A line that both the held
// one and after have something else for is after's.
func remadeText(before, held, after string) string {
	if after == "" {
		return "" // a text is not asked for
	}
	names := table{}
	was, has, is := names.lines(before), names.lines(held), names.lines(after)
	toHeld, made := diff(keys(was), keys(has)), diff(keys(was), keys(is))
	if len(made) == 0 {
		return held
	}
	gone := make([]bool, len(was)) // the lines that after lacks
	for _, h := range made {
		for i := h.a0; i < h.a1; i++ {
			gone[i] = true
		}
	}
	var out []line
	at := 0             // how far the held text is gone through
	lacks, both := 0, 0 // up to which line the held text has something else, and after as well
	for i := range len(was) + 1 {
		var own []line
		if len(toHeld) > 0 && toHeld[0].a0 == i {
			h := toHeld[0]
			toHeld, at = toHeld[1:], h.b1
			if slices.Contains(gone[h.a0:h.a1], true) {
				both = h.a1
			} else {
				own, lacks = has[h.b0:h.b1], h.a1
			}
		}
		out = append(out, own...)
		if len(made) > 0 && made[0].a0 == i {
			there := count(keys(own))
			for _, l := range is[made[0].b0:made[0].b1] {
				if there[l.key] == 0 {
					out = append(out, l)
				}
			}
			made = made[1:]
		}
		if i == len(was) || i < lacks {
			continue
		}
		l := was[i]
		if i >= both {
			l = has[at]
			at++
		}
		if !gone[i] {
			out = append(out, l)
		}
	}
	return join(out)
}

// remadeValues does so with values, each by its name.
func remadeValues(before, held, after Values) Values {
	out := maps.Clone(after)
	for name, is := range after {
		was, given := before[name]
		if old, ok := held[name]; ok && given && canonical(was) == canonical(is) {
			out[name] = old
		}
	}
	return out
}

func sameLines(names table, a, b string) bool {
	return a == b || slices.Equal(keys(names.lines(a)), keys(names.lines(b)))
}

func sameValues(a, b Values) bool {
	return maps.EqualFunc(a, b, func(v, w jsontext.Value) bool { return canonical(v) == canonical(w) })
}

// sameList reports whether two lists have the same entries, and say the same of each.
func sameList(a, b []Entry) bool {
	return slices.EqualFunc(a, b, func(x, y Entry) bool { return x.Key == y.Key && sameValues(x.Fields, y.Fields) })
}
