package schedule

import (
	"slices"
	"time"
)

// hours are a stretch of the day on some days of the week.
type hours struct {
	from, to time.Duration // since the midnight before, to being later than from
	days     uint64        // on which they begin
}

// hoursOf reads what stands behind an interval: from 8:00 to 18:00 on weekdays.
func hoursOf(words []string, every time.Duration) (*hours, error) {
	if every > day {
		return nil, wrong(`an interval with hours or days is "24h" at most: for a time on some days, write "mondays at 9:00"`)
	}
	h, err := &hours{0, day, everyDay}, error(nil)
	if len(words) > 3 && words[0] == "from" && words[2] == "to" {
		if h.from, err = clockTime(words[1]); err != nil {
			return nil, err
		}
		if h.to, err = clockTime(words[3]); err != nil {
			return nil, err
		}
		if h.to == h.from {
			return nil, wrong("from %s to %s are no hours: leave them out for the whole day", words[1], words[3])
		}
		if h.to < h.from {
			h.to += day
		}
		words = words[4:]
	}
	if len(words) > 1 && words[0] == "on" && !slices.Contains(words, "from") {
		if h.days, err = daysOf(words[1:]); err != nil {
			return nil, err
		}
		words = nil
	}
	if len(words) > 0 {
		return nil, wrong("%q is not understood: %s", words[0], within)
	}
	return h, nil
}

// on are the moments at which the hours of a date begin and end, which is the same moment
// when they are none of its hours. The date is its midnight as if in UTC.
func (h *hours) on(date time.Time, zone *time.Location) (begin, end time.Time) {
	if h.days>>date.Weekday()&1 == 0 {
		return begin, end
	}
	return moments(date.Add(h.from), zone, false)[0], moments(date.Add(h.to), zone, false)[0]
}

// after is the first moment after t that is so many intervals after the hours began, and
// a monitor's share of the first one.
func (h *hours) after(t time.Time, every time.Duration, share func(time.Duration) time.Duration, zone *time.Location) time.Time {
	y, m, d := t.In(zone).Date()
	first := share(min(every, h.to-h.from))
	// Hours that the clocks skip are there a week later.
	for i := -1; i < 30; i++ {
		begin, end := h.on(time.Date(y, m, d+i, 0, 0, 0, 0, time.UTC), zone)
		if !begin.Before(end) {
			continue
		}
		// The change of the clocks may have left less of them than that.
		due := begin.Add(first % end.Sub(begin))
		if !due.After(t) {
			due = due.Add((t.Sub(due)/every + 1) * every)
		}
		if due.Before(end) {
			return due
		}
	}
	return time.Time{} // there are none in a month
}

// Open reports whether a check can be made at a time: within its hours, when the schedule
// has any.
func (s *Schedule) Open(t time.Time) bool {
	if s.hours == nil {
		return true
	}
	y, m, d := t.In(s.zone).Date()
	for i := -1; i < 1; i++ {
		begin, end := s.hours.on(time.Date(y, m, d+i, 0, 0, 0, 0, time.UTC), s.zone)
		if !t.Before(begin) && t.Before(end) {
			return true
		}
	}
	return false
}
