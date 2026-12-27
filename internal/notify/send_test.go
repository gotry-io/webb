package notify

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// sender reaches this machine, where the tests' servers are.
func sender() *Sender {
	return New(fetch.New(fetch.Options{Version: "1.0", Guard: &address.Guard{Private: true}, Clock: clock.NewFake(now)}), nil)
}

// A got is what a server was sent.
type got struct {
	path, query string
	header      http.Header
	body        []byte
	json        map[string]any
}

// server answers every request with a status and a text, and keeps the last one.
func server(t *testing.T, status int, answer string, header ...string) (*httptest.Server, *got) {
	t.Helper()
	g := &got{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*g = got{path: r.URL.Path, query: r.URL.RawQuery, header: r.Header, body: body}
		if err := json.Unmarshal(body, &g.json); err != nil || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s with %s: %v", r.Method, r.Header.Get("Content-Type"), err)
		}
		for i := 0; i < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	t.Cleanup(s.Close)
	return s, g
}

// instead sends what is for a service to a server of the test's.
func (d Destination) instead(s *httptest.Server) Destination {
	u, _ := url.Parse(s.URL)
	to := *d.url
	to.Scheme, to.Host = u.Scheme, u.Host
	d.url = &to
	return d
}

var services = map[string]string{
	"slack":    "https://hooks.slack.com/services/T0/B0/s3cret",
	"discord":  "https://discord.com/api/webhooks/123/s3cret?thread_id=5",
	"telegram": "telegram://" + bot + "@-1001234567890",
	"ntfy":     "ntfy://me:s3cret@ntfy.sh/s3cret-topic",
	"gotify":   "gotify://gotify.example.com/below/s3cret.token",
	"apprise":  "apprise://me:s3cret@apprise.example.com/s3cret-key?tag=phone",
}

// hostile is what a page could say to be more than text.
const hostile = "*Bob* `x` [a](https://evil.example) <b>&amp;</b> <!channel> <@U1> @everyone @someone"

// changed is a message of one change, and several one of five.
var changed = Message{Monitor: "pricing", Changes: []Change{{
	ID: 1024, Name: "5f0c93ae-1024", URL: "https://example.com/pricing", Title: "Plans " + hostile, Kind: "changed", At: now.In(time.FixedZone("CET", 3600)),
	Difference: []byte(`{"lines":1.50}`), Text: "- $20 <b>\n+ $25 @someone",
}}}

func several() Message {
	at := now.Add(-time.Minute)
	return Message{Monitor: "pricing", Changes: []Change{
		{ID: 7, Name: "5f0c93ae-7", URL: "https://example.com/a", Title: "A", Kind: "changed", At: at, Text: "+ a"},
		{ID: 8, URL: "https://example.com/b", Kind: "changed", At: at, Text: "+ b"},
		{ID: 9, URL: "https://example.com/c", Title: "C", Kind: "new", At: at},
		{ID: 10, URL: "https://example.com/d", Title: "D", Kind: "failed", At: at, Failure: failure.New(failure.Refused, "example.com refused the request: status 403").WithStatus(403)},
		{ID: 11, URL: "https://example.com/e", Title: "E", Kind: "recovered", At: at},
	}}
}

// result is what became of an attempt, the zero Error when it was delivered.
func result(t *testing.T, err error) Error {
	t.Helper()
	if err == nil {
		return Error{}
	}
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Reason == "" || e.Error() != e.Reason {
		t.Fatalf("%#v is no *Error with a reason", err)
	}
	return *e
}

func send(t *testing.T, to Destination, m Message) {
	t.Helper()
	if err := sender().Send(t.Context(), to, m); err != nil {
		t.Fatal(err)
	}
}

// A program is told where on a picture of the page what changed stands, or why there is none.
func TestAProgramIsToldOfThePicture(t *testing.T) {
	const shown = `{"places":[{"x":20,"y":40,"width":100,"height":0}]}`
	m := changed
	m.Changes = []Change{changed.Changes[0]}
	m.Changes[0].Screenshot = []byte(shown)
	if got, err := event(m); err != nil || !strings.Contains(string(got), `"difference":{"lines":1.50},"screenshot":`+shown+"}") {
		t.Errorf("%s, %v", got, err)
	}
}

func TestWebhooksAreSigned(t *testing.T) {
	s, g := server(t, 204, "")
	to := at(t, s.URL+"/hook?a=1#"+signed)
	send(t, to, changed)
	if want := `{"type":"page.changed","timestamp":"2026-12-01T09:00:00Z","data":{"id":"5f0c93ae-1024","monitor":"pricing","url":"https://example.com/pricing","at":"2026-12-01T09:00:00Z","kind":"changed","title":"Plans ` + hostile + `","difference":{"lines":1.50}}}`; string(g.body) != want || g.path != "/hook" || g.query != "a=1" {
		t.Errorf("sent %s to %s?%s, want %s", g.body, g.path, g.query, want)
	}
	if g.header.Get("webhook-id") != "change-5f0c93ae-1024" || g.header.Get("webhook-timestamp") != "1796115600" {
		t.Errorf("sent with %v", g.header)
	}
	if got := g.header.Get("webhook-signature"); got != sign(to.key, "change-5f0c93ae-1024", now, g.body) {
		t.Errorf("signed %q", got)
	}
	failed := several()
	failed.Changes = failed.Changes[3:4]
	send(t, to, failed)
	if want := `"kind":"failed","title":"D","error":{"code":"refused","message":"example.com refused the request: status 403","status":403}}}`; !strings.HasSuffix(string(g.body), want) {
		t.Errorf("sent %s, want %s at its end", g.body, want)
	}
	// A difference that servers would refuse for its size is asked for instead.
	long := changed.Changes[0]
	long.Difference = []byte(`"` + strings.Repeat("a", webhookLimit) + `"`)
	send(t, to, Message{Monitor: "pricing", Changes: []Change{long}})
	if data := g.json["data"].(map[string]any); data["difference"] != nil || !strings.Contains(fmt.Sprint(data["warnings"]), "code:too_large message:the difference is too long to be sent; GET /v1/changes/5f0c93ae-1024 gives it") {
		t.Errorf("a long difference: %v", data)
	}
	// A program is told one change at a time.
	if r := result(t, sender().Send(t.Context(), to, several())); !r.Final {
		t.Errorf("several changes: %+v", r)
	}
	if r := result(t, sender().Send(t.Context(), to, Message{})); !r.Final {
		t.Errorf("none: %+v", r)
	}
}

// The example of the Standard Webhooks specification's libraries.
func TestSignature(t *testing.T) {
	key := at(t, "https://example.com/#whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw").key
	if got, want := sign(key, "msg_p5jXN8AQM9LWM0D4loKWxJek", time.Unix(1614265330, 0), []byte(`{"test": 2432232314}`)), "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

func TestSlack(t *testing.T) {
	s, g := server(t, 200, "ok")
	to := at(t, services["slack"]).instead(s)
	send(t, to, changed)
	if g.path != "/services/T0/B0/s3cret" {
		t.Errorf("sent to %s", g.path)
	}
	title := "pricing: Plans " + hostile + " changed"
	want := `{"blocks":[{"elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"` + title + `","style":{"bold":true}},{"type":"text","text":"\n"},` +
		`{"type":"link","url":"https://example.com/pricing","text":"https://example.com/pricing"},{"type":"text","text":" · 1 Dec 2026, 10:00 CET"}]},` +
		`{"type":"rich_text_preformatted","elements":[{"type":"text","text":"- $20 <b>\n+ $25 @someone"}]}],"type":"rich_text"}],` +
		`"text":"` + strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(title) + `","unfurl_links":false,"unfurl_media":false}`
	if string(g.body) != want {
		t.Errorf("sent\n%s, want\n%s", g.body, want)
	}
	send(t, to, long(1))
	if n := slackCharacters(g.json["blocks"]); n > slackLimit || n < slackLimit*9/10 || !strings.Contains(string(g.body), "… (shortened)") {
		t.Errorf("a long message has %d characters", n)
	}
}

func slackCharacters(v any) (n int) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			n += slackCharacters(e)
		}
	case map[string]any:
		text, _ := v["text"].(string)
		n = utf16Len(text) + slackCharacters(v["elements"])
	}
	return n
}

func TestTelegram(t *testing.T) {
	s, g := server(t, 200, `{"ok":true}`)
	send(t, at(t, services["telegram"]).instead(s), changed)
	if g.path != "/bot"+bot+"/sendMessage" || g.json["chat_id"] != "-1001234567890" || g.json["parse_mode"] != "HTML" {
		t.Errorf("sent %s to %s", g.body, g.path)
	}
	want := "<b>pricing: Plans *Bob* `x` [a](https://evil.example) &lt;b&gt;&amp;amp;&lt;/b&gt; &lt;!channel&gt; &lt;@\u2060U1&gt; @\u2060everyone @\u2060someone changed</b>\n" +
		"<a href=\"https://example.com/pricing\">https://example.com/pricing</a> · 1 Dec 2026, 10:00 CET\n" +
		"<pre><code class=\"language-diff\">- $20 &lt;b&gt;\n+ $25 @someone</code></pre>"
	if g.json["text"] != want {
		t.Errorf("sent\n%s, want\n%s", g.json["text"], want)
	}
	send(t, at(t, "telegram://"+bot+"@example_channel").instead(s), changed)
	if g.json["chat_id"] != "@example_channel" {
		t.Errorf("a channel is %v", g.json["chat_id"])
	}
}

func TestDiscord(t *testing.T) {
	s, g := server(t, 200, `{"id":"1"}`)
	to := at(t, services["discord"]).instead(s)
	description := func() string { return g.json["embeds"].([]any)[0].(map[string]any)["description"].(string) }
	send(t, to, changed)
	if g.path != "/api/webhooks/123/s3cret" || g.query != "thread_id=5&wait=true" {
		t.Errorf("sent to %s?%s", g.path, g.query)
	}
	if want := "**pricing\\: Plans \\*Bob\\* \\`x\\` \\[a\\]\\(https\\:\\/\\/evil\\.example\\) \\<b\\>\\&amp\\;\\<\\/b\\> \\<\\!channel\\> \\<\\@U1\\> \\@everyone \\@someone changed**"; g.json["content"] != want {
		t.Errorf("the title is\n%s, want\n%s", g.json["content"], want)
	}
	if want := "<https://example.com/pricing> · 1 Dec 2026\\, 10\\:00 CET\n```diff\n- $20 <b>\n+ $25 @someone\n```"; description() != want {
		t.Errorf("sent\n%s, want\n%s", description(), want)
	}
	if !strings.Contains(string(g.body), `"allowed_mentions":{"parse":[]}`) {
		t.Errorf("mentions are allowed: %s", g.body)
	}
	escape := changed.Changes[0]
	escape.Text = "+ ```\n+ @everyone ````"
	send(t, to, Message{Changes: []Change{escape}})
	if strings.Count(description(), "```") != 2 {
		t.Errorf("a page's text ends the block of code: %q", description())
	}
}

func TestNtfy(t *testing.T) {
	s, g := server(t, 200, `{"id":"1"}`)
	send(t, at(t, services["ntfy"]).instead(s), changed)
	want := `{"click":"https://example.com/pricing","message":"https://example.com/pricing · 1 Dec 2026, 10:00 CET\n- $20 <b>\n+ $25 @someone","title":"pricing: Plans ` + hostile + ` changed","topic":"s3cret-topic"}`
	if g.path != "/" || string(g.body) != want {
		t.Errorf("sent to %s\n%s, want\n%s", g.path, g.body, want)
	}
	if g.header.Get("Authorization") != "Basic bWU6czNjcmV0" {
		t.Errorf("sent with %q", g.header.Get("Authorization"))
	}
	send(t, at(t, "ntfy://ntfy.sh/a").instead(s), several())
	if g.header.Get("Authorization") != "" || g.json["click"] != nil {
		t.Errorf("sent %s with %q", g.body, g.header.Get("Authorization"))
	}
}

func TestGotify(t *testing.T) {
	s, g := server(t, 200, `{"id":1}`)
	to := at(t, services["gotify"]).instead(s)
	send(t, to, changed)
	want := `{"extras":{"client::notification":{"click":{"url":"https://example.com/pricing"}}},"message":"https://example.com/pricing · 1 Dec 2026, 10:00 CET\n- $20 <b>\n+ $25 @someone","priority":5,"title":"pricing: Plans ` + hostile + ` changed"}`
	if g.path != "/below/message" || g.query != "" || g.header.Get("X-Gotify-Key") != "s3cret.token" || string(g.body) != want {
		t.Errorf("sent to %s with %v\n%s, want\n%s", g.path, g.header, g.body, want)
	}
	send(t, to, several())
	if g.json["extras"] != nil {
		t.Errorf("several changes lead to %v", g.json["extras"])
	}
	send(t, to, long(1))
	if n := utf16Len(g.json["message"].(string)); n > plainLimit || n < plainLimit*9/10 {
		t.Errorf("a long message has %d characters", n)
	}
}

func TestApprise(t *testing.T) {
	s, g := server(t, 200, `{"error":null,"details":[]}`)
	to := at(t, services["apprise"]).instead(s)
	send(t, to, changed)
	want := `{"body":"https://example.com/pricing · 1 Dec 2026, 10:00 CET\n- $20 <b>\n+ $25 @someone","format":"text","tag":"phone","title":"pricing: Plans ` + hostile + ` changed","type":"info"}`
	if g.path != "/notify/s3cret-key" || g.query != "" || string(g.body) != want {
		t.Errorf("sent to %s\n%s, want\n%s", g.path, g.body, want)
	}
	if g.header.Get("Authorization") != "Basic bWU6czNjcmV0" || g.header.Get("Accept") != "application/json" {
		t.Errorf("sent with %v", g.header)
	}
	send(t, to, long(1))
	if n := utf16Len(g.json["body"].(string)); n > plainLimit || n < plainLimit*9/10 {
		t.Errorf("a long message has %d characters", n)
	}
	// Without a key, to the services the server names itself.
	send(t, at(t, "apprise+http://apprise:8000").instead(s), several())
	if g.path != "/notify/" || g.header.Get("Authorization") != "" || g.json["tag"] != nil {
		t.Errorf("sent to %s with %v: %s", g.path, g.header, g.body)
	}
	for kinds, want := range map[string]string{"changed": "info", "failed": "failure", "failed failed": "failure", "failed changed": "info", "recovered": "success", "unclear": "info"} {
		var m Message
		for kind := range strings.FieldsSeq(kinds) {
			m.Changes = append(m.Changes, Change{ID: 1, Kind: kind})
		}
		if send(t, to, m); g.json["type"] != want {
			t.Errorf("%s: the type is %v, want %s", kinds, g.json["type"], want)
		}
	}
}

// Its answer names what went wrong and not with which service, so all of them are asked
// again.
func TestAppriseCouldNotTellAService(t *testing.T) {
	to := at(t, services["apprise"])
	for answer, want := range map[string]string{
		`{"error":"One or more notification could not be sent","details":[["INFO","2026-12-01 09:00:00,000","Sent Matrix notification."],["WARNING","2026-12-01 09:00:00,000","Failed to send Gotify notification: s3cret-key, error=500."]]}`: "One or more notification could not be sent: Failed to send Gotify notification: …, error=500.",
		`{"error":"One or more notification could not be sent","details":[]}`: "One or more notification could not be sent: no service was asked; without ?tag= those are left out that have a tag",
	} {
		s, _ := server(t, 424, answer)
		if r := result(t, sender().Send(t.Context(), to.instead(s), changed)); outcome(r) != later || r.Reason != "127.0.0.1 answered with status 424: "+want {
			t.Errorf("%+v, want %q", r, want)
		}
	}
	s, _ := server(t, 404, `{"error": "There was no configuration found"}`)
	if r := result(t, sender().Send(t.Context(), to.instead(s), changed)); outcome(r) != final || !strings.HasSuffix(r.Reason, "404: There was no configuration found") {
		t.Errorf("a key it does not have: %+v", r)
	}
}

// A test says that it is one, wherever it goes.
func TestATest(t *testing.T) {
	s, g := server(t, 200, "ok")
	for name, want := range map[string]string{
		"slack":    `"text":"webb: a test message"`,
		"discord":  `"description":"This is a test\\. What the monitors of this server find is sent here\\."`,
		"telegram": `"text":"<b>webb: a test message</b>\nThis is a test. What the monitors of this server find is sent here."`,
		"ntfy":     `{"message":"This is a test. What the monitors of this server find is sent here.","title":"webb: a test message","topic":"s3cret-topic"}`,
		"gotify":   `{"message":"This is a test. What the monitors of this server find is sent here.","priority":5,"title":"webb: a test message"}`,
		"apprise":  `{"body":"This is a test. What the monitors of this server find is sent here.","format":"text","tag":"phone","title":"webb: a test message","type":"info"}`,
	} {
		if send(t, at(t, services[name]).instead(s), Test(now)); !strings.Contains(string(g.body), want) {
			t.Errorf("%s: sent %s, want %s", name, g.body, want)
		}
	}
	to := at(t, s.URL+"/hook#"+signed)
	send(t, to, Test(now))
	if want := `{"type":"test","timestamp":"2026-12-01T09:00:00Z","data":{"message":"This is a test. What the monitors of this server find is sent here."}}`; string(g.body) != want {
		t.Errorf("sent %s, want %s", g.body, want)
	}
	id := g.header.Get("webhook-id")
	if !strings.HasPrefix(id, "test-") || g.header.Get("webhook-signature") != sign(to.key, id, now, g.body) {
		t.Errorf("sent with %v", g.header)
	}
	if send(t, to, Test(now.Add(time.Millisecond))); g.header.Get("webhook-id") == id {
		t.Errorf("two tests are one to their receiver: %s", id)
	}
}

// What becomes of an attempt.
const (
	delivered = "delivered"
	later     = "later"
	final     = "final"
)

func outcome(r Error) string {
	switch {
	case r == Error{}:
		return delivered
	case r.Final:
		return final
	}
	return later
}

func TestAnswers(t *testing.T) {
	for _, c := range []struct {
		status           int
		webhook, service string
	}{
		{200, delivered, delivered}, {202, delivered, delivered}, {301, later, final}, {400, later, final}, {401, later, final}, {404, later, final},
		{408, later, later}, {410, final, final}, {429, later, later}, {500, later, later}, {503, later, later},
	} {
		s, _ := server(t, c.status, "")
		check := func(to Destination, want string) {
			r := result(t, sender().Send(t.Context(), to, changed))
			if outcome(r) != want || (want != delivered && !strings.Contains(r.Reason, fmt.Sprint(c.status))) || !r.After.IsZero() {
				t.Errorf("%s answers %d: %+v, want %s", to.kind, c.status, r, want)
			}
		}
		check(at(t, s.URL+"/s3cret#"+signed), c.webhook)
		for _, text := range services {
			check(at(t, text).instead(s), c.service)
		}
	}
}

func TestWhenToTryAgain(t *testing.T) {
	for asked, want := range map[string]time.Duration{"90": 90 * time.Second, "360000": 24 * time.Hour, "Tue, 01 Dec 2026 10:00:00 GMT": time.Hour} {
		s, _ := server(t, 503, "", "Retry-After", asked)
		if r := result(t, sender().Send(t.Context(), at(t, s.URL+"#"+signed), changed)); outcome(r) != later || !r.After.Equal(now.Add(want)) {
			t.Errorf("Retry-After %s: %+v", asked, r)
		}
	}
	s, _ := server(t, 429, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 35","parameters":{"retry_after":35}}`)
	if r := result(t, sender().Send(t.Context(), at(t, services["telegram"]).instead(s), changed)); outcome(r) != later || !r.After.Equal(now.Add(35*time.Second)) {
		t.Errorf("Telegram's own: %+v", r)
	}
}

func TestReasonsAreTheServicesOwnWithoutSecrets(t *testing.T) {
	for _, c := range []struct{ kind, answer, want string }{
		{"slack", "invalid_payload", "status 400: invalid_payload"},
		{"slack", "<html><h1>Not found</h1>", "status 400"},
		{"discord", `{"message": "Unknown Webhook 123/s3cret", "code": 10015}`, "status 400: Unknown Webhook 123/…"},
		{"telegram", `{"ok":false,"error_code":400,"description":"Bad Request: chat not found for ` + bot + `"}`, "status 400: Bad Request: chat not found for …"},
		{"ntfy", `{"code":40301,"http":403,"error":"forbidden: s3cret-topic\nby me:s3cret"}`, "status 400: forbidden: … by me:…"},
		{"gotify", `{"error":"Unauthorized","errorCode":401,"errorDescription":"s3cret.token is no valid token"}`, "status 400: Unauthorized: … is no valid token"},
		{"ntfy", `{"error":"` + strings.Repeat("a", 5000) + `"}`, "aaa…"},
	} {
		s, _ := server(t, 400, c.answer)
		r := result(t, sender().Send(t.Context(), at(t, services[c.kind]).instead(s), changed))
		if !r.Final || !strings.HasPrefix(r.Reason, "127.0.0.1 answered with status 400") || !strings.HasSuffix(r.Reason, c.want) || len([]rune(r.Reason)) > maxReason {
			t.Errorf("%s: %+v, want %q", c.kind, r, c.want)
		}
	}
}

func TestWhereNothingIsSent(t *testing.T) {
	s, g := server(t, 200, "")
	closed := httptest.NewServer(nil)
	closed.Close()
	public := New(fetch.New(fetch.Options{Clock: clock.NewFake(now)}), nil)
	for name, c := range map[string]struct {
		from *Sender
		to   string
		want string
	}{
		"a private address":    {public, s.URL, final},
		"a private name":       {public, "https://localhost", final},
		"a server that is off": {sender(), closed.URL, later},
	} {
		to := at(t, c.to+"/s3cret#"+signed)
		r := result(t, c.from.Send(t.Context(), to, changed))
		if outcome(r) != c.want || strings.Contains(r.Reason, "s3cret") || g.body != nil {
			t.Errorf("%s: %+v, want %s", name, r, c.want)
		}
		if err := c.from.Allowed(to); (c.want == final) != failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%s: %v before anything is sent", name, err)
		}
	}
	for _, host := range []string{"10.0.0.1", "[::1]", "localhost:25"} {
		mail := at(t, "smtp://"+host+"/?from=a@b.c&to=a@b.c")
		if err := public.Allowed(mail); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("a private mail server: %v", err)
		}
		if r := result(t, public.Send(t.Context(), mail, changed)); outcome(r) != final {
			t.Errorf("a private mail server: %+v", r)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := result(t, sender().Send(ctx, at(t, s.URL+"#"+signed), changed)); outcome(r) != later {
		t.Errorf("webb is told to stop: %+v", r)
	}
}

// Who runs the server says where a name leads, and may mean a program beside it. An address
// that a monitor or a crawl holds comes from whoever can ask the server.
func TestANamedOneMayBeAnywhere(t *testing.T) {
	s, g := server(t, 200, "")
	environ := []string{"WEBB_NOTIFY_PROGRAM=" + s.URL + "#" + signed, "WEBB_NOTIFY_MAIL=smtp://localhost/?from=a@b.c&to=a@b.c", "WEBB_NOTIFY_CLOUD=https://169.254.169.254/#" + signed}
	named, err := FromEnvironment(environ)
	if err != nil {
		t.Fatal(err)
	}
	from := New(fetch.New(fetch.Options{Clock: clock.NewFake(now)}), named)
	if err := from.Send(t.Context(), named["program"], changed); err != nil || g.body == nil {
		t.Errorf("a program on this machine: %v", err)
	}
	if err := from.Allowed(named["mail"]); err != nil {
		t.Errorf("a mail server on this machine: %v", err)
	}
	if err := from.Allowed(at(t, s.URL+"/s3cret#"+signed)); err == nil || !strings.Contains(err.Error(), "WEBB_NOTIFY_HOME") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("an address in a monitor is answered with %v", err)
	}
	for name, to := range map[string]Destination{
		"its address without the name":        at(t, s.URL+"#"+signed),
		"another at the same host":            at(t, s.URL+"/other#"+signed),
		"where a cloud gives out its secrets": named["cloud"],
	} {
		*g = got{}
		if err := from.Allowed(to); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%s: %v before anything is sent", name, err)
		}
		if r := result(t, from.Send(t.Context(), to, changed)); outcome(r) != final || g.body != nil {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer other.Close()
	s, _ := server(t, 307, "", "Location", other.URL)
	if r := result(t, sender().Send(t.Context(), at(t, s.URL+"#"+signed), changed)); outcome(r) != later || !strings.Contains(r.Reason, "redirect") || strings.Contains(r.Reason, other.URL) || asked.Load() != 0 {
		t.Errorf("%+v, and the other host was asked %d times", r, asked.Load())
	}
}
