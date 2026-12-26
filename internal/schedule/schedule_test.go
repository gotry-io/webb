package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

func parse(t *testing.T, text, zone string) *Schedule {
	t.Helper()
	s, err := Parse(text, zone)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func at(t *testing.T, text string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// minutes are the next n times a schedule is due, to the minute, since each monitor has a
// second of its own.
func minutes(s *Schedule, after time.Time, n int) string {
	var out []string
	for range n {
		after = s.Next("a", after, 0)
		out = append(out, after.In(s.zone).Truncate(time.Minute).Format("Mon 02 Jan 15:04 -07"))
	}
	return strings.Join(out, ", ")
}

func TestDue(t *testing.T) {
	for _, c := range []struct{ text, zone, after, want string }{
		{"daily at 9:00", "", "2026-12-01T08:00:00Z", "Tue 01 Dec 09:00 +00, Wed 02 Dec 09:00 +00"},
		{"Daily  at 09:05", "Asia/Shanghai", "2026-12-01T08:00:00Z", "Wed 02 Dec 09:05 +08, Thu 03 Dec 09:05 +08"},
		{"weekdays at 23:59", "", "2026-12-03T23:59:59Z", "Fri 04 Dec 23:59 +00, Mon 07 Dec 23:59 +00"},
		{"mondays at 0:00", "", "2026-12-01T08:00:00Z", "Mon 07 Dec 00:00 +00, Mon 14 Dec 00:00 +00"},
		{"tuesdays, Thursdays, and sundays at 9:00", "", "2026-12-01T08:00:00Z", "Tue 01 Dec 09:00 +00, Thu 03 Dec 09:00 +00, Sun 06 Dec 09:00 +00"},
		{"weekdays and saturdays at 9:00", "", "2026-12-04T08:00:00Z", "Fri 04 Dec 09:00 +00, Sat 05 Dec 09:00 +00, Mon 07 Dec 09:00 +00"},
		{"sundays at 9:00", "", "2026-12-01T08:00:00Z", "Sun 06 Dec 09:00 +00, Sun 13 Dec 09:00 +00"},
		{"*/20 9-10 * * *", "", "2026-12-01T10:30:00Z", "Tue 01 Dec 10:40 +00, Wed 02 Dec 09:00 +00, Wed 02 Dec 09:20 +00"},
		{"5,35 8-12/2 * * mon-fri", "", "2026-12-04T13:00:00Z", "Mon 07 Dec 08:05 +00, Mon 07 Dec 08:35 +00, Mon 07 Dec 10:05 +00"},
		{"0 9 31 * *", "", "2026-12-31T10:00:00Z", "Sun 31 Jan 09:00 +00, Wed 31 Mar 09:00 +00, Mon 31 May 09:00 +00"},
		{"0 0 29 feb *", "", "2026-12-01T00:00:00Z", "Tue 29 Feb 00:00 +00, Sun 29 Feb 00:00 +00"},
		{"0 0 29 2 *", "", "2096-12-01T00:00:00Z", "Fri 29 Feb 00:00 +00"},
		{"0 9 13 * 5", "", "2026-12-04T10:00:00Z", "Fri 11 Dec 09:00 +00, Sun 13 Dec 09:00 +00, Fri 18 Dec 09:00 +00"},
		{"0 9 * * 5-7", "", "2026-12-04T10:00:00Z", "Sat 05 Dec 09:00 +00, Sun 06 Dec 09:00 +00, Fri 11 Dec 09:00 +00"},
		{"0 9 * * 0", "", "2026-12-04T10:00:00Z", "Sun 06 Dec 09:00 +00, Sun 13 Dec 09:00 +00"},
		{"0 0 1 1,7 *", "", "2026-12-04T10:00:00Z", "Fri 01 Jan 00:00 +00, Thu 01 Jul 00:00 +00"},
	} {
		s := parse(t, c.text, c.zone)
		if got := minutes(s, at(t, c.after), strings.Count(c.want, ",")+1); got != c.want {
			t.Errorf("%s after %s is due %s, want %s", c.text, c.after, got, c.want)
		}
	}
}

func TestWhenTheClocksChange(t *testing.T) {
	const berlin = "Europe/Berlin" // 2:00 to 3:00 on 28 March 2027, back at 3:00 on 31 October
	for _, c := range []struct{ name, text, zone, after, want string }{
		{"a time that is skipped", "daily at 2:30", berlin, "2027-03-27T12:00:00Z", "Sun 28 Mar 03:00 +02, Mon 29 Mar 02:30 +02"},
		{"several of them are one", "0,30 2,3 * * *", berlin, "2027-03-27T12:00:00Z", "Sun 28 Mar 03:00 +02, Sun 28 Mar 03:30 +02, Mon 29 Mar 02:00 +02"},
		{"every quarter past the gap", "*/15 * * * *", berlin, "2027-03-28T00:40:00Z", "Sun 28 Mar 01:45 +01, Sun 28 Mar 03:00 +02, Sun 28 Mar 03:15 +02"},
		{"half past every hour", "30 * * * *", berlin, "2027-03-28T00:00:00Z", "Sun 28 Mar 01:30 +01, Sun 28 Mar 03:30 +02"},
		{"a time that comes twice", "daily at 2:30", berlin, "2027-10-30T12:00:00Z", "Sun 31 Oct 02:30 +02, Mon 01 Nov 02:30 +01"},
		{"asked between the two", "daily at 2:30", berlin, "2027-10-31T00:45:00Z", "Mon 01 Nov 02:30 +01"},
		{"every half hour through both", "*/30 * * * *", berlin, "2027-10-31T00:20:00Z", "Sun 31 Oct 02:30 +02, Sun 31 Oct 02:00 +01, Sun 31 Oct 02:30 +01, Sun 31 Oct 03:00 +01"},
		{"a zone that moves by half an hour", "daily at 2:15", "Australia/Lord_Howe", "2026-10-03T00:00:00Z", "Sun 04 Oct 02:30 +11, Mon 05 Oct 02:15 +11"},
		{"a change at midnight", "daily at 0:00", "America/Havana", "2024-03-09T12:00:00Z", "Sun 10 Mar 01:00 -04, Mon 11 Mar 00:00 -04"},
		{"a day that is missing", "daily at 9:00", "Pacific/Apia", "2011-12-30T00:00:00Z", "Sat 31 Dec 00:00 +14, Sat 31 Dec 09:00 +14"},
	} {
		if got := minutes(parse(t, c.text, c.zone), at(t, c.after), strings.Count(c.want, ",")+1); got != c.want {
			t.Errorf("%s: %s after %s is due %s, want %s", c.name, c.text, c.after, got, c.want)
		}
	}
}

func TestAnIntervalGoesByTheTimeThatPasses(t *testing.T) {
	s := parse(t, "every 90m", "Europe/Berlin")
	due := s.Next("a", at(t, "2027-03-27T12:00:00Z"), 0)
	for range 40 {
		next := s.Next("a", due, 0)
		if next.Sub(due) != 90*time.Minute {
			t.Fatalf("%v follows %v", next, due)
		}
		due = next
	}
}

// checks are when a monitor's checks begin within a time, to the minute, as in "Mon 8:07".
func checks(t *testing.T, s *Schedule, id, from, to string) (out []time.Time) {
	t.Helper()
	for due := s.Next(id, at(t, from).Add(-1), 0); due.Before(at(t, to)); due = s.Next(id, due, 0) {
		out = append(out, due.In(s.zone))
	}
	return out
}

func TestHours(t *testing.T) {
	const berlin = "Europe/Berlin"
	for _, c := range []struct {
		name, text, zone, from, to string
		first, last                string // that any monitor is checked at, at most a tenth of the interval inside the hours
		each                       int    // how many checks each monitor has
	}{
		{"working hours", "every 15m from 8:00 to 18:00 on weekdays", berlin, "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z", "Tue 08:0", "Tue 17:5", 40},
		{"not on other days", "every 15m from 8:00 to 18:00 on weekdays", berlin, "2026-12-04T18:00:00Z", "2026-12-07T09:00:00Z", "Mon 08:0", "Mon 09:5", 8},
		{"a night", "every 10m from 22:30 to 6:00", "", "2026-12-01T12:00:00Z", "2026-12-02T12:00:00Z", "Tue 22:3", "Wed 05:5", 45},
		{"its day is the one it begins on", "every 1h from 22:00 to 6:00 on fridays", "", "2026-12-01T00:00:00Z", "2026-12-08T00:00:00Z", "Fri 22:0", "Sat 05:5", 8},
		{"until midnight", "every 30m from 18:00 to 0:00 on sundays", "", "2026-12-01T00:00:00Z", "2026-12-08T00:00:00Z", "Sun 18:0", "Sun 23:5", 12},
		{"whole days", "every 1h on saturdays and sundays", berlin, "2026-12-01T00:00:00Z", "2026-12-08T00:00:00Z", "Sat 00:0", "Sun 23:5", 48},
		{"an interval that does not divide them", "every 45m from 9:00 to 10:00", "", "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z", "Tue 09:0", "Tue 09:5", 0},
		{"one longer than they are", "every 24h from 9:00 to 11:00", "", "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z", "Tue 09:0", "Tue 10:5", 1},
		{"a night that is shorter", "every 30m from 22:00 to 6:00", berlin, "2027-03-27T12:00:00Z", "2027-03-28T12:00:00Z", "Sat 22:0", "Sun 05:5", 14},
		{"a night that is longer", "every 30m from 22:00 to 6:00", berlin, "2027-10-30T12:00:00Z", "2027-10-31T12:00:00Z", "Sat 22:0", "Sun 05:5", 18},
		{"both hours that look the same", "every 10m from 2:00 to 3:00", berlin, "2027-10-30T12:00:00Z", "2027-10-31T12:00:00Z", "Sun 02:0", "Sun 02:5", 12},
		{"an end that comes twice", "every 10m from 1:00 to 2:30", berlin, "2027-10-30T12:00:00Z", "2027-10-31T12:00:00Z", "Sun 01:0", "Sun 02:2", 9},
		{"a beginning that is skipped", "every 10m from 2:30 to 4:00", berlin, "2027-03-27T12:00:00Z", "2027-03-28T12:00:00Z", "Sun 03:0", "Sun 03:5", 6},
		{"hours of which little is left", "every 24h from 1:30 to 3:10", berlin, "2027-03-27T12:00:00Z", "2027-03-28T12:00:00Z", "Sun 01:3", "Sun 03:0", 1},
		{"hours that are skipped", "every 10m from 2:00 to 3:00", berlin, "2027-03-27T12:00:00Z", "2027-03-29T12:00:00Z", "Mon 02:0", "Mon 02:5", 6},
		{"a day that is missing", "every 1h", "Pacific/Apia", "2011-12-29T10:00:00Z", "2011-12-31T10:00:00Z", "Thu 00:0", "Sat 23:5", 48},
		{"the days beside it", "every 1h from 8:00 to 10:00", "Pacific/Apia", "2011-12-29T10:00:00Z", "2011-12-31T10:00:00Z", "Thu 08:0", "Sat 09:5", 4},
	} {
		s := parse(t, c.text, c.zone)
		var first, last time.Time
		for i := range 100 {
			got := checks(t, s, fmt.Sprint("monitor ", i), c.from, c.to)
			if len(got) == 0 || (c.each > 0 && len(got) != c.each) {
				t.Errorf("%s: %s has a monitor checked at %v, want %d checks", c.name, c.text, got, c.each)
				break
			}
			for _, due := range got {
				if !s.Open(due) {
					t.Errorf("%s: %s is due %v, which is not in its hours", c.name, c.text, due)
				}
			}
			if first.IsZero() || got[0].Before(first) {
				first = got[0]
			}
			if got[len(got)-1].After(last) {
				last = got[len(got)-1]
			}
		}
		if a, b := first.Format("Mon 15:04"), last.Format("Mon 15:04"); !strings.HasPrefix(a, c.first) || !strings.HasPrefix(b, c.last) {
			t.Errorf("%s: %s is due from %s to %s, want from %s… to %s…", c.name, c.text, a, b, c.first, c.last)
		}
	}
}

func TestWhatIsWithinTheHours(t *testing.T) {
	for _, c := range []struct {
		text, at string
		want     bool
	}{
		{"every 15m from 8:00 to 18:00 on weekdays", "2026-12-01T07:00:00Z", true}, // 8:00 in Berlin
		{"every 15m from 8:00 to 18:00 on weekdays", "2026-12-01T06:59:59Z", false},
		{"every 15m from 8:00 to 18:00 on weekdays", "2026-12-01T16:59:59Z", true},
		{"every 15m from 8:00 to 18:00 on weekdays", "2026-12-01T17:00:00Z", false},
		{"every 15m from 8:00 to 18:00 on weekdays", "2026-12-05T12:00:00Z", false},
		{"every 15m from 22:00 to 6:00 on fridays", "2026-12-05T04:59:00Z", true},
		{"every 15m from 22:00 to 6:00 on fridays", "2026-12-04T04:59:00Z", false},
		{"every 15m on saturdays", "2026-12-04T23:00:00Z", true},
		{"every 15m on saturdays", "2026-12-05T23:00:00Z", false},
		{"every 15m", "2026-12-05T23:00:00Z", true},
		{"daily at 9:00", "2026-12-05T23:00:00Z", true},
		{"*/15 9-17 * * mon-fri", "2026-12-05T23:00:00Z", true},
	} {
		if got := parse(t, c.text, "Europe/Berlin").Open(at(t, c.at)); got != c.want {
			t.Errorf("%s at %s: %v", c.text, c.at, got)
		}
	}
}

// Whatever is asked, the answer is later, and the same when asked from any moment before it.
func TestNextIsTheFirstAfter(t *testing.T) {
	for _, text := range []string{"every 1m", "every 7m", "every 720h", "daily at 2:30", "*/7 * * * *", "0 */5 * * 1", "every 7m from 22:30 to 2:30", "every 25m from 2:00 to 3:00 on sundays"} {
		s := parse(t, text, "Europe/Berlin")
		for _, id := range []string{"a", "b"} {
			now, end := at(t, "2027-10-30T20:00:00Z"), at(t, "2027-10-31T06:00:00Z")
			due := s.Next(id, now, 0)
			for ; now.Before(end); now = now.Add(31 * time.Second) {
				got := s.Next(id, now, 0)
				if !got.After(now) || got.Before(due) || (now.Before(due) && !got.Equal(due)) {
					t.Fatalf("%s of %s after %v is due %v, and %v before", text, id, now, got, due)
				}
				due = got
			}
		}
	}
}

func TestSpreading(t *testing.T) {
	now := at(t, "2026-12-01T08:59:59Z")
	for text, within := range map[string]time.Duration{"every 30m": 30 * time.Minute, "daily at 9:00": time.Minute, "* * * * *": time.Minute} {
		quarters := map[time.Duration]int{}
		for i := range 400 {
			id := fmt.Sprintf("01990a2e-7c1b-7d3a-9a53-%012d", i)
			due := parse(t, text, "").Next(id, now, 0)
			if again := parse(t, text, "").Next(id, now, 0); !again.Equal(due) {
				t.Fatalf("%s of one monitor is due %v and %v", text, due, again)
			}
			after := due.Sub(now.Add(time.Second))
			if after < 0 || after >= within {
				t.Fatalf("%s is due %v, which is not within %v of 9:00", text, due, within)
			}
			quarters[after*4/within]++
		}
		for q := range time.Duration(4) {
			if quarters[q] < 60 {
				t.Errorf("%s: %d of 400 monitors in quarter %d", text, quarters[q], q+1)
			}
		}
	}
}

func TestFailuresMoveChecksApart(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string // after so many failures in a row, from the due time before
	}{
		{"every 30m", []string{"30m", "30m", "30m", "1h", "2h", "4h", "8h", "16h", "24h", "24h"}},
		{"every 23h", []string{"23h", "23h", "23h", "23h", "23h"}},
		{"every 48h", []string{"48h", "48h", "48h", "48h", "48h"}},
		{"*/15 * * * *", []string{"15m", "15m", "15m", "30m", "1h", "2h", "4h", "8h", "16h", "24h"}},
		{"daily at 9:00", []string{"24h", "24h", "24h", "24h", "24h"}},
		{"every 30m from 0:00 to 23:00", []string{"30m", "30m", "30m", "1h", "2h", "4h", "8h"}},
	} {
		s := parse(t, c.text, "")
		due := s.Next("a", at(t, "2026-12-01T09:01:00Z"), 0)
		for failures, want := range c.want {
			d, _ := time.ParseDuration(want)
			// A check ends a little after it was due.
			for _, late := range []time.Duration{0, 40 * time.Second} {
				if strings.HasPrefix(c.text, "daily") || late < 15*time.Minute {
					if got := s.Next("a", due.Add(late), failures).Sub(due); got != d {
						t.Errorf("%s after %d failures and %v: next in %v, want %v", c.text, failures, late, got, d)
					}
				}
			}
		}
		if got := s.Next("a", due, 1_000_000); !got.After(due) || got.Sub(due) > 48*time.Hour {
			t.Errorf("%s after a million failures: next in %v", c.text, got.Sub(due))
		}
	}
}

// The time between two hours is no interval, and a check that has moved apart is made in
// hours too.
func TestFailuresAndHours(t *testing.T) {
	s := parse(t, "every 1h from 9:00 to 17:00", "")
	const id = "a"
	day := checks(t, s, id, "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z")
	next := checks(t, s, id, "2026-12-02T00:00:00Z", "2026-12-03T00:00:00Z")
	for _, c := range []struct {
		after    time.Time
		failures int
		want     time.Time
	}{
		{day[0], 3, day[2]},
		{day[0], 5, next[0]}, // 8 hours, which end with the day's last
		{day[6], 3, next[0]},
		{day[7], 1, next[0]},
		{day[7], 4, next[3]},
		{day[2], 9, next[2]},
	} {
		if got := s.Next(id, c.after, c.failures); !got.Equal(c.want) {
			t.Errorf("after %v and %d failures: %v, want %v", c.after, c.failures, got, c.want)
		}
	}
}

func TestWhatWasProbablyMeant(t *testing.T) {
	for text, want := range map[string]string{
		"30m":                          "every 30m",
		"90 minutes":                   "every 1h30m",
		"every 30":                     "every 30m",
		"every 5 minutes":              "every 5m",
		"every hour":                   "every 1h",
		"hourly":                       "every 1h",
		"every 2 days":                 "every 48h",
		"every 7d":                     "every 168h",
		"daily":                        "daily at 9:00",
		"every day":                    "daily at 9:00",
		"Every day at 17:30":           "daily at 17:30",
		"9:00":                         "daily at 9:00",
		"at 9 am":                      "daily at 9:00",
		"daily at 9":                   "daily at 9:00",
		"daily at 12am":                "daily at 0:00",
		"daily at 12:15 pm":            "daily at 12:15",
		"each weekday at 5pm":          "weekdays at 17:00",
		"weekly":                       "mondays at 9:00",
		"monday at 9:00":               "mondays at 9:00",
		"every monday":                 "mondays at 9:00",
		"every tue and thu at 8:30":    "tuesdays and thursdays at 8:30",
		"on Monday, Tuesday at 8:30":   "mondays and tuesdays at 8:30",
		"mondays and fridays":          "mondays and fridays at 9:00",
		"weekends":                     "saturdays and sundays at 9:00",
		"every week on friday at noon": "",
		"every 30m at 9:00":            "",
		"daily at 9:00 and 17:00":      "",
		"daily and mondays at 9:00":    "",
		"every other day":              "",
		"every 60 days":                "",
		"every 0 minutes":              "",
		"at 25":                        "",
	} {
		_, err := Parse(text, "")
		if !failure.Is(err, failure.InvalidRequest) {
			t.Errorf("%q: %v; want invalid_request", text, err)
			continue
		}
		if _, meant, _ := strings.Cut(err.Error(), " is not a schedule; write "); meant != "" != (want != "") || want != "" && meant != strconv.Quote(want) {
			t.Errorf("%q: %v; want %q", text, err, want)
		}
	}
}

func TestMistakesSayWhatWouldBeRight(t *testing.T) {
	for _, c := range []struct{ text, zone, want string }{
		{"", "", `"every 30m"`},
		{"often", "", `"every 30m", "daily at 9:00", "weekdays at 9:00", "mondays at 9:00"`},
		{"every 30", "", `"every 30m"`},
		{"every 15m from 8:00", "", `"every 15m from 8:00 to 18:00 on weekdays"`},
		{"every 15m between 8:00 and 18:00", "", `"every 15m from 8:00 to 18:00 on weekdays"`},
		{"every 15m on weekdays from 8:00 to 18:00", "", `"every 15m from 8:00 to 18:00 on weekdays"`},
		{"every 15m weekdays", "", `"every 15m from 8:00 to 18:00 on weekdays"`},
		{"every 15m from 8am to 6pm", "", `"8am" is not a time from 0:00 to 23:59`},
		{"every 15m from 8:00 to 24:00", "", `midnight is "0:00"`},
		{"every 15m from 8:00 to 8:00", "", "leave them out"},
		{"every 15m on", "", `"every 15m from 8:00 to 18:00 on weekdays"`},
		{"every 15m on monday", "", `"monday" names no day here: write "mondays"`},
		{"every 15m on mondays tuesdays", "", `"mondays tuesdays"`},
		{"every 15m on mondays,", "", `""`},
		{"every 15m on daily", "", `"daily"`},
		{"every 15m on holidays", "", `"holidays"`},
		{"every 48h on weekdays", "", `"mondays at 9:00"`},
		{"daily and mondays at 9:00", "", `"daily" names no day here`},
		{"every now", "", `"now" is not an interval: write minutes and hours with their unit, as in "every 30m"`},
		{"every 30s", "", `"every 1m"`},
		{"every -1h", "", `"every 1m"`},
		{"every 1000h", "", `"every 720h"`},
		{"daily at 9.00", "", `write it as in "9:00"`},
		{"mondays at 24:00", "", "0:00 to 23:59"},
		{"mondays and feasts at 9:00", "", `"feasts" names no day here: write "mondays"`},
		{"0 9 * *", "", "five fields"},
		{"0 0 9 * * *", "", "five fields"},
		{"60 * * * *", "", `minute "60": takes numbers from 0 to 59`},
		{"0 24 * * *", "", `hour "24": takes numbers from 0 to 23`},
		{"0 0 0 * *", "", `day of the month "0": takes numbers from 1 to 31`},
		{"0 0 * 13 *", "", `month "13": takes numbers from 1 to 12`},
		{"0 0 * * 8", "", `day of the week "8": takes numbers from 0 to 7`},
		{"0 0 L * *", "", `day of the month "l"`},
		{"0 9-17/0 * * *", "", "step"},
		{"0 17-9 * * *", "", `"17-23,0-9"`},
		{"0 0 31 2 *", "", "never"},
		{"0 0 30-31 feb *", "", "never"},
		{"*/15,,3 * * * *", "", "minute"},
		{"daily at 9:00", "Berlin", `"Europe/Berlin"`},
		{"daily at 9:00", "Local", `"Europe/Berlin"`},
		{"daily at 9:00", "../../etc/passwd", `"Europe/Berlin"`},
	} {
		_, err := Parse(c.text, c.zone)
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q in %q: %v; want invalid_request that says %s", c.text, c.zone, err, c.want)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, text := range []string{"every 30m", "daily at 9:00", "*/15 9-17 1,15 * mon-fri", "0 0 29 2 *", "mondays at 23:59", "every 7m from 22:00 to 2:30 on fridays, sundays and mondays"} {
		f.Add(text)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, text string) {
		s, err := Parse(text, "Europe/Berlin")
		if err != nil {
			return
		}
		for _, failures := range []int{0, 5} {
			if next := s.Next("a", now, failures); !next.After(now) || !s.Open(next) {
				t.Errorf("%q is due %v", text, next)
			}
		}
	})
}
