package clock

import (
	"testing"
	"time"
)

// A fake clock calls what is due when it is moved, and nothing that was stopped.
func TestLater(t *testing.T) {
	f := NewFake(time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
	called := make(chan string, 3)
	f.Later(time.Minute, func() { called <- "after a minute" })
	f.Later(time.Hour, func() { called <- "after an hour" })
	f.Later(time.Minute, func() { called <- "stopped" })()
	f.Advance(59 * time.Second)
	if n := len(f.later); n != 2 {
		t.Errorf("%d calls are to come, want 2", n)
	}
	if err := f.Sleep(t.Context(), time.Second); err != nil {
		t.Fatal(err)
	}
	if got := <-called; got != "after a minute" {
		t.Error("called what is due", got)
	}
	f.Advance(time.Hour)
	if got := <-called; got != "after an hour" {
		t.Error("called what is due", got)
	}

	System{}.Later(time.Hour, func() { called <- "stopped" })()
	System{}.Later(time.Millisecond, func() { called <- "by itself" })
	if got := <-called; got != "by itself" {
		t.Error("called what is due", got)
	}
}
