package condition

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
)

// A shelf is a list that a monitor reads again and again, as it does with each page.
type shelf struct {
	t          *testing.T
	conditions Conditions
	at         time.Time
	held       compare.Held
	memory     Memory
	reads      int
	changes    int // that were recorded
}

// goods are entries as in "lamp $10; desk $20", known by their names.
func goods(at time.Time, text string) compare.Content {
	c := compare.Content{At: at, Entries: []compare.Entry{}}
	for one := range strings.SplitSeq(text, "; ") {
		if one == "" {
			continue
		}
		name, rest, _ := strings.Cut(one, " ")
		price, stock, _ := strings.Cut(rest, ", ")
		fields := compare.Values{"name": jsontext.Value(`"` + name + `"`), "price": jsontext.Value("null"), "stock": jsontext.Value("null")}
		if price != "" {
			fields["price"] = jsontext.Value(`"` + price + `"`)
		}
		if stock != "" {
			fields["stock"] = jsontext.Value(`"` + stock + `"`)
		}
		c.Entries = append(c.Entries, compare.Entry{Key: name, Fields: fields})
	}
	return c
}

var shelfNames = Names{Entries: map[string]bool{"name": false, "price": false, "stock": false}, Key: []string{"name"}}

func shelved(t *testing.T, first string, texts ...string) *shelf {
	s := &shelf{t: t, conditions: parse(t, shelfNames, texts...), at: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	now := goods(s.at, first)
	s.held = compare.Hold(now)
	j := s.conditions.Judge(t.Context(), Reading{Now: now, Entries: now.Entries, Named: true})
	s.keep(j.Memory)
	return s
}

// keep stores what is known in between.
func (s *shelf) keep(m Memory) {
	s.t.Helper()
	text, err := json.Marshal(m)
	if err != nil {
		s.t.Fatal(err)
	}
	s.memory = Memory{}
	if err := json.Unmarshal(text, &s.memory); err != nil {
		s.t.Fatal(err)
	}
}

// check reads the list an hour later, a second time where it differs, and gives what is
// told: the difference as a person reads it, without what meets no condition.
func (s *shelf) check(texts ...string) string {
	s.t.Helper()
	s.at = s.at.Add(time.Hour)
	s.held.Awaited = s.conditions.Awaited(s.t.Context(), s.memory)
	first := goods(s.at, texts[0])
	s.reads++
	r := compare.Check(s.held, first)
	if r.Verdict == compare.Unsure {
		s.reads++
		r = compare.Confirm(s.held, first, goods(s.at.Add(time.Minute), texts[len(texts)-1]))
	}
	before := s.held.Content
	j := s.conditions.Judge(s.t.Context(), Reading{Before: &before, Now: r.Held.Content, Entries: r.Entries, Named: true, Memory: s.memory})
	s.keep(j.Memory)
	s.held = r.Held
	if r.Difference == nil {
		return ""
	}
	s.changes++
	r.Want(j.Wanted)
	if !j.Told {
		return ""
	}
	return r.Difference.Text(1000)
}

func (s *shelf) want(got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%q, want %q", got, want)
	}
}

func TestAnEntryComesToMeetACondition(t *testing.T) {
	s := shelved(t, "lamp $10; desk $20; bulb $3", "price below 9")
	s.want(s.check("lamp $5; desk $20; bulb $3"), "~ lamp\n~   price: $10 → $5")
	s.want(s.check("lamp $5; desk $20; bulb $3"), "")
	s.want(s.check("lamp $4; desk $20; bulb $2"), "")
	if s.changes != 1 || s.reads != 4 {
		t.Errorf("%d changes in %d reads, want 1 in 4: a price that turns nothing is no change", s.changes, s.reads)
	}
	// It is told anew once it was not so.
	s.want(s.check("lamp $12; desk $20; bulb $2"), "")
	if s.changes != 2 {
		t.Errorf("that a condition is not so any more is not recorded")
	}
	s.want(s.check("lamp $8; desk $20; bulb $2"), "~ lamp\n~   price: $12 → $8")
	s.want(s.check("lamp $8; desk $7; stool $5; chair $50"), "+ stool\n+   price: $5\n~ desk\n~   price: $20 → $7\n  and 1 other entry that meets no condition")
	s.want(s.check(""), "")
}

func TestBothReadsHaveToSayIt(t *testing.T) {
	s := shelved(t, "lamp 90", "price above 100")
	s.want(s.check("lamp 101", "lamp 99"), "")
	s.want(s.check("lamp 101", ""), "")
	s.want(s.check("lamp 99"), "")
	s.want(s.check("lamp 101", "lamp 103"), "~ lamp\n~   price: 90 → 101")
	// One read that says otherwise does not have it told again.
	s.want(s.check("lamp 95", "lamp 104"), "")
	s.want(s.check("lamp 105"), "")

	s = shelved(t, "lamp $10", "price changes")
	s.want(s.check("lamp $11", "lamp $12"), "")
	if s.changes != 0 {
		t.Error("a price that is another one at each read is a change")
	}
	s.want(s.check("lamp $12"), "~ lamp\n~   price: $10 → $12")
	s = shelved(t, "lamp $10; desk $20", "entry leaves")
	s.want(s.check("lamp $10", "lamp $10; desk $20"), "")
	s.want(s.check("lamp $10"), "- desk")
}

func TestAnEntrysPriceFalls(t *testing.T) {
	s := shelved(t, "lamp $100; desk $100", "price falls by 5%", "price rises by 5%")
	for _, price := range []string{"$99", "$98", "$97", "$96"} {
		s.want(s.check("lamp "+price+"; desk $100"), "")
	}
	s.want(s.check("lamp $95; desk $100"), "~ lamp\n~   price: $96 → $95")
	s.want(s.check("lamp $97; desk $100"), "")
	s.want(s.check("lamp $99.75; desk $100"), "~ lamp\n~   price: $97 → $99.75")
	s.want(s.check("lamp $99.75; desk $103"), "")
	s.want(s.check("lamp $99.75; desk $105"), "~ desk\n~   price: $103 → $105")

	// Prices that rise and never fall by so much are read once and kept nowhere.
	s = shelved(t, "lamp 100", "price rises by 50")
	for i := range 40 {
		s.want(s.check(fmt.Sprint("lamp ", 101+i)), "")
	}
	if s.changes != 0 || s.reads != 40 {
		t.Errorf("%d changes in %d reads", s.changes, s.reads)
	}
	s.want(s.check("lamp 150"), "~ lamp\n~   price: 100 → 150")
	s.want(s.check("lamp 199"), "")
	s.want(s.check("lamp 200"), "~ lamp\n~   price: 150 → 200")

	// Another entry that comes meanwhile does not have the price counted anew.
	s = shelved(t, "lamp $100", "price falls by 5%")
	s.want(s.check("lamp $98"), "")
	s.want(s.check("desk $20; lamp $98"), "")
	s.want(s.check("desk $20; lamp $95"), "~ lamp\n~   price: $100 → $95")
}

func TestAnEntryThatCannotBeJudged(t *testing.T) {
	s := shelved(t, "lamp $10; desk $20", "price below 9")
	s.want(s.check("lamp Ask us; desk $20"), "~ lamp\n~   price: $10 → Ask us")
	s.want(s.check("lamp Ask us; desk $20"), "")
	s.want(s.check("lamp Call us; desk $20"), "")
	s.want(s.check("lamp $5; desk "), "~ lamp\n~   price: Ask us → $5\n~ desk\n~   price: $20 → nothing")
	s.want(s.check("lamp $5; desk "), "")
	s.want(s.check("lamp $5; desk $8"), "~ desk\n~   price: nothing → $8")

	// What is sold out needs no price.
	s = shelved(t, "lamp $10, yes", "price below 9 and stock has 'yes'")
	s.want(s.check("lamp , no"), "")
	s.want(s.check("lamp $5, no"), "")
	s.want(s.check("lamp $5, yes"), "~ lamp\n~   price: $10 → $5")
}

func TestAnEntryThatChanges(t *testing.T) {
	s := shelved(t, "lamp $10, 3 hours ago; desk $20, 1 day ago", "price changes")
	s.want(s.check("lamp $10, yes; desk $20, no"), "")
	s.want(s.check("lamp $11, yes; desk $20, no"), "~ lamp\n~   price: $10 → $11")
	s.want(s.check("lamp $10, yes; desk $20, no; bed $90"), "~ lamp\n~   price: $11 → $10\n  and 1 other entry that meets no condition")
	s.want(s.check("lamp ; desk $20"), "~ lamp\n~   price: $10 → nothing")

	// A clock that goes on is no change.
	s = shelved(t, "lamp $10, 3 hours ago; desk $20, 1 day ago", "entry changes", "entry appears")
	s.want(s.check("lamp $10, 4 hours ago; desk $20, 1 day ago"), "")
	s.want(s.check("lamp $10, 5 hours ago; desk $20, 1 day ago; bed $5"), "+ bed\n+   price: $5")
	s.want(s.check("lamp $10, 6 hours ago; desk $21, 1 day ago; bed $5"), "~ desk\n~   price: $20 → $21")
	s.want(s.check("lamp $10, 1 hour ago; desk $21, 1 day ago; bed $5"), "~ lamp\n~   stock: 6 hours ago → 1 hour ago")
	if s.changes != 3 {
		t.Errorf("%d changes, want 3", s.changes)
	}
}

func TestAnEntryThatLeaves(t *testing.T) {
	s := shelved(t, "lamp $10; desk $20; bed $90", "entry leaves and price below 50")
	s.want(s.check("lamp $10; desk $20"), "")
	if s.changes != 0 {
		t.Error("an entry that nobody waits for is recorded as it leaves")
	}
	s.want(s.check("lamp $10"), "- desk")
	s.want(s.check("lamp $10"), "")
	// One that was told as gone is new when it is back, and gone when it leaves again.
	s.want(s.check("lamp $10; desk $20"), "")
	if s.changes != 2 {
		t.Errorf("%d changes, want the one that is gone and the one that is new", s.changes)
	}
	s.want(s.check("lamp $10"), "- desk")
	s = shelved(t, "lamp $10; desk $20", "entry leaves", "entry appears")
	s.want(s.check("lamp $10"), "- desk")
	s.want(s.check("desk $20; lamp $10"), "+ desk\n+   price: $20")
	s.want(s.check(""), "- desk\n- lamp")
}

func TestAnEntryThatComesBack(t *testing.T) {
	s := shelved(t, "lamp $5; desk $20", "price below 9", "entry appears")
	for range 3 {
		s.want(s.check("desk $20"), "")
		s.want(s.check("desk $20; lamp $5"), "")
	}
	s.want(s.check("desk $20; bed $90"), "+ bed\n+   price: $90")
	s.want(s.check("desk $20; bed $90; lamp $4"), "")
	s.want(s.check("bed $90"), "")
	s.want(s.check("bed $90; stool $60"), "+ stool\n+   price: $60")
	s.want(s.check("bed $90; desk $8"), "~ desk\n~   price: $20 → $8")

	// What the last ones to leave said is known, and no more.
	s = shelved(t, "lamp $5", "price below 9")
	var many []string
	for i := range maxGone + 100 {
		many = append(many, fmt.Sprint("a", i, " $1"))
	}
	s.check(strings.Join(many, "; "))
	s.check("bed $90")
	s.check("bed $90; stool $5")
	if len(s.memory.Entries) > maxGone {
		t.Errorf("%d entries that left are known", len(s.memory.Entries))
	}
	s = shelved(t, "lamp $5", "entry changes")
	long := strings.Repeat("a", 1000)
	many = nil
	for i := range 1500 {
		many = append(many, fmt.Sprint("a", i, " ", long))
	}
	s.check(strings.Join(many, "; "))
	s.check("bed $90")
	if n := len(s.memory.Entries); n == 0 || n > maxGoneText/1000 {
		t.Errorf("%d entries of 1,000 characters are known", n)
	}
}

func TestConditionsOnEntriesThatAreNew(t *testing.T) {
	s := shelved(t, "lamp $5; desk $20", "price above 100")
	s.want(s.check("lamp $6; desk $20; bed $90"), "")
	// Others that are asked begin with what is held, and not with what was known to these.
	s.conditions = parse(t, shelfNames, "price below 9", "stock changes")
	s.want(s.check("lamp $6; desk $20; bed $90"), "")
	s.want(s.check("lamp $6, yes; desk $8; bed $90"), "~ lamp\n~   stock: nothing → yes\n~ desk\n~   price: $20 → $8")
	s.conditions = parse(t, shelfNames, "entry leaves")
	s.want(s.check("lamp $6; desk $8"), "- bed")
}

func TestEntriesThatShareAKey(t *testing.T) {
	s := shelved(t, "lamp $10; lamp $20", "price below 9")
	s.want(s.check("lamp $10; lamp $5"), "")
	s.want(s.check("lamp $8; lamp $20"), "~ lamp\n~   price: $10 → $8")
	s.want(s.check("lamp $8; lamp $20; bed $1; bed $2", "lamp $8"), "")
	s.want(s.check("lamp $8; bed $1; bed $2"), "+ bed\n+   price: $1")
}

func TestHowManyEntriesMeetIt(t *testing.T) {
	c := parse(t, shelfNames, "price below 9", "entry appears", "price falls")
	now := goods(time.Time{}, "lamp $5; desk $20; bulb $3")
	got, _ := json.Marshal(c.Judge(t.Context(), Reading{Now: now, Entries: now.Entries}).Findings)
	if want := `[{"condition":"price below 9","met":true,"entry_count":2},{"condition":"entry appears","met":false},{"condition":"price falls","met":false}]`; string(got) != want {
		t.Errorf("%s, want %s", got, want)
	}
	if f := c.Judge(t.Context(), Reading{Now: now, Entries: now.Entries}).Findings[0]; f.String() != "price below 9" || f.WithNumbers() != "price below 9: 2 entries" {
		t.Errorf("a person reads %q", f.WithNumbers())
	}
	for i := range now.Entries {
		now.Entries[i].Op = compare.Came
	}
	if j := c.Judge(t.Context(), Reading{Now: now, Entries: now.Entries}); !j.Findings[1].Met || j.Findings[2].Met || !slices.Equal(j.Wanted, []bool{true, true, true}) {
		t.Errorf("a page that is new: %+v", j)
	}
}

// A text that is too long to look through in time is told of, and not taken for the same.
func TestEntriesWithoutTime(t *testing.T) {
	s := shelved(t, "lamp $10, a; desk $20, a", "stock has '/b$/'")
	late, cancel := context.WithCancel(t.Context())
	cancel()
	s.held.Awaited = s.conditions.Awaited(late, s.memory)
	now := goods(s.at.Add(time.Hour), "lamp $10, ab; desk $20, a")
	if r := compare.Check(s.held, now); r.Verdict != compare.Unsure {
		t.Errorf("an entry there was no time for is %s", r.Verdict)
	}
	r := compare.Confirm(s.held, now, now)
	j := s.conditions.Judge(late, Reading{Before: &s.held.Content, Now: r.Held.Content, Entries: r.Entries})
	if len(r.Entries) != 1 || !j.Told || j.Findings[0].Unclear == "" {
		t.Errorf("%+v of %+v", j, r.Entries)
	}
}

func TestAValueThatChanges(t *testing.T) {
	w := watching(t, shop, "stock changes", "price changes and stock has 'in stock'")
	w.says(fields("$10; stock=In stock"))
	w.says(fields("$11; stock=In stock"), "price changes and stock has 'in stock': price $10 → $11, stock In stock")
	w.says(fields("$11; stock=In stock"))
	w.says(fields("$12; stock=Sold out"), "stock changes: In stock → Sold out")
	w.says(fields("$12; stock="), "stock changes: Sold out → nothing")
}

// An entry of a feed has the fields that its author gave it, and may lose one.
func TestAnEntryThatLosesAField(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	lamp := func(at time.Time, fields compare.Values) compare.Content {
		return compare.Content{At: at, Entries: []compare.Entry{{Key: "lamp", Fields: fields}}}
	}
	name := jsontext.Value(`"lamp"`)
	first := lamp(at, compare.Values{"name": name, "price": jsontext.Value(`"$10"`), "stock": jsontext.Value("null")})
	for text, want := range map[string]bool{"price changes": true, "entry changes": true, "stock changes": false} {
		c := parse(t, shelfNames, text)
		held := compare.Hold(first)
		memory := c.Judge(t.Context(), Reading{Now: first, Entries: first.Entries, Named: true}).Memory
		now := lamp(at.Add(time.Hour), compare.Values{"name": name})
		held.Awaited = c.Awaited(t.Context(), memory)
		r := compare.Confirm(held, now, now)
		j := c.Judge(t.Context(), Reading{Before: &held.Content, Now: r.Held.Content, Entries: r.Entries, Named: true, Memory: memory})
		if j.Told != want {
			t.Errorf("%s: told %v, want %v: %+v of %+v", text, j.Told, want, j.Findings, r.Entries)
		}
	}
}
