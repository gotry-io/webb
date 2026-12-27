package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/apitest"
)

func TestDestinations(t *testing.T) {
	taken := ""
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		if taken = string(text); strings.Contains(taken, "closed") {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(chat.Close)
	topic := strings.Replace(chat.URL, "http://", "ntfy+http://", 1)
	at := apitest.Server(t, "", "WEBB_NOTIFY_PHONE="+topic+"/open", "WEBB_NOTIFY_ON_CALL="+topic+"/closed")
	for _, c := range []struct {
		args      []string
		out, errs string
		status    int
	}{
		{[]string{"list"}, "NAME     KIND\non_call  ntfy\nphone    ntfy\nteam     ntfy\n", "", done},
		{[]string{"list", "--json"}, `{"name":"on_call","kind":"ntfy"}` + "\n" + `{"name":"phone","kind":"ntfy"}` + "\n" + `{"name":"team","kind":"ntfy"}` + "\n", "", done},
		{[]string{"test", "phone"}, "sent  phone\n", "", done},
		{[]string{"test", "on_call", "fax", "phone"}, "sent  phone\n", "webb: on_call: undelivered: 127.0.0.1 answered with status 403\nwebb: fax: unknown_destination: there is no such destination\n\"webb destination list\" gives those there are.\n", failed},
	} {
		var out, errs bytes.Buffer
		if status := run(t.Context(), append([]string{"destination"}, c.args...), &out, &errs, []string{"WEBB_SERVER=" + at}); out.String() != c.out || errs.String() != c.errs || status != c.status {
			t.Errorf("destination %v: %d\n%s\n%s", c.args, status, out.String(), errs.String())
		}
	}
	if !strings.Contains(taken, "This is a test") {
		t.Errorf("sent %s", taken)
	}
}
