package schedule

import (
	"fmt"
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

// Whatever is asked, the answer is later, and the same when asked from any moment before it.
func TestNextIsTheFirstAfter(t *testing.T) {
	for _, text := range []string{"every 1m", "every 7m", "every 720h", "daily at 2:30", "*/7 * * * *", "0 */5 * * 1"} {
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

func TestMistakesSayWhatWouldBeRight(t *testing.T) {
	for _, c := range []struct{ text, zone, want string }{
		{"", "", `"every 30m"`},
		{"hourly", "", `"every 30m", "daily at 9:00", "weekdays at 9:00", "mondays at 9:00"`},
		{"every day", "", `"every 30m"`},
		{"every 30", "", `"every 30m"`},
		{"every 7d", "", `"every 48h"`},
		{"every 30s", "", `"every 1m"`},
		{"every -1h", "", `"every 1m"`},
		{"every 1000h", "", `"every 720h"`},
		{"daily", "", `"daily at 9:00"`},
		{"daily at 9am", "", `"daily at 9:00"`},
		{"mondays at 24:00", "", "0:00 to 23:59"},
		{"monday at 9:00", "", `"mondays at 9:00"`},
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
	for _, text := range []string{"every 30m", "daily at 9:00", "*/15 9-17 1,15 * mon-fri", "0 0 29 2 *", "mondays at 23:59"} {
		f.Add(text)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, text string) {
		s, err := Parse(text, "Europe/Berlin")
		if err != nil {
			return
		}
		if next := s.Next("a", now, 0); !next.After(now) {
			t.Errorf("%q is due %v", text, next)
		}
	})
}
