// Package model asks the language model that webb's user named about a page or a change
// (docs/design/language-models.md). It knows the two APIs that models are offered with,
// checks what they answer, and keeps within what they may use.
package model

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// How many bytes of a page or a change a model is given at most.
const (
	DefaultInput = 100_000
	MinInput     = 1_000
	MaxInput     = 10_000_000
)

// AnswerTime is how long a model has for what is asked of a page or a change. One that
// runs on a machine without much to run it on reads a long page in a minute, and thinks
// for another.
const AnswerTime = 5 * time.Minute

const (
	maxAtOnce = 4 // requests
	maxTries  = 3
	maxAnswer = 8 << 20 // bytes of a response, with what the model thought
	// The host is one its user has an account with, or runs, and is not spaced as a site is.
	spacing = time.Millisecond
	// perToken is how many bytes are taken for a token where nobody counts them, fewer than
	// most texts have.
	perToken = 3
)

// pauses are those between the tries, unless the host asks for a longer one.
var pauses = [maxTries - 1]time.Duration{time.Second, 4 * time.Second}

// None is what whoever asks for a model is told when none is named.
func None() error {
	return failure.New(failure.InvalidRequest, "ask, summary, notify_about and notify_summary need a language model, and this webb has none: name one in its environment with WEBB_MODEL and WEBB_MODEL_URL, the address of its API, and give its key in WEBB_MODEL_KEY")
}

// A Use is how many tokens a model read and wrote.
type Use struct {
	Input  int `json:"input_tokens"`
	Output int `json:"output_tokens"`
}

// Add adds what another request took.
func (u *Use) Add(other Use) { u.Input, u.Output = u.Input+other.Input, u.Output+other.Output }

// Tokens are those read and written together.
func (u Use) Tokens() int { return u.Input + u.Output }

// A Meter keeps how many tokens were used on a day, which is written as 2026-12-01.
type Meter interface {
	Used(ctx context.Context, day string) (int, error)
	// Use adds to them and returns how many they are now.
	Use(ctx context.Context, day string, tokens int) (int, error)
}

// Options name a model and say what it may use.
type Options struct {
	URL     string // of its API
	Name    string
	Key     string   // empty when it takes none
	Input   int      // how many bytes it is given, DefaultInput when 0
	Proxy   *url.URL // the way out to a public host, nil for none
	Version string   // webb's
	Clock   clock.Clock

	Daily int   // how many tokens it may use in a day, as the Meter counts them
	Meter Meter // nil for no limit
	Log   *slog.Logger
}

// A Model answers questions. It is safe for concurrent use.
type Model struct {
	Options
	at     *url.URL
	speaks dialect
	fetch  *fetch.Client
	clock  clock.Clock
	turns  chan struct{}
}

// New returns a Model. It asks nothing yet.
func New(o Options) (*Model, error) {
	invalid := func(format string, args ...any) (*Model, error) {
		return nil, failure.New(failure.InvalidRequest, format, args...)
	}
	switch {
	case o.Name == "" && o.URL == "":
		return nil, None()
	case o.Name == "":
		return invalid("the language model has an address and no name: WEBB_MODEL is the name its provider has for it")
	case o.URL == "":
		return invalid("the language model has a name and no address: WEBB_MODEL_URL is that of its provider's API, such as https://api.anthropic.com or http://localhost:11434/v1")
	}
	at, err := address.Parse(o.URL)
	if err != nil || !strings.Contains(o.URL, "://") || at.Fragment != "" {
		return invalid("the address of a language model's API is written as https://api.anthropic.com or http://localhost:11434/v1")
	}
	if o.Input == 0 {
		o.Input = DefaultInput
	}
	if o.Input < MinInput || o.Input > MaxInput {
		return invalid("a language model is given between %d and %d bytes of a page", MinInput, MaxInput)
	}
	if o.Key = strings.TrimSpace(o.Key); !httpguts.ValidHeaderFieldValue(o.Key) {
		return invalid("the language model's key holds what no key does, such as a line break")
	}
	public := (&address.Guard{}).Check(at) == nil
	if public && at.Scheme == "http" && o.Key != "" {
		return invalid("%s is asked over http, where others can read the language model's key; give its https address", at.Hostname())
	}
	if !public {
		o.Proxy = nil
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	m := &Model{Options: o, turns: make(chan struct{}, maxAtOnce)}
	m.at, m.speaks = spoken(at)
	m.fetch = fetch.New(fetch.Options{Version: o.Version, Guard: &address.Guard{Hosts: []string{at.Hostname()}}, Proxy: o.Proxy, Spacing: spacing, Clock: o.Clock})
	m.clock = m.fetch.Clock()
	return m, nil
}

// Host is that of the model's API.
func (m *Model) Host() string { return m.at.Hostname() }

// Close ends the connections no request uses.
func (m *Model) Close() { m.fetch.Close() }

// Ready says, before a page is read for it, why the model cannot be asked now: it has used
// what it may in a day.
func (m *Model) Ready(ctx context.Context) error {
	if m.Meter == nil {
		return nil
	}
	now := m.clock.Now()
	used, err := m.Meter.Used(ctx, now.Format(time.DateOnly))
	if err != nil {
		return err
	}
	if used < m.Daily {
		return nil
	}
	f := failure.New(failure.Model, "the language model has used what it may in a day, %d tokens (--model-daily-tokens)", m.Daily)
	f.RetryAt = now.Truncate(24 * time.Hour).Add(24 * time.Hour)
	return f
}

// used counts what a request took.
func (m *Model) used(ctx context.Context, u Use) error {
	if m.Meter == nil || u.Tokens() == 0 {
		return nil
	}
	total, err := m.Meter.Use(context.WithoutCancel(ctx), m.clock.Now().Format(time.DateOnly), u.Tokens())
	if err == nil && total >= m.Daily && total-u.Tokens() < m.Daily {
		m.Log.Warn("the language model has used what it may in a day, and is not asked again until midnight in UTC", "tokens", total, "limit", m.Daily)
	}
	return err
}

// A question is what is asked in one request.
type question struct {
	system string // what is to be done, and how
	text   string // what it is about
	form   *form  // what the answer has to look like, nil for any JSON object
	most   int    // tokens of the answer
}

// ask has a question answered with a JSON object of the form it names. It counts what that
// took whether an answer came or not. A model has so long from when it is its turn.
func (m *Model) ask(all context.Context, q question, within time.Duration) (answer jsontext.Value, use Use, err error) {
	select {
	case m.turns <- struct{}{}:
		defer func() { <-m.turns }()
	case <-all.Done():
		if errors.Is(all.Err(), context.Canceled) {
			return nil, use, all.Err()
		}
		return nil, use, m.failed("it had too much to answer before")
	}
	ctx, cancel := context.WithTimeout(all, within)
	defer cancel()
	plain, unfit := false, 0
	for try := 1; ; try++ {
		if err := m.Ready(context.WithoutCancel(ctx)); err != nil {
			return nil, use, err
		}
		got, wrong := m.once(ctx, q, plain)
		use.Add(got.use)
		if err := m.used(all, got.use); err != nil {
			return nil, use, err
		}
		switch {
		case wrong == nil:
			return got.answer, use, nil
		case errors.Is(all.Err(), context.Canceled):
			return nil, use, all.Err()
		case wrong.formRefused && !plain:
			// Not every server knows how to hold a model to a form.
			plain = true
			try--
			continue
		}
		if wrong.unfit {
			unfit++
		}
		if !wrong.again || unfit > 1 || try == maxTries || ctx.Err() != nil {
			return nil, use, wrong.why
		}
		if !wrong.unfit && m.clock.Sleep(ctx, pauses[try-1]) != nil {
			return nil, use, wrong.why
		}
	}
}

// A got is what a request brought.
type got struct {
	answer jsontext.Value
	use    Use
}

// A wrong is why a request brought no answer.
type wrong struct {
	why         *failure.Error
	again       bool // asking once more may help
	unfit       bool // there is an answer, and it has not the form
	formRefused bool // the server may not know what was asked for
}

// once makes one request. In a plain one the form stands in the question only.
func (m *Model) once(ctx context.Context, q question, plain bool) (got, *wrong) {
	body, err := json.Marshal(m.speaks.request(m.Name, q, plain), jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return got{}, &wrong{why: m.failed("the question cannot be written as JSON: %w", err)}
	}
	header := m.speaks.header(m.Key)
	header.Set("Content-Type", "application/json")
	resp, err := m.fetch.Post(ctx, fetch.Post{URL: m.at, Header: header, Body: body, Most: maxAnswer})
	if resp == nil {
		return m.unanswered(err, len(body))
	}
	if resp.Status != http.StatusOK {
		w := &wrong{why: m.failed("%s answered with status %d%s", m.Host(), resp.Status, failure.Said(m.hidden(explained(resp.Body))))}
		if f := failure.Of(err); f != nil {
			w.why.RetryAt = f.RetryAt
		}
		w.again = resp.Status == http.StatusRequestTimeout || resp.Status == http.StatusTooManyRequests || resp.Status >= 500
		w.formRefused = resp.Status == http.StatusBadRequest || resp.Status == http.StatusUnprocessableEntity
		return got{}, w
	}
	r, err := m.speaks.answer(resp.Body)
	if err != nil {
		return got{}, &wrong{why: m.failed("%s answered with something else than a language model does", m.Host()), again: true}
	}
	g := got{use: r.use}
	if g.use == (Use{}) {
		g.use = Use{len(body) / perToken, len(r.text) / perToken}
	}
	switch r.ended {
	case refused:
		return g, &wrong{why: m.failed("the model declined to answer")}
	case cut:
		return g, &wrong{why: m.failed("the answer was longer than the %d tokens it may have, or than the model has room for", q.most)}
	}
	var fits error
	if g.answer, fits = object(r.text); fits == nil && q.form != nil {
		fits = q.form.check(g.answer)
	}
	if fits != nil {
		return g, &wrong{why: m.failed("the answer is not what was asked for: %s", failure.Said(m.hidden(fits.Error()))), again: true, unfit: true}
	}
	return g, nil
}

// unanswered is a request that brought no response.
func (m *Model) unanswered(err error, sent int) (got, *wrong) {
	f := failure.Of(err)
	if f == nil {
		return got{}, &wrong{why: m.failed("%s could not be asked: %w", m.Host(), err)}
	}
	w := &wrong{why: m.failed("%w", f), again: f.Code == failure.Network}
	w.why.RetryAt = f.RetryAt
	if f.Code == failure.Timeout {
		return got{use: Use{Input: sent / perToken}}, w // it may have been read all the same
	}
	return got{}, w
}

func (m *Model) failed(format string, args ...any) *failure.Error {
	return failure.New(failure.Model, "the language model gave no answer: "+format, args...)
}

// hidden is what a server said, without the key in it.
func (m *Model) hidden(text string) string {
	if m.Key == "" {
		return text
	}
	return strings.ReplaceAll(text, m.Key, "…")
}

// marked puts what somebody else wrote between two lines that he cannot write.
func marked(name, text string) string {
	b := make([]byte, 4)
	rand.Read(b)
	name += " " + hex.EncodeToString(b)
	return "<" + name + ">\n" + text + "\n</" + name + ">"
}

// beginning is as much of a text as the model is given, up to the end of a line, and
// reports whether that is not all.
func (m *Model) beginning(text string) (string, bool) {
	if len(text) <= m.Input {
		return text, false
	}
	text = strings.ToValidUTF8(text[:m.Input], "")
	if end := strings.LastIndexByte(text, '\n'); end > m.Input/2 {
		text = text[:end]
	}
	return text, true
}
