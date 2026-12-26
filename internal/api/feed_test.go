package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// take asks for a feed, and returns its answer whole.
func take(t *testing.T, method, at string, headers ...string) (*http.Response, string) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, at, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "password" {
			r.SetBasicAuth("anyone", headers[i+1])
			continue
		}
		r.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(text)
}

func TestWhoReadsTheFeed(t *testing.T) {
	const token = "secret"
	s := server(t, token)
	feed := s.URL + "/v1/changes.atom"
	for name, test := range map[string]struct {
		at, method string
		headers    []string
		status     int
	}{
		"nobody":                          {feed, "GET", nil, 401},
		"its password":                    {feed, "GET", []string{"password", readers}, 200},
		"its password, for the head only": {feed, "HEAD", []string{"password", readers}, 200},
		"a wrong password":                {feed, "GET", []string{"password", readers + "."}, 401},
		"no password":                     {feed, "GET", []string{"password", ""}, 401},
		"the server's token":              {feed, "GET", []string{"Authorization", "Bearer " + token}, 200},
		"that as a password":              {feed, "GET", []string{"password", token}, 401},
		"its password as a token":         {feed, "GET", []string{"Authorization", "Bearer " + readers}, 401},
		"its password, elsewhere":         {s.URL + "/v1/changes", "GET", []string{"password", readers}, 401},
		"in the address":                  {feed + "?token=" + readers, "GET", nil, 401},
		"from another site's page":        {feed, "POST", []string{"password", readers, "Origin", "https://evil.example"}, 403},
	} {
		resp, text := take(t, test.method, test.at, test.headers...)
		if resp.StatusCode != test.status {
			t.Errorf("%s: %d %s", name, resp.StatusCode, text)
		}
		if asks := resp.Header.Get("WWW-Authenticate"); resp.StatusCode == 401 && strings.HasPrefix(asks, "Basic ") != strings.HasPrefix(test.at, feed) {
			t.Errorf("%s: it is asked for %q", name, asks)
		}
	}
}

func TestTheFeed(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one")
	if resp, text := take(t, "GET", s.URL+"/v1/changes.atom"); resp.StatusCode != 200 || strings.Contains(text, "<entry>") {
		t.Errorf("without monitors: %d %s", resp.StatusCode, text)
	}
	ask(t, "PUT", s.URL+"/v1/monitors/plans", fmt.Sprintf(`{"urls": ["%s/"], "schedule": "every 720h"}`, p.URL))
	until(t, s.URL+"/v1/monitors/plans", func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" })
	feed := s.URL + "/v1/changes.atom?monitor=plans"
	resp, _ := take(t, "GET", feed)
	before := resp.Header.Get("ETag")
	p.write("two <script>alert(1)</script>")
	ask(t, "POST", s.URL+"/v1/monitors/plans/check", "")
	until(t, s.URL+"/v1/changes?monitor=plans", func(b object) bool { return len(list(b, "changes")) == 2 })

	resp, text := take(t, "GET", feed, "If-None-Match", before)
	h := resp.Header
	if resp.StatusCode != 200 || h.Get("Content-Type") != "application/atom+xml; charset=utf-8" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "private, no-cache" || h.Get("Last-Modified") != "" {
		t.Errorf("%d %v", resp.StatusCode, h)
	}
	if strings.Count(text, "<entry>") != 1 || !strings.Contains(text, "<title>plans: Plans changed</title>") || strings.Contains(text, "<script") {
		t.Errorf("%s", text)
	}
	if resp, text := take(t, "GET", feed, "If-None-Match", h.Get("ETag")); resp.StatusCode != http.StatusNotModified || text != "" {
		t.Errorf("when nothing is new: %d %s", resp.StatusCode, text)
	}
	if status, body := ask(t, "GET", s.URL+"/v1/changes.atom?monitor=none", ""); status != 404 || why(body)["code"] != "unknown_monitor" {
		t.Errorf("of no monitor: %d %v", status, body)
	}
}
