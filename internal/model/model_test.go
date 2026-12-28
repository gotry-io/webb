package model

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

const key = "sk-secret-of-the-user"

var start = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

type dict = map[string]any

// A server is a model's API that answers what a test has it answer, one after the other,
// and the last of it from then on.
type server struct {
	*httptest.Server
	mu   sync.Mutex
	turn int
	got  []asked
}

// asked are the requests so far.
func (s *server) asked() []asked {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.got)
}

type asked struct {
	path   string
	header http.Header
	body   dict
	text   string // the body as it came
}

func serve(t *testing.T, answers ...http.HandlerFunc) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		a := asked{path: r.URL.RequestURI(), header: r.Header, text: string(text)}
		if err := json.Unmarshal(text, &a.body); err != nil {
			t.Errorf("a request is not JSON: %v", err)
		}
		s.mu.Lock()
		s.got = append(s.got, a)
		answer := answers[min(s.turn, len(answers)-1)]
		s.turn++
		s.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

// claude and gpt answer a text as the two APIs do.
func claude(text, stop string) http.HandlerFunc {
	return write(200, dict{"type": "message", "stop_reason": stop, "content": []any{
		dict{"type": "thinking", "thinking": ""}, dict{"type": "text", "text": text},
	}, "usage": dict{"input_tokens": 90, "cache_read_input_tokens": 10, "cache_creation_input_tokens": 0, "output_tokens": 7}})
}

func gpt(text, finish string) http.HandlerFunc {
	return write(200, dict{"object": "chat.completion", "choices": []any{
		dict{"index": 0, "finish_reason": finish, "message": dict{"role": "assistant", "content": text, "refusal": nil}},
	}, "usage": dict{"prompt_tokens": 100, "completion_tokens": 7}})
}

func write(status int, body dict, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		json.MarshalWrite(w, body)
	}
}

func fails(status int, message string, header ...string) http.HandlerFunc {
	return write(status, dict{"type": "error", "error": dict{"type": "an_error", "message": message}}, header...)
}

// at returns a model at a server's path, which goes by a clock of the test's.
func at(t *testing.T, s *server, path string, more ...func(*Options)) (*Model, *clock.Fake) {
	t.Helper()
	now := clock.NewFake(start)
	o := Options{URL: s.URL + path, Name: "a-model", Key: key, Version: "1.0", Clock: now}
	for _, m := range more {
		m(&o)
	}
	m, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, now
}

func asking(t *testing.T, schema string) question {
	t.Helper()
	q := question{system: "Be brief.", text: "What is the price?", most: 500}
	if schema != "" {
		f, err := newForm(jsontext.Value(schema))
		if err != nil {
			t.Fatal(err)
		}
		q.form = f
	}
	return q
}

const price = `{"type":"object","properties":{"price":{"type":["number","null"]}},"required":["price"]}`

func TestTheTwoAPIs(t *testing.T) {
	const closed = `{"type":"object","properties":{"price":{"type":["number","null"]}},"required":["price"],"additionalProperties":false}`
	for name, test := range map[string]struct {
		path, asks string
		answer     http.HandlerFunc
		header     map[string]string
		body       string
		free       string // what differs without a form
	}{
		"Messages": {"/v1/messages", "/v1/messages", claude(`{"price": 20}`, "end_turn"),
			map[string]string{"X-Api-Key": key, "Anthropic-Version": "2026-10-21", "Authorization": ""},
			`{"max_tokens":500,"messages":[{"content":"What is the price?","role":"user"}],"model":"a-model","output_config":{"format":{"schema":` + closed + `,"type":"json_schema"}},"system":"Be brief."}`,
			`{"max_tokens":500,"messages":[{"content":"What is the price?","role":"user"}],"model":"a-model","system":"Be brief."}`},
		"Chat Completions": {"/v1/", "/v1/chat/completions", gpt(`{"price": 20}`, "stop"),
			map[string]string{"Authorization": "Bearer " + key, "X-Api-Key": ""},
			`{"max_completion_tokens":500,"messages":[{"content":"Be brief.","role":"system"},{"content":"What is the price?","role":"user"}],"model":"a-model","response_format":{"json_schema":{"name":"answer","schema":` + closed + `,"strict":true},"type":"json_schema"}}`,
			`{"max_completion_tokens":500,"messages":[{"content":"Be brief.","role":"system"},{"content":"What is the price?","role":"user"}],"model":"a-model","response_format":{"type":"json_object"}}`},
	} {
		s := serve(t, test.answer)
		m, _ := at(t, s, test.path)
		for schema, want := range map[string]string{price: test.body, "": test.free} {
			answer, use, err := m.ask(t.Context(), asking(t, schema), time.Minute)
			if err != nil || string(answer) != `{"price":20}` || use != (Use{100, 7}) {
				t.Fatalf("%s: %s, %+v, %v", name, answer, use, err)
			}
			got := s.asked()[len(s.asked())-1]
			if got.path != test.asks || !same(t, got.text, want) {
				t.Errorf("%s: asked %s for\n%s\nand not for\n%s", name, got.path, got.text, want)
			}
			if schema != "" && !strings.Contains(got.text, closed) {
				t.Errorf("%s: the order of the schema is lost: %s", name, got.text)
			}
			for h, want := range test.header {
				if got.header.Get(h) != want {
					t.Errorf("%s: %s is %q, not %q", name, h, got.header.Get(h), want)
				}
			}
		}
	}
}

func same(t *testing.T, a, b string) bool {
	t.Helper()
	x, y := jsontext.Value(a), jsontext.Value(b)
	if x.Canonicalize() != nil || y.Canonicalize() != nil {
		t.Fatalf("%s or %s is not JSON", a, b)
	}
	return bytes.Equal(x, y)
}

func TestWhereAnAPIIsAsked(t *testing.T) {
	for given, want := range map[string]string{
		"https://api.anthropic.com":                   "https://api.anthropic.com/v1/messages, Messages",
		"https://api.anthropic.com/v1/":               "https://api.anthropic.com/v1/messages, Messages",
		"https://api.anthropic.com/v1/messages":       "https://api.anthropic.com/v1/messages, Messages",
		"http://localhost:11434/v1/messages":          "http://localhost:11434/v1/messages, Messages",
		"https://api.openai.com/v1":                   "https://api.openai.com/v1/chat/completions, Chat Completions",
		"http://localhost:11434/v1/":                  "http://localhost:11434/v1/chat/completions, Chat Completions",
		"https://example.com/openai/v1?version=1":     "https://example.com/openai/v1/chat/completions?version=1, Chat Completions",
		"https://example.com/openai/chat/completions": "https://example.com/openai/chat/completions, Chat Completions",
	} {
		m, err := New(Options{URL: given, Name: "a"})
		if err != nil {
			t.Fatal(err)
		}
		dialect := "Messages"
		if _, ok := m.speaks.(completions); ok {
			dialect = "Chat Completions"
		}
		if got := m.at.String() + ", " + dialect; got != want {
			t.Errorf("%s is asked as %s, not %s", given, got, want)
		}
	}
}

func TestAModelThatCannotBeMeant(t *testing.T) {
	for want, o := range map[string]Options{
		"has none":                    {},
		"has an address and no name":  {URL: "https://api.example.com"},
		"has a name and no address":   {Name: "a"},
		"is written as":               {Name: "a", URL: "api.example.com/v1"},
		"others can read":             {Name: "a", URL: "http://api.example.com/v1", Key: key},
		"between 1000 and 10000000":   {Name: "a", URL: "https://api.example.com", Input: 10},
		"what no key does":            {Name: "a", URL: "https://api.example.com", Key: "a\nb"},
		"is written as https://api.a": {Name: "a", URL: "ftp://api.example.com"},
	} {
		if _, err := New(o); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), key) || !failure.Is(err, failure.InvalidRequest) {
			t.Errorf("%+v: %v does not say %q", o.URL, err, want)
		}
	}
	for _, o := range []Options{
		{Name: "a", URL: "http://api.example.com/v1"},               // without a key there is nothing to read
		{Name: "a", URL: "http://10.0.0.5:8000/v1", Key: key},       // a network of the user's own
		{Name: "a", URL: "http://models.internal/v1", Key: key},     // by its name, too
		{Name: "a", URL: "https://api.example.com", Key: key + " "}, // as it is copied
	} {
		if m, err := New(o); err != nil || strings.HasSuffix(m.Key, " ") {
			t.Errorf("%s: %v", o.URL, err)
		}
	}
}

// The proxy is the way to the internet, and does not know the user's own network.
func TestAProxyIsForPublicHosts(t *testing.T) {
	proxy, _ := url.Parse("http://proxy.example.com:3128")
	for at, want := range map[string]bool{"https://api.example.com": true, "http://localhost:11434/v1": false, "http://192.168.1.5/v1": false} {
		m, err := New(Options{Name: "a", URL: at, Proxy: proxy})
		if err != nil || (m.Proxy != nil) != want {
			t.Errorf("%s: through the proxy: %t, %v", at, !want, err)
		}
	}
}

func TestTryingAgain(t *testing.T) {
	good := claude(`{"price":20}`, "end_turn")
	broken := func(w http.ResponseWriter, _ *http.Request) { panic(http.ErrAbortHandler) }
	for name, test := range map[string]struct {
		answers []http.HandlerFunc
		asked   int
		took    time.Duration
		says    string // of the failure; empty when there is an answer
	}{
		"overloaded once":            {[]http.HandlerFunc{fails(529, "overloaded"), good}, 2, time.Second, ""},
		"twice":                      {[]http.HandlerFunc{fails(500, "oh"), broken, good}, 3, 5 * time.Second, ""},
		"always":                     {[]http.HandlerFunc{fails(529, "overloaded")}, 3, 5 * time.Second, "answered with status 529: overloaded"},
		"asked to wait":              {[]http.HandlerFunc{fails(429, "slow down", "Retry-After", "20"), good}, 2, 20 * time.Second, ""},
		"asked to wait for too long": {[]http.HandlerFunc{fails(429, "slow down", "Retry-After", "3600")}, 1, time.Second, "until 2026-12-01T09:00:00Z"},
		"a wrong key":                {[]http.HandlerFunc{fails(401, "invalid x-api-key "+key)}, 1, 0, "answered with status 401: invalid x-api-key …"},
		"no such model":              {[]http.HandlerFunc{fails(404, "model: a-model")}, 1, 0, "answered with status 404: model: a-model"},
		"no longer there":            {[]http.HandlerFunc{broken}, 3, 5 * time.Second, "network"},
		"something else":             {[]http.HandlerFunc{write(200, dict{"hello": "there"})}, 3, 5 * time.Second, "something else than a language model"},
		"too long an answer":         {[]http.HandlerFunc{claude(`{"pri`, "max_tokens")}, 1, 0, "longer than the 500 tokens"},
		"no room for the question":   {[]http.HandlerFunc{claude(``, "model_context_window_exceeded")}, 1, 0, "longer than the 500 tokens"},
		"declined":                   {[]http.HandlerFunc{claude(``, "refusal")}, 1, 0, "declined to answer"},
		"not of the form once":       {[]http.HandlerFunc{claude(``, "schema_enforcement_failed"), good}, 2, 0, ""},
		"never of the form":          {[]http.HandlerFunc{claude(`{"price":"twenty"}`, "end_turn")}, 2, 0, "at '/price': got string"},
		"no JSON":                    {[]http.HandlerFunc{claude(`I cannot say {really`, "end_turn")}, 2, 0, "holds no JSON object"},
		"elsewhere":                  {[]http.HandlerFunc{write(307, dict{}, "Location", "/elsewhere")}, 1, 0, "answered with status 307"},
		"words around it":            {[]http.HandlerFunc{claude("Here it is:\n```json\n{\"price\": 20}\n```", "end_turn")}, 1, 0, ""},
	} {
		s := serve(t, test.answers...)
		m, now := at(t, s, "/v1/messages")
		answer, _, err := m.ask(t.Context(), asking(t, price), time.Minute)
		if took := now.Now().Sub(start); len(s.asked()) != test.asked || took.Round(time.Second) != test.took && test.says == "" {
			t.Errorf("%s: asked %d times in %s, not %d in %s", name, len(s.asked()), took, test.asked, test.took)
		}
		switch {
		case test.says == "" && (err != nil || string(answer) != `{"price":20}`):
			t.Errorf("%s: %s, %v", name, answer, err)
		case test.says != "" && (!failure.Is(err, failure.Model) || !strings.Contains(err.Error(), test.says) || strings.Contains(err.Error(), key)):
			t.Errorf("%s: %v does not say %q", name, err, test.says)
		}
	}
}

// Not every server knows how to hold a model to a schema, and older ones call the limit
// otherwise. The schema stands in the question as well.
func TestAServerThatKnowsLess(t *testing.T) {
	for path, test := range map[string]struct {
		good  http.HandlerFunc
		gone  []string
		there string
	}{
		"/v1/messages": {claude(`{"price":20}`, "end_turn"), []string{"output_config"}, "max_tokens"},
		"/v1":          {gpt(`{"price":20}`, "stop"), []string{"response_format", "max_completion_tokens"}, "max_tokens"},
	} {
		s := serve(t, fails(400, "unknown parameter"), test.good)
		m, _ := at(t, s, path)
		if _, _, err := m.ask(t.Context(), asking(t, price), time.Minute); err != nil || len(s.asked()) != 2 {
			t.Fatalf("%s: %v after %d requests", path, err, len(s.asked()))
		}
		for _, name := range test.gone {
			if s.asked()[0].body[name] == nil || s.asked()[1].body[name] != nil {
				t.Errorf("%s: %s is not left out: %s", path, name, s.asked()[1].text)
			}
		}
		if s.asked()[1].body[test.there] == nil {
			t.Errorf("%s: %s is missing: %s", path, test.there, s.asked()[1].text)
		}
		s = serve(t, fails(400, "prompt is too long"))
		m, _ = at(t, s, path)
		if _, _, err := m.ask(t.Context(), asking(t, price), time.Minute); err == nil || !strings.HasSuffix(err.Error(), "status 400: prompt is too long") || len(s.asked()) != 2 {
			t.Errorf("%s: %v after %d requests", path, err, len(s.asked()))
		}
	}
}

func TestAModelThatIsSlow(t *testing.T) {
	stop := make(chan struct{})
	s := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	})
	defer close(stop)
	m, _ := at(t, s, "/v1")
	_, use, err := m.ask(t.Context(), asking(t, price), 50*time.Millisecond)
	if !failure.Is(err, failure.Model) || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("%v", err)
	}
	if sent := len(s.asked()[0].text); use != (Use{Input: sent / 3}) {
		t.Errorf("a question of %d bytes that may have been read counts as %+v", sent, use)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, _, err := m.ask(ctx, asking(t, price), time.Minute); err != context.Canceled {
		t.Errorf("one that is cancelled: %v", err)
	}
}

// Four are asked at a time, and one that waits for its turn has its time from then on.
func TestAFewAtATime(t *testing.T) {
	var mu sync.Mutex
	now, most := 0, 0
	full := make(chan struct{}) // closed once as many are asked as may be
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if now++; now == maxAtOnce && most < maxAtOnce {
			close(full)
		}
		most = max(most, now)
		mu.Unlock()
		select {
		case <-full:
		case <-time.After(20 * time.Second):
		}
		time.Sleep(20 * time.Millisecond) // for one too many
		mu.Lock()
		now--
		mu.Unlock()
		gpt(`{"price":20}`, "stop")(w, r)
	})
	m, _ := at(t, s, "/v1")
	var all sync.WaitGroup
	for range 12 {
		all.Go(func() {
			if _, _, err := m.ask(t.Context(), asking(t, price), time.Minute); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if most != maxAtOnce {
		t.Errorf("%d were asked at a time", most)
	}
}

// A meter counts in memory.
type meter map[string]int

func (m meter) Used(_ context.Context, day string) (int, error) { return m[day], nil }

func (m meter) Use(_ context.Context, day string, tokens int) (int, error) {
	m[day] += tokens
	return m[day], nil
}

func TestTheLimitOfADay(t *testing.T) {
	var log bytes.Buffer
	used := meter{}
	s := serve(t, claude(`{"price":20}`, "end_turn"))
	m, now := at(t, s, "/v1/messages", func(o *Options) {
		o.Daily, o.Meter, o.Log = 200, used, slog.New(slog.NewTextHandler(&log, nil))
	})
	for i, want := range []string{"", "", "model: the language model has used what it may in a day, 200 tokens"} {
		_, _, err := m.ask(t.Context(), asking(t, price), time.Minute)
		if want == "" && err != nil || want != "" && (err == nil || !strings.HasPrefix(err.Error(), want)) {
			t.Fatalf("question %d: %v", i+1, err)
		}
		if want != "" && !failure.Of(err).RetryAt.Equal(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("it may be asked again at %s", failure.Of(err).RetryAt)
		}
	}
	if len(s.asked()) != 2 || used["2026-12-01"] != 214 {
		t.Errorf("asked %d times with %v", len(s.asked()), used)
	}
	if strings.Count(log.String(), "\n") != 1 || !strings.Contains(log.String(), "level=WARN") || !strings.Contains(log.String(), "limit=200") {
		t.Errorf("the log says %q", log.String())
	}
	now.Advance(16 * time.Hour)
	if err := m.Ready(t.Context()); err != nil {
		t.Errorf("on the next day: %v", err)
	}
}

func TestTokensThatNobodyCounts(t *testing.T) {
	s := serve(t, write(200, dict{"choices": []any{dict{"message": dict{"content": `{"price":20}`}, "finish_reason": "stop"}}}))
	m, _ := at(t, s, "/v1")
	_, use, err := m.ask(t.Context(), asking(t, price), time.Minute)
	if want := (Use{len(s.asked()[0].text) / 3, 4}); err != nil || use != want {
		t.Errorf("%+v and not %+v, %v", use, want, err)
	}
}

func TestExplanations(t *testing.T) {
	for body, want := range map[string]string{
		`{"type":"error","error":{"type":"a","message":"no credit"}}`: ": no credit",
		`{"error":"model not found"}`:                                 ": model not found",
		`{"error":{"code":5}}`:                                        "",
		`<html>`:                                                      "",
		`{}`:                                                          "",
	} {
		if got := explained([]byte(body)); got != want {
			t.Errorf("%s says %q", body, got)
		}
	}
}
