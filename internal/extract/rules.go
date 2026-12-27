// Package extract takes values and lists of entries from a page by rules
// (docs/design/extraction.md). It is given what was read, and asks for nothing.
package extract

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/pattern"
)

// The limits of rules.
const (
	maxFields = 100 // of a page, and of an entry
	maxPath   = 2_000
	maxParts  = 100 // of a path
)

// Rules are the options of a page that say what to take of it. Their JSON is the API's.
type Rules struct {
	Product bool             `json:"product"`
	Fields  map[string]Field `json:"fields,omitzero"`
	// An Entries without rules asks for a list that needs none, so that it is not the
	// same as nil.
	Entries *Entries `json:"entries,omitzero"`
}

// A Field says where a value is. In JSON it is an object, or a text: its selector, then
// an @ and the attribute if it takes one, then a pattern if it takes a part of that.
type Field struct {
	Selector  string `json:"selector,omitzero"`
	Attribute string `json:"attribute,omitzero"`
	// Path leads into JSON. The empty one is all of it, and nil is none.
	Path *string `json:"path,omitzero"`
	// Match is the pattern whose group the value is, empty for all that is there.
	Match string `json:"match,omitzero"`
	// Above looks for a field of an entry over it, and not in it.
	Above bool `json:"above,omitzero"`
	// All takes the value of every element that matches, or of every place the path leads to.
	All      bool `json:"all,omitzero"`
	Required bool `json:"required,omitzero"`
}

// Entries say where a list is and what to take of each entry.
type Entries struct {
	Selector string  `json:"selector,omitzero"`
	Path     *string `json:"path,omitzero"` // as a Field's
	// Section takes what follows the element for the entry's too.
	Section    bool             `json:"section,omitzero"`
	Key        Key              `json:"key,omitzero"`
	Fields     map[string]Field `json:"fields,omitzero"`
	AllowEmpty bool             `json:"allow_empty,omitzero"`
}

// A Key names the fields that tell an entry from others. In JSON it is a list, or a
// name alone.
type Key []string

var errKind = errors.New("neither of the forms it has")

// attributed is a selector with an attribute after it. In a selector, an @ stands only
// between quotation marks or behind a backslash.
var attributed = regexp.MustCompile(`(?s)^(|.*[^\\])@([A-Za-z_][\w:.-]*)$`)

// UnmarshalJSONFrom reads a field in either form.
func (f *Field) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	type object Field
	switch d.PeekKind() {
	case '"':
		var text string
		if err := json.UnmarshalDecode(d, &text); err != nil {
			return err
		}
		text, f.Match = matched(text)
		f.Selector = text
		if m := attributed.FindStringSubmatch(text); m != nil {
			f.Selector, f.Attribute = m[1], m[2]
		}
		return nil
	case '{':
		return json.UnmarshalDecode(d, (*object)(f))
	}
	return errKind
}

// matched takes a pattern off the end of a field. In a selector, a slash stands only between
// quotation marks, in brackets or behind a backslash, so that the first one elsewhere begins it.
func matched(text string) (rest, match string) {
	var quote byte
	depth := 0
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '[' || c == '(':
			depth++
		case c == ']' || c == ')':
			depth--
		case c == '/' && depth == 0:
			if !pattern.IsExpression(text[i:]) {
				return text, ""
			}
			return strings.TrimSpace(text[:i]), text[i:]
		}
	}
	return text, ""
}

// Takes says in which forms a field is written.
func (Field) Takes() string { return "a selector or an object" }

// UnmarshalJSONFrom reads a key in either form.
func (k *Key) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	switch d.PeekKind() {
	case '"':
		*k = Key{""}
		return json.UnmarshalDecode(d, &(*k)[0])
	case '[':
		return json.UnmarshalDecode(d, (*[]string)(k))
	}
	return errKind
}

// Takes says in which forms a key is written.
func (Key) Takes() string { return "a field's name or a list of them" }

// An Extraction is rules that were checked. It is safe for concurrent use.
type Extraction struct {
	product bool
	fields  []field
	json    bool // the fields are in a response that is JSON
	entries *entries
}

// A field is where a value is, within a page, an entry's element or an entry's JSON.
type field struct {
	name      string
	selector  *content.Selector // nil for the element itself
	attribute string
	path      path             // nil for the text or the attribute as it is
	match     *pattern.Pattern // nil for all of it
	above     bool             // it is over the entry, and has a selector, or a path in JSON
	all       bool             // it is the list of all there are, and has a selector or a path
	required  bool
}

type entries struct {
	selector   *content.Selector // nil when the response is JSON, or a list itself
	path       path              // nil when the entries are elements, or the list's own
	section    bool              // each is an element and what follows it
	key        []string          // nil for all of the fields, or the list's own
	fields     []field
	allowEmpty bool
}

// A holder is what a field is looked for in.
type holder int

const (
	inPage holder = iota
	inElement
	inJSON
)

// Compile checks rules whole. It returns nil for those that ask for nothing.
func Compile(r Rules) (*Extraction, error) {
	if !r.Product && r.Fields == nil && r.Entries == nil {
		return nil, nil
	}
	x := &Extraction{product: r.Product}
	var err error
	if r.Fields != nil {
		if x.fields, err = compile("fields", r.Fields, inPage); err != nil {
			return nil, err
		}
		x.json = x.fields[0].selector == nil
		for _, f := range x.fields {
			if (f.selector == nil) != x.json {
				return nil, invalid("fields: %s reads a response that is JSON and %s one that is HTML; JSON within a page needs a selector too", jsonFirst(x.fields[0], f)...)
			}
		}
	}
	if r.Entries != nil {
		if x.entries, err = r.Entries.compile(); err != nil {
			return nil, err
		}
		e := x.entries
		if ofJSON := e.selector == nil && e.path != nil; len(x.fields) > 0 && (ofJSON && !x.json || x.json && e.selector != nil) {
			return nil, invalid("entries: fields and entries read the same response, which cannot be both JSON and HTML; JSON within a page needs a selector too")
		}
	}
	return x, nil
}

func jsonFirst(a, b field) []any {
	if a.selector != nil {
		a, b = b, a
	}
	return []any{a.name, b.name}
}

func (e *Entries) compile() (*entries, error) {
	out := &entries{key: e.Key, section: e.Section, allowEmpty: e.AllowEmpty}
	var err error
	if e.Section && (e.Selector == "" || e.Path != nil) {
		return nil, invalid("entries.section: it is for entries that are elements, which a selector alone names")
	}
	if e.Selector != "" {
		if out.selector, err = selector("entries.selector", e.Selector); err != nil {
			return nil, err
		}
	}
	if e.Path != nil {
		if out.path, err = parsePath("entries.path", *e.Path); err != nil {
			return nil, err
		}
	}
	names := Listed
	switch in := inElement; {
	case e.Selector == "" && e.Path == nil:
		if e.Fields != nil {
			return nil, invalid("entries.fields: these need a selector or a path that says what an entry is")
		}
	case e.Fields == nil:
		return nil, invalid("entries: name the fields to take of each entry")
	default:
		if e.Path != nil {
			in = inJSON
		}
		if out.fields, err = compile("entries.fields", e.Fields, in); err != nil {
			return nil, err
		}
		names = slices.Collect(maps.Keys(e.Fields))
	}
	if e.Key != nil && len(e.Key) == 0 {
		return nil, invalid("entries.key: it names no field")
	}
	for _, name := range e.Key {
		if !slices.Contains(names, name) {
			return nil, invalid("entries.key: the entries have no field %q", name)
		}
	}
	return out, nil
}

// compile checks fields and puts them in the order of their names.
func compile(option string, rules map[string]Field, in holder) ([]field, error) {
	if len(rules) == 0 || len(rules) > maxFields {
		return nil, invalid("%s: from 1 to %d fields", option, maxFields)
	}
	var out []field
	for _, name := range slices.Sorted(maps.Keys(rules)) {
		rule, at := rules[name], option+"."+name
		f := field{name: name, attribute: strings.ToLower(rule.Attribute), above: rule.Above, all: rule.All, required: rule.Required}
		switch {
		case name == "":
			return nil, invalid("%s: a field needs a name", option)
		case rule.Above && in == inPage:
			return nil, invalid("%s: above is for the fields of entries", at)
		case rule.Above && rule.Selector == "" && (in == inElement || rule.Path == nil || *rule.Path == ""):
			return nil, invalid("%s: above needs a selector, or a path in JSON, which says what stands over the entry", at)
		case rule.All && rule.Above:
			return nil, invalid("%s: above is the one value nearest over the entry, and all are many", at)
		case rule.All && rule.Selector == "" && rule.Path == nil:
			return nil, invalid("%s: all needs a selector or a path that can lead to more than one value", at)
		case in == inJSON && (rule.Path == nil || rule.Selector != "" || rule.Attribute != ""):
			return nil, invalid(`%s: these entries are JSON, where a field is a path, as in {"path": "title"}`, at)
		case in == inPage && rule.Selector == "" && (rule.Path == nil || rule.Attribute != ""):
			return nil, invalid("%s: a field needs a selector, or a path when the response is JSON", at)
		}
		var err error
		if rule.Selector != "" {
			if f.selector, err = selector(at, rule.Selector); err != nil {
				return nil, err
			}
		}
		if rule.Path != nil {
			if f.path, err = parsePath(at, *rule.Path); err != nil {
				return nil, err
			}
		}
		if rule.Match != "" {
			if f.match, err = part(at, rule.Match); err != nil {
				return nil, err
			}
		}
		out = append(out, f)
	}
	return out, nil
}

func selector(option, text string) (*content.Selector, error) {
	s, err := content.ParseSelector(text)
	if err != nil {
		return nil, invalid("%s: %q is not a selector: %w", option, text, err)
	}
	return s, nil
}

// part is the pattern that takes a part of a value.
func part(option, text string) (*pattern.Pattern, error) {
	p, err := pattern.Parse(text)
	switch {
	case err != nil:
		return nil, invalid("%s: match: %s", option, err.Error())
	case !pattern.IsExpression(text):
		return nil, invalid(`%s: match: %q is a text, and a pattern stands between slashes, as in "/v([0-9.]+)/"`, option, text)
	case p.Groups() > 1:
		return nil, invalid("%s: match: %s has %d groups, and the value is what one matches; write the others as (?:…)", option, text, p.Groups())
	}
	return p, nil
}

// A path leads into JSON by names and positions. The empty one is not nil.
type path []step

type step struct {
	name string
	at   int  // the position it may be in a list, -1 when it is none
	any  bool // every name or position
}

func parsePath(option, text string) (path, error) {
	if len(text) > maxPath {
		return nil, invalid("%s: a path has at most %d characters", option, maxPath)
	}
	p := path{}
	if text == "" {
		return p, nil
	}
	var name strings.Builder
	plain := true // no backslash was in it
	end := func() error {
		s := step{name: name.String(), at: -1, any: plain && name.String() == "*"}
		if s.name == "" {
			return invalid("%s: a part of the path %q is empty", option, text)
		}
		if at, err := strconv.ParseUint(s.name, 10, 31); err == nil {
			s.at = int(at)
		}
		if p = append(p, s); len(p) > maxParts {
			return invalid("%s: a path has at most %d parts", option, maxParts)
		}
		name.Reset()
		plain = true
		return nil
	}
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\' && i+1 < len(text):
			i++
			plain = false
			name.WriteByte(text[i])
		case c == '\\':
			return nil, invalid("%s: the path %q ends in a backslash", option, text)
		case c == '.':
			if err := end(); err != nil {
				return nil, err
			}
		default:
			name.WriteByte(c)
		}
	}
	if err := end(); err != nil {
		return nil, err
	}
	return p, nil
}

func invalid(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}
