package model

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/gotry-io/webb/internal/failure"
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
}

// nowhere is asked for the schemas that another refers to. Checking an answer reads
// nothing.
type nowhere struct{}

func (nowhere) Load(string) (any, error) {
	return nil, errors.New("webb does not read schemas from elsewhere; put it under $defs")
}

func newForm(text jsontext.Value) (*form, error) {
	const at = "schema"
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
	if err := c.AddResource(at, v); err != nil {
		return nil, err
	}
	f := &form{text: text, strict: true}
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

// check says what of an answer is not as the form has it.
func (f *form) check(answer jsontext.Value) error {
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(answer))
	if err != nil {
		return err
	}
	if err := f.schema.Validate(v); err != nil {
		return errors.New(brief(err))
	}
	return nil
}

// brief is the first of what is wrong, in one line. The library's own errors are a tree
// below a line that names the schema.
func brief(err error) string {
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
