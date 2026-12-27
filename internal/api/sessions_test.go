package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSessions(t *testing.T) {
	members := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if held, err := r.Cookie("sid"); err != nil || held.Value != "hush" {
			http.Error(w, "who are you?", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "seen", Value: "hush"})
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>What you owe</h1>")
	}))
	t.Cleanup(members.Close)
	s := server(t, "")
	at := s.URL + "/v1/sessions/work"
	login := func(sid string) string {
		return fmt.Sprintf(`{"hosts": [%q], "cookies": [
			{"name": "sid", "value": %q, "domain": "127.0.0.1", "path": "/", "expires": 4102444800, "httpOnly": true, "secure": false, "sameSite": "Lax"},
			{"name": "of-another", "value": "hush", "domain": "example.com", "path": "/", "expires": -1}
		], "origins": []}`, members.URL, sid)
	}
	if status, body := ask(t, "GET", at, ""); status != http.StatusNotFound || why(body)["code"] != "unknown_session" {
		t.Errorf("before there is one: %d %v", status, body)
	}
	status, body := ask(t, "PUT", at, login("hush"))
	if status != http.StatusCreated || body["name"] != "work" || body["cookie_count"] != 1.0 || body["local_storage_count"] != 0.0 || body["expires_at"] != "2100-01-01T00:00:00Z" || !reflect.DeepEqual(body["hosts"], []any{members.URL}) {
		t.Errorf("a new one: %d %v", status, body)
	}
	if status, body := ask(t, "PUT", s.URL+"/v1/sessions/home", login("wrong")); status != http.StatusCreated {
		t.Errorf("another: %d %v", status, body)
	}

	status, body = ask(t, "POST", s.URL+"/v1/scrape", fmt.Sprintf(`{"url": "%s/bill", "session": "work"}`, members.URL))
	if status != http.StatusOK || body["session"] != "work" || !strings.Contains(fmt.Sprint(body["markdown"]), "What you owe") {
		t.Errorf("a page: %d %v", status, body)
	}
	status, body = ask(t, "POST", s.URL+"/v1/scrape", fmt.Sprintf(`{"url": "%s/bill", "session": "work", "ask": "How much?"}`, members.URL))
	if status != http.StatusOK || body["session"] != "work" || body["model"] == nil {
		t.Errorf("a page that a language model is asked about: %d %v", status, body)
	}
	for request, want := range map[string]struct {
		status int
		code   string
	}{
		`{"url": "@/bill"}`:                                              {422, "refused"},
		`{"url": "@/bill", "session": "home"}`:                           {422, "session"},
		`{"url": "@/bill", "session": "none"}`:                           {422, "session"},
		`{"url": "https://example.com/", "session": "work"}`:             {400, "invalid_request"},
		`{"url": "@/bill", "session": "work", "insecure": true}`:         {400, "invalid_request"},
		`{"url": "@/", "session": "work", "headers": {"Cookie": "a=1"}}`: {400, "invalid_request"},
	} {
		if status, body := ask(t, "POST", s.URL+"/v1/scrape", strings.ReplaceAll(request, "@", members.URL)); status != want.status || why(body)["code"] != want.code {
			t.Errorf("%s: %d %v", request, status, body)
		}
	}

	status, body = ask(t, "GET", at, "")
	if status != http.StatusOK || body["cookie_count"] != 2.0 || body["renewed_at"] == nil || body["expires_at"] != nil || strings.Contains(fmt.Sprint(body), "hush") {
		t.Errorf("one that a site gave another cookie: %d %v", status, body)
	}
	_, body = ask(t, "GET", s.URL+"/v1/sessions", "")
	if held := list(body, "sessions"); len(held) != 2 || held[0].(object)["name"] != "home" || strings.Contains(fmt.Sprint(body), "hush") {
		t.Errorf("all of them: %v", body)
	}
	if status, body := ask(t, "PUT", at, login("hush")); status != http.StatusOK || body["renewed_at"] != nil {
		t.Errorf("another login: %d %v", status, body)
	}
	for request, about := range map[string]string{
		`{"cookies": [], "origins": []}`: "hosts",
		`{"hosts": ["https://a.example"], "cookies": [{"name": "sid", "value": "hush", "domain": "b.example", "path": "/", "expires": -1}]}`: "nothing for https://a.example",
		`{"hosts": ["https://a.example"], "cookies": [{"name": "sid", "value": "hush;", "domain": "a.example", "path": "/"}]}`:               "cookies.0",
		`{"hosts": ["https://a.example"], "cookies": [{"name": "sid", "value": ["hush"]}]}`:                                                  "cookies.0.value",
	} {
		status, body := ask(t, "PUT", at, request)
		message := fmt.Sprint(why(body)["message"])
		if status != http.StatusBadRequest || !strings.Contains(message, about) || strings.Contains(message, "hush") {
			t.Errorf("%s: %d %v", request, status, body)
		}
	}
	if status, _ := ask(t, "PUT", s.URL+"/v1/sessions/a%2Fb", login("hush")); status != http.StatusBadRequest {
		t.Errorf("a name with a slash: %d", status)
	}
	r, err := http.NewRequestWithContext(t.Context(), "DELETE", at, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := http.DefaultClient.Do(r); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Errorf("deleted: %v, %v", resp, err)
	}
	if status, body := ask(t, "DELETE", at, ""); status != http.StatusNotFound || why(body)["code"] != "unknown_session" {
		t.Errorf("deleted twice: %d %v", status, body)
	}
}
