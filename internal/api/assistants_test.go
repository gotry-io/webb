package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Whoever may not ask the API may not ask for an assistant either.
func TestWhoMayAskForAnAssistant(t *testing.T) {
	const token = "a-token-of-this-test"
	reached := 0
	assistants := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		io.Copy(w, r.Body)
	})
	log := slog.New(slog.DiscardHandler)
	closed := httptest.NewServer((&Server{Token: token, Readers: readers, Log: log, Assistants: assistants}).Handler())
	defer closed.Close()
	open := httptest.NewServer((&Server{Log: log, Assistants: assistants}).Handler())
	defer open.Close()
	for name, test := range map[string]struct {
		at     string
		header map[string]string
		status int
	}{
		"the token":                    {closed.URL, map[string]string{"Authorization": "Bearer " + token}, 200},
		"no token":                     {closed.URL, nil, 401},
		"another token":                {closed.URL, map[string]string{"Authorization": "Bearer guess"}, 401},
		"the token of a feed's reader": {closed.URL, map[string]string{"Authorization": "Bearer " + readers}, 401},
		"the token in the address":     {closed.URL + "/mcp?token=" + token, nil, 401},
		"the token from a page":        {closed.URL, map[string]string{"Authorization": "Bearer " + token, "Origin": "https://evil.example"}, 403},
		"this machine":                 {open.URL, nil, 200},
		"a page of another site":       {open.URL, map[string]string{"Origin": "https://evil.example", "Content-Type": "text/plain"}, 403},
		"a page without an origin":     {open.URL, map[string]string{"Origin": "null"}, 403},
		"a page of another port":       {open.URL, map[string]string{"Origin": "http://127.0.0.1:1"}, 403},
		"a page a browser tells of":    {open.URL, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		"a name that leads here":       {open.URL, map[string]string{"Host": "evil.example:9322", "Origin": "http://evil.example:9322"}, 403},
	} {
		at := test.at
		if !strings.Contains(at, "?") {
			at += assistantsPath
		}
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, at, strings.NewReader("hello"))
		if err != nil {
			t.Fatal(err)
		}
		for name, value := range test.header {
			r.Header.Set(name, value)
		}
		r.Host = r.Header.Get("Host")
		before := reached
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != test.status || (reached > before) != (test.status == 200) || (string(text) == "hello") != (test.status == 200) {
			t.Errorf("%s: %d %s, want %d", name, resp.StatusCode, text, test.status)
		}
	}
}
