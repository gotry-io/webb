package api

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/site"
)

const secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"

// A page is a site of one page whose text a test writes, and which takes webhooks.
type page struct {
	*httptest.Server
	mu    sync.Mutex
	text  string
	hooks []object
}

func newPage(t *testing.T, text string) *page {
	p := &page{text: text}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if r.Method == http.MethodPost {
			var body object
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			p.hooks = append(p.hooks, body)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>Plans</title><main><p>%s</p><p>%s</p></main>", p.text, r.Header.Get("X-Key"))
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *page) write(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text = text
}

// until asks until an answer is as it should be.
func until(t *testing.T, at string, ok func(object) bool) object {
	t.Helper()
	var body object
	for range 12000 { // a minute, for a machine that is busy
		if _, body = ask(t, "GET", at, ""); ok(body) {
			return body
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s stays %v", at, body)
	return nil
}

func list(body object, name string) []any {
	l, _ := body[name].([]any)
	return l
}

func TestAMonitor(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one")
	at := s.URL + "/v1/monitors/plans"
	definition := fmt.Sprintf(`{"urls": ["%s/"], "page": {"headers": {"X-Key": "hush"}}, "schedule": "every 720h", "notify": ["%s/hook#%s", "team"]}`, p.URL, p.URL, secret)
	status, body := ask(t, "PUT", at, definition)
	if status != http.StatusCreated || body["name"] != "plans" || body["schedule"] != "every 720h" {
		t.Fatalf("%d %v", status, body)
	}
	if text := fmt.Sprint(body); strings.Contains(text, "hush") || strings.Contains(text, "MfKQ") || !strings.Contains(text, "X-Key:…") || !strings.Contains(text, "team") {
		t.Errorf("a monitor is shown as %s", text)
	}
	if status, _ := ask(t, "PUT", at, definition); status != http.StatusOK {
		t.Errorf("written again: %d", status)
	}
	checked := func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" }
	if body := until(t, at, checked); body["page_count"] != 1.0 || body["failed_count"] != 0.0 || body["next_check_at"] == nil || body["error"] != nil {
		t.Errorf("after its first check: %v", body)
	}

	_, all := ask(t, "GET", s.URL+"/v1/changes", "")
	if first := list(all, "changes"); len(first) != 1 || first[0].(object)["kind"] != "initial" {
		t.Fatalf("%v", all)
	}
	p.write("two")
	if status, body := ask(t, "POST", at+"/check", ""); status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	news := until(t, fmt.Sprintf("%s/v1/changes?monitor=plans&cursor=%s", s.URL, all["next_cursor"]), func(b object) bool { return len(list(b, "changes")) > 0 })
	change := list(news, "changes")[0].(object)
	if change["kind"] != "changed" || change["title"] != "Plans" || change["difference"] == nil || change["id"] != news["next_cursor"] || change["before"] != nil {
		t.Errorf("%v", news)
	}

	// A program that is sent a change gets what one that reads it does.
	var hooks []object
	for range 12000 { // a minute, for a machine that is busy
		p.mu.Lock()
		hooks = p.hooks
		p.mu.Unlock()
		if len(hooks) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(hooks) != 1 || hooks[0]["type"] != "page.changed" || !reflect.DeepEqual(hooks[0]["data"], any(change)) {
		t.Errorf("sent %v, want %v", hooks, change)
	}

	if change["content_type"] != "text/html" {
		t.Errorf("the type of what it was found in: %v", change)
	}

	one := s.URL + "/v1/changes/" + change["id"].(string)
	if status, body := ask(t, "GET", one, ""); status != http.StatusOK || !strings.Contains(fmt.Sprint(body["before"]), "one") || !strings.Contains(fmt.Sprint(body["after"]), "two") {
		t.Errorf("%d %v", status, body)
	}
	_, number, _ := strings.Cut(change["id"].(string), "-")
	for _, other := range []string{number, "00000000-" + number, change["id"].(string) + "0"} {
		if status, body := ask(t, "GET", s.URL+"/v1/changes/"+other, ""); status != http.StatusNotFound || why(body)["code"] != "unknown_change" {
			t.Errorf("a change of another server's, %s: %d %v", other, status, body)
		}
	}
	resp, err := http.Get(one + "/original")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	if h := resp.Header; !strings.Contains(string(text), "<p>two</p>") || h.Get("Content-Type") != "text/html" || h.Get("Content-Disposition") != "attachment" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("the original: %v %s", h, text)
	}

	if _, body := ask(t, "GET", at+"/pages", ""); len(list(body, "pages")) != 1 || list(body, "pages")[0].(object)["state"] != "changed" {
		t.Errorf("%v", body)
	}
	if _, body := ask(t, "GET", at+"/checks", ""); len(list(body, "checks")) != 2 || list(body, "checks")[0].(object)["page_counts"].(object)["changed"] != 1.0 {
		t.Errorf("%v", body)
	}
	if _, body := ask(t, "GET", s.URL+"/v1/changes?last=1", ""); len(list(body, "changes")) != 1 {
		t.Errorf("the newest change: %v", body)
	}
	for query, want := range map[string]int{"url=" + p.URL: 2, "url=" + p.URL + "&last=1": 1, "url=" + p.URL + "&monitor=plans": 2, "url=" + p.URL + "/other": 0, "url=" + p.URL + "&cursor=" + change["id"].(string): 0} {
		if _, body := ask(t, "GET", s.URL+"/v1/changes?"+query, ""); len(list(body, "changes")) != want {
			t.Errorf("%s: got %v, want %d changes", query, body, want)
		}
	}
	if _, body := ask(t, "GET", s.URL+"/v1/monitors", ""); len(list(body, "monitors")) != 1 || body["next_cursor"] != nil {
		t.Errorf("%v", body)
	}
	if status, body := ask(t, "POST", at+"/pause", ""); status != http.StatusOK || body["state"] != "paused" || body["next_check_at"] != nil {
		t.Errorf("%d %v", status, body)
	}
	if status, body := ask(t, "POST", at+"/check", ""); status != http.StatusConflict || why(body)["code"] != "paused" {
		t.Errorf("%d %v", status, body)
	}
	if status, body := ask(t, "POST", at+"/resume", ""); status != http.StatusOK || body["state"] != "active" {
		t.Errorf("%d %v", status, body)
	}
	last := fmt.Sprintf("%s/v1/changes?cursor=%s&wait=", s.URL, news["next_cursor"])
	if _, body := ask(t, "GET", last+"10ms", ""); len(list(body, "changes")) != 0 || body["next_cursor"] != news["next_cursor"] {
		t.Errorf("waiting for nothing: %v", body)
	}
	came := make(chan object, 1)
	go func() {
		_, body := ask(t, "GET", last+"1m", "")
		came <- body
	}()
	p.write("three")
	ask(t, "POST", at+"/check", "")
	if body := <-came; len(list(body, "changes")) != 1 {
		t.Errorf("waiting for a change: %v", body)
	}
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, at, nil)
	if resp, err := http.DefaultClient.Do(r); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Errorf("%v, %v", resp, err)
	}
	if status, body := ask(t, "GET", at, ""); status != http.StatusNotFound || why(body)["code"] != "unknown_monitor" {
		t.Errorf("%d %v", status, body)
	}
}

func TestWhatAPageLooksLike(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one")
	at := s.URL + "/v1/monitors/plans"
	if status, body := ask(t, "PUT", at, fmt.Sprintf(`{"urls": ["%s/"], "page": {"formats": ["screenshot"]}, "schedule": "every 720h"}`, p.URL)); status != http.StatusCreated {
		t.Fatalf("%d %v", status, body)
	}
	until(t, at, func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" })
	p.write("two")
	ask(t, "POST", at+"/check", "")
	news := until(t, s.URL+"/v1/changes", func(b object) bool { return len(list(b, "changes")) == 2 })
	change := list(news, "changes")[1].(object)
	if areas := list(change["difference"].(object), "areas"); len(areas) != 1 || areas[0].(object)["after"].(object)["width"] != 100.0 {
		t.Errorf("%v", change)
	}
	one := s.URL + "/v1/changes/" + change["id"].(string)
	if _, body := ask(t, "GET", one, ""); body["before"].(object)["screenshot"].(object)["width"] != 200.0 || body["after"].(object)["screenshot"].(object)["digest"] == nil {
		t.Errorf("%v", body)
	}
	for which, least := range map[string]image.Point{"before": {200, 80}, "after": {200, 80}, "difference": {480, 240}} {
		resp, err := http.Get(one + "/screenshots/" + which)
		if err != nil {
			t.Fatal(err)
		}
		size, err := png.DecodeConfig(resp.Body)
		resp.Body.Close()
		if err != nil || size.Width != least.X || size.Height < least.Y || resp.Header.Get("Content-Type") != "image/png" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %+v, %v, %v", which, size, resp.Header, err)
		}
	}
	if status, body := ask(t, "GET", one+"/screenshots/now", ""); status != http.StatusNotFound || why(body)["code"] != "unknown_change" {
		t.Errorf("a picture there is none of: %d %v", status, body)
	}
	first := s.URL + "/v1/changes/" + list(news, "changes")[0].(object)["id"].(string)
	if status, _ := ask(t, "GET", first+"/screenshots/before", ""); status != http.StatusNotFound {
		t.Errorf("a new page before: %d", status)
	}
}

func TestAPictureBesideAText(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one <p>two")
	at := s.URL + "/v1/monitors/plans"
	if status, body := ask(t, "PUT", at, fmt.Sprintf(`{"urls": ["%s/"], "schedule": "every 720h", "notify_screenshot": true}`, p.URL)); status != http.StatusCreated || body["notify_screenshot"] != true {
		t.Fatalf("%d %v", status, body)
	}
	until(t, at, func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" })
	p.write("one <p>three")
	ask(t, "POST", at+"/check", "")
	news := until(t, s.URL+"/v1/changes", func(b object) bool { return len(list(b, "changes")) == 2 })
	change := list(news, "changes")[1].(object)
	if places := list(change["screenshot"].(object), "places"); len(places) != 1 || places[0].(object)["width"] != 100.0 {
		t.Errorf("%v", change)
	}
	one := s.URL + "/v1/changes/" + change["id"].(string)
	if _, body := ask(t, "GET", one, ""); body["screenshot"] == nil || body["after"].(object)["screenshot"] != nil {
		t.Errorf("%v", body)
	}
	for which, want := range map[string]int{"before": http.StatusNotFound, "after": http.StatusOK, "difference": http.StatusOK} {
		resp, err := http.Get(one + "/screenshots/" + which)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want || want == http.StatusOK && resp.Header.Get("Content-Type") != "image/png" {
			t.Errorf("%s: %s, %v", which, resp.Status, resp.Header)
		}
	}
}

func TestAChangeThatIsHeldBack(t *testing.T) {
	s, p := server(t, ""), newPage(t, "<b>$100</b>")
	at := s.URL + "/v1/monitors/plans"
	status, body := ask(t, "PUT", at, fmt.Sprintf(`{"urls": ["%s/"], "page": {"fields": {"price": "b"}}, "schedule": "every 720h", "notify": ["%s/hook#%s"], "notify_when": ["price falls by 5%%"]}`, p.URL, p.URL, secret))
	if status != http.StatusCreated || fmt.Sprint(body["notify_when"]) != "[price falls by 5%]" {
		t.Fatalf("%d %v", status, body)
	}
	until(t, at, func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" })
	cursor := ""
	changes := func(price string) object {
		p.write("<b>" + price + "</b>")
		ask(t, "POST", at+"/check", "")
		body := until(t, s.URL+"/v1/changes?monitor=plans&cursor="+cursor, func(b object) bool { return len(list(b, "changes")) > 0 })
		cursor = body["next_cursor"].(string)
		until(t, at, func(m object) bool { return m["state"] == "active" })
		all := list(body, "changes")
		return all[len(all)-1].(object)
	}
	_, first := ask(t, "GET", s.URL+"/v1/changes", "")
	cursor = first["next_cursor"].(string)
	held := changes("$96")
	result := list(held, "conditions")[0].(object)
	if held["held_back"] != true || held["kind"] != "changed" || held["difference"] == nil || result["met"] != false || fmt.Sprint(result["values"]) != "[map[after:$96 before:$100 name:price number:96]]" {
		t.Errorf("%v", held)
	}
	told := changes("$95")
	if told["held_back"] != nil || list(told, "conditions")[0].(object)["met"] != true {
		t.Errorf("%v", told)
	}
	p.sent(t, told)
}

// sent waits for the first webhook, which is to be of a change.
func (p *page) sent(t *testing.T, change object) {
	t.Helper()
	for range 12000 { // a minute, for a machine that is busy
		p.mu.Lock()
		hooks := p.hooks
		p.mu.Unlock()
		if len(hooks) > 0 {
			if len(hooks) != 1 || !reflect.DeepEqual(hooks[0]["data"], any(change)) {
				t.Errorf("sent %v, want only %v", hooks, change)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the change that is to be told was not sent")
}

func TestAChangeThatALanguageModelJudges(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one")
	at := s.URL + "/v1/monitors/plans"
	status, body := ask(t, "PUT", at, fmt.Sprintf(`{"urls": ["%s/"], "schedule": "every 720h", "notify": ["%s/hook#%s"], "notify_about": "$", "notify_summary": true}`, p.URL, p.URL, secret))
	if status != http.StatusCreated || body["notify_about"] != "$" || body["notify_summary"] != true {
		t.Fatalf("%d %v", status, body)
	}
	body = until(t, s.URL+"/v1/changes", func(b object) bool { return len(list(b, "changes")) == 1 })
	for _, test := range []struct{ text, model string }{
		{"two", "map[input_tokens:50 matters:false name:a-model output_tokens:5 reason:It was to be about $. summary:Plans changed.]"},
		{"$20", "map[input_tokens:50 matters:true name:a-model output_tokens:5 reason:It was to be about $. summary:Plans changed.]"},
	} {
		until(t, at, func(m object) bool { return m["state"] == "active" })
		p.write(test.text)
		ask(t, "POST", at+"/check", "")
		body = until(t, s.URL+"/v1/changes?cursor="+body["next_cursor"].(string), func(b object) bool { return len(list(b, "changes")) == 1 })
		change := list(body, "changes")[0].(object)
		if held := test.text == "two"; fmt.Sprint(change["model"]) != test.model || (change["held_back"] == true) != held || change["difference"] == nil {
			t.Errorf("%s: %v", test.text, change)
		}
	}
	p.sent(t, list(body, "changes")[0].(object))

	without := server(t, "", func(c *site.Crawler) { c.Model = nil })
	if status, body := ask(t, "PUT", without.URL+"/v1/monitors/plans", `{"urls": ["https://example.com/"], "schedule": "every 1h", "notify_about": "prices"}`); status != http.StatusBadRequest || !strings.Contains(why(body)["message"].(string), "WEBB_MODEL") {
		t.Errorf("without a model: %d %v", status, body)
	}
}

func TestWhatWritingAMonitorDoes(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one")
	at := s.URL + "/v1/monitors/plans"
	definition := func(header, rest string) string {
		return fmt.Sprintf(`{"urls": ["%s/"], "page": {"headers": {"X-Key": "%s"}}, %s}`, p.URL, header, rest)
	}
	const often, seldom = `"schedule": "every 1h", "notify": ["team"]`, `"schedule": "every 720h", "notify": ["team"]`
	if status, body := ask(t, "POST", at+"/try", definition("hush", often)); status != http.StatusOK || body["outcome"] != "created" || body["schedule"] != "every 1h" || body["name"] != "plans" || strings.Contains(fmt.Sprint(body), "hush") {
		t.Errorf("tried: %d %v", status, body)
	}
	if status, body := ask(t, "GET", at, ""); status != http.StatusNotFound {
		t.Fatalf("trying it wrote it: %d %v", status, body)
	}
	if status, body := ask(t, "PUT", at, definition("hush", often)); status != http.StatusCreated || body["outcome"] != "created" || body["state"] == nil {
		t.Errorf("%d %v", status, body)
	}
	for name, test := range map[string]struct{ header, rest, outcome string }{
		"the same":                   {"hush", often, "unchanged"},
		"the same, in another order": {"hush", `"notify": ["team"],  "schedule": "every 1h"`, "unchanged"},
		"another option":             {"hush", seldom, "changed"},
		"another secret":             {"tush", often, "changed"},
	} {
		if status, body := ask(t, "POST", at+"/try", definition(test.header, test.rest)); status != http.StatusOK || body["outcome"] != test.outcome || body["state"] != nil {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	if status, body := ask(t, "PUT", at, definition("hush", seldom)); status != http.StatusOK || body["outcome"] != "changed" || body["schedule"] != "every 720h" {
		t.Errorf("%d %v", status, body)
	}
	if status, body := ask(t, "PUT", at, definition("hush", seldom)); status != http.StatusOK || body["outcome"] != "unchanged" {
		t.Errorf("%d %v", status, body)
	}
	if _, body := ask(t, "GET", at, ""); body["schedule"] != "every 720h" || body["outcome"] != nil {
		t.Errorf("%v", body)
	}
}

func TestWhatAMonitorWouldRead(t *testing.T) {
	s, p := server(t, ""), newPage(t, `<b>$1,249.00</b> <i>one</i>`)
	at := s.URL + "/v1/monitors/laptop"
	try := func(more, rest string) object {
		t.Helper()
		status, body := ask(t, "POST", at+"/try?read=true", fmt.Sprintf(`{%s, "page": {"fields": {"price": "b", "name": "i"%s}}, "schedule": "every 720h"}`, fmt.Sprintf(more, p.URL), rest))
		if status != http.StatusOK || body["outcome"] != "created" {
			t.Fatalf("%d %v", status, body)
		}
		return body["reading"].(object)
	}
	const conditions = `, "notify_when": ["price below 1300", "price falls by 5%", "name rises"]`
	for _, more := range []string{`"urls": ["%s/a", "http://127.0.0.1:1/"]`, `"site": "%s/a"`} {
		read := try(more+strings.ReplaceAll(conditions, "%", "%%"), "")
		found := list(read, "conditions")
		if read["url"] != p.URL+"/a" || read["title"] != "Plans" || read["error"] != nil || len(found) != 3 {
			t.Fatalf("%v", read)
		}
		if fmt.Sprint(found[0]) != "map[condition:price below 1300 met:true values:[map[after:$1,249.00 name:price number:1249]]]" {
			t.Errorf("%v", found[0])
		}
		if fall, name := found[1].(object), found[2].(object); fall["met"] != false || fall["unclear"] != nil || name["unclear"] == nil {
			t.Errorf("%v", found)
		}
	}
	if read := try(`"urls": ["%s/"]`, ""); read["title"] != "Plans" || read["conditions"] != nil {
		t.Errorf("without conditions: %v", read)
	}
	if read := try(`"urls": ["%s/"]`, `, "stock": ".stock"`); read["title"] != "Plans" || read["error"] != nil || fmt.Sprint(read["content"].(object)["fields"]) != "map[name:one price:$1,249.00 stock:<nil>]" {
		t.Errorf("a field that is not there: %v", read)
	}
	p.write("")
	if read := try(`"urls": ["%s/"]`+strings.ReplaceAll(conditions, "%", "%%"), ""); read["error"].(object)["code"] != "empty" || read["conditions"] != nil || read["content"] != nil {
		t.Errorf("fields that are not there: %v", read)
	}
	if _, body := ask(t, "GET", s.URL+"/v1/monitors", ""); len(list(body, "monitors")) != 0 {
		t.Errorf("a trial left something: %v", body)
	}
}

func TestADestinationThatCannotBeTold(t *testing.T) {
	s, p := server(t, ""), newPage(t, "one")
	at := s.URL + "/v1/monitors/plans"
	// Its own server answers a webhook with something else than 2xx.
	ask(t, "PUT", at, fmt.Sprintf(`{"urls": ["%s/"], "schedule": "every 720h", "notify": ["%s/none#%s"]}`, p.URL, s.URL, secret))
	until(t, at, func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" })
	p.write("two")
	ask(t, "POST", at+"/check", "")
	body := until(t, at, func(m object) bool { return m["undelivered"] != nil })
	if u := list(body, "undelivered")[0].(object); !strings.Contains(why(u)["message"].(string), "403") && !strings.Contains(why(u)["message"].(string), "404") || strings.Contains(u["to"].(string), "MfKQ") || u["next_try_at"] == nil {
		t.Errorf("%v", u)
	}
}

func TestWhatMonitorsRefuse(t *testing.T) {
	s := server(t, "")
	for name, test := range map[string]struct {
		method, path, body string
		status             int
		code               string
	}{
		"no schedule":              {"PUT", "/monitors/a", `{"urls": ["https://example.com/"]}`, 400, "invalid_request"},
		"a trial without schedule": {"POST", "/monitors/a/try", `{"urls": ["https://example.com/"]}`, 400, "invalid_request"},
		"a trial that reads maybe": {"POST", "/monitors/a/try?read=1", `{"urls": ["https://example.com/"], "schedule": "every 1h"}`, 400, "invalid_request"},
		"a trial with a mark":      {"POST", "/monitors/a/try", `{"urls": ["https://example.com/"], "schedule": "every 1h", "page": {"headers": {"X-Key": "…"}}}`, 400, "invalid_request"},
		"a name of another kind":   {"PUT", "/monitors/a%20b", `{"urls": ["https://example.com/"], "schedule": "every 1h"}`, 400, "invalid_request"},
		"an unknown destination":   {"PUT", "/monitors/a", `{"urls": ["https://example.com/"], "schedule": "every 1h", "notify": ["none"]}`, 400, "invalid_request"},
		"a private destination":    {"PUT", "/monitors/a", `{"urls": ["https://example.com/"], "schedule": "every 1h", "notify": ["http://10.0.0.1/#` + secret + `"]}`, 400, "address_not_allowed"},
		"a monitor that is none":   {"POST", "/monitors/a/check", "", 404, "unknown_monitor"},
		"pages of none":            {"GET", "/monitors/a/pages", "", 404, "unknown_monitor"},
		"changes of none":          {"GET", "/changes?monitor=a", "", 404, "unknown_monitor"},
		"a change that is none":    {"GET", "/changes/12", "", 404, "unknown_change"},
		"a change without number":  {"GET", "/changes/x/original", "", 404, "unknown_change"},
		"a cursor that is none":    {"GET", "/changes?cursor=x", "", 400, "invalid_request"},
		"another server's cursor":  {"GET", "/changes?cursor=00000000-0", "", 400, "invalid_request"},
		"an unknown parameter":     {"GET", "/changes?monitro=a", "", 400, "invalid_request"},
		"a wait that is too long":  {"GET", "/changes?wait=2m", "", 400, "invalid_request"},
		"a beginning and a cursor": {"GET", "/changes?cursor=1&last=2", "", 400, "invalid_request"},
		"the newest none":          {"GET", "/changes?last=0", "", 400, "invalid_request"},
		"an address that is none":  {"GET", "/changes?url=", "", 400, "invalid_request"},
	} {
		if status, body := ask(t, test.method, s.URL+"/v1"+test.path, test.body); status != test.status || why(body)["code"] != test.code {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
}
