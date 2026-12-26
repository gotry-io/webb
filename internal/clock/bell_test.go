package clock

import (
	"context"
	"testing"
	"time"
)

func TestABellWakesAllWhoWait(t *testing.T) {
	var b Bell
	b.Ring() // nobody waits
	next, woken := b.Next(), make(chan struct{})
	for range 2 {
		go func() {
			Await(t.Context(), System{}, next, time.Hour)
			woken <- struct{}{}
		}()
	}
	b.Ring()
	<-woken
	<-woken
	select {
	case <-b.Next():
		t.Error("it rings again by itself")
	default:
	}
	Await(t.Context(), System{}, b.Next(), time.Millisecond) // nothing comes
	ctx, end := context.WithCancel(t.Context())
	end()
	Await(ctx, System{}, b.Next(), time.Hour)
}
