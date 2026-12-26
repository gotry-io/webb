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

var errDuration = errors.New("not a duration")

var durations = json.JoinOptions(
	json.WithMarshalers(json.MarshalFunc(func(d time.Duration) ([]byte, error) {
		return []byte(`"` + Duration(d) + `"`), nil
	})),
	json.WithUnmarshalers(json.UnmarshalFunc(func(text []byte, d *time.Duration) error {
		var s string
		if err := json.Unmarshal(text, &s); err != nil {
			return errDuration
		}
		var err error
		if *d, err = time.ParseDuration(s); err != nil {
			return errDuration
		}
		return nil
	})),
)

// Read reads a request into a value that holds the defaults. Its failures name the
// option that is wrong and never what was given for it, which may be secret.
func Read(text []byte, into any) error {
	err := json.Unmarshal(text, into, durations, json.RejectUnknownMembers(true))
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
		return failure.New(failure.InvalidRequest, "webb has no option %q", name)
	case name == "":
		return failure.New(failure.InvalidRequest, "the request is not a JSON object")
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
func Write(v any) ([]byte, error) { return json.Marshal(v, durations, json.Deterministic(true)) }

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
