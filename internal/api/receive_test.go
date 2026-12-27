package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Many large requests that are sent slowly wait for each other, and small ones do not wait.
func TestLargeRequestsComeInAFewAtATime(t *testing.T) {
	begun := make(chan int, 100)
	s := &Server{receiving: make(chan struct{}, maxLarge)}
	h := httptest.NewServer(s.receive(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first := make([]byte, largeBody+1)
		n, _ := io.ReadFull(r.Body, first)
		begun <- n
		rest, _ := io.Copy(io.Discard, r.Body)
		if rest > 0 {
			begun <- -1
		}
	})))
	defer h.Close()
	answered := make(chan int, 100)
	send := func(body io.Reader) {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, h.URL, body)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Error(err)
			answered <- 0
			return
		}
		resp.Body.Close()
		answered <- resp.StatusCode
	}
	var held []*io.PipeWriter
	large := func() {
		body, client := io.Pipe()
		held = append(held, client)
		go send(body)
		go client.Write(make([]byte, 2*largeBody))
	}
	for range maxLarge {
		large()
	}
	for range maxLarge {
		if n := <-begun; n != largeBody+1 {
			t.Fatalf("a large request brought %d bytes", n)
		}
	}
	large()
	go send(strings.NewReader("small"))
	if n := <-begun; n != len("small") {
		t.Errorf("%d bytes came of one large request more than there is room for", n)
	}
	select {
	case n := <-begun:
		t.Errorf("one large request more than there is room for is taken: %d", n)
	case <-time.After(50 * time.Millisecond):
	}
	held[0].Close() // the rest of it is here
	for came := 0; came < 1; {
		if <-begun > 0 {
			came++
		}
	}
	for _, client := range held {
		client.Close()
	}
	for range maxLarge + 2 {
		if status := <-answered; status != http.StatusOK {
			t.Errorf("status %d", status)
		}
	}
	if len(s.receiving) != 0 {
		t.Errorf("%d places were not given back", len(s.receiving))
	}
}
