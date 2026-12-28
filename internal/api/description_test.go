package api

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// What of OpenAPI the description of the API uses. It is read strictly, so that a keyword
// that is misspelled is a mistake.
type (
	description struct {
		Version string `json:"openapi"`
		Info    struct {
			Title       string         `json:"title"`
			Version     string         `json:"version"`
			Summary     string         `json:"summary"`
			Description string         `json:"description"`
			License     jsontext.Value `json:"license"`
		} `json:"info"`
		More     jsontext.Value                   `json:"externalDocs"`
		Servers  []named                          `json:"servers"`
		Security []map[string][]string            `json:"security"`
		Tags     []named                          `json:"tags"`
		Paths    map[string]map[string]*operation `json:"paths"`
		Parts    struct {
			Schemes    jsontext.Value        `json:"securitySchemes"`
			Parameters map[string]*parameter `json:"parameters"`
			Headers    map[string]*parameter `json:"headers"`
			Examples   map[string]*example   `json:"examples"`
			Responses  map[string]*response  `json:"responses"`
			Schemas    map[string]*schema    `json:"schemas"`
		} `json:"components"`

		operations map[string]*operation // by their patterns, as in "GET /v1/crawls/{id}"
		used       map[string]bool       // the parts that something refers to
	}
	named struct {
		Name        string `json:"name"`
		URL         string `json:"url"`
		Description string `json:"description"`
	}
	operation struct {
		ID          string                `json:"operationId"`
		Tags        []string              `json:"tags"`
		Summary     string                `json:"summary"`
		Description string                `json:"description"`
		Security    []map[string][]string `json:"security"`
		Parameters  []*parameter          `json:"parameters"`
		Request     *struct {
			Required bool              `json:"required"`
			Content  map[string]*media `json:"content"`
		} `json:"requestBody"`
		Responses map[string]*response `json:"responses"`
	}
	parameter struct {
		Ref         string         `json:"$ref"`
		Name        string         `json:"name"`
		In          string         `json:"in"`
		Description string         `json:"description"`
		Required    bool           `json:"required"`
		Schema      *schema        `json:"schema"`
		Example     jsontext.Value `json:"example"`
	}
	response struct {
		Ref         string                `json:"$ref"`
		Description string                `json:"description"`
		Headers     map[string]*parameter `json:"headers"`
		Content     map[string]*media     `json:"content"`
	}
	media struct {
		Schema   *schema             `json:"schema"`
		Examples map[string]*example `json:"examples"`

		check func(value []byte) error
	}
	example struct {
		Ref     string         `json:"$ref"`
		Summary string         `json:"summary"`
		Value   jsontext.Value `json:"value"`
	}
	schema struct {
		Ref           string             `json:"$ref,omitzero"`
		Type          string             `json:"type,omitzero"`
		Description   string             `json:"description,omitzero"`
		Properties    map[string]*schema `json:"properties,omitzero"`
		Required      []string           `json:"required,omitzero"`
		Additional    *schema            `json:"additionalProperties,omitzero"`
		Unevaluated   *bool              `json:"unevaluatedProperties,omitzero"`
		MinProperties *int               `json:"minProperties,omitzero"`
		MaxProperties *int               `json:"maxProperties,omitzero"`
		Items         *schema            `json:"items,omitzero"`
		MinItems      *int               `json:"minItems,omitzero"`
		MaxItems      *int               `json:"maxItems,omitzero"`
		UniqueItems   bool               `json:"uniqueItems,omitzero"`
		AllOf         []*schema          `json:"allOf,omitzero"`
		OneOf         []*schema          `json:"oneOf,omitzero"`
		Enum          []string           `json:"enum,omitzero"`
		Const         *string            `json:"const,omitzero"`
		Minimum       *int               `json:"minimum,omitzero"`
		Maximum       *int               `json:"maximum,omitzero"`
		MaxLength     *int               `json:"maxLength,omitzero"`
		Pattern       string             `json:"pattern,omitzero"`
		Format        string             `json:"format,omitzero"`
		Default       jsontext.Value     `json:"default,omitzero"`
		Examples      []jsontext.Value   `json:"examples,omitzero"`
	}
)

const inJSON = "application/json"

// described is the description that a server gives, with all it refers to in its place.
func described(t *testing.T) *description {
	t.Helper()
	d, err := readDescription()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var readDescription = sync.OnceValues(func() (d *description, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("openapi.json: %v", p)
		}
	}()
	d = &description{operations: map[string]*operation{}, used: map[string]bool{}}
	if err := json.Unmarshal(openAPI, d, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	for path, methods := range d.Paths {
		for method, op := range methods {
			d.operations[strings.ToUpper(method)+" "+path] = op
			for i, p := range op.Parameters {
				op.Parameters[i] = d.parameter(p)
			}
			if op.Request != nil {
				d.media(op.Request.Content)
			}
			for status, r := range op.Responses {
				op.Responses[status] = d.response(r)
			}
		}
	}
	return d, nil
})

// part finds what a reference names.
func part[T any](d *description, ref, kind string, parts map[string]*T) *T {
	name, ok := strings.CutPrefix(ref, "#/components/"+kind+"/")
	if !ok || parts[name] == nil {
		panic("there is no " + ref)
	}
	d.used[ref] = true
	return parts[name]
}

func (d *description) parameter(p *parameter) *parameter {
	if p.Ref != "" {
		return d.parameter(part(d, p.Ref, "parameters", d.Parts.Parameters))
	}
	return p
}

func (d *description) response(r *response) *response {
	if r.Ref != "" {
		return d.response(part(d, r.Ref, "responses", d.Parts.Responses))
	}
	for name, h := range r.Headers {
		if h.Ref != "" {
			r.Headers[name] = part(d, h.Ref, "headers", d.Parts.Headers)
		}
	}
	d.media(r.Content)
	return r
}

func (d *description) media(content map[string]*media) {
	for _, m := range content {
		if m.check != nil {
			continue // it is a response that others refer to as well
		}
		for name, e := range m.Examples {
			if e.Ref != "" {
				m.Examples[name] = part(d, e.Ref, "examples", d.Parts.Examples)
			}
		}
		m.Schema = d.whole(m.Schema)
		m.check = compiled(m.Schema)
	}
}

// whole is a schema with what it refers to in its place, and with what it is all of in
// one piece. An object whose members it names has no others, so that what the server
// answers and the description does not know is found.
func (d *description) whole(s *schema) *schema {
	if s == nil {
		return nil
	}
	out := *s
	if s.Ref != "" {
		out = *d.whole(part(d, s.Ref, "schemas", d.Parts.Schemas))
		out.Description = cmp.Or(s.Description, out.Description)
		return &out
	}
	out.Properties = nil
	add := func(name string, p *schema) {
		if out.Properties == nil {
			out.Properties = map[string]*schema{}
		}
		if out.Properties[name] != nil {
			panic("a schema has " + name + " twice")
		}
		out.Properties[name] = p
	}
	for name, p := range s.Properties {
		add(name, d.whole(p))
	}
	for _, p := range s.AllOf {
		p = d.whole(p)
		out.Type = p.Type
		out.Required = append(slices.Clone(out.Required), p.Required...)
		for name, p := range p.Properties {
			add(name, p)
		}
	}
	out.AllOf, out.OneOf = nil, nil
	for _, p := range s.OneOf {
		out.OneOf = append(out.OneOf, d.whole(p))
	}
	out.Items, out.Additional = d.whole(s.Items), d.whole(s.Additional)
	if out.Properties != nil {
		out.Unevaluated = new(false)
	}
	return &out
}

// compiled returns what checks a value against a whole schema.
func compiled(s *schema) func(value []byte) error {
	text, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	read, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("webb:description", read); err != nil {
		panic(err)
	}
	valid, err := c.Compile("webb:description")
	if err != nil {
		panic(err)
	}
	return func(value []byte) error {
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(value))
		if err != nil {
			return err
		}
		if err := valid.Validate(v); err != nil {
			return errors.New(strings.ReplaceAll(err.Error(), "false schema", "it is not described"))
		}
		return nil
	}
}

// codes are those of the errors a response is described with: it has an example of each.
func (r *response) codes() []string {
	var codes []string
	if m := r.Content[inJSON]; m != nil {
		for _, e := range m.Examples {
			var body object
			if json.Unmarshal(e.Value, &body) == nil && why(body) != nil {
				codes = append(codes, why(body)["code"].(string))
			}
		}
	}
	return codes
}

// watch has every request that a server is sent in a test, and every answer it gives,
// checked against the description.
func watch(t *testing.T, server http.Handler) http.Handler {
	t.Helper()
	seen := func(check func(r *http.Request, sent []byte, got *httptest.ResponseRecorder) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			sent, err := io.ReadAll(r.Body)
			if err != nil {
				return // the client is gone
			}
			r.Body = io.NopCloser(bytes.NewReader(sent))
			got := httptest.NewRecorder()
			server.ServeHTTP(got, r)
			if r.Context().Err() != nil {
				return // nobody waits for the answer
			}
			if err := check(r, sent, got); err != nil {
				t.Errorf("%s %s answers %d, which is not as described: %v", r.Method, r.URL, got.Code, err)
			}
			maps.Copy(w.Header(), got.Header())
			w.WriteHeader(got.Code)
			w.Write(got.Body.Bytes())
		}
	}
	d := described(t)
	mux := http.NewServeMux()
	for pattern, op := range d.operations {
		mux.Handle(pattern, seen(op.fits))
	}
	mux.Handle("/", seen(func(_ *http.Request, _ []byte, got *httptest.ResponseRecorder) error {
		if got.Code < 400 {
			return errors.New("there is no such operation")
		}
		return d.Parts.Responses["Internal"].Content[inJSON].check(got.Body.Bytes())
	}))
	return mux
}

// fits checks an answer to an operation, and the request when it was taken.
func (op *operation) fits(r *http.Request, sent []byte, got *httptest.ResponseRecorder) error {
	as := op.Responses[strconv.Itoa(got.Code)]
	if as == nil {
		return fmt.Errorf("it does not say when: %.200s", got.Body)
	}
	if got.Code < 300 {
		for name := range r.URL.Query() {
			if !slices.ContainsFunc(op.Parameters, func(p *parameter) bool { return p.In == "query" && p.Name == name }) {
				return fmt.Errorf("the request was taken, and there is no parameter %s", name)
			}
		}
		if op.Request != nil {
			if err := op.Request.Content[inJSON].check(sent); err != nil {
				return fmt.Errorf("the request was taken: %w", err)
			}
		}
	}
	for name := range as.Headers {
		if got.Header().Get(name) == "" {
			return fmt.Errorf("it has no header %s", name)
		}
	}
	if as.Content == nil {
		if got.Body.Len() > 0 {
			return fmt.Errorf("it has a body: %.200s", got.Body)
		}
		return nil
	}
	kind, _, _ := mime.ParseMediaType(got.Header().Get("Content-Type"))
	if as.Content["*/*"] != nil {
		return nil
	}
	if as.Content[kind] == nil {
		return fmt.Errorf("it is of type %s", kind)
	}
	if kind != inJSON {
		return nil
	}
	if err := as.Content[kind].check(got.Body.Bytes()); err != nil {
		return err
	}
	if got.Code >= 400 {
		var body object
		if err := json.Unmarshal(got.Body.Bytes(), &body); err != nil {
			return err
		}
		if code, _ := why(body)["code"].(string); !slices.Contains(as.codes(), code) {
			return fmt.Errorf("the code %s has no example", code)
		}
	}
	return nil
}

var inPath = regexp.MustCompile(`\{(\w+)\}`)

func TestTheDescriptionHoldsTogether(t *testing.T) {
	d := described(t)
	ids, tags := map[string]bool{}, map[string]bool{}
	for _, tag := range d.Tags {
		tags[tag.Name] = true
	}
	for pattern, op := range d.operations {
		if op.ID == "" || ids[op.ID] || op.Summary == "" || len(op.Tags) != 1 || !tags[op.Tags[0]] {
			t.Errorf("%s: an operation has an operationId of its own, a summary and one of the tags", pattern)
		}
		ids[op.ID] = true
		var named []string
		for _, p := range op.Parameters {
			if p.Description == "" || p.Schema == nil || p.Required != (p.In == "path") {
				t.Errorf("%s: the parameter %s has a description and a schema, and is required in a path only", pattern, p.Name)
			}
			if p.In == "path" {
				named = append(named, p.Name)
			}
			if p.Example != nil || p.Required {
				if err := compiled(d.whole(p.Schema))(p.Example); err != nil {
					t.Errorf("%s: the example of %s: %v", pattern, p.Name, err)
				}
			}
		}
		var has []string
		for _, m := range inPath.FindAllStringSubmatch(pattern, -1) {
			has = append(has, m[1])
		}
		if !slices.Equal(named, has) {
			t.Errorf("%s: the parameters of its path are %v", pattern, named)
		}
		content := map[string]*media{}
		if op.Request != nil {
			content["the request"] = op.Request.Content[inJSON]
		}
		for status, r := range op.Responses {
			if r.Description == "" {
				t.Errorf("%s: %s has no description", pattern, status)
			}
			if m := r.Content[inJSON]; m != nil {
				content[status] = m
			}
		}
		for at, m := range content {
			if m == nil || len(m.Examples) == 0 {
				t.Errorf("%s: %s has no example", pattern, at)
				continue
			}
			for name, e := range m.Examples {
				if err := m.check(e.Value); err != nil {
					t.Errorf("%s: %s: the example %s: %v", pattern, at, name, err)
				}
			}
		}
	}
	for kind, parts := range map[string][]string{
		"parameters": slices.Collect(maps.Keys(d.Parts.Parameters)), "headers": slices.Collect(maps.Keys(d.Parts.Headers)), "examples": slices.Collect(maps.Keys(d.Parts.Examples)),
		"responses": slices.Collect(maps.Keys(d.Parts.Responses)), "schemas": slices.Collect(maps.Keys(d.Parts.Schemas)),
	} {
		for _, name := range parts {
			if !d.used["#/components/"+kind+"/"+name] {
				t.Errorf("nothing refers to components/%s/%s", kind, name)
			}
		}
	}
}

// TestTheExamplesWork sends the requests of the description to a server, with a site of
// the test's own for example.com. watch checks what comes back.
func TestTheExamplesWork(t *testing.T) {
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(chat.Close)
	d, s := described(t), serverWith(t, "", []string{"WEBB_NOTIFY_PHONE=" + strings.Replace(chat.URL, "http://", "ntfy+http://", 1) + "/topic"})
	pages := newPage(t, `<b class="plans">one</b> <div class="post"><h2>Hello</h2> <a href="/hello">Read</a> <time datetime="2026-12-01">today</time></div>
		<script type="application/ld+json">{"@type": "Product", "name": "Desk lamp Arc", "offers": {"price": "64.00", "priceCurrency": "EUR", "availability": "https://schema.org/InStock"}}</script>`)
	here := strings.NewReplacer("https://example.com", pages.URL, "https://docs.example.com", pages.URL)
	done := map[string]bool{}
	do := func(pattern string, names ...string) (last object) {
		t.Helper()
		op := d.operations[pattern]
		if op == nil {
			t.Fatalf("there is no %s", pattern)
		}
		done[pattern] = true
		bodies := []string{""}
		if op.Request != nil {
			bodies = nil
			examples := op.Request.Content[inJSON].Examples
			for _, name := range slices.Sorted(maps.Keys(examples)) {
				bodies = append(bodies, here.Replace(string(examples[name].Value)))
			}
		}
		method, path, _ := strings.Cut(pattern, " ")
		for _, name := range names {
			path = strings.Replace(path, inPath.FindString(path), url.PathEscape(name), 1)
		}
		for _, body := range bodies {
			r, err := http.NewRequestWithContext(t.Context(), method, s.URL+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			text, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode >= 300 {
				t.Fatalf("%s with %s: %v, %d %s", pattern, body, err, resp.StatusCode, text)
			}
			last = nil
			json.Unmarshal(text, &last) // not all answers are JSON
		}
		return last
	}
	do("GET /health")
	do("GET /v1/openapi.json")
	do("POST /v1/scrape")
	do("POST /v1/map")
	const name = "pricing"
	do("POST /v1/monitors/{name}/try", name)
	do("PUT /v1/monitors/{name}", name)
	until(t, s.URL+"/v1/monitors/"+name, func(m object) bool { return m["checked_at"] != nil && m["state"] == "active" })
	do("GET /v1/monitors")
	for _, op := range []string{"GET /v1/monitors/{name}", "GET /v1/monitors/{name}/pages", "GET /v1/monitors/{name}/checks", "POST /v1/monitors/{name}/check", "POST /v1/monitors/{name}/pause", "POST /v1/monitors/{name}/resume"} {
		do(op, name)
	}
	changes := list(do("GET /v1/changes"), "changes")
	if len(changes) == 0 {
		t.Fatal("there are no changes")
	}
	id := changes[0].(object)["id"].(string)
	do("GET /v1/changes.atom")
	do("GET /v1/changes/{id}", id)
	do("GET /v1/changes/{id}/original", id)
	ask(t, "PUT", s.URL+"/v1/monitors/looks", here.Replace(`{"urls": ["https://example.com/"], "page": {"formats": ["screenshot"]}, "schedule": "every 720h"}`))
	looks := until(t, s.URL+"/v1/changes?monitor=looks", func(b object) bool { return len(list(b, "changes")) > 0 })
	do("GET /v1/changes/{id}/screenshots/{which}", list(looks, "changes")[0].(object)["id"].(string), "after")
	do("DELETE /v1/monitors/{name}", name)
	do("PUT /v1/sessions/{name}", "work")
	do("GET /v1/sessions")
	do("GET /v1/sessions/{name}", "work")
	do("DELETE /v1/sessions/{name}", "work")
	do("GET /v1/destinations", "")
	do("POST /v1/destinations/{name}/test", "phone")

	// These come last: the delay of a crawl is kept for its site.
	do("POST /v1/crawls")
	for _, c := range list(do("GET /v1/crawls"), "crawls") {
		// The list has two pages and a delay between them.
		if id := c.(object)["id"].(string); c.(object)["url"] == nil {
			do("GET /v1/crawls/{id}", id)
			do("GET /v1/crawls/{id}/pages", id)
			do("POST /v1/crawls/{id}/cancel", id)
		}
	}
	for pattern := range d.operations {
		if !done[pattern] {
			t.Errorf("%s was not tried", pattern)
		}
		if method, path, _ := strings.Cut(pattern, " "); path != "/health" {
			if status, _ := ask(t, method, s.URL+inPath.ReplaceAllString(path, "a")+"?colour=1", ""); status != http.StatusBadRequest {
				t.Errorf("%s takes a parameter that it does not have: %d", pattern, status)
			}
		}
	}
}
