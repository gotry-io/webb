package wire

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

type page struct {
	Formats []string          `json:"formats"`
	Timeout time.Duration     `json:"timeout"`
	Mobile  bool              `json:"mobile"`
	Headers map[string]string `json:"headers"`
}

type request struct {
	URL   string `json:"url"`
	Limit int    `json:"limit"`
	Page  page   `json:"page"`
}

func defaults() request {
	return request{Limit: 7, Page: page{Formats: []string{"markdown"}, Timeout: time.Minute}}
}

func TestRead(t *testing.T) {
	r := defaults()
	if err := Read([]byte(`{"url": "a", "page": {"timeout": "1h30m", "headers": {"X-A": "1"}}}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.URL != "a" || r.Limit != 7 || r.Page.Timeout != 90*time.Minute || len(r.Page.Formats) != 1 || r.Page.Headers["X-A"] != "1" {
		t.Errorf("%+v", r)
	}
}

func TestNullIsLeftOut(t *testing.T) {
	r := defaults()
	if err := Read([]byte(`{"url": null, "limit": null, "page": {"formats": null, "timeout": null, "mobile": null, "headers": null}}`), &r); err != nil {
		t.Fatal(err)
	}
	if want := defaults(); !reflect.DeepEqual(r, want) {
		t.Errorf("%+v, want the defaults, %+v", r, want)
	}
	if err := Read([]byte(`{"page": null}`), &r); err != nil || len(r.Page.Formats) != 1 {
		t.Errorf("%+v, %v", r, err)
	}
	// One of a type with forms of its own, and a JSON value that is kept as it is written.
	var own struct {
		Colour *colour        `json:"colour"`
		Kept   jsontext.Value `json:"kept"`
	}
	if err := Read([]byte(`{"colour": null, "kept": {"default": null}}`), &own); err != nil || own.Colour != nil || string(own.Kept) != `{"default": null}` {
		t.Errorf("%+v, %v", own, err)
	}
}

func TestWhatIsWrongIsNamed(t *testing.T) {
	for text, want := range map[string]string{
		`{"limt": 1}`:                           `webb has no option "limt"`,
		`{"Limit": 1}`:                          `webb has no option "Limit"`,
		`{"page": {"actions": []}}`:             `webb has no option "page.actions"`,
		`{"limit": "7"}`:                        "limit: this option takes a whole number",
		`{"limit": 1.5}`:                        "limit: this option takes a whole number",
		`{"page": {"mobile": 1}}`:               "page.mobile: this option takes true or false",
		`{"page": {"timeout": 30}}`:             `page.timeout: this option takes a duration such as "30s"`,
		`{"page": {"timeout": "30"}}`:           `page.timeout: this option takes a duration such as "30s"`,
		`{"page": {"formats": "html"}}`:         "page.formats: this option takes a list",
		`{"page": {"formats": ["html", 1]}}`:    "page.formats.1: this option takes a text",
		`{"page": []}`:                          "page: this option takes an object",
		`{"page": {"headers": {"X-A": ["b"]}}}`: "page.headers.X-A: this option takes a text",
		`{"page": {"headers": {"X-A": "secret}`: "not valid JSON",
		`[]`:                                    "the request is not a JSON object",
		`null`:                                  "the request is not a JSON object",
		`{"limt": null}`:                        `webb has no option "limt"`,
		``:                                      "not valid JSON",
		`{"url": "a", "url": "b"}`:              `"url"`,
		`{"url": "a"} {}`:                       "not valid JSON",
	} {
		r := defaults()
		err := Read([]byte(text), &r)
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v, want invalid_request that says %s", text, err, want)
		}
	}
}

func TestWhatWasMeant(t *testing.T) {
	type rule struct {
		Selector string `json:"selector"`
	}
	type crawl struct {
		request
		Depth  int             `json:"max_depth"`
		Rules  map[string]rule `json:"rules"`
		Hidden string          `json:"-"`
	}
	for text, want := range map[string]string{
		`{"limt": 1}`:                         `; did you mean "limit"?`,
		`{"maxDepth": 1}`:                     `; did you mean "max_depth"?`,
		`{"depth": 1}`:                        `; did you mean "max_depth"?`,
		`{"formats": ["html"]}`:               `; did you mean "page.formats"?`,
		`{"format": "html"}`:                  `; did you mean "page.formats"?`,
		`{"page": {"limit": 1}}`:              `; did you mean "limit"?`,
		`{"page": {"header": {}}}`:            `; did you mean "page.headers"?`,
		`{"rules": {"a": {"selectr": "h1"}}}`: `; did you mean "rules.a.selector"?`,
		`{"colour": "red"}`:                   `webb has no option "colour"`,
		`{"Hidden": "red"}`:                   `webb has no option "Hidden"`,
		`{"rules": {"a": {"colour": "red"}}}`: `webb has no option "rules.a.colour"`,
	} {
		if err := Read([]byte(text), &crawl{}); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v, want what ends with %s", text, err, want)
		}
	}
}

func TestWhatIsWrittenIsRead(t *testing.T) {
	in := defaults()
	in.Page.Timeout = 1500 * time.Millisecond
	text, err := Write(in)
	if err != nil {
		t.Fatal(err)
	}
	var out request
	if err := Read(text, &out); err != nil || out.Page.Timeout != in.Page.Timeout || out.Limit != in.Limit {
		t.Errorf("%s: %+v, %v", text, out, err)
	}
}

func TestDifferences(t *testing.T) {
	r := defaults()
	r.Page.Mobile, r.Page.Headers = true, map[string]string{"X-A": "1"}
	got, err := Differences(r.Page, defaults().Page)
	if text, _ := Write(got); err != nil || string(text) != `{"headers":{"X-A":"1"},"mobile":true}` {
		t.Errorf("%s, %v", text, err)
	}
}

func TestTheSameIsWrittenTheSame(t *testing.T) {
	in := page{Headers: map[string]string{}}
	for i := range 20 {
		in.Headers[strings.Repeat("a", i+1)] = "1"
	}
	first, err := Write(in)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if text, _ := Write(in); string(text) != string(first) {
			t.Fatalf("%s, and then %s", first, text)
		}
	}
}

// colour is a type with forms of its own.
type colour struct{}

func (c *colour) UnmarshalJSON([]byte) error { return errors.New("neither") }
func (colour) Takes() string                 { return "a name or three numbers" }

func TestATypeSaysWhatItTakes(t *testing.T) {
	var r struct {
		Colour *colour `json:"colour"`
	}
	const want = "colour: this option takes a name or three numbers"
	if err := Read([]byte(`{"colour": 1}`), &r); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0s", 500 * time.Millisecond: "500ms", 30 * time.Second: "30s", 5 * time.Minute: "5m", time.Hour: "1h", 90 * time.Minute: "1h30m", 10 * time.Minute: "10m", 70 * time.Second: "1m10s"} {
		if got := Duration(d); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

// Whatever a request holds, reading it comes to an end.
func FuzzRead(f *testing.F) {
	for _, text := range []string{"null", "[]", `{"limt": 1}`, `{"page": {"formats": null}}`, `{"url": "https://example.com", "limit": 10, "page": {"timeout": "30s", "mobile": true}}`} {
		f.Add([]byte(text))
	}
	f.Fuzz(func(_ *testing.T, text []byte) {
		into := defaults()
		Read(text, &into)
	})
}
