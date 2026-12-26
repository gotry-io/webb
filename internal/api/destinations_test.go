package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDestinations(t *testing.T) {
	taken, status := "", http.StatusOK
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		taken = string(text)
		w.WriteHeader(status)
		io.WriteString(w, `{"error": "forbidden for hush-topic"}`)
	}))
	t.Cleanup(chat.Close)
	s := serverWith(t, "", []string{"WEBB_NOTIFY_PHONE=" + strings.Replace(chat.URL, "http://", "ntfy+http://", 1) + "/hush-topic"})
	at := s.URL + "/v1/destinations"
	got, body := ask(t, "GET", at, "")
	if all := list(body, "destinations"); got != http.StatusOK || len(all) != 2 || all[0].(object)["name"] != "phone" || all[0].(object)["kind"] != "ntfy" || len(all[0].(object)) != 2 || all[1].(object)["name"] != "team" {
		t.Errorf("%d %v", got, body)
	}
	resp, err := http.Post(at+"/phone/test", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || !strings.Contains(taken, "This is a test") {
		t.Errorf("a test: %d, sent %q", resp.StatusCode, taken)
	}
	status = http.StatusForbidden
	if got, body := ask(t, "POST", at+"/phone/test", ""); got != http.StatusUnprocessableEntity || why(body)["code"] != "undelivered" || why(body)["message"] != "127.0.0.1 answered with status 403: forbidden for …" {
		t.Errorf("one that is not taken: %d %v", got, body)
	}
	if got, body := ask(t, "POST", at+"/fax/test", ""); got != http.StatusNotFound || why(body)["code"] != "unknown_destination" {
		t.Errorf("one that is not there: %d %v", got, body)
	}
}
