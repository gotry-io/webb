package monitors

import (
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// next is when a monitor is checked next, as in "Tue 8:30". Its minutes are cut to tens,
// since each monitor has its own.
func (b *bench) next(name string) string {
	b.t.Helper()
	return b.monitor(name).Due.Truncate(10 * time.Minute).Format("Mon 15:04")
}

// moves has the time be another one of the first week of December 2026.
func (b *bench) moves(to string) {
	b.t.Helper()
	at, err := time.Parse("2 15:04", to)
	if err != nil {
		b.t.Fatal(err)
	}
	b.now.Advance(time.Date(2026, 12, at.Day(), at.Hour(), at.Minute(), 0, 0, time.UTC).Sub(b.now.Now()))
}

func TestHours(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.moves("1 6:00")
	b.put("m", `{"urls": ["@/a"], "schedule": "every 10m from 8:00 to 18:00 on weekdays"}`)
	b.want("the first check is made at once", b.comes("m"), "initial /a")
	b.want("it was", b.now.Now().Format("15:04"), "06:00")
	b.want("the second", b.next("m"), "Tue 08:00")

	b.moves("1 17:59")
	b.comes("m")
	b.want("after the day's last", b.next("m"), "Wed 08:00")

	// One that somebody asks for is made whatever the hours.
	b.show(map[string]string{"/a": "two"})
	b.moves("1 22:00")
	if err := b.Check(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	b.now.Advance(10 * time.Minute) // the server was busy, or started again
	b.want("by hand", b.comes("m"), "changed /a")
	b.want("then", b.next("m"), "Wed 08:00")

	// One that was missed waits for the hours, and is made at once within them.
	b.show(map[string]string{"/a": "three"})
	b.moves("4 20:00")
	b.want("missed", b.comes("m"), "")
	b.want("nothing was read", strings.Join(b.asked, ", "), "")
	b.want("it waits", b.next("m"), "Mon 08:00")
	if checks, err := b.store.Checks(t.Context(), "m"); err != nil || len(checks) != 3 {
		t.Errorf("a check that waits is no check: %+v, %v", checks, err)
	}
	b.moves("7 12:00")
	b.want("within the hours", b.comes("m"), "changed /a")
	b.want("at once", b.now.Now().Format("15:04"), "12:00")
}

// A check that begins a moment after the hours ended was due within them.
func TestACheckThatIsALittleLate(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1m from 8:00 to 8:01"}`)
	b.comes("m")
	b.now.Advance(b.monitor("m").Due.Sub(b.now.Now()))
	b.moves("1 8:01")
	b.show(map[string]string{"/a": "two"})
	b.want("a little late", b.comes("m"), "changed /a")
}

func TestWhatWaitsIsReadWithinTheHours(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	d, err := read([]byte(`{"urls": ["https://example.com/"], "schedule": "every 10m from 8:00 to 18:00"}`))
	if err != nil {
		t.Fatal(err)
	}
	for asked, want := range map[time.Duration]string{
		5 * time.Minute: "Tue 12:0", // before the next
		5 * time.Hour:   "Tue 17:00",
		8 * time.Hour:   "Wed 08:0",
	} {
		now := start.Add(12 * time.Hour)
		got := d.next("m", now, 0, &failure.Error{Code: failure.RateLimited, RetryAt: now.Add(asked)})
		if text := got.Format("Mon 15:04"); text[:len(want)] != want {
			t.Errorf("asked again in %v, it is due %s, want %s", asked, text, want)
		}
	}

	// A page waits for hours that are written later, too.
	b.show(map[string]string{"/a": "500"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 4h"}`)
	for range 5 {
		b.comes("m")
	}
	b.put("m", `{"urls": ["@/a"], "schedule": "every 10m from 8:00 to 9:00"}`)
	for range 4 {
		b.comes("m")
		if at := b.now.Now(); at.Hour() != 8 {
			t.Errorf("it is checked at %v", at)
		}
	}
}
