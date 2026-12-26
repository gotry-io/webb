package condition

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/compare"
)

// A Reading is what is known of a page when it was read.
type Reading struct {
	Before *compare.Content // what is held of it, nil when that is nothing
	Now    compare.Content  // what it is taken to say; the same when it did not change
	New    []compare.Entry  // its new entries
	Named  bool             // its user named the page, which then has the values asked for
	Memory Memory           // from the reading before
}

// Memory is what judging a page has to know of it from before, by the conditions' texts.
type Memory map[string]state

type state struct {
	// Marks are for each statement about a number that moves the value it moves from: the
	// highest since the condition was met, or the lowest.
	Marks []jsontext.Value `json:"marks,omitzero"`
	// Unclear says that the condition could not be judged, which is told once.
	Unclear bool `json:"unclear,omitzero"`
}

// A Judgment is what conditions say of a reading.
type Judgment struct {
	Findings []Finding // one for each condition
	Told     bool      // one of them is met
	Wanted   []bool    // of the new entries, those to be told; nil when no condition is about entries
	Unclear  []Finding // of those that cannot be judged from now on
	Memory   Memory
}

// A Finding is what became of a condition.
type Finding struct {
	Condition string  `json:"condition"`
	Met       bool    `json:"met"`
	Unclear   string  `json:"unclear,omitzero"` // why it cannot be judged
	Values    []Value `json:"values,omitzero"`  // that it is about
}

// A Value is one that a condition looked at.
type Value struct {
	Name   string         `json:"name"`
	Old    jsontext.Value `json:"old,omitzero"` // what it was compared with, nil when that is nothing
	New    jsontext.Value `json:"new"`
	Number *float64       `json:"number,omitzero"` // taken from New, where the condition is about one
}

// ReadAs is the number that was taken from a value, "" for none.
func (v Value) ReadAs() string {
	if v.Number == nil {
		return ""
	}
	return strconv.FormatFloat(*v.Number, 'f', -1, 64)
}

// String is a finding on one line for a person: the condition, and each value as it is,
// with what it was where that was another.
func (f Finding) String() string { return f.line(false) }

// WithNumbers is String with the number that was taken from a value beside it.
func (f Finding) WithNumbers() string { return f.line(true) }

func (f Finding) line(numbers bool) string {
	if f.Unclear != "" {
		return f.Condition + ": " + f.Unclear
	}
	var said []string
	for _, v := range f.Values {
		text := compare.ValueText(v.New)
		if v.Old != nil {
			if old := compare.ValueText(v.Old); old != text {
				text = old + " → " + text
			}
		}
		if number := v.ReadAs(); numbers && number != "" {
			text += " (read as " + number + ")"
		}
		if len(f.Values) > 1 {
			text = v.Name + " " + text
		}
		said = append(said, text)
	}
	if said == nil {
		return f.Condition
	}
	return f.Condition + ": " + strings.Join(said, ", ")
}

// Awaited is what the conditions are about.
func (c Conditions) Awaited() (a compare.Awaited) {
	for _, one := range c {
		for _, s := range one.all {
			switch {
			case one.ofEntries: // they are told once
			case s.name == "":
				a.Page = true
			default:
				a.Fields = append(a.Fields, s.name)
			}
		}
	}
	return a
}

// Judge says which conditions a reading meets. Those it has no time for are unclear.
func (c Conditions) Judge(ctx context.Context, r Reading) Judgment {
	j := Judgment{Memory: Memory{}}
	now := &side{Content: r.Now}
	before := &side{}
	if r.Before != nil {
		before.Content = *r.Before
	}
	for _, one := range c {
		if one.ofEntries {
			if j.Wanted == nil {
				j.Wanted = make([]bool, len(r.New))
			}
			f := one.amongEntries(ctx, r.New, j.Wanted)
			j.Findings = append(j.Findings, f)
			j.Told = j.Told || f.Met || f.Unclear != ""
			continue
		}
		was := r.Memory[one.text]
		f, next := one.ofPage(ctx, before, now, r, was)
		j.Findings = append(j.Findings, f)
		j.Told = j.Told || f.Met
		if next.Unclear && !was.Unclear {
			j.Unclear = append(j.Unclear, f)
		}
		if next.Unclear || next.Marks != nil {
			j.Memory[one.text] = next
		}
	}
	return j
}

// amongEntries looks for new entries that meet the condition. One that cannot be judged
// is told of too.
func (c *condition) amongEntries(ctx context.Context, entries []compare.Entry, wanted []bool) Finding {
	f := Finding{Condition: c.text}
	for i, e := range entries {
		is, why := c.ask(func(_ int, s *statement) (answer, string) { return s.of(ctx, value(e.Fields, s.name), nil, nil) })
		f.Met = f.Met || is == yes
		if is == unclear && f.Unclear == "" {
			f.Unclear = why
		}
		wanted[i] = wanted[i] || is != no
	}
	return f
}

// ofPage judges what the page says now, and gives what is to be known of it next time.
func (c *condition) ofPage(ctx context.Context, before, now *side, r Reading, was state) (Finding, state) {
	marks := make([]jsontext.Value, len(c.all))
	for i := range c.all {
		s := &c.all[i]
		if !s.moves() {
			continue
		}
		if i < len(was.Marks) {
			marks[i] = given(was.Marks[i])
		}
		if held := value(before.Fields, s.name); marks[i] == nil && s.numberOf(held) != nil {
			marks[i] = held
		}
	}
	is, why := c.ask(func(i int, s *statement) (answer, string) {
		v := value(now.Fields, s.name)
		if v == nil && s.numeric() && (r.Named || was.Unclear || value(before.Fields, s.name) != nil) {
			return unclear, "there is nothing where " + s.name + " was looked for"
		}
		return s.of(ctx, v, now, marks[i])
	})
	met := is == yes
	if met && r.Before != nil {
		then, _ := c.ask(func(i int, s *statement) (answer, string) {
			return s.of(ctx, value(before.Fields, s.name), before, marks[i])
		})
		met = then != yes
	}

	f := Finding{Condition: c.text, Met: met, Unclear: why}
	next := state{Unclear: is == unclear}
	for i := range c.all {
		s := &c.all[i]
		if s.name == "" {
			continue
		}
		v := value(now.Fields, s.name)
		n := s.numberOf(v)
		old := value(before.Fields, s.name)
		if marks[i] != nil {
			old = marks[i]
		}
		if s.moves() && n != nil && (met || marks[i] == nil || s.beyond(n, s.numberOf(marks[i]))) {
			marks[i] = v
		}
		if marks[i] != nil {
			next.Marks = marks
		}

		at := slices.IndexFunc(f.Values, func(v Value) bool { return v.Name == s.name })
		if at < 0 {
			at = len(f.Values)
			f.Values = append(f.Values, Value{Name: s.name, New: short(v)})
			if r.Before != nil {
				f.Values[at].Old = short(old)
			}
		} else if s.moves() && r.Before != nil {
			f.Values[at].Old = short(old)
		}
		if n != nil {
			number, _ := n.Float64()
			f.Values[at].Number = &number
		}
	}
	return f, next
}

// An answer says whether something is so.
type answer int8

const (
	no answer = iota
	unclear
	yes
)

// ask asks of each statement whether it is so. All have to be, and one that is not says
// enough: then it does not matter that another cannot be judged.
func (c *condition) ask(of func(i int, s *statement) (answer, string)) (is answer, why string) {
	is = yes
	for i := range c.all {
		one, reason := of(i, &c.all[i])
		if one == no {
			return no, ""
		}
		if one == unclear && is == yes {
			is, why = unclear, reason
		}
	}
	return is, why
}

// of says whether the statement is so of a value, nil for none, or of the text of a page.
// mark is the value that a number moves from, nil when there is none.
func (s *statement) of(ctx context.Context, v jsontext.Value, page *side, mark jsontext.Value) (answer, string) {
	so := func(is bool) (answer, string) {
		if is {
			return yes, ""
		}
		return no, ""
	}
	if !s.numeric() {
		var lines []string
		if s.name == "" {
			lines = page.text(ctx)
		} else if v != nil {
			lines = []string{textOf(v)}
		}
		found := slices.ContainsFunc(lines, func(line string) bool {
			return ctx.Err() != nil || s.in(ctx, line)
		})
		if ctx.Err() != nil {
			return unclear, "there is too much of it to look through in the time a page has"
		}
		return so(found != (s.verb == lacks))
	}
	if v == nil {
		return no, ""
	}
	n, err := numberIn(v, s.written)
	if err != nil {
		return unclear, err.Error()
	}
	switch s.verb {
	case below:
		return so(n.Cmp(s.number) < 0)
	case above:
		return so(n.Cmp(s.number) > 0)
	}
	from := s.numberOf(mark)
	if from == nil {
		return no, ""
	}
	by := new(big.Rat).Sub(n, from)
	if s.verb == falls {
		by.Neg(by)
	}
	least := new(big.Rat)
	if s.number != nil {
		least.Set(s.number)
	}
	if s.share {
		least.Mul(least, new(big.Rat).Abs(from))
		least.Quo(least, big.NewRat(100, 1))
	}
	return so(by.Sign() > 0 && by.Cmp(least) >= 0)
}

// longLine is a line that an expression is looked for in with an eye on the time.
const longLine = 10_000

// in says whether a line holds the text or matches the expression.
func (s *statement) in(ctx context.Context, line string) bool {
	switch {
	case s.expr == nil:
		return strings.Contains(strings.ToLower(line), s.text)
	case len(line) <= longLine:
		return s.expr.MatchString(line)
	}
	return s.expr.MatchReader(&timed{Reader: strings.NewReader(line), ctx: ctx})
}

// A timed text ends when its time does: an expression of 20 characters can take a fifth of
// a second for 10 KB.
type timed struct {
	*strings.Reader
	ctx  context.Context
	read int
}

func (t *timed) ReadRune() (rune, int, error) {
	if t.read++; t.read%256 == 0 && t.ctx.Err() != nil {
		return 0, 0, io.EOF
	}
	return t.Reader.ReadRune()
}

// numberOf is the number a value holds, nil when it holds none or the statement is not
// about one.
func (s *statement) numberOf(v jsontext.Value) *big.Rat {
	if v == nil || !s.numeric() {
		return nil
	}
	n, err := numberIn(v, s.written)
	if err != nil {
		return nil
	}
	return n
}

// beyond says whether a number is one to fall from rather than another, or to rise from.
func (s *statement) beyond(n, mark *big.Rat) bool {
	if s.verb == falls {
		return n.Cmp(mark) > 0
	}
	return n.Cmp(mark) < 0
}

// value is that of a field, nil when there is none.
func value(of compare.Values, name string) jsontext.Value { return given(of[name]) }

func given(v jsontext.Value) jsontext.Value {
	if len(v) == 0 || v.Kind() == 'n' {
		return nil
	}
	return v
}

// textOf is a value as a text on one line.
func textOf(v jsontext.Value) string {
	var text string
	if json.Unmarshal(v, &text) != nil {
		text = string(v)
	}
	return oneLine(text)
}

// most is how long a value is shown, in characters.
const most = 200

// short is a value as it is shown, null for none.
func short(v jsontext.Value) jsontext.Value {
	if v == nil {
		return jsontext.Value("null")
	}
	if len(v) <= most {
		return v
	}
	text := []rune(textOf(v))
	if len(text) > most {
		text = append(text[:most-1], '…')
	}
	out, _ := json.Marshal(string(text))
	return out
}
