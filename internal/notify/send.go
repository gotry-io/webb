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
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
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
	// pictureTime is the same when it is sent a picture first.
	pictureTime = 30 * time.Second
	// appriseTime is the same for an Apprise server, which answers when its services have.
	appriseTime = time.Minute
	// mailTime is how long the whole exchange with a mail server may take.
	mailTime = time.Minute
	// maxAsked is the longest pause a destination gets by asking for it.
	maxAsked = 24 * time.Hour
	// maxReason is how much of a reason is given.
	maxReason = 300
)

// gotifyPriority is one at which Gotify's app gives a sound. That of an application is 0
// unless its user says otherwise, at which the app shows no notice.
const gotifyPriority = 5

// The most each destination takes.
const (
	slackLimit    = 4000 // characters, where Slack begins to break a message up
	telegramLimit = 4096 // characters
	captionLimit  = 1024 // characters of a photo's, in Telegram
	discordLimit  = 4096 // characters of an embed
	ntfyLimit     = 4096 // bytes, beyond which the message becomes a file
	plainLimit    = 4000 // characters, which most services take that an Apprise server knows
	emailLimit    = 100_000
	webhookLimit  = 100_000 // bytes, what common servers take of a body
)

// A Sender sends messages.
type Sender struct {
	client   *fetch.Client
	own      map[string]*fetch.Client // of the destinations the environment names, by name
	mailTime time.Duration
	roots    *x509.CertPool // whose certificates count for mail, the system's when nil
}

// New returns a Sender whose requests and connections go out through a client. The
// destinations that the server's environment names may be anywhere: whoever runs the server
// wrote their addresses.
func New(c *fetch.Client, named Named) *Sender {
	s := &Sender{client: c, own: map[string]*fetch.Client{}, mailTime: mailTime}
	for name, d := range named {
		s.own[name] = c.Own(d.at())
	}
	return s
}

// by is the client that reaches a destination.
func (s *Sender) by(to Destination) *fetch.Client {
	if own := s.own[to.name]; own != nil {
		return own
	}
	return s.client
}

// Allowed refuses, before anything is sent, a destination whose address the client may
// not reach. Send checks again, where the address leads.
func (s *Sender) Allowed(to Destination) error {
	err := s.by(to).Allowed(to.at())
	if to.name == "" && failure.Is(err, failure.AddressNotAllowed) {
		return failure.New(failure.AddressNotAllowed, "%s is in a private network, where webb sends messages only to a destination that the server's environment names, as %s does one named home", to.at().Hostname(), Variable("home"))
	}
	return err
}

// NotDelivered is the code of what a destination did not take.
const NotDelivered failure.Code = "undelivered"

// An Undelivered is a destination that could not be told, as the API says it.
type Undelivered struct {
	To        string         `json:"to"` // without what is secret in it
	Error     *failure.Error `json:"error"`
	NextTryAt time.Time      `json:"next_try_at,omitzero"`
}

// Untold is a destination that could not be told, why, and when it is tried again, zero
// when it is not.
func Untold(to, why string, next time.Time) Undelivered {
	return Undelivered{to, failure.New(NotDelivered, "%s", failure.Said(why)), next}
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
	if !m.test() && m.Crawl == nil && len(m.Changes) == 0 || to.Program() && len(m.Changes) > 1 {
		return &Error{Reason: fmt.Sprintf("a message of %d changes is none for %s", len(m.Changes), to), Final: true}
	}
	send := s.post
	if to.kind == email {
		send = s.mail
	}
	failed := send(ctx, to, m)
	if failed != nil && failed.Final && m.Picture != nil {
		// What is refused may be the picture, by a server that takes no files or none so large.
		m.Picture = nil
		failed = send(ctx, to, m)
	}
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

// Again is when to try again after so many attempts, the last of which failed so. It is
// false when that is of no use, or there have been enough, some three days after the first:
// the delivery has failed.
func (e *Error) Again(attempts int, now time.Time) (time.Time, bool) {
	if e.Final || attempts > len(pauses) {
		return time.Time{}, false
	}
	at := now.Add(pauses[attempts-1])
	if e.After.After(at) {
		at = e.After
	}
	return at, true
}

// pauses are those the Standard Webhooks specification gives as its example.
var pauses = []time.Duration{
	5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour,
	10 * time.Hour, 14 * time.Hour, 20 * time.Hour, 24 * time.Hour,
}

// post makes one request.
func (s *Sender) post(ctx context.Context, to Destination, m Message) *Error {
	p, err := to.request(m)
	if err != nil {
		return &Error{Reason: "the message cannot be written as JSON: " + err.Error(), Final: true}
	}
	if to.Program() {
		id, now := m.id(), s.client.Clock().Now()
		p.Header.Set("webhook-id", id)
		p.Header.Set("webhook-timestamp", strconv.FormatInt(now.Unix(), 10))
		p.Header.Set("webhook-signature", sign(to.key, id, now, p.Body))
	}
	if to.login != nil {
		password, _ := to.login.Password()
		p.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(to.login.Username()+":"+password)))
	}
	ctx, cancel := context.WithTimeout(ctx, turnTime)
	defer cancel()
	switch {
	case to.kind == apprise:
		p.Timeout = appriseTime
	case m.Picture != nil:
		p.Timeout = pictureTime
	default:
		p.Timeout = answerTime
	}
	resp, err := s.by(to).Post(ctx, p)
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
	failed.Final = status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooEarly && status != http.StatusTooManyRequests &&
		!(d.kind == apprise && status == http.StatusFailedDependency) // a service behind it did not take the message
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
		Description string      `json:"description"`      // Telegram
		Message     string      `json:"message"`          // Discord
		Error       string      `json:"error"`            // ntfy, Gotify and Apprise
		More        string      `json:"errorDescription"` // Gotify
		Details     *[][]string `json:"details"`          // Apprise: what it did, each with a level, a time and a text
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(body, &answer) == nil {
		all := []string{answer.Description, answer.Message, answer.Error, answer.More}
		if answer.Details != nil && len(*answer.Details) == 0 {
			all = append(all, "no service was asked; without ?tag= those are left out that have a tag")
		} else if answer.Details != nil {
			for _, d := range *answer.Details {
				if len(d) == 3 && (d[0] == "WARNING" || d[0] == "ERROR") {
					all = append(all, d[2])
				}
			}
		}
		all = slices.DeleteFunc(all, func(s string) bool { return s == "" })
		return strings.Join(all, ": "), time.Duration(min(answer.Parameters.RetryAfter, 7*24*3600)) * time.Second
	}
	// Slack answers with a word, such as invalid_payload.
	if text := string(body); len(text) < 100 && !strings.ContainsAny(text, "<\n") {
		return text, 0
	}
	return "", 0
}

// request is what is sent of a message, and where it goes.
func (d Destination) request(m Message) (fetch.Post, error) {
	switch d.kind {
	case webhook:
		body, err := event(m)
		return ofJSON(d.url, body), err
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
		text := func(limit int) string {
			return title + write(m.body(characters(asTelegram), limit-utf16Len(title)), asTelegram)
		}
		if m.Picture != nil {
			to := *d.url
			to.Path = strings.TrimSuffix(to.Path, "sendMessage") + "sendPhoto"
			return form(&to, "photo", m.Picture, [][2]string{{"chat_id", d.chat}, {"parse_mode", "HTML"}, {"caption", text(captionLimit)}})
		}
		return encode(d.url, map[string]any{
			"chat_id": d.chat, "parse_mode": "HTML", "link_preview_options": map[string]any{"is_disabled": true}, "text": text(telegramLimit),
		})
	case discord:
		to := *d.url
		query := to.Query()
		query.Set("wait", "true") // or a message that was not taken is answered as if it was
		to.RawQuery = query.Encode()
		embed := map[string]any{"description": write(m.body(characters(asDiscord), discordLimit), asDiscord)}
		if m.Picture != nil {
			embed["image"] = map[string]any{"url": "attachment://" + m.Picture.file()}
		}
		p, err := encode(&to, map[string]any{
			// An embed is not shown in a notice, so the title stands outside of it.
			"content":          asDiscord(piece{text: m.title(), bold: true}),
			"embeds":           []any{embed},
			"allowed_mentions": map[string]any{"parse": []string{}},
		})
		if err != nil || m.Picture == nil {
			return p, err
		}
		return form(&to, "files[0]", m.Picture, [][2]string{{"payload_json", string(p.Body)}})
	case gotify:
		message := map[string]any{"title": m.title(), "message": write(m.body(characters(asPlain), plainLimit), asPlain), "priority": gotifyPriority}
		if to := m.leads(); to != "" {
			message["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]any{"url": to}}}
		}
		p, err := encode(d.url, message)
		p.Header.Set("X-Gotify-Key", d.token)
		return p, err
	case apprise:
		fields := [][2]string{{"title", m.title()}, {"body", write(m.body(characters(asPlain), plainLimit), asPlain)}, {"format", "text"}, {"type", m.mood()}}
		if d.tag != "" {
			fields = append(fields, [2]string{"tag", d.tag})
		}
		var p fetch.Post
		var err error
		if m.Picture != nil {
			p, err = form(d.url, "attach", m.Picture, fields)
		} else {
			message := map[string]string{}
			for _, f := range fields {
				message[f[0]] = f[1]
			}
			p, err = encode(d.url, message)
		}
		if err != nil {
			return p, err
		}
		p.Header.Set("Accept", "application/json") // or it may tell what it did as a page
		return p, err
	}
	message := map[string]any{"topic": d.topic, "title": m.title()}
	if to := m.leads(); to != "" {
		message["click"] = to
	}
	if m.Picture != nil {
		return d.attached(m, message), nil
	}
	message["message"] = write(m.body(bytes(asPlain), ntfyLimit), asPlain)
	return encode(d.url, message)
}

// attached is a message to ntfy that comes with a picture: the picture is what is sent,
// and the address it goes to says all else.
func (d Destination) attached(m Message, fields map[string]any) fetch.Post {
	to := *d.url
	to.Path += d.topic
	query, room := url.Values{"filename": {m.Picture.file()}}, ntfyLimit
	for _, name := range []string{"title", "click"} {
		if text, _ := fields[name].(string); text != "" {
			query.Set(name, text)
			room -= inQuery(piece{text: text})
		}
	}
	query.Set("message", write(m.body(inQuery, room), asPlain))
	to.RawQuery = query.Encode()
	return fetch.Post{URL: &to, Header: http.Header{"Content-Type": {m.Picture.Type}}, Body: m.Picture.Data}
}

// inQuery measures a text in the query of an address. Common servers take addresses of
// 8,192 bytes, so of ntfyLimit there is room for the text's bytes and for 1.6 times as many
// as the address writes them.
func inQuery(p piece) int {
	text := asPlain(p)
	return max(len(text), (len(url.QueryEscape(text))*5+7)/8)
}

func encode(to *url.URL, v any) (fetch.Post, error) {
	body, err := json.Marshal(v, json.Deterministic(true), jsontext.AllowInvalidUTF8(true))
	return ofJSON(to, body), err
}

func ofJSON(to *url.URL, body []byte) fetch.Post {
	return fetch.Post{URL: to, Header: http.Header{"Content-Type": {"application/json"}}, Body: body}
}

// form is a request with fields, and a picture under a name of its own.
func form(to *url.URL, name string, p *Picture, fields [][2]string) (fetch.Post, error) {
	var b strings.Builder
	parts := multipart.NewWriter(&b)
	for _, f := range fields {
		if err := parts.WriteField(f[0], f[1]); err != nil {
			return fetch.Post{}, err
		}
	}
	w, err := parts.CreatePart(textproto.MIMEHeader{"Content-Disposition": {multipart.FileContentDisposition(name, p.file())}, "Content-Type": {p.Type}})
	if err != nil {
		return fetch.Post{}, err
	}
	if _, err := w.Write(p.Data); err != nil {
		return fetch.Post{}, err
	}
	err = parts.Close()
	return fetch.Post{URL: to, Header: http.Header{"Content-Type": {parts.FormDataContentType()}}, Body: []byte(b.String())}, err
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
	if m.Crawl != nil {
		return json.Marshal(envelope{"crawl.ended", m.Crawl.Ended.UTC(), m.Crawl.Standing})
	}
	c := m.Changes[0]
	type data struct {
		ID         string           `json:"id"`
		Monitor    string           `json:"monitor"`
		URL        string           `json:"url"`
		FinalURL   string           `json:"final_url,omitzero"`
		Type       string           `json:"content_type,omitzero"`
		At         time.Time        `json:"at"`
		Kind       string           `json:"kind"`
		Expired    bool             `json:"expired,omitzero"`
		Title      string           `json:"title,omitzero"`
		Conditions jsontext.Value   `json:"conditions,omitzero"`
		Model      jsontext.Value   `json:"model,omitzero"`
		Difference jsontext.Value   `json:"difference,omitzero"`
		Screenshot jsontext.Value   `json:"screenshot,omitzero"`
		Error      *failure.Error   `json:"error,omitzero"`
		Warnings   failure.Warnings `json:"warnings,omitzero"`
	}
	of := data{ID: c.Name, Monitor: m.Monitor, URL: c.URL, FinalURL: c.Final, Type: c.Type, At: c.At.UTC(), Kind: c.Kind, Expired: c.Expired, Title: c.Title, Conditions: c.Conditions, Model: c.Model, Difference: c.Difference, Screenshot: c.Screenshot, Error: c.Failure}
	if len(of.Difference) > webhookLimit {
		of.Difference = nil
		of.Warnings.Add(failure.WarnTooLarge, fmt.Sprintf("the difference is too long to be sent; GET /v1/changes/%s gives it", c.Name))
	}
	return json.Marshal(envelope{"page." + c.Kind, of.At, of}, jsontext.AllowInvalidUTF8(true))
}
