package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/failure"
)

const (
	// maxPart is how much text an answer holds, in bytes: 7,500 to 10,000 tokens.
	maxPart     = 30_000
	maxHeld     = 32 << 20 // of text, in all readings together
	maxReadings = 100
	maxOpen     = 10 // crawls that have not ended
	keptFor     = time.Hour
)

// A reading is what a call read, in parts that each fit an answer. What pages say stands
// between lines with a mark that no page can know (docs/design/mcp.md, Answers). The mark
// also names the reading, for the calls that ask for its other parts.
type reading struct {
	mark string
	key  string // the tool and the options that read it
	head string // what is said above every part

	more func(ctx context.Context, tell func(string)) error // adds what comes next, or ends the reading
	stop func()                                             // ends what still reads
	open atomic.Bool                                        // something still reads for it
	size atomic.Int64                                       // of all parts, in bytes

	mu     sync.Mutex
	parts  []string
	filled strings.Builder // the part being filled
	ended  bool            // there will be no more parts
	last   string          // what is said above the last part

	// The shelf's own.
	users int       // calls that wait for a part
	used  time.Time // when the last of them was answered
}

func newReading() *reading { return &reading{mark: newMark(), stop: func() {}} }

// newMark is a number that nobody outside can know.
func newMark() string {
	random := make([]byte, 4)
	rand.Read(random)
	return hex.EncodeToString(random)
}

// between puts a text that is not webb's between lines with a mark.
func between(label, mark, text string) string {
	return fmt.Sprintf("<%s %s>\n%s\n</%s %s>", label, mark, text, label, mark)
}

// say adds webb's own words.
func (r *reading) say(words string) { r.filled.WriteString("\n" + words + "\n") }

// add adds what a page says, below webb's own words about it. It is divided when it does
// not fit one part.
func (r *reading) add(about, label, text string) {
	if r.filled.Len() > 0 && r.filled.Len()+len(text) > maxPart {
		r.seal()
	}
	for {
		var rest string
		if len(text) > maxPart {
			text, rest = cut(text, maxPart)
		}
		r.filled.WriteString("\n")
		if about != "" {
			r.filled.WriteString(about + "\n")
		}
		r.filled.WriteString(between(label, r.mark, text) + "\n")
		if rest == "" {
			return
		}
		r.say("The next part goes on from here.")
		r.seal()
		if about != "" && !strings.HasSuffix(about, continued) {
			about += continued
		}
		text = rest
	}
}

const continued = " (continued)"

// cut divides a text after at most size bytes: at the end of a paragraph, a line or a
// word, unless that leaves less than half.
func cut(text string, size int) (string, string) {
	for _, end := range []string{"\n\n", "\n", " "} {
		if at := strings.LastIndex(text[:size], end); at >= size/2 {
			return text[:at], text[at+len(end):]
		}
	}
	for !utf8.RuneStart(text[size]) {
		size--
	}
	return text[:size], text[size:]
}

// seal ends the part being filled.
func (r *reading) seal() {
	r.parts = append(r.parts, r.filled.String())
	r.size.Add(int64(r.filled.Len()))
	r.filled.Reset()
}

// end ends the reading with the part being filled.
func (r *reading) end(last string) {
	r.seal()
	r.ended, r.last = true, last
}

// outline has the first of several parts of a page say what headings are in each.
func (r *reading) outline() {
	if len(r.parts) < 2 {
		return
	}
	if in := contents(r.parts); in != "" {
		in = "\nWhat is in each part, … where there are more headings:\n" + between("contents", r.mark, in) + "\n"
		r.parts[0] = in + r.parts[0]
		r.size.Add(int64(len(in)))
	}
}

// name is what a call asks for a part by.
func (r *reading) name(n int) string { return fmt.Sprintf("%s-%d", r.mark, n) }

// part returns the answer that is part n, once it is read. After patience it is what was
// read by then. When ctx ends, what comes next is left to the next call.
func (r *reading) part(ctx context.Context, n int, patience time.Duration, tell func(string)) (string, error) {
	waiting, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.ended && n > len(r.parts):
		return "", failure.New(failure.InvalidRequest, "part: there are %d, and no part %d", len(r.parts), n)
	case n > len(r.parts)+1:
		return "", failure.New(failure.InvalidRequest, "part: they are read in order, and the next one is %s", r.name(len(r.parts)+1))
	}
	for len(r.parts) < n {
		switch err := r.more(waiting, tell); {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case waiting.Err() != nil:
			if r.filled.Len() == 0 {
				r.say("No new page has been read yet.")
			}
			r.seal()
		case err != nil:
			return "", err
		}
	}
	lines := []string{r.head}
	last := r.ended && n == len(r.parts)
	if last && r.last != "" {
		lines = append(lines, r.last)
	}
	switch {
	case last && n > 1:
		lines = append(lines, fmt.Sprintf("Part %d of %d.", n, n))
	case r.ended && !last:
		lines = append(lines, fmt.Sprintf("Part %d of %d. The same call with part: %s gives the next.", n, len(r.parts), r.name(n+1)))
	case !last:
		lines = append(lines, fmt.Sprintf("Part %d. The same call with part: %s gives the next.", n, r.name(n+1)))
	}
	return r.under(lines, r.parts[n-1]), nil
}

// whole is all of a reading that has ended, in one answer.
func (r *reading) whole() string { return r.under([]string{r.head}, strings.Join(r.parts, "")) }

// under is an answer: what is said above a text, and the text.
func (r *reading) under(lines []string, text string) string {
	if strings.Contains(text, r.mark) {
		lines = append(lines, "What the site says is between the lines marked "+r.mark+".")
	}
	return strings.Join(lines, "\n") + "\n" + text
}

// single reports whether a reading came whole in one part.
func (r *reading) single() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ended && len(r.parts) == 1
}

// A shelf holds the readings whose parts may be asked for, the last used first.
type shelf struct {
	mu   sync.Mutex
	held []*reading
}

// put holds a new reading for the call that began it, and reports whether there is room.
func (s *shelf) put(r *reading, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.users, r.used = 1, now
	s.held = slices.Insert(s.held, 0, r)
	return s.fit(now)
}

// get returns the reading of a mark for a call, nil when it is not held.
func (s *shelf) get(mark string, now time.Time) *reading {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fit(now)
	at := slices.IndexFunc(s.held, func(r *reading) bool { return r.mark == mark })
	if at < 0 {
		return nil
	}
	s.held[at].users++
	return s.held[at]
}

// leave ends a call's use of a reading, and with keep holds it for the next.
func (s *shelf) leave(r *reading, keep bool, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.users--
	r.used = now
	s.held = slices.DeleteFunc(s.held, func(h *reading) bool { return h == r })
	if keep {
		s.held = slices.Insert(s.held, 0, r)
	} else {
		r.stop()
	}
	s.fit(now)
}

// tidy lets go of the readings that nobody asked for in time.
func (s *shelf) tidy(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fit(now)
}

// fit lets go of the readings there is no room or time for, the last used first to stay.
// Those that a call waits for stay in any case, and it reports whether there is room for
// them.
func (s *shelf) fit(now time.Time) bool {
	size, readings, open := int64(0), 0, 0
	count := func(r *reading) {
		size += r.size.Load()
		readings++
		if r.open.Load() {
			open++
		}
	}
	for _, r := range s.held {
		if r.users > 0 {
			count(r)
		}
	}
	room := open <= maxOpen
	first := true
	s.held = slices.DeleteFunc(s.held, func(r *reading) bool {
		if r.users > 0 {
			return false
		}
		full := readings >= maxReadings || size+r.size.Load() > maxHeld && !first || r.open.Load() && open >= maxOpen
		first = false
		if full || now.Sub(r.used) > keptFor {
			r.stop()
			return true
		}
		count(r)
		return false
	})
	return room
}
