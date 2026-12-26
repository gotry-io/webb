package notify

import (
	"testing"
	"time"
)

func TestPausesGrowOverThreeDays(t *testing.T) {
	var total, before time.Duration
	attempts := 1
	for ; ; attempts++ {
		pause, ok := Pause(attempts)
		if !ok {
			break
		}
		if pause <= before {
			t.Errorf("after %d attempts a pause of %v follows one of %v", attempts, pause, before)
		}
		total, before = total+pause, pause
	}
	if attempts != 10 || total < 72*time.Hour || total > 84*time.Hour {
		t.Errorf("%d attempts over %v, want 10 over three days", attempts, total)
	}
}
