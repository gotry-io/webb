package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const modelKey = "sk-secret-of-the-user"

// languageModel is an API like OpenAI's that says how many questions it has answered, and
// returns its address and the environment that names it.
func languageModel(t *testing.T) (at string, environ []string) {
	t.Helper()
	var mu sync.Mutex
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+modelKey {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"error": {"message": "the key %s is not known"}}`, r.Header.Get("Authorization"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		asked++
		answer := fmt.Sprintf(`{"count": %d}`, asked)
		if strings.Contains(string(body), "a summary of the page") {
			answer = `{"summary": "It is about a page."}`
		}
		text, _ := json.Marshal(answer)
		fmt.Fprintf(w, `{"choices": [{"finish_reason": "stop", "message": {"content": %s}}], "usage": {"prompt_tokens": 100, "completion_tokens": 7}}`, text)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/v1", []string{"WEBB_MODEL=a-model", "WEBB_MODEL_URL=" + s.URL + "/v1", "WEBB_MODEL_KEY=" + modelKey}
}

func TestALanguageModel(t *testing.T) {
	at := origin(t)
	where, environ := languageModel(t)
	const used = "a-model read 100 tokens and wrote 7\n"
	for _, test := range []struct {
		args      []string
		environ   []string
		out, errs string // what they hold; "" is for nothing at all
		status    int
	}{
		{[]string{"scrape", at, "--ask", "How many?"}, environ, "{\"count\":1}\n", "webb: " + at + ": " + used, done},
		{[]string{"scrape", at, "--ask", `{"schema": {"type": "object", "properties": {"count": {"type": "integer"}}}}`}, environ, "{\"count\":2}\n", used, done},
		{[]string{"scrape", at, "--summary"}, environ, "It is about a page.\n", used, done},
		{[]string{"scrape", at, "--summary", "--formats", "links"}, environ, `"model":{"name":"a-model","summary":"It is about a page.","input_tokens":100,"output_tokens":7}`, used, done},
		{[]string{"crawl", at + "/docs/", "--ask", "How many?"}, environ, `"answer":{"count":5}`, "webb: " + used, done},
		{[]string{"scrape", at, "--model", "a-model", "--model-url", where, "--summary"}, environ[2:], "It is about a page.\n", used, done},
		{[]string{"scrape", at + "/docs/a"}, environ, "# /docs/a\n", "", done},

		{[]string{"scrape", at, "--ask", "How many?"}, append([]string{"WEBB_MODEL_KEY=sk-another"}, environ...), "", "model: the language model gave no answer: 127.0.0.1 answered with status 401", failed},
		{[]string{"scrape", at, "--ask", "How many?"}, nil, "", "WEBB_MODEL_URL", mistaken},
		{[]string{"crawl", at, "--summary"}, nil, "", "WEBB_MODEL_URL", mistaken},
		{[]string{"scrape", at, "--summary"}, environ[:1], "", "WEBB_MODEL_URL", mistaken},
		{[]string{"scrape", at, "--summary", "--model-input", "10"}, environ, "", "--model-input takes a number from 1000", mistaken},
		{[]string{"scrape", at, "--ask", `{"prompt": "How many?"`}, environ, "", "--ask takes a question in words, or JSON", mistaken},
		{[]string{"scrape", at, "--ask", `{"question": "How many?"}`}, environ, "", `"ask.question"`, mistaken},
	} {
		var out, errs bytes.Buffer
		status := run(t.Context(), test.args, &out, &errs, test.environ)
		if status != test.status || !strings.Contains(out.String(), test.out) || !strings.Contains(errs.String(), test.errs) || test.out == "" && out.Len() > 0 || test.errs == "" && errs.Len() > 0 {
			t.Errorf("%v: %q, %q, %d; want %q, %q", test.args, out.String(), errs.String(), status, test.out, test.errs)
		}
		if said := out.String() + errs.String(); strings.Contains(said, "sk-") {
			t.Errorf("%v shows the key: %q", test.args, said)
		}
	}
}

func TestServeWithALanguageModel(t *testing.T) {
	page := origin(t)
	_, environ := languageModel(t)
	at, log, stop := servingWith(t, append(environ, "WEBB_TOKEN="), "--allow-private", "--model-daily-tokens", "200")
	ask := func() (int, string) {
		resp, err := http.Post(at+"/v1/scrape", "application/json", strings.NewReader(`{"url": "`+page+`", "ask": "How many?"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	for i := range 2 {
		if status, body := ask(); status != http.StatusOK || !strings.Contains(body, fmt.Sprintf(`"answer":{"count":%d}`, i+1)) {
			t.Fatalf("%d %s", status, body)
		}
	}
	if status, body := ask(); status != http.StatusUnprocessableEntity || !strings.Contains(body, `"code":"model"`) || !strings.Contains(body, "200 tokens") || !strings.Contains(body, `"retry_at":`) {
		t.Errorf("when it has used what it may in a day: %d %s", status, body)
	}
	if status := stop(); status != done || !strings.Contains(log.String(), "model=a-model at=127.0.0.1") || !strings.Contains(log.String(), "tokens=214 limit=200") || strings.Contains(log.String(), "sk-") {
		t.Errorf("%d, %s", status, log)
	}
}
