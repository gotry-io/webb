//go:build !race

package model

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAnswersAreChecked(t *testing.T) {
	number := `{"type":"object","properties":{"a":{"type":"number","minimum":0,"multipleOf":0.5}}}`
	// Each part applies the next one twice, whether that fits or not.
	twice := func(with, last string) string {
		s := `{"type":"object","$ref":"#/$defs/a40","$defs":{"a0":` + last
		for i := range 40 {
			s += fmt.Sprintf(`,"a%d":{"%s":[{"$ref":"#/$defs/a%d"},{"$ref":"#/$defs/a%[3]d"}]}`, i+1, with, i)
		}
		return s + `}}`
	}
	list := `{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","properties":{"b":{"type":"string"},"c":{"type":["number","null"]}},"required":["b"]}}}}`
	for name, test := range map[string]struct{ schema, answer, want string }{
		"one that fits":              {number, `{"a":2.5}`, ""},
		"a wrong one":                {number, `{"a":-1}`, "at '/a': minimum: got -1, want 0"},
		"a number without an end":    {number, `{"a":1e10000000}`, "1e10000000 is no number a program can count with"},
		"one of a million zeros":     {number, `{"a":1E999999}`, "1E999999 is no number"},
		"one that is next to none":   {number, `{"a":-1.5e-10000000}`, "-1.5e-10000000 is no number"},
		"none":                       {number, `{"a":-0.0e-5}`, ""},
		"a long list":                {list, `{"a":[` + strings.Repeat(`{"b":"text","c":1},`, 10_000) + `{"b":"text","c":null}]}`, ""},
		"one with a wrong end":       {list, `{"a":[` + strings.Repeat(`{"b":"text","c":1},`, 10_000) + `{"c":null}]}`, "at '/a/10000': missing property 'b'"},
		"one with nothing right":     {list, `{"a":[` + strings.Repeat(`{"b":1},`, 10_000) + `1]}`, "/b': got number, want string"},
		"a schema without an end":    {twice("allOf", `{"type":"object"}`), `{"a":1}`, "takes too long"},
		"one that nothing fits":      {twice("allOf", `{"type":"string"}`), `{"a":1}`, "takes too long"},
		"one that nothing fits, too": {twice("anyOf", `{"type":"string"}`), `{"a":1}`, "takes too long"},
		"a pattern":                  {`{"type":"object","properties":{"a":{"type":"string","pattern":"^[a-z]+$"}}}`, `{"a":"` + strings.Repeat("a", 100_000) + `"}`, ""},
		"one that does not match":    {`{"type":"object","properties":{"a":{"type":"string","pattern":"^b"}}}`, `{"a":"a"}`, "does not match pattern"},
		"one that takes hours":       {`{"type":"object","properties":{"a":{"type":"string","pattern":"` + strings.Repeat("(a?){1000}", 20) + `b"}}}`, `{"a":"` + strings.Repeat("a", 100_000) + `"}`, "takes too long"},
	} {
		began := time.Now()
		err := compiled(t, Ask{Schema: jsontext.Value(test.schema)}).form.check(jsontext.Value(test.answer))
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: %v, want %q", name, err, test.want)
		}
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
}
