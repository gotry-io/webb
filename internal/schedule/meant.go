package schedule

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	apart   = regexp.MustCompile(`(\d) +(am|pm|min(?:ute)?s?|h(?:ou)?rs?|days?|weeks?)\b`)
	lasting = regexp.MustCompile(`^(\d{0,4})(m|min(?:ute)?s?|h|h(?:ou)?rs?|d|days?|weeks?)$`)
	onClock = regexp.MustCompile(`^(\d{1,2})(?::([0-5]\d))?(am|pm)?$`)
)

// dayNamed are the days of the week as people write them, by their first three letters.
var dayNamed = map[string]string{
	"sun": "sundays", "mon": "mondays", "tue": "tuesdays", "wed": "wednesdays", "thu": "thursdays", "fri": "fridays", "sat": "saturdays",
}

// meant is the schedule that a text which is none stands for, "" when its words do not say
// it plainly. Where they name days and no time, it is one at 9:00.
func meant(words []string) string {
	text := apart.ReplaceAllString(strings.ReplaceAll(strings.Join(words, " "), ",", " "), "$1$2")
	var on []string
	var every time.Duration
	at, before := "", ""
	for _, word := range strings.Fields(text) {
		days, lasts, moment := daysMeant(word), lastsMeant(word, before), timeMeant(word, before)
		switch {
		case word == "on" && every > 0:
			return "" // hours belong to an interval in their own way
		case word == "every" || word == "each" || word == "on" || word == "at" || word == "and":
		case days != nil:
			on = append(on, days...)
		case lasts > 0 && every == 0:
			every = lasts
		case moment != "" && at == "":
			at = moment
		default:
			return ""
		}
		before = word
	}
	switch {
	case every > 0 && on == nil && at == "":
		return "every " + strings.Replace(strings.TrimSuffix(every.String(), "0s"), "h0m", "h", 1)
	case every > 0 || on == nil && at == "":
		return ""
	case on == nil:
		on = []string{"daily"}
	}
	if at == "" {
		at = "9:00"
	}
	return strings.Join(on, " and ") + " at " + at
}

func daysMeant(word string) []string {
	switch word {
	case "day", "daily":
		return []string{"daily"}
	case "weekday", "weekdays":
		return []string{"weekdays"}
	case "weekend", "weekends":
		return []string{"saturdays", "sundays"}
	case "weekly":
		return []string{"mondays"}
	}
	if len(word) < 3 {
		return nil
	}
	if name := dayNamed[word[:3]]; name != "" && (strings.HasPrefix(name, word) || word == "tues" || word == "thurs") {
		return []string{name}
	}
	return nil
}

func lastsMeant(word, before string) time.Duration {
	switch m := lasting.FindStringSubmatch(word); {
	case word == "hourly":
		return time.Hour
	case m != nil && (m[1] != "" || before == "every" || before == "each"):
		n := 1
		if m[1] != "" {
			n, _ = strconv.Atoi(m[1])
		}
		unit := map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': day, 'w': 7 * day}[m[2][0]]
		return time.Duration(n) * unit
	case before == "every" || before == "each":
		n, err := strconv.Atoi(word)
		if err == nil && n < 10_000 {
			return time.Duration(n) * time.Minute
		}
	}
	return 0
}

func timeMeant(word, before string) string {
	switch word {
	case "noon":
		return "12:00"
	case "midnight":
		return "0:00"
	}
	m := onClock.FindStringSubmatch(word)
	if m == nil || m[2] == "" && m[3] == "" && before != "at" {
		return ""
	}
	hour, _ := strconv.Atoi(m[1])
	if m[3] != "" {
		if hour < 1 || hour > 12 {
			return ""
		}
		if hour %= 12; m[3] == "pm" {
			hour += 12
		}
	}
	if m[2] == "" {
		m[2] = "00"
	}
	return strconv.Itoa(hour) + ":" + m[2]
}
