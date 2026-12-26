package changedetection

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/schedule"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	shortest = time.Minute
	longest  = 720 * time.Hour
	day      = 24 * 60 // in minutes
)

var week = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// hours are when checks are made on a day of the week, in minutes since its midnight.
type hours struct{ from, to int }

func (d *draft) schedule() {
	timed := func(o options) options {
		if limit := o.object("time_schedule_limit"); limit.is("enabled", false) {
			return limit
		}
		return nil
	}
	has := func(o options) bool { return interval(o) > 0 || timed(o) != nil }
	own := !d.is("time_between_check_use_default", true)
	by := d.decided("time_between_check_group_mode", own, has)
	if by == nil {
		by = d.backup.requests
	}
	every, limit := interval(by), timed(by)
	if every == 0 {
		every = interval(d.backup.requests)
	}
	if every == 0 {
		every = 3 * time.Hour // what changedetection.io begins with
	}
	if bound := min(max(every, shortest), longest); bound != every {
		d.say("time_between_check", "it was %s, and webb checks at most every minute and at least every 30 days", wire.Duration(every))
		every = bound
	}

	application := d.backup.application
	zone := application.text("scheduler_timezone_default")
	if zone == "" {
		zone = application.text("timezone")
	}
	within := ""
	if limit != nil {
		if own := limit.text("timezone"); own != "" {
			zone = own
		}
		within = d.hours(limit)
		if within != "" && zone == "" {
			d.say("time_schedule_limit", "it names no time zone, and changedetection.io then goes by that of its machine. These hours are in UTC until timezone says otherwise")
		}
		if within != "" && every > 24*time.Hour {
			d.say("time_between_check", "it was %s; with hours or days it is at most a day", wire.Duration(every))
			every = 24 * time.Hour
		}
	}
	d.Schedule = "every " + wire.Duration(every) + within
	if _, err := schedule.Parse(d.Schedule, zone); err != nil && zone != "" {
		d.leave("the time zone", "webb knows no %s, so times are in UTC", quoted(zone))
		zone = ""
	}
	if zone != "UTC" {
		d.Timezone = zone
	}
}

// hours are what a weekly schedule adds to an interval.
func (d *draft) hours(limit options) string {
	var on []string
	var each []hours
	for _, name := range week {
		of := limit.object(name)
		if !of.is("enabled", false) {
			continue
		}
		var hour, minute int
		if _, err := fmt.Sscanf(of.text("start_time"), "%d:%d", &hour, &minute); err != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
			hour, minute = 0, 0
		}
		duration := of.object("duration")
		h, _ := duration.number("hours")
		m, _ := duration.number("minutes")
		lasts := int(min(max(h, 0), 24)*60 + min(max(m, 0), 59))
		if lasts == 0 {
			continue
		}
		from := hour*60 + minute
		on, each = append(on, name+"s"), append(each, hours{from, from + min(lasts, day)})
	}
	if on == nil {
		d.stop("time_schedule_limit", "no day is chosen, so changedetection.io does not check it either")
		return ""
	}
	widest := each[0]
	for _, one := range each {
		widest = hours{min(widest.from, one.from), max(widest.to, one.to)}
	}
	if slices.ContainsFunc(each, func(one hours) bool { return one != widest }) {
		d.say("time_schedule_limit", "the hours differ between the days, and webb has one stretch of the day for all of them. This one holds them all. Two monitors with other names can have hours of their own")
	}
	if widest.to-widest.from >= day {
		widest.to = widest.from + day
		if widest.from > 0 && len(on) < len(week) {
			widest.to-- // a day that begins at 8:00 ends at 7:59
		}
	}
	out := ""
	if widest.to-widest.from < day {
		clock := func(at int) string { return fmt.Sprintf("%d:%02d", at/60%24, at%60) }
		out = " from " + clock(widest.from) + " to " + clock(widest.to)
	}
	switch strings.Join(on, " ") {
	case strings.Join(week, "s ") + "s":
		return out
	case strings.Join(week[:5], "s ") + "s":
		return out + " on weekdays"
	}
	last := len(on) - 1
	if last == 0 {
		return out + " on " + on[0]
	}
	return out + " on " + strings.Join(on[:last], ", ") + " and " + on[last]
}
