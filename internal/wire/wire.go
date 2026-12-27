// Package wire reads and writes requests as JSON (docs/design/api.md, Conventions).
// What it reads is taken strictly: an option nobody knows is a mistake, not a wish that
// is passed over.
package wire

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// noObject is said of a request that is JSON and no object.
const noObject = "the request is not a JSON object"

var errDuration = errors.New("not a duration")

// writing writes a duration as its text.
var writing = json.WithMarshalers(json.MarshalFunc(func(d time.Duration) ([]byte, error) {
	return []byte(`"` + Duration(d) + `"`), nil
}))

// reading reads one, and takes no option that nobody knows. What is null it passes over, so
// that the value there stays, which for an option is its default: many clients write null
// for what they leave out.
var reading = json.JoinOptions(
	json.RejectUnknownMembers(true),
	json.WithUnmarshalers(json.JoinUnmarshalers(
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, _ any) error {
			if d.StackDepth() == 0 || d.PeekKind() != 'n' {
				return errors.ErrUnsupported
			}
			return d.SkipValue()
		}),
		json.UnmarshalFunc(func(text []byte, d *time.Duration) error {
			var s string
			if err := json.Unmarshal(text, &s); err != nil {
				return errDuration
			}
			var err error
			if *d, err = time.ParseDuration(s); err != nil {
				return errDuration
			}
			return nil
		}),
	)),
)

// Read reads a request into a value that holds the defaults. An option that is null is
// left out. Its failures name the option that is wrong and never what was given for it,
// which may be secret.
func Read(text []byte, into any) error {
	if jsontext.Value(text).Kind() == 'n' {
		return failure.New(failure.InvalidRequest, "%s", noObject)
	}
	err := json.Unmarshal(text, into, reading)
	if err == nil {
		return nil
	}
	wrong, ok := errors.AsType[*json.SemanticError](err)
	if !ok {
		return failure.New(failure.InvalidRequest, "the request is not valid JSON: %s", strings.TrimPrefix(err.Error(), "jsontext: "))
	}
	var names []string
	for name := range wrong.JSONPointer.Tokens() {
		names = append(names, name)
	}
	name := strings.Join(names, ".")
	switch {
	case errors.Is(err, json.ErrUnknownName):
		return failure.New(failure.InvalidRequest, "webb has no option %q%s", name, probably(into, names))
	case name == "":
		return failure.New(failure.InvalidRequest, "%s", noObject)
	}
	return failure.New(failure.InvalidRequest, "%s: this option takes %s", name, takes(wrong.GoType))
}

// takes says what a value of a type is written as. A type with forms of its own says so
// itself.
func takes(t reflect.Type) string {
	if t == nil {
		return "something else"
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[time.Duration]() {
		return `a duration such as "30s"`
	}
	if own, ok := reflect.Zero(t).Interface().(interface{ Takes() string }); ok {
		return own.Takes()
	}
	switch t.Kind() {
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int64:
		return "a whole number"
	case reflect.Float64:
		return "a number"
	case reflect.String:
		return "a text"
	case reflect.Slice:
		return "a list"
	}
	return "an object"
}

// Write writes what Read reads. The same value gives the same text.
func Write(v any) ([]byte, error) { return json.Marshal(v, writing, json.Deterministic(true)) }

// Differences are the options of one struct that are not as in another, by name.
func Differences(from, base any) (map[string]jsontext.Value, error) {
	var read [2]map[string]jsontext.Value
	for i, v := range []any{from, base} {
		text, err := Write(v)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(text, &read[i]); err != nil {
			return nil, err
		}
	}
	maps.DeleteFunc(read[0], func(name string, v jsontext.Value) bool { return bytes.Equal(v, read[1][name]) })
	return read[0], nil
}

// Duration writes a duration without the units that are zero.
func Duration(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

var names = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// Name checks the name that a user gives to something of theirs, such as a monitor.
func Name(of, name string) error {
	if !names.MatchString(name) {
		return failure.New(failure.InvalidRequest, "the name of %s is at most 100 letters, digits, -, _ and ., and begins with a letter or a digit", of)
	}
	return nil
}
