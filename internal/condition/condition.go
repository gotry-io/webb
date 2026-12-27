// Package condition says whether something happened that a monitor's user waits for
// (docs/design/monitoring.md, Conditions). It is told what a page said and says, and asks
// for nothing.
package condition

import (
	"cmp"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/number"
	"github.com/gotry-io/webb/internal/pattern"
)

// The limits of a monitor's conditions.
const (
	MaxConditions = 20
	maxLength     = 1_000 // characters of each
)

// What a condition can be about beside the fields, by name: the text of the whole page, and
// an entry as one of its list.
const (
	thePage  = "page"
	theEntry = "entry"
)

// Names are what conditions can be about.
type Names struct {
	Page bool // the text of the page is compared
	// Fields are those of the page, and Entries those of its entries, by name. They say
	// whether a program wrote the value, for programs.
	Fields, Entries map[string]bool
	// Key are the fields of the entries that tell one from the others.
	Key []string
	// Said are the fields that each page is asked for in the same way, whether it has them or
	// not. Nothing is judged without them, where a selector that matches nothing says so.
	Said []string
	// Prices are the fields that are in the currency which the field of that name has.
	Prices []string
}

// Conditions are those of a monitor. A change that meets one of them is told.
type Conditions []*condition

// A condition is so when all of its statements are.
type condition struct {
	text      string
	ofEntries bool
	all       []statement
}

type verb string

const (
	falls   verb = "falls"
	rises   verb = "rises"
	below   verb = "below"
	above   verb = "above"
	has     verb = "has"
	lacks   verb = "lacks"
	adds    verb = "adds"
	removes verb = "removes"
	changes verb = "changes"
	appears verb = "appears"
	leaves  verb = "leaves"
)

var (
	ofValues = []verb{falls, rises, below, above, has, lacks, changes}
	ofPages  = []verb{has, lacks, adds, removes}
	ofLists  = []verb{appears, leaves, changes}
)

// said are verbs as a sentence lists them.
func said(verbs []verb) string {
	var b strings.Builder
	for i, v := range verbs {
		switch {
		case i == 0:
		case i == len(verbs)-1:
			b.WriteString(" and ")
		default:
			b.WriteString(", ")
		}
		b.WriteString(string(v))
	}
	return b.String()
}

// A statement is about one value, about the text of the page, or about an entry of a list.
type statement struct {
	name    string // of the field, "" for the page and an entry
	entry   bool   // it is about an entry as one of its list
	verb    verb
	written bool // a program wrote the value
	said    bool // it is one of Said
	price   bool // and of Prices

	number *big.Rat         // the limit, or by how much, nil for any
	share  bool             // of the number before
	what   *pattern.Pattern // that is looked for
}

// moves says whether a statement compares a number with one from before.
func (s *statement) moves() bool { return s.verb == falls || s.verb == rises }

// ofBefore says whether a statement is about something that was before.
func (s *statement) ofBefore() bool { return s.moves() || s.verb == changes }

func (s *statement) numeric() bool { return s.moves() || s.verb == below || s.verb == above }

func wrong(text, format string, args ...any) error {
	return failure.New(failure.InvalidRequest, "notify_when: %q: %s", text, fmt.Sprintf(format, args...))
}

// Parse reads conditions about what has these names. It returns nil when there are none.
func Parse(texts []string, names Names) (Conditions, error) {
	if len(texts) > MaxConditions {
		return nil, failure.New(failure.InvalidRequest, "notify_when: at most %d conditions", MaxConditions)
	}
	var out Conditions
	for _, text := range texts {
		if utf8.RuneCountInString(text) > maxLength {
			return nil, wrong(string([]rune(text)[:50])+"…", "a condition has at most 1,000 characters")
		}
		text = strings.TrimSpace(text)
		c := &condition{text: text}
		words, why := wordsOf(text)
		for why == "" {
			var s statement
			if s, words, why = c.statement(words, names); why != "" {
				break
			}
			c.all = append(c.all, s)
			if len(words) == 0 {
				break
			}
			switch next := words[0]; {
			case next.is("and"):
				words = words[1:]
			case next.is("or"):
				why = "one of the conditions is enough: write them as two"
			default:
				why = strconv.Quote(next.text) + " is not understood: conditions that must be so together are joined by and"
			}
		}
		if why == "" {
			why = c.never()
		}
		if why != "" {
			return nil, wrong(text, "%s", why)
		}
		out = append(out, c)
	}
	return out, nil
}

// never says why a condition is never met, "" when it can be.
func (c *condition) never() string {
	for i, s := range c.all {
		if s.verb != appears && s.verb != leaves {
			continue
		}
		for j, other := range c.all {
			if i != j && (other.ofBefore() || other.verb == appears || other.verb == leaves) {
				return "an entry that " + string(s.verb) + " does nothing else at once: write them as two"
			}
		}
	}
	return ""
}

// statement reads one from the words that come next, and says which words are left or
// what is wrong.
func (c *condition) statement(words []word, names Names) (s statement, rest []word, why string) {
	if len(words) == 0 {
		return s, nil, names.begin()
	}
	s.name = words[0].text
	ofPage, inPage := names.Fields[s.name]
	ofEntry, inEntry := names.Entries[s.name]
	switch {
	case inPage && inEntry:
		return s, nil, "both the page and its entries have a field " + strconv.Quote(s.name) + "; give one of them another name"
	case inPage || inEntry:
		s.written, s.said, s.price = ofPage || ofEntry, slices.Contains(names.Said, s.name), slices.Contains(names.Prices, s.name)
	case words[0].is(thePage) && names.Page:
		s.name = ""
	case words[0].is(thePage):
		return s, nil, "the text of the page is compared only with markdown in page.formats"
	case words[0].is(theEntry) && names.Entries != nil:
		s.name, s.entry, inEntry = "", true, true
	default:
		return s, nil, "there is no " + strconv.Quote(s.name) + ": " + names.begin()
	}
	if len(c.all) > 0 && c.ofEntries != inEntry {
		return s, nil, "a condition is about the page or about its entries, and not about both"
	}
	c.ofEntries = inEntry

	verbs := ofValues
	switch {
	case s.entry:
		verbs = ofLists
	case s.name == "":
		verbs = ofPages
	}
	if len(words) == 1 {
		return s, nil, "it does not say what is asked of " + words[0].text + ": one of " + said(verbs)
	}
	s.verb, rest = verb(strings.ToLower(words[1].text)), words[2:]
	if words[1].quoted {
		s.verb = ""
	}
	switch {
	case s.name == "" && s.numeric():
		return s, nil, "a number is taken from a field, and not from the whole page"
	case s.name == "" && !s.entry && s.verb == changes:
		return s, nil, "every change of the page's text is told without a condition; say what it " + said(ofPages) + ", or name a field"
	case !slices.Contains(verbs, s.verb):
		return s, nil, strconv.Quote(words[1].text) + " is none of " + said(verbs)
	case inEntry && s.ofBefore() && names.fixed(s.name):
		return s, nil, "an entry is known by " + names.known() + ", so one with another " + cmp.Or(s.name, "value") + " is another entry; name the field that stays the same, as in \"key\": \"url\", in page.entries"
	case s.verb == changes || s.verb == appears || s.verb == leaves:
	case (s.verb == adds || s.verb == removes) && (len(rest) == 0 || rest[0].is("and") || rest[0].is("or")): // any line
	case s.moves():
		rest, why = s.by(rest)
	case s.numeric():
		if len(rest) == 0 {
			return s, nil, "write a number behind " + string(s.verb) + ", as in 499.90"
		}
		if s.number = rest[0].number(); s.number == nil {
			return s, nil, strconv.Quote(rest[0].text) + " is no number here: write it as in 499.90"
		}
		rest = rest[1:]
	default:
		rest, why = s.words(rest)
	}
	return s, rest, why
}

// by reads by how much a number has to move.
func (s *statement) by(words []word) (rest []word, why string) {
	if len(words) == 0 || words[0].is("and") || words[0].is("or") {
		return words, ""
	}
	if !words[0].is("by") {
		return nil, strconv.Quote(words[0].text) + " is not understood: " + string(s.verb) + " stands alone or goes on with by, as in " + string(s.verb) + " by 5%"
	}
	const form = "write a number behind by, as in 5% or 10"
	if len(words) == 1 {
		return nil, form
	}
	amount := words[1]
	rest = words[2:]
	if len(rest) > 0 && rest[0].is("%") {
		amount.text += "%"
		rest = rest[1:]
	}
	said := amount.text
	amount.text, s.share = strings.CutSuffix(said, "%")
	if s.number = amount.number(); s.number == nil {
		return nil, strconv.Quote(said) + " is no number here: " + form
	}
	if s.number.Sign() <= 0 {
		return nil, "a number " + string(s.verb) + " by more than 0"
	}
	return rest, ""
}

// words reads what is looked for.
func (s *statement) words(words []word) (rest []word, why string) {
	switch {
	case len(words) > 0 && words[0].quoted:
	case len(words) > 0 && strings.HasPrefix(words[0].text, "/"):
		return nil, "the pattern behind " + string(s.verb) + " stands in quotation marks too, as in '/in stock/i'"
	default:
		return nil, "the text behind " + string(s.verb) + " stands in quotation marks, as in 'In stock'"
	}
	what, err := pattern.Parse(words[0].text)
	if err != nil {
		return nil, "the text behind " + string(s.verb) + ": " + err.Error()
	}
	s.what = what
	return words[1:], ""
}

// fixed says whether a field of an entry cannot change, or all of them for no name, since
// the entry would be another one.
func (n Names) fixed(name string) bool {
	if name != "" {
		return slices.Contains(n.Key, name)
	}
	for name := range n.Entries {
		if !slices.Contains(n.Key, name) {
			return false
		}
	}
	return true
}

// known says by what an entry is known.
func (n Names) known() string {
	if len(n.Key) == len(n.Entries) {
		return "all of its fields"
	}
	return strings.Join(n.Key, " and ")
}

// begin says how a condition can begin.
func (n Names) begin() string {
	var all []string
	for _, name := range slices.Sorted(maps.Keys(n.Fields)) {
		all = append(all, strconv.Quote(name))
	}
	for _, name := range slices.Sorted(maps.Keys(n.Entries)) {
		all = append(all, strconv.Quote(name))
	}
	if n.Entries != nil {
		all = append(all, strconv.Quote(theEntry))
	}
	if n.Page {
		all = append(all, strconv.Quote(thePage))
	}
	if len(all) > 1 {
		all[0] = "one of " + all[0]
	}
	about := "it begins with what it is about: " + strings.Join(all, ", ")
	if len(n.Fields)+len(n.Entries) == 0 {
		about += ", or a value that fields name, as in price=.price"
	}
	return about
}

// A word of a condition is what stands between white space, or between quotation marks.
type word struct {
	text   string
	quoted bool
}

func (w word) is(text string) bool { return !w.quoted && strings.EqualFold(w.text, text) }

// number is the number a word is, nil when it is none.
func (w word) number() *big.Rat {
	if w.quoted {
		return nil
	}
	return number.Plain(w.text)
}

// wordsOf takes a condition apart. A mark that is written twice between marks of its kind
// is one that belongs to the text.
func wordsOf(text string) (out []word, why string) {
	for {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			return out, ""
		}
		mark := text[0]
		if mark != '\'' && mark != '"' {
			end := strings.IndexFunc(text, unicode.IsSpace)
			if end < 0 {
				end = len(text)
			}
			out = append(out, word{text: text[:end]})
			text = text[end:]
			continue
		}
		var b strings.Builder
		for text = text[1:]; ; {
			end := strings.IndexByte(text, mark)
			if end < 0 {
				return nil, "a quotation mark is not closed"
			}
			b.WriteString(text[:end])
			if text = text[end+1:]; text == "" || text[0] != mark {
				break
			}
			b.WriteByte(mark)
			text = text[1:]
		}
		out = append(out, word{b.String(), true})
	}
}

// oneLine is a text with its white space collapsed.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
