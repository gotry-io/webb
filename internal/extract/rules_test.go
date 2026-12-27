package extract

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/wire"
)

// options are a page's, which hold the rules beside others.
type options struct {
	URL string `json:"url"`
	Rules
}

func read(t *testing.T, text string) (Rules, error) {
	t.Helper()
	var o options
	err := wire.Read([]byte(text), &o)
	return o.Rules, err
}

func to[T any](v T) *T { return &v }

func TestRulesAreReadAndWritten(t *testing.T) {
	for text, want := range map[string]Rules{
		`{"url": "a"}`: {},
		`{"fields": {"a": "h1", "b": {"selector": "a", "attribute": "href", "required": true}, "c": {"path": ""}}}`: {
			Fields: map[string]Field{"a": {Selector: "h1"}, "b": {Selector: "a", Attribute: "href", Required: true}, "c": {Path: to("")}}},
		`{"fields": {"a": "a@href", "b": "@data-a", "c": "[a='b@c']@xlink:href", "d": "[a='b@c'] .d\\@e"}}`: {
			Fields: map[string]Field{"a": {Selector: "a", Attribute: "href"}, "b": {Attribute: "data-a"}, "c": {Selector: "[a='b@c']", Attribute: "xlink:href"}, "d": {Selector: `[a='b@c'] .d\@e`}}},
		`{"fields": {"a": "h1 /v([\\d.]+)/", "b": "a@href /\\/(\\d+)$/i", "c": "a[href='/b /c/'] /https://x/", "d": "p:contains(\"a/b\")", "e": ".w-1\\/2 /x/", "f": {"path": "a", "match": "/b/"}, "g": "p:matches(a/b)"}}`: {
			Fields: map[string]Field{"a": {Selector: "h1", Match: `/v([\d.]+)/`}, "b": {Selector: "a", Attribute: "href", Match: `/\/(\d+)$/i`}, "c": {Selector: "a[href='/b /c/']", Match: "/https://x/"},
				"d": {Selector: `p:contains("a/b")`}, "e": {Selector: `.w-1\/2`, Match: "/x/"}, "f": {Path: to("a"), Match: "/b/"}, "g": {Selector: "p:matches(a/b)"}}},
		`{"entries": {"selector": "li", "fields": {"a": "/\\d+/", "b": "@title /x/"}}}`: {
			Entries: &Entries{Selector: "li", Fields: map[string]Field{"a": {Match: `/\d+/`}, "b": {Attribute: "title", Match: "/x/"}}}},
		`{"entries": {}}`: {Entries: &Entries{}},
		`{"entries": {"selector": "li", "key": "a", "fields": {"a": {}}}}`: {
			Entries: &Entries{Selector: "li", Key: Key{"a"}, Fields: map[string]Field{"a": {}}}},
		`{"entries": {"path": "", "key": ["a", "b"], "fields": {"a": {"path": "x"}, "b": {"path": "y"}}, "allow_empty": true}}`: {
			Entries: &Entries{Path: to(""), Key: Key{"a", "b"}, Fields: map[string]Field{"a": {Path: to("x")}, "b": {Path: to("y")}}, AllowEmpty: true}},
	} {
		got, err := read(t, text)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read %+v, %v", text, got, err)
			continue
		}
		written, err := wire.Write(options{Rules: got})
		if err != nil {
			t.Fatal(err)
		}
		if again, err := read(t, string(written)); err != nil || !reflect.DeepEqual(again, want) {
			t.Errorf("%s: written as %s and read as %+v, %v", text, written, again, err)
		}
	}
}

func TestWhatIsWrongWithRulesIsNamed(t *testing.T) {
	long := strings.Repeat("a", maxPath+1)
	many := `{"fields": {"a": "b"`
	for i := range maxFields {
		many += `, "x` + strings.Repeat("y", i) + `": "b"`
	}
	for text, want := range map[string]string{
		`{"fields": "h1"}`:                     "fields: this option takes an object",
		`{"fields": {}}`:                       "fields: from 1 to 100 fields",
		many + `}}`:                            "fields: from 1 to 100 fields",
		`{"fields": {"a": 1}}`:                 "fields.a: this option takes a selector or an object",
		`{"fields": {"a": null}}`:              "fields.a: a field needs a selector",
		`{"fields": {"a": {"selectr": "h1"}}}`: `webb has no option "fields.a.selectr"`,
		`{"fields": {"a": {"selector": "h1", "required": 1}}}`:                                 "fields.a.required: this option takes true or false",
		`{"fields": {"a": "h1["}}`:                                                             `fields.a: "h1[" is not a selector`,
		`{"fields": {"a": "//h1"}}`:                                                            `fields.a: "//h1" is not a selector: it is an XPath, and webb takes CSS`,
		`{"fields": {"a": "h1@"}}`:                                                             `fields.a: "h1@" is not a selector`,
		`{"fields": {"a": "@href"}}`:                                                           "fields.a: a field needs a selector",
		`{"fields": {"a": {"selector": "a@href"}}}`:                                            `fields.a: "a@href" is not a selector`,
		`{"fields": {"a": "` + long + `"}}`:                                                    "is not a selector: it has more than 2000 characters",
		`{"fields": {"a": "/x/"}}`:                                                             "fields.a: a field needs a selector",
		`{"fields": {"a": "h1 /x/g"}}`:                                                         "fields.a: match: behind the last slash of a pattern stands i",
		`{"fields": {"a": "h1 /(/"}}`:                                                          "fields.a: match: /(/ is no regular expression: missing closing )",
		`{"fields": {"a": "h1 /x"}}`:                                                           `fields.a: "h1 /x" is not a selector`,
		`{"fields": {"a": "h1 /(a)(b)/"}}`:                                                     "fields.a: match: /(a)(b)/ has 2 groups, and the value is what one matches; write the others as (?:…)",
		`{"fields": {"a": {"selector": "h1", "match": "v2"}}}`:                                 `fields.a: match: "v2" is a text, and a pattern stands between slashes, as in "/v([0-9.]+)/"`,
		`{"entries": {"path": "", "fields": {"a": {"match": "/x/"}}}}`:                         "entries.fields.a: these entries are JSON, where a field is a path",
		`{"fields": {"a": {}}}`:                                                                "fields.a: a field needs a selector",
		`{"fields": {"a": {"attribute": "href"}}}`:                                             "fields.a: a field needs a selector",
		`{"fields": {"": "h1"}}`:                                                               "fields: a field needs a name",
		`{"fields": {"a": {"path": "a..b"}}}`:                                                  `fields.a: a part of the path "a..b" is empty`,
		`{"fields": {"a": {"path": "a."}}}`:                                                    `fields.a: a part of the path "a." is empty`,
		`{"fields": {"a": {"path": "a\\"}}}`:                                                   "ends in a backslash",
		`{"fields": {"a": {"path": "` + long + `"}}}`:                                          "fields.a: a path has at most 2000 characters",
		`{"fields": {"a": {"path": "a` + strings.Repeat(".a", maxParts) + `"}}}`:               "fields.a: a path has at most 100 parts",
		`{"fields": {"a": "h1", "b": {"path": "x"}}}`:                                          "fields: b reads a response that is JSON and a one that is HTML",
		`{"fields": {"a": "h1"}, "entries": {"path": "x", "fields": {"b": {"path": "y"}}}}`:    "entries: fields and entries read the same response",
		`{"fields": {"a": {"path": "x"}}, "entries": {"selector": "li", "fields": {"b": {}}}}`: "entries: fields and entries read the same response",
		`{"entries": true}`:                                                                    "entries: this option takes an object",
		`{"entries": {"key": 1}}`:                                                              "entries.key: this option takes a field's name or a list of them",
		`{"entries": {"key": ["a", 1]}}`:                                                       "entries.key.1: this option takes a text",
		`{"entries": {"key": []}}`:                                                             "entries.key: it names no field",
		`{"entries": {"key": "link"}}`:                                                         `entries.key: the entries have no field "link"`,
		`{"entries": {"fields": {"a": "h2"}}}`:                                                 "entries.fields: these need a selector or a path",
		`{"entries": {"selector": "li"}}`:                                                      "entries: name the fields to take of each entry",
		`{"entries": {"selector": "li[", "fields": {"a": "h2"}}}`:                              `entries.selector: "li[" is not a selector`,
		`{"entries": {"path": ".", "fields": {"a": {"path": "b"}}}}`:                           "entries.path: a part of the path",
		`{"entries": {"selector": "li", "key": "b", "fields": {"a": "h2"}}}`:                   `entries.key: the entries have no field "b"`,
		`{"entries": {"selector": "li", "fields": {"a": "h2:first"}}}`:                         `entries.fields.a: "h2:first" is not a selector`,
		`{"entries": {"path": "x", "fields": {"a": "h2"}}}`:                                    "entries.fields.a: these entries are JSON, where a field is a path",
		`{"entries": {"selector": "script", "path": "x", "fields": {"a": {}}}}`:                "entries.fields.a: these entries are JSON, where a field is a path",
	} {
		rules, err := read(t, text)
		if err == nil {
			_, err = Compile(rules)
		}
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), want) {
			t.Errorf("%.120s: %v, want invalid_request that says %s", text, err, want)
		}
	}
}

func TestNoRulesAskForNothing(t *testing.T) {
	if x, err := Compile(Rules{}); x != nil || err != nil {
		t.Errorf("got %v, %v", x, err)
	}
}
