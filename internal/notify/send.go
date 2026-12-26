// Package notify tells programs and people what a monitor found
// (docs/design/notifications.md). It makes one attempt at a time. What is still to be
// sent, in which order and when, is its caller's.
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

const (
	// turnTime is how long an attempt waits for the host's turn.
	turnTime = time.Minute
	// answerTime is how long a host may take to answer.
	answerTime = 10 * time.Second
	// mailTime is how long the whole exchange with a mail server may take.
	mailTime = time.Minute
	// maxAsked is the longest pause a destination gets by asking for it.
	maxAsked = 24 * time.Hour
	// maxReason is how much of a reason is given.
	maxReason = 300
)

// The most each destination takes.
const (
	slackLimit    = 4000 // characters, where Slack begins to break a message up
	telegramLimit = 4096 // characters
	discordLimit  = 4096 // characters of an embed
	ntfyLimit     = 4096 // bytes, beyond which the message becomes a file
	emailLimit    = 100_000
	webhookLimit  = 100_000 // bytes, what common servers take of a body
)

// A Sender sends messages.
type Sender struct {
	client   *fetch.Client
	mailTime time.Duration
	roots    *x509.CertPool // whose certificates count for mail, the system's when nil
}

// New returns a Sender whose requests and connections go out through a client.
func New(c *fetch.Client) *Sender { return &Sender{client: c, mailTime: mailTime} }

// Allowed refuses, before anything is sent, a destination whose address the client may
// not reach. Send checks again, where the address leads.
func (s *Sender) Allowed(to Destination) error {
	if to.kind == email {
		return s.client.Allowed(&url.URL{Host: net.JoinHostPort(to.host, to.port)})
	}
	return s.client.Allowed(to.url)
}

// An Error is an attempt that did not deliver. It holds none of the destination's secrets.
type Error struct {
	Reason string
	Final  bool      // another attempt would end the same
	After  time.Time // when the destination asks to be tried again, at most a day from now; zero when it does not say
}

func (e *Error) Error() string { return e.Reason }

// Send makes one attempt to deliver a message, which takes a minute or two at most. Its
// error is an *Error. When ctx ends first, the attempt says nothing of the destination.
func (s *Sender) Send(ctx context.Context, to Destination, m Message) error {
	if !m.test() && len(m.Changes) == 0 || to.Program() && len(m.Changes) > 1 {
		return &Error{Reason: fmt.Sprintf("a message of %d changes is none for %s", len(m.Changes), to), Final: true}
	}
	send := s.post
	if to.kind == email {
		send = s.mail
	}
	failed := send(ctx, to, m)
	if failed == nil {
		return nil
	}
	// A server can repeat what it was sent, the secret among it.
	for _, secret := range to.hide {
		failed.Reason = strings.ReplaceAll(failed.Reason, secret, hidden)
	}
	failed.Reason = line(failed.Reason, maxReason)
	if latest := s.client.Clock().Now().Add(maxAsked); failed.After.After(latest) {
		failed.After = latest
	}
	return failed
}

// Pause is how long to wait after so many attempts have failed, unless the destination
// asks for longer. When there have been enough, some three days after the first, it is
// false: the delivery has failed.
func Pause(attempts int) (time.Duration, bool) {
	if attempts > len(pauses) {
		return 0, false
	}
	return pauses[max(attempts, 1)-1], true
}

// pauses are those the Standard Webhooks specification gives as its example.
var pauses = []time.Duration{
	5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour,
	10 * time.Hour, 14 * time.Hour, 20 * time.Hour, 24 * time.Hour,
}

// post makes one request.
func (s *Sender) post(ctx context.Context, to Destination, m Message) *Error {
	header := http.Header{"Content-Type": {"application/json"}}
	url, body, err := to.request(m)
	if err != nil {
		return &Error{Reason: "the message cannot be written as JSON: " + err.Error(), Final: true}
	}
	if to.Program() {
		id, now := m.id(), s.client.Clock().Now()
		header.Set("webhook-id", id)
		header.Set("webhook-timestamp", strconv.FormatInt(now.Unix(), 10))
		header.Set("webhook-signature", sign(to.key, id, now, body))
	}
	if to.kind == ntfy && to.login != nil {
		password, _ := to.login.Password()
		header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(to.login.Username()+":"+password)))
	}
	ctx, cancel := context.WithTimeout(ctx, turnTime)
	defer cancel()
	resp, err := s.client.Post(ctx, fetch.Post{URL: url, Header: header, Body: body, Timeout: answerTime})
	if resp == nil {
		return unsent(err)
	}
	return to.judge(resp, err)
}

// sign is a Standard Webhooks signature.
func sign(key []byte, id string, at time.Time, body []byte) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s.%d.%s", id, at.Unix(), body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// unsent is an attempt that brought no answer.
func unsent(err error) *Error {
	f := failure.Of(err)
	if f == nil {
		return &Error{Reason: err.Error()}
	}
	return &Error{Reason: f.Message, Final: f.Code == failure.AddressNotAllowed || f.Code == failure.InvalidRequest, After: f.RetryAt}
}

// judge says what an answer means for what was sent, asked being the failure of a host
// that asks to be left alone.
func (d Destination) judge(resp *fetch.Response, asked error) *Error {
	status := resp.Status
	if status >= 200 && status < 300 {
		return nil
	}
	failed := &Error{Reason: fmt.Sprintf("%s answered with status %d", d.url.Hostname(), status)}
	if status >= 300 && status < 400 {
		failed.Reason += ", a redirect, which what is sent does not follow; give the address it leads to"
	}
	if f := failure.Of(asked); f != nil {
		failed.After = f.RetryAt
	}
	if d.Program() {
		// Its receiver may be a program that is being set up. Only 410 says that it is gone.
		failed.Final = status == http.StatusGone
		return failed
	}
	failed.Final = status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooEarly && status != http.StatusTooManyRequests
	said, wait := explained(resp.Body)
	if said != "" {
		failed.Reason += ": " + said
	}
	if failed.After.IsZero() && wait > 0 {
		failed.After = resp.At.Add(wait)
	}
	return failed
}

// explained is what a service says went wrong, in the words and under the names each of
// them uses, and how long to wait, which Telegram says there alone.
func explained(body []byte) (said string, wait time.Duration) {
	var answer struct {
		Description string `json:"description"` // Telegram
		Message     string `json:"message"`     // Discord
		Error       string `json:"error"`       // ntfy
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(body, &answer) == nil {
		return answer.Description + answer.Message + answer.Error, time.Duration(min(answer.Parameters.RetryAfter, 7*24*3600)) * time.Second
	}
	// Slack answers with a word, such as invalid_payload.
	if text := string(body); len(text) < 100 && !strings.ContainsAny(text, "<\n") {
		return text, 0
	}
	return "", 0
}

// request is where a message goes and what is sent there.
func (d Destination) request(m Message) (*url.URL, []byte, error) {
	switch d.kind {
	case webhook:
		body, err := event(m)
		return d.url, body, err
	case slack:
		title := []piece{{text: m.title(), bold: true}, {text: "\n"}}
		room := slackLimit - slackSize(title[0]) - 1
		return encode(d.url, map[string]any{
			// What a notice shows. It is parsed, so what Slack parses is escaped.
			"text":         strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(m.title()),
			"blocks":       []any{map[string]any{"type": "rich_text", "elements": asSlack(append(title, m.body(slackSize, room)...))}},
			"unfurl_links": false, "unfurl_media": false,
		})
	case telegram:
		title := asTelegram(piece{text: m.title(), bold: true}) + "\n"
		return encode(d.url, map[string]any{
			"chat_id": d.chat, "parse_mode": "HTML", "link_preview_options": map[string]any{"is_disabled": true},
			"text": title + write(m.body(characters(asTelegram), telegramLimit-utf16Len(title)), asTelegram),
		})
	case discord:
		to := *d.url
		query := to.Query()
		query.Set("wait", "true") // or a message that was not taken is answered as if it was
		to.RawQuery = query.Encode()
		return encode(&to, map[string]any{
			// An embed is not shown in a notice, so the title stands outside of it.
			"content":          asDiscord(piece{text: m.title(), bold: true}),
			"embeds":           []any{map[string]any{"description": write(m.body(characters(asDiscord), discordLimit), asDiscord)}},
			"allowed_mentions": map[string]any{"parse": []string{}},
		})
	}
	message := map[string]any{"topic": d.topic, "title": m.title(), "message": write(m.body(bytes(asPlain), ntfyLimit), asPlain)}
	if to := m.leads(); to != "" {
		message["click"] = to
	}
	return encode(d.url, message)
}

func encode(to *url.URL, v any) (*url.URL, []byte, error) {
	body, err := json.Marshal(v, json.Deterministic(true), jsontext.AllowInvalidUTF8(true))
	return to, body, err
}

// An envelope is a webhook's body.
type envelope struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Data      any       `json:"data"`
}

// event is a message as a webhook's body.
func event(m Message) ([]byte, error) {
	if m.test() {
		return json.Marshal(envelope{"test", m.tested.UTC(), map[string]string{"message": aTest}})
	}
	c := m.Changes[0]
	type data struct {
		ID         int64          `json:"id,string"`
		Cursor     string         `json:"cursor"`
		Monitor    string         `json:"monitor"`
		URL        string         `json:"url"`
		At         time.Time      `json:"at"`
		Kind       string         `json:"kind"`
		Title      string         `json:"title,omitzero"`
		Conditions jsontext.Value `json:"conditions,omitzero"`
		Model      jsontext.Value `json:"model,omitzero"`
		Difference jsontext.Value `json:"difference,omitzero"`
		Error      *failure.Error `json:"error,omitzero"`
		Warning    string         `json:"warning,omitzero"`
	}
	of := data{ID: c.ID, Cursor: c.Cursor, Monitor: m.Monitor, URL: c.URL, At: c.At.UTC(), Kind: c.Kind, Title: c.Title, Conditions: c.Conditions, Model: c.Model, Difference: c.Difference, Error: c.Failure}
	if len(of.Difference) > webhookLimit {
		of.Difference = nil
		of.Warning = fmt.Sprintf("the difference is too long to be sent; GET /v1/changes/%d gives it", c.ID)
	}
	return json.Marshal(envelope{"page." + c.Kind, of.At, of}, jsontext.AllowInvalidUTF8(true))
}
