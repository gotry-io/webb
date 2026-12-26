package model

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/gotry-io/webb/internal/chars"
)

// A dialect is an API that a model is asked with.
type dialect interface {
	header(key string) http.Header
	// request is a question as the API takes it. A plain one leaves out what only some
	// servers know.
	request(name string, q question, plain bool) any
	answer(body []byte) (reply, error)
}

// A reply is what a server answered.
type reply struct {
	text  string
	use   Use // zero when the server does not say
	ended end
}

// An end is why a model stopped.
type end int

const (
	whole end = iota // it had said what it had to say
	cut              // it had no more room
	refused
)

// spoken is where the API at an address is asked, and in which dialect.
func spoken(at *url.URL) (*url.URL, dialect) {
	path := strings.TrimSuffix(at.Path, "/")
	switch {
	case strings.HasSuffix(path, "/messages"):
		return at, messages{}
	case at.Hostname() == "api.anthropic.com":
		if path == "" {
			at = at.JoinPath("v1")
		}
		return at.JoinPath("messages"), messages{}
	case strings.HasSuffix(path, "/chat/completions"):
		return at, completions{}
	}
	return at.JoinPath("chat/completions"), completions{}
}

// messages is Anthropic's Messages API
// (https://platform.claude.com/docs/en/api/messages).
type messages struct{}

func (messages) header(key string) http.Header {
	h := http.Header{"Anthropic-Version": {"2026-10-21"}}
	if key != "" {
		h.Set("X-Api-Key", key)
	}
	return h
}

func (messages) request(name string, q question, plain bool) any {
	r := map[string]any{
		"model": name, "max_tokens": q.most, "system": q.system,
		"messages": []any{map[string]any{"role": "user", "content": q.text}},
	}
	if q.form != nil && !plain {
		r["output_config"] = map[string]any{"format": map[string]any{"type": "json_schema", "schema": q.form.closed}}
	}
	return r
}

func (messages) answer(body []byte) (reply, error) {
	var a struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			Input   int `json:"input_tokens"`
			Written int `json:"cache_creation_input_tokens"`
			Read    int `json:"cache_read_input_tokens"`
			Output  int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return reply{}, err
	}
	if a.Content == nil && a.StopReason == "" {
		return reply{}, errors.New("no message")
	}
	r := reply{use: Use{a.Usage.Input + a.Usage.Written + a.Usage.Read, a.Usage.Output}}
	for _, c := range a.Content {
		if c.Type == "text" {
			r.text = c.Text // the last one is the answer
		}
	}
	switch a.StopReason {
	case "max_tokens", "model_context_window_exceeded":
		r.ended = cut
	case "refusal":
		r.ended = refused
	case "schema_enforcement_failed":
		r.text = "" // what there is has not the form
	}
	return r, nil
}

// completions is the API of OpenAI's Chat Completions
// (https://developers.openai.com/api/reference/resources/chat), which most providers and
// local servers have too.
type completions struct{}

func (completions) header(key string) http.Header {
	h := http.Header{}
	if key != "" {
		h.Set("Authorization", "Bearer "+key)
	}
	return h
}

func (completions) request(name string, q question, plain bool) any {
	r := map[string]any{"model": name, "messages": []any{
		map[string]any{"role": "system", "content": q.system},
		map[string]any{"role": "user", "content": q.text},
	}}
	switch {
	case plain:
		r["max_tokens"] = q.most // the older name
		return r
	case q.form != nil:
		r["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "answer", "schema": q.form.closed, "strict": q.form.strict,
		}}
	default:
		r["response_format"] = map[string]any{"type": "json_object"}
	}
	r["max_completion_tokens"] = q.most
	return r
}

func (completions) answer(body []byte) (reply, error) {
	var a struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Input  int `json:"prompt_tokens"`
			Output int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return reply{}, err
	}
	if len(a.Choices) == 0 {
		return reply{}, errors.New("no choices")
	}
	c := a.Choices[0]
	r := reply{text: c.Message.Content, use: Use{a.Usage.Input, a.Usage.Output}}
	switch {
	case c.FinishReason == "length":
		r.ended = cut
	case c.FinishReason == "content_filter" || c.Message.Refusal != "":
		r.ended = refused
	}
	return r, nil
}

// explained is what a server says went wrong, as both APIs and most others write it,
// behind a colon.
func explained(body []byte) string {
	var a struct {
		Error jsontext.Value `json:"error"`
	}
	if json.Unmarshal(body, &a) != nil {
		return ""
	}
	var text string
	if json.Unmarshal(a.Error, &text) != nil {
		var in struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(a.Error, &in) != nil {
			return ""
		}
		text = in.Message
	}
	if text == "" {
		return ""
	}
	return ": " + text
}

// object is the JSON object in an answer, around which some models write a few words. Its
// texts hold only the characters a text may: a page can have a model repeat what it says.
func object(text string) (jsontext.Value, error) {
	from, to := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if from < 0 || to < from {
		return nil, errors.New("it holds no JSON object")
	}
	v := jsontext.Value(text[from : to+1])
	if !v.IsValid() {
		return nil, errors.New("it is not valid JSON")
	}
	var out bytes.Buffer
	d, e := jsontext.NewDecoder(bytes.NewReader(v)), jsontext.NewEncoder(&out)
	for {
		t, err := d.ReadToken()
		if errors.Is(err, io.EOF) {
			return bytes.TrimSpace(out.Bytes()), nil
		}
		if err == nil && t.Kind() == '"' {
			t = jsontext.String(chars.Clean(t.String()))
		}
		if err == nil {
			err = e.WriteToken(t)
		}
		if err != nil {
			return nil, err
		}
	}
}
