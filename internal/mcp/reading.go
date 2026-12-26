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
	keptFor     = time.Hour
)

// A reading is what a call read, in parts that each fit an answer. What pages say stands
// between lines with a mark that no page can know (docs/design/mcp.md, Answers).
type reading struct {
	mark string
	head string // what is said above every part

	more func(ctx context.Context, tell func(string)) error // adds what comes next, or ends the reading
	stop func()                                             // ends what still reads
	size atomic.Int64                                       // of all parts, in bytes

	mu     sync.Mutex
	parts  []string
	filled strings.Builder // the part being filled
	ended  bool            // there will be no more parts
	last   string          // what is said above the last part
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

// part returns the answer that is part n, once it is read. After patience it is what was
// read by then.
func (r *reading) part(ctx context.Context, n int, patience time.Duration, tell func(string)) (string, error) {
	waiting, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.ended && n > len(r.parts):
		return "", failure.New(failure.InvalidRequest, "part: there are %d, and no part %d", len(r.parts), n)
	case n > len(r.parts)+1:
		return "", failure.New(failure.InvalidRequest, "part: they are read in order, and the next one is %d", len(r.parts)+1)
	}
	for len(r.parts) < n {
		switch err := r.more(waiting, tell); {
		case ctx.Err() != nil: // nobody waits any longer
			r.stop()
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
		lines = append(lines, fmt.Sprintf("Part %d of %d. The same call with part: %d gives the next.", n, len(r.parts), n+1))
	case !last:
		lines = append(lines, fmt.Sprintf("Part %d. The same call with part: %d gives the next.", n, n+1))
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

// A shelf holds the readings whose parts may be asked for, the last used first.
type shelf struct {
	mu   sync.Mutex
	held []holding
}

type holding struct {
	*reading
	key  string // of the call that read it
	used time.Time
}

// put holds a reading, in place of an older one of the same call.
func (s *shelf) put(key string, r *reading, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.take(key, now); old != nil {
		old.stop()
	}
	s.hold(holding{r, key, now})
}

// get returns the reading of a call, nil when it is not held.
func (s *shelf) get(key string, now time.Time) *reading {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.take(key, now)
	if r != nil {
		s.hold(holding{r, key, now})
	}
	return r
}

// take takes a reading away. One that was not used for long is as good as none.
func (s *shelf) take(key string, now time.Time) *reading {
	at := slices.IndexFunc(s.held, func(h holding) bool { return h.key == key })
	if at < 0 {
		return nil
	}
	h := s.held[at]
	s.held = slices.Delete(s.held, at, at+1)
	if now.Sub(h.used) > keptFor {
		h.stop()
		return nil
	}
	return h.reading
}

// hold puts a reading first, and lets go of those there is no room or time for.
func (s *shelf) hold(first holding) {
	s.held = slices.Insert(s.held, 0, first)
	sum := int64(0)
	for i, h := range s.held {
		sum += h.size.Load()
		if i > 0 && (i >= maxReadings || sum > maxHeld || first.used.Sub(h.used) > keptFor) {
			for _, old := range s.held[i:] {
				old.stop()
			}
			s.held = slices.Delete(s.held, i, len(s.held))
			return
		}
	}
}
