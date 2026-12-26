package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// A record is what a server writes while it is read.
type record struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (r *record) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.Write(p)
}

func (r *record) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.String()
}

var listens = regexp.MustCompile(`address=(http://\S+)`)

func TestServe(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	log, ended := &record{}, make(chan int, 1)
	env := map[string]string{"WEBB_TOKEN": "secret", "XDG_DATA_HOME": t.TempDir()}
	go func() {
		ended <- run(ctx, []string{"serve", "--listen", "127.0.0.1:0", "--allow-host", "allowed.example"}, io.Discard, log, func(name string) string { return env[name] })
	}()
	var at string
	for range 1000 {
		if found := listens.FindStringSubmatch(log.String()); found != nil {
			at = found[1]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ask := func(token string) (int, string) {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, at+"/v1/scrape", strings.NewReader(`{"url":"`+at+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if status, body := ask("guess"); status != http.StatusUnauthorized {
		t.Errorf("a wrong token: %d %s", status, body)
	}
	// Its own address is one of this machine.
	if status, body := ask("secret"); status != http.StatusBadRequest || !strings.Contains(body, "address_not_allowed") {
		t.Errorf("%d %s", status, body)
	}
	stop()
	if status := <-ended; status != done || !strings.Contains(log.String(), "webb stops") || strings.Contains(log.String(), "secret") {
		t.Errorf("%d, %s", status, log)
	}
}
