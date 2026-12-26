package notify

import (
	"testing"
	"time"
)

func TestPausesGrowOverThreeDays(t *testing.T) {
	var total, before time.Duration
	attempts := 1
	for ; ; attempts++ {
		at, ok := (&Error{}).Again(attempts, now)
		if !ok {
			break
		}
		pause := at.Sub(now)
		if pause <= before {
			t.Errorf("after %d attempts a pause of %v follows one of %v", attempts, pause, before)
		}
		total, before = total+pause, pause
	}
	if attempts != 10 || total < 72*time.Hour || total > 84*time.Hour {
		t.Errorf("%d attempts over %v, want 10 over three days", attempts, total)
	}
}

func TestWhatADestinationAsksForIsKept(t *testing.T) {
	if at, ok := (&Error{After: now.Add(time.Hour)}).Again(1, now); !ok || !at.Equal(now.Add(time.Hour)) {
		t.Errorf("an hour is asked for: %v, %t", at, ok)
	}
	if at, ok := (&Error{After: now.Add(time.Second)}).Again(1, now); !ok || !at.Equal(now.Add(5*time.Second)) {
		t.Errorf("less than a pause is asked for: %v, %t", at, ok)
	}
	if at, ok := (&Error{Final: true, After: now.Add(time.Hour)}).Again(1, now); ok || !at.IsZero() {
		t.Errorf("another attempt is of no use: %v, %t", at, ok)
	}
}
