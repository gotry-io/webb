package condition

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/number"
)

// A Reading is what is known of a page when it was read.
type Reading struct {
	Before *compare.Content // what is held of it, nil when that is nothing
	Now    compare.Content  // what it is taken to say; the same when it did not change
	// Entries are those of a list of which something may be told: the new ones, those that
	// changed and those that are gone. All of them have no Op when they are there from the
	// beginning.
	Entries []compare.Entry
	Named   bool   // its user named the page, which then has the values asked for
	Memory  Memory // from the reading before
}

// Memory is what judging a page has to know of it from before.
type Memory struct {
	Page    map[string]state `json:"page,omitzero"`    // by the conditions' texts
	Asked   []string         `json:"asked,omitzero"`   // the texts of the conditions about entries
	Entries map[uint64]known `json:"entries,omitzero"` // by what tells them apart
}

// Empty reports whether nothing is to be known.
func (m Memory) Empty() bool { return len(m.Page)+len(m.Entries) == 0 }

type state struct {
	// Marks are for each statement about a number that moves the value it moves from: the
	// highest since the condition was met, or the lowest.
	Marks []jsontext.Value `json:"marks,omitzero"`
	// Currency is the one that marks of prices are in.
	Currency string `json:"currency,omitzero"`
	// Unclear says that the condition could not be judged, which is told once.
	Unclear bool `json:"unclear,omitzero"`
}

// A Judgment is what conditions say of a reading.
type Judgment struct {
	Findings []Finding // one for each condition
	Told     bool      // one of them is met
	Wanted   []bool    // of the entries, those to be told; nil when no condition is about entries
	Unclear  []Finding // of those that cannot be judged from now on
	Memory   Memory
}

// A Finding is what became of a condition.
type Finding struct {
	Condition string  `json:"condition"`
	Met       bool    `json:"met"`
	Unclear   string  `json:"unclear,omitzero"` // why it cannot be judged
	Values    []Value `json:"values,omitzero"`  // that it is about
	Entries   int     `json:"entries,omitzero"` // of a list, how many meet it
}

// A Value is one that a condition looked at.
type Value struct {
	Name   string         `json:"name"`
	Old    jsontext.Value `json:"old,omitzero"` // what it was compared with, nil when that is nothing
	New    jsontext.Value `json:"new"`
	Number *float64       `json:"number,omitzero"` // taken from New, where the condition is about one
	// Currency is the one that a product's price is in.
	Currency string `json:"currency,omitzero"`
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

// WithNumbers is String with the number that was taken from a value beside it, and with
// how many entries meet the condition.
func (f Finding) WithNumbers() string { return f.line(true) }

func (f Finding) line(numbers bool) string {
	if f.Unclear != "" {
		return f.Condition + ": " + f.Unclear
	}
	var said []string
	for _, v := range f.Values {
		text := compare.Priced(v.New, v.Currency)
		if v.Old != nil {
			if old := compare.ValueText(v.Old); old != compare.ValueText(v.New) {
				text = old + " → " + text
			}
		}
		if number := v.ReadAs(); numbers && number != "" && v.New.Kind() != '0' {
			text += " (read as " + number + ")"
		}
		if len(f.Values) > 1 {
			text = v.Name + " " + text
		}
		said = append(said, text)
	}
	switch {
	case numbers && f.Entries == 1:
		said = []string{"1 entry"}
	case numbers && f.Entries > 1:
		said = []string{strconv.Itoa(f.Entries) + " entries"}
	case said == nil:
		return f.Condition
	}
	return f.Condition + ": " + strings.Join(said, ", ")
}

// Awaited is what the conditions are about, for a comparison that has as long as ctx.
func (c Conditions) Awaited(ctx context.Context, m Memory) (a compare.Awaited) {
	if l := c.list(ctx, m); l != nil {
		a.Entries = l
	}
	for _, one := range c {
		for _, s := range one.all {
			switch {
			case one.ofEntries:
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
	j := Judgment{Memory: Memory{Page: map[string]state{}}}
	var ofEntries map[*condition]Finding
	if l := c.list(ctx, r.Memory); l != nil {
		if ofEntries, j.Wanted, j.Memory.Entries = l.judge(r); j.Memory.Entries != nil {
			j.Memory.Asked = l.texts
		}
	}
	now := &side{Content: r.Now}
	before := &side{}
	if r.Before != nil {
		before.Content = *r.Before
	}
	for _, one := range c {
		if one.ofEntries {
			f := ofEntries[one]
			j.Findings = append(j.Findings, f)
			j.Told = j.Told || f.Met || f.Unclear != ""
			continue
		}
		was := r.Memory.Page[one.text]
		f, next := one.ofPage(ctx, before, now, r, was)
		j.Findings = append(j.Findings, f)
		j.Told = j.Told || f.Met
		if next.Unclear && !was.Unclear {
			j.Unclear = append(j.Unclear, f)
		}
		if next.Unclear || next.Marks != nil {
			j.Memory.Page[one.text] = next
		}
	}
	return j
}

// ofPage judges what the page says now, and gives what is to be known of it next time.
func (c *condition) ofPage(ctx context.Context, before, now *side, r Reading, was state) (Finding, state) {
	// A price in another currency neither fell nor rose. While there is none, as of what is
	// sold out, the last one's currency holds.
	currency, priced := cmp.Or(was.Currency, currencyOf(before)), c.priced(now)
	anew := priced && currencyOf(now) != currency
	if priced {
		currency = currencyOf(now)
	}
	marks := make([]jsontext.Value, len(c.all))
	for i := range c.all {
		s := &c.all[i]
		if !s.moves() || s.price && anew {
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
		if s.verb == changes {
			if v == nil && s.said && (r.Before == nil || was.Unclear) {
				return unclear, nothingThere(s.name) // and never was
			}
			return whether(r.Before != nil && (s.price && anew || !compare.SameValue(before.Fields[s.name], now.Fields[s.name], now.At.Sub(before.At))))
		}
		if v == nil && (s.numeric() || s.said) && (r.Named || was.Unclear || value(before.Fields, s.name) != nil) {
			return unclear, nothingThere(s.name)
		}
		return s.of(ctx, v, now, marks[i])
	})
	met := is == yes
	if met && r.Before != nil {
		then, _ := c.ask(func(i int, s *statement) (answer, string) {
			if s.verb == changes {
				return no, ""
			}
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
		old, compared := value(before.Fields, s.name), r.Before != nil && !(s.price && anew)
		if marks[i] != nil {
			old = marks[i]
		}
		if s.moves() && n != nil && (met || marks[i] == nil || s.beyond(n, s.numberOf(marks[i]))) {
			marks[i] = v
		}
		if marks[i] != nil {
			next.Marks = marks
			if s.price {
				next.Currency = currency
			}
		}

		at := slices.IndexFunc(f.Values, func(v Value) bool { return v.Name == s.name })
		if at < 0 {
			at = len(f.Values)
			f.Values = append(f.Values, Value{Name: s.name, New: short(v)})
			if compared {
				f.Values[at].Old = short(old)
			}
			if s.price && v != nil {
				f.Values[at].Currency = currency
			}
		} else if s.moves() && compared {
			f.Values[at].Old = short(old)
		}
		if n != nil {
			number, _ := n.Float64()
			f.Values[at].Number = &number
		}
	}
	return f, next
}

// priced reports whether a page says one of the prices that the condition is about.
func (c *condition) priced(page *side) bool {
	return slices.ContainsFunc(c.all, func(s statement) bool { return s.price && value(page.Fields, s.name) != nil })
}

func currencyOf(page *side) string { return textOf(value(page.Fields, "currency")) }

// An answer says whether something is so.
type answer int8

const (
	no answer = iota
	unclear
	yes
)

func (a answer) String() string { return [...]string{"no", "unclear", "yes"}[a] }

func whether(so bool) (answer, string) {
	if so {
		return yes, ""
	}
	return no, ""
}

func nothingThere(name string) string { return "there is nothing where " + name + " was looked for" }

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
		return whether(found != (s.verb == lacks))
	}
	if v == nil {
		return no, ""
	}
	n, err := number.Of(v, s.written)
	if err != nil {
		return unclear, err.Error()
	}
	switch s.verb {
	case below:
		return whether(n.Cmp(s.number) < 0)
	case above:
		return whether(n.Cmp(s.number) > 0)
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
	return whether(by.Sign() > 0 && by.Cmp(least) >= 0)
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
	n, err := number.Of(v, s.written)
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
