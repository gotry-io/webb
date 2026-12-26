// Package schedule says when a check is due (docs/design/monitoring.md, Schedules). It
// is pure: it is told the time, and gives the same answer for the same question.
package schedule

import (
	"hash/fnv"
	"math/bits"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // for machines without a database of time zones

	"github.com/gotry-io/webb/internal/failure"
)

const (
	shortest = time.Minute
	longest  = 720 * time.Hour
	day      = 24 * time.Hour
	// patience is how many failures in a row leave a schedule as it is.
	patience = 2
)

// A Schedule is a set of times.
type Schedule struct {
	text  string
	zone  *time.Location
	every time.Duration // 0 when it goes by the clock
	hours *hours        // in which an interval counts, nil for always
	clock fields
}

// String is the schedule as it is written, in one form.
func (s *Schedule) String() string { return s.text }

// daysOfWeek are bits, Sunday's the lowest.
var daysOfWeek = map[string]uint64{
	"weekdays": 0b0111110, "sundays": 1, "mondays": 1 << 1, "tuesdays": 1 << 2, "wednesdays": 1 << 3,
	"thursdays": 1 << 4, "fridays": 1 << 5, "saturdays": 1 << 6,
}

const (
	everyDay  = 1<<7 - 1
	everyHour = 1<<24 - 1
)

var timeOfDay = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)

const (
	forms  = `a schedule is written as "every 30m", "daily at 9:00", "weekdays at 9:00", "mondays at 9:00" or, for cron, "0 9 * * 1"`
	within = `hours and days stand behind an interval as in "every 15m from 8:00 to 18:00 on weekdays"`
)

func wrong(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}

// Parse reads a schedule and the name of its time zone, which is UTC when it is empty.
func Parse(text, zone string) (*Schedule, error) {
	words := strings.Fields(strings.ToLower(text))
	s := &Schedule{text: strings.Join(words, " ")}
	var err error
	// "Local" is what time calls the zone of the machine, whichever that is.
	if s.zone, err = time.LoadLocation(zone); err != nil || zone == "Local" {
		return nil, wrong(`webb knows no time zone %q: it is named as in "Europe/Berlin" or "UTC"`, zone)
	}
	if err = s.read(words); err == nil {
		return s, nil
	}
	if text := meant(words); text != "" && (&Schedule{}).read(strings.Fields(text)) == nil {
		return nil, wrong("%q is not a schedule; write %q", s.text, text)
	}
	return nil, err
}

func (s *Schedule) read(words []string) (err error) {
	switch {
	case len(words) == 0:
		return wrong("there is no schedule: %s", forms)
	case strings.ContainsAny(words[0][:1], "*0123456789"):
		s.clock, err = cron(words)
	case words[0] == "every" && len(words) > 1:
		if s.every, err = interval(words[1]); err == nil && len(words) > 2 {
			s.hours, err = hoursOf(words[2:], s.every)
		}
	case len(words) > 2 && words[len(words)-2] == "at":
		s.clock, err = atTime(words[:len(words)-2], words[len(words)-1])
	default:
		return wrong("%q is not a schedule: %s", strings.Join(words, " "), forms)
	}
	return err
}

// atTime is a time of day on some days.
func atTime(on []string, at string) (f fields, err error) {
	f = fields{month: 1<<13 - 1, weekday: everyDay, anyDay: true}
	if len(on) != 1 || on[0] != "daily" {
		if f.weekday, err = daysOf(on); err != nil {
			return f, err
		}
	}
	past, err := clockTime(at)
	f.hour, f.minute = 1<<int(past.Hours()), 1<<(int(past.Minutes())%60)
	return f, err
}

var commas = strings.NewReplacer(", and ", ",", " and ", ",")

// daysOf reads days of the week, joined by commas or and.
func daysOf(words []string) (days uint64, err error) {
	for name := range strings.SplitSeq(commas.Replace(strings.Join(words, " ")), ",") {
		name = strings.TrimSpace(name)
		day := daysOfWeek[name]
		if day == 0 {
			return 0, wrong(`%q names no day here: write "mondays", and so for each day, "weekdays", or several as in "tuesdays and thursdays"`, name)
		}
		days |= day
	}
	return days, nil
}

// clockTime is a time of day, counted from midnight.
func clockTime(text string) (time.Duration, error) {
	m := timeOfDay.FindStringSubmatch(text)
	if m == nil {
		return 0, wrong(`%q is not a time from 0:00 to 23:59: write it as in "9:00" or "17:30", and midnight is "0:00"`, text)
	}
	return time.ParseDuration(m[1] + "h" + m[2] + "m")
}

func interval(text string) (time.Duration, error) {
	d, err := time.ParseDuration(text)
	switch {
	case err != nil:
		return 0, wrong(`%q is not an interval: write minutes and hours with their unit, as in "every 30m" or "every 48h"`, text)
	case d < shortest:
		return 0, wrong(`%q is too short: the shortest interval is "every 1m"`, text)
	case d > longest:
		return 0, wrong(`%q is too long: the longest interval is "every 720h"`, text)
	}
	return d, nil
}

// Next is when a check of the monitor id is due after a time, when so many checks before
// it have failed in a row.
func (s *Schedule) Next(id string, after time.Time, failures int) time.Time {
	next := s.next(id, after)
	if failures <= patience {
		return next
	}
	own := s.every
	if own == 0 {
		own = s.next(id, next).Sub(next)
	}
	apart := own
	for i := patience; i < failures && apart < day; i++ {
		apart *= 2
	}
	// Whole intervals are left out, so that a check stays at a time of the schedule and
	// is no more than a day away, unless the schedule itself is.
	skip := (min(apart, day) - own).Truncate(own)
	if skip <= 0 {
		return next
	}
	return s.next(id, next.Add(skip-1))
}

func (s *Schedule) next(id string, after time.Time) time.Time {
	h := fnv.New64a()
	h.Write([]byte(id))
	// Seconds are enough to spread by, and read better.
	share := func(d time.Duration) time.Duration {
		return time.Duration(h.Sum64()%uint64(d/time.Second)) * time.Second
	}
	if s.every == 0 {
		offset := share(time.Minute)
		return s.clock.after(after.Add(-offset), s.zone).Add(offset)
	}
	if s.hours != nil {
		return s.hours.after(after, s.every, share, s.zone)
	}
	// Intervals are counted from 1970, so that they do not depend on when webb started.
	offset := share(s.every)
	since := after.Sub(time.Unix(0, 0)) - offset
	past := since / s.every
	if since < 0 && since%s.every != 0 {
		past--
	}
	return time.Unix(0, 0).UTC().Add(offset + (past+1)*s.every)
}

// fields are the times a cron expression names: a bit for each value.
type fields struct {
	minute, hour, day, month, weekday uint64
	anyDay, anyWeekday                bool // the field is *
}

var months = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
var days = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func cron(words []string) (f fields, err error) {
	if len(words) != 5 {
		return f, wrong("a cron expression has five fields, minute, hour, day of the month, month and day of the week, and this one has %d", len(words))
	}
	for i, p := range []struct {
		name     string
		from, to int
		names    []string // of the values, the first being from
		into     *uint64
	}{
		{"minute", 0, 59, nil, &f.minute},
		{"hour", 0, 23, nil, &f.hour},
		{"day of the month", 1, 31, nil, &f.day},
		{"month", 1, 12, months, &f.month},
		{"day of the week", 0, 7, days, &f.weekday},
	} {
		for part := range strings.SplitSeq(words[i], ",") {
			set, why := values(part, p.from, p.to, p.names)
			if why != "" {
				return f, wrong("%s %q: %s", p.name, words[i], why)
			}
			*p.into |= set
		}
	}
	f.weekday |= f.weekday >> 7 // Sunday is 0 and 7
	f.anyDay, f.anyWeekday = words[2] == "*", words[4] == "*"
	if f.anyWeekday && !f.comes() {
		return f, wrong("%q never comes: no month it names has such a day", strings.Join(words, " "))
	}
	return f, nil
}

// comes reports whether one of the months has one of the days.
func (f fields) comes() bool {
	first := bits.TrailingZeros64(f.day)
	for m := time.January; m <= time.December; m++ {
		// 2024 has a 29 February.
		if f.month>>m&1 == 1 && first <= time.Date(2024, m+1, 0, 0, 0, 0, 0, time.UTC).Day() {
			return true
		}
	}
	return false
}

// values are those one part of a field names, or why it names none.
func values(part string, from, to int, names []string) (set uint64, why string) {
	number := func(text string) (int, bool) {
		for i, name := range names {
			if text == name {
				return from + i, true
			}
		}
		n, err := strconv.ParseUint(text, 10, 8)
		return int(n), err == nil && int(n) >= from && int(n) <= to
	}
	takes := "takes numbers from " + strconv.Itoa(from) + " to " + strconv.Itoa(to) + `, ranges such as "` + strconv.Itoa(from+1) + "-" + strconv.Itoa(from+4) + `", steps such as "*/2", and lists of these with commas`
	body, by, stepped := strings.Cut(part, "/")
	step := 1
	if stepped {
		n, err := strconv.ParseUint(by, 10, 8)
		if err != nil || n == 0 {
			return 0, `a step is a number after a range, as in "*/2"`
		}
		step = int(n)
	}
	first, last := from, to
	if body != "*" {
		a, b, ranged := strings.Cut(body, "-")
		var ok bool
		if first, ok = number(a); !ok {
			return 0, takes
		}
		last = first
		if ranged {
			if last, ok = number(b); !ok {
				return 0, takes
			}
		} else if stepped {
			return 0, `a step is a number after a range, as in "*/2"`
		}
		if last < first {
			end := to
			if to == 7 {
				end = 6
			}
			return 0, "a range goes upwards: write \"" + a + "-" + strconv.Itoa(end) + "," + strconv.Itoa(from) + "-" + b + `"`
		}
	}
	for v := first; v <= last; v += step {
		set |= 1 << v
	}
	return set, ""
}

// after is the first moment after t at which the clocks of a zone show one of the times.
func (f fields) after(t time.Time, zone *time.Location) time.Time {
	y, m, d := t.In(zone).Date()
	// 29 February is at most eight years away.
	for i := range 9 * 366 {
		date := time.Date(y, m, d+i, 0, 0, 0, 0, time.UTC)
		if !f.on(date) {
			continue
		}
		var first time.Time
		for hour := range 24 {
			for minute := range 60 {
				if f.hour>>hour&1 == 0 || f.minute>>minute&1 == 0 {
					continue
				}
				for _, at := range moments(date.Add(time.Duration(hour)*time.Hour+time.Duration(minute)*time.Minute), zone, f.hour == everyHour) {
					if at.After(t) && (first.IsZero() || at.Before(first)) {
						first = at
					}
				}
			}
		}
		if !first.IsZero() {
			return first
		}
	}
	return time.Time{} // cron refuses what never comes
}

func (f fields) on(date time.Time) bool {
	day, weekday := f.day>>date.Day()&1 == 1, f.weekday>>date.Weekday()&1 == 1
	switch {
	case f.month>>date.Month()&1 == 0:
		return false
	case f.anyDay:
		return weekday
	case f.anyWeekday:
		return day
	}
	return day || weekday
}

// moments are when a time the clocks of a zone show is due, wall being that time as if in
// UTC: once, but for a schedule of every hour, which goes by the time that passes.
func moments(wall time.Time, zone *time.Location, hourly bool) []time.Time {
	shown := func(t time.Time) time.Time {
		_, offset := t.In(zone).Zone()
		return t.UTC().Add(time.Duration(offset) * time.Second)
	}
	at := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, zone)
	start, end := at.ZoneBounds()
	if s := shown(at); !s.Equal(wall) {
		// The clocks skip it. Date answers with a moment on one side of the change.
		switch {
		case hourly:
			return nil
		case s.After(wall):
			return []time.Time{start.UTC()}
		}
		return []time.Time{end.UTC()}
	}
	// Where the clocks go back, a time is shown on both sides of the change.
	first, second := at, time.Time{}
	if !start.IsZero() {
		back := shown(start.Add(-1)).Add(1).Sub(shown(start))
		if before := at.Add(-back); back > 0 && before.Before(start) {
			first, second = before, at
		}
	}
	if !end.IsZero() {
		back := shown(end.Add(-1)).Add(1).Sub(shown(end))
		if again := at.Add(back); back > 0 && !again.Before(end) {
			second = again
		}
	}
	if hourly && !second.IsZero() {
		return []time.Time{first.UTC(), second.UTC()}
	}
	return []time.Time{first.UTC()}
}
