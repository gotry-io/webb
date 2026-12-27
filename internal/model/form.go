package model

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/gotry-io/webb/internal/failure"
	patterns "github.com/gotry-io/webb/internal/pattern"
)

// The limits of what is asked.
const (
	maxPrompt = 4_000 // characters
	maxSchema = 32 << 10
)

// An Ask is a question about a page. In JSON it is an object, or a text: its prompt.
type Ask struct {
	Prompt string         `json:"prompt,omitzero"`
	Schema jsontext.Value `json:"schema,omitzero"` // of the answer, nil for any object

	form *form
}

var errKind = errors.New("neither of the forms it has")

// UnmarshalJSONFrom reads a question in either form.
func (a *Ask) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	type object Ask
	switch d.PeekKind() {
	case '"':
		return json.UnmarshalDecode(d, &a.Prompt)
	case '{':
		return json.UnmarshalDecode(d, (*object)(a))
	}
	return errKind
}

// Takes says in which forms a question is written.
func (Ask) Takes() string { return "a question in words or an object" }

// Compile checks a question whole and readies it for use.
func (a *Ask) Compile() error {
	invalid := func(format string, args ...any) error {
		return failure.New(failure.InvalidRequest, "ask: "+format, args...)
	}
	switch {
	case strings.TrimSpace(a.Prompt) == "" && a.Schema == nil:
		return invalid("say in words what you want to know, or give the schema of the answer")
	case utf8.RuneCountInString(a.Prompt) > maxPrompt:
		return invalid("the prompt has at most %d characters", maxPrompt)
	case len(a.Schema) > maxSchema:
		return invalid("the schema has at most %d KB", maxSchema>>10)
	case a.Schema == nil:
		return nil
	}
	f, err := newForm(a.Schema)
	if err != nil {
		return invalid("schema: %s", failure.Said(err.Error()))
	}
	a.form = f
	return nil
}

// A form is what an answer has to look like: a JSON schema.
type form struct {
	text   jsontext.Value // as it was written
	closed jsontext.Value // as providers hold a model to it
	strict bool           // no part of it is optional, which some ask for
	schema *jsonschema.Schema

	patterns map[string]*pattern // each is asked for twice
	room     int                 // for those still to come, in steps

	mu   sync.Mutex // for a check
	left int        // of the steps that one may take
}

// maxPlaces are the steps of all patterns of a schema together.
const maxPlaces = 100_000

// steps are those that checking an answer may take. Some lines of a schema can ask for more
// than anybody has time for: each part of it applies the next one twice. An answer of
// 10,000 values takes some 100,000.
const steps = 1_000_000

var errSteps = errors.New("checking it against the schema takes too long")

// nowhere is asked for the schemas that another refers to. Checking an answer reads
// nothing.
type nowhere struct{}

func (nowhere) Load(string) (any, error) {
	return nil, errors.New("webb does not read schemas from elsewhere; put it under $defs")
}

func newForm(text jsontext.Value) (*form, error) {
	const at = "schema:///" // for a file, errors would name the directory webb runs in
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		return nil, err
	}
	if root, ok := v.(map[string]any); !ok || root["type"] != "object" {
		return nil, errors.New(`the answer is an object, so its type is "object"`)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(nowhere{})
	f := &form{text: text, strict: true, patterns: map[string]*pattern{}, room: maxPlaces}
	c.RegisterVocabulary(&jsonschema.Vocabulary{URL: "steps", Compile: f.count})
	c.AssertVocabs()
	c.UseRegexpEngine(f.pattern)
	if err := c.AddResource(at, v); err != nil {
		return nil, err
	}
	if f.schema, err = c.Compile(at); err != nil {
		return nil, errors.New(brief(err))
	}
	var out bytes.Buffer
	if err := f.close(jsontext.NewDecoder(bytes.NewReader(text)), jsontext.NewEncoder(&out)); err != nil {
		return nil, err
	}
	f.closed = bytes.TrimSpace(out.Bytes())
	return f, nil
}

// must is a form of webb's own.
func must(text string) *form {
	f, err := newForm(jsontext.Value(text))
	if err != nil {
		panic(err)
	}
	return f
}

// count is asked for each part of a schema, and has it count what it is used for: a format
// is looked at before anything that leads to another part.
func (f *form) count(ctx *jsonschema.CompilerContext, keywords map[string]any) (jsonschema.SchemaExt, error) {
	parts := 1
	for _, k := range keywords {
		parts += size(k)
	}
	ctx.Enqueue(nil).Format = &jsonschema.Format{Validate: func(v any) error {
		f.take(parts * (1 + size(v)))
		return nil
	}}
	return nil, nil
}

func (f *form) take(steps int) {
	if f.left -= steps; f.left < 0 {
		panic(errSteps)
	}
}

// A pattern is a regular expression that takes steps: at each letter of a text it can be at
// every place of its own, of which `(a?){1000}` has thousands.
type pattern struct {
	*regexp.Regexp
	form   *form
	places int
}

func (f *form) pattern(text string) (jsonschema.Regexp, error) {
	if p := f.patterns[text]; p != nil {
		return p, nil
	}
	before := f.room
	compiled, err := patterns.Compile(text, &f.room)
	if err != nil {
		return nil, err
	}
	f.patterns[text] = &pattern{compiled, f, before - f.room}
	return f.patterns[text], nil
}

func (p *pattern) MatchString(text string) bool {
	p.form.take(len(text) * p.places / 100)
	return p.Regexp.MatchString(text)
}

func size(v any) int {
	switch v := v.(type) {
	case []any:
		return len(v)
	case map[string]any:
		return len(v)
	}
	return 0
}

// check says what of an answer is not as the form has it.
func (f *form) check(answer jsontext.Value) (err error) {
	if err := counted(answer); err != nil {
		return err
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(answer))
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left = steps
	defer func() {
		if p := recover(); p == errSteps {
			err = errSteps
		} else if p != nil {
			panic(p)
		}
	}()
	if err := f.schema.Validate(v); err != nil {
		return errors.New(brief(err))
	}
	return nil
}

// counted says that an answer holds no number beyond those that programs count with. The
// library writes them out, with each of their zeros, or fails on them.
func counted(answer jsontext.Value) error {
	for d := jsontext.NewDecoder(bytes.NewReader(answer)); ; {
		t, err := d.ReadToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if t.Kind() != '0' {
			continue
		}
		digits, _, _ := strings.Cut(strings.ToLower(t.String()), "e")
		if n, err := strconv.ParseFloat(t.String(), 64); err != nil || n == 0 && strings.Trim(digits, "-0.") != "" {
			return fmt.Errorf("%s is no number a program can count with", t)
		}
	}
}

// brief is the first of what is wrong, in one line. The library's own errors are a tree
// below a line that names the schema.
func brief(err error) string {
	// Of an answer there can be as many as it was checked in steps, which nobody reads.
	if e, ok := errors.AsType[*jsonschema.ValidationError](err); ok {
		for len(e.Causes) > 0 {
			e = e.Causes[0]
		}
		err = e
	}
	lines := strings.Split(err.Error(), "\n")
	last := strings.TrimLeft(lines[min(1, len(lines)-1)], " -")
	for _, l := range lines[min(1, len(lines)-1):] {
		if last = strings.TrimLeft(l, " -"); !strings.HasSuffix(l, "failed") {
			break // the first that says what, and not only where
		}
	}
	return last
}

// close copies a schema in its own order, which is the one a model writes its answer in.
// Objects that name their properties are closed, as providers demand, and whether all of
// these are required is noted.
func (f *form) close(from *jsontext.Decoder, to *jsontext.Encoder) error {
	if from.PeekKind() != '{' {
		return copied(from, to)
	}
	if err := token(from, to); err != nil {
		return err
	}
	properties, required, says := -1, 0, false
	for from.PeekKind() != '}' {
		name, err := from.ReadToken()
		if err != nil {
			return err
		}
		key := name.String()
		if err := to.WriteToken(name); err != nil {
			return err
		}
		switch key {
		case "properties", "$defs", "definitions":
			n, err := f.each(from, to)
			if err != nil {
				return err
			}
			if key == "properties" {
				properties = n
			}
		case "items", "anyOf", "oneOf", "allOf", "prefixItems":
			if from.PeekKind() == '[' {
				_, err = f.each(from, to)
			} else {
				err = f.close(from, to)
			}
			if err != nil {
				return err
			}
		case "required":
			list, err := from.ReadValue()
			if err != nil {
				return err
			}
			var names []string
			if json.Unmarshal(list, &names) == nil {
				required = len(names)
			}
			if err := to.WriteValue(list); err != nil {
				return err
			}
		default:
			if key == "additionalProperties" {
				says = true
				f.strict = f.strict && from.PeekKind() == 'f'
			}
			if err := copied(from, to); err != nil {
				return err
			}
		}
	}
	if properties >= 0 && !says {
		if err := to.WriteToken(jsontext.String("additionalProperties")); err != nil {
			return err
		}
		if err := to.WriteToken(jsontext.False); err != nil {
			return err
		}
	}
	f.strict = f.strict && required >= properties
	return token(from, to)
}

// each closes the schemas that a list or an object holds, and returns how many they are.
func (f *form) each(from *jsontext.Decoder, to *jsontext.Encoder) (int, error) {
	kind := from.PeekKind()
	if kind != '{' && kind != '[' {
		return 0, copied(from, to)
	}
	if err := token(from, to); err != nil {
		return 0, err
	}
	n := 0
	for ; from.PeekKind() != '}' && from.PeekKind() != ']'; n++ {
		if kind == '{' {
			if err := token(from, to); err != nil {
				return n, err
			}
		}
		if err := f.close(from, to); err != nil {
			return n, err
		}
	}
	return n, token(from, to)
}

func token(from *jsontext.Decoder, to *jsontext.Encoder) error {
	t, err := from.ReadToken()
	if err != nil {
		return err
	}
	return to.WriteToken(t)
}

func copied(from *jsontext.Decoder, to *jsontext.Encoder) error {
	v, err := from.ReadValue()
	if err != nil {
		return err
	}
	return to.WriteValue(v)
}
