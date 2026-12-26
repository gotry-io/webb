package changedetection

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/chars"
)

// options are an object of a backup. A value may be anything, so each is asked for as
// what it should be, and is nothing when it is something else.
type options map[string]any

func (o options) text(name string) string {
	text, _ := o[name].(string)
	return strings.TrimSpace(text)
}

// maxList is how much of a list is looked at. It is far beyond what webb takes of any, so
// a longer one is refused, or named in a comment, as it is cut.
const maxList = 1_000

// list is a list of texts, without the empty ones and those that come again.
func (o options) list(name string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(value any) {
		if text, ok := value.(string); ok && len(out) < maxList {
			if text = strings.TrimSpace(text); text != "" && !seen[text] {
				seen[text] = true
				out = append(out, text)
			}
		}
	}
	add(o[name])
	all, _ := o[name].([]any)
	for _, value := range all {
		add(value)
	}
	return out
}

func (o options) is(name string, otherwise bool) bool {
	switch value := o[name].(type) {
	case bool:
		return value
	case float64:
		return value != 0
	case string:
		if is, err := strconv.ParseBool(strings.ToLower(value)); err == nil {
			return is
		}
	}
	return otherwise
}

func (o options) number(name string) (float64, bool) {
	switch value := o[name].(type) {
	case float64:
		return value, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	return 0, false
}

func (o options) object(name string) options {
	object, _ := o[name].(map[string]any)
	return object
}

// set reports whether an option says something: it is there, and neither empty, 0 nor
// false.
func (o options) set(name string) bool { return says(o[name]) }

func says(value any) bool {
	switch value := value.(type) {
	case nil:
		return false
	case bool:
		return value
	case float64:
		return value != 0
	case string:
		return strings.TrimSpace(value) != ""
	case []any:
		for _, one := range value {
			if says(one) {
				return true
			}
		}
		return false
	case map[string]any:
		for _, one := range value {
			if says(one) {
				return true
			}
		}
		return false
	}
	return true
}

// interval is the time between two checks, 0 when there is none.
func interval(o options) time.Duration {
	between := o.object("time_between_check")
	seconds := 0.0
	for unit, of := range map[string]float64{"weeks": 604800, "days": 86400, "hours": 3600, "minutes": 60, "seconds": 1} {
		if n, ok := between.number(unit); ok && n > 0 {
			seconds += n * of
		}
	}
	if minutes, ok := o.number("minutes_between_check"); ok && seconds == 0 && minutes > 0 {
		seconds = minutes * 60
	}
	return time.Duration(min(seconds, 1e9)) * time.Second
}

const maxSaid = 200 // characters of a text that a comment repeats

// said is a text of the backup as a comment repeats it: on one line and shortened.
func said(text string) string {
	text = strings.Join(strings.Fields(chars.Clean(text)), " ")
	if runes := []rune(text); len(runes) > maxSaid {
		text = string(runes[:maxSaid-1]) + "…"
	}
	return text
}

// quoted are texts of the backup as a comment names them, some of them when they are many.
func quoted(texts ...string) string {
	const most = 5
	var out []string
	for i, text := range texts {
		if i == most {
			out = append(out, "and "+strconv.Itoa(len(texts)-most)+" more")
			break
		}
		out = append(out, "“"+said(text)+"”")
	}
	return strings.Join(out, ", ")
}
