package compare

// filled gives bare readings the held lines that they lack: these may be what the page's
// scripts add (docs/design/monitoring.md, What is compared). A line that no reading has waits,
// and is taken to be gone once it has been missing for a day.
func (c *comparison) filled(held, first, second []line) (a, b []line) {
	known := marks(held)
	a, waits := c.fill(held, first, known, c.first.Bare)
	if b = second; c.second != nil {
		var also []lack
		b, also = c.fill(held, second, known, c.second.Bare)
		for i, l := range also {
			if l == there || waits[i] == there {
				waits[i] = there
			} else {
				waits[i] = max(waits[i], l)
			}
		}
	}
	tracked := 0 // of the lines that stand together
	for i, l := range waits {
		if l != given {
			tracked = 0
			continue
		}
		id := digest(known[i].here, "gone")
		if tracked++; tracked <= maxTracked {
			c.Waiting[id] = c.since(id)
		}
		c.setAside(Waiting, Line{Op: Removed, Text: held[i].text}).since(c.since(id))
		c.lacks = true
	}
	return a, b
}

// A lack says whether a reading lacks a held line.
type lack byte

const (
	there lack = iota
	gone
	given // it lacks it, and was given it
)

// fill gives a reading the held lines that it lacks if it is bare, but for those that others
// came in the place of.
func (c *comparison) fill(held, read []line, known []mark, bare bool) (out []line, lacks []lack) {
	lacks = make([]lack, len(held))
	at := 0
	for _, h := range diff(keys(held), keys(read)) {
		out = append(out, read[at:h.b0]...)
		at = h.b1
		went, came := held[h.a0:h.a1], read[h.b0:h.b1]
		to := pairs(went, came, true)
		alone, stood := 0, false
		for i, k := range to {
			lacks[h.a0+i] = gone
			if k < 0 {
				alone++
				stood = stood || c.stood(c.since(digest(known[h.a0+i].here, "gone")))
			}
		}
		if !bare || stood || alone <= len(came)-(len(went)-alone) {
			out = append(out, came...)
			continue
		}
		next := 0
		for i, k := range to {
			if k < 0 {
				lacks[h.a0+i] = given
				out = append(out, went[i])
				continue
			}
			out = append(out, came[next:k+1]...)
			next = k + 1
		}
		out = append(out, came[next:]...)
	}
	return append(out, read[at:]...), lacks
}
