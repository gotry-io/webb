// Package file reads and writes the monitors people keep in files (docs/design/cli.md,
// Monitors in a file). A file says what the API takes, as YAML, and is read as strictly.
package file

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

const (
	maxNodes = 200_000 // of a file, those an alias repeats among them
	maxDepth = 50
)

// A Mistake is what cannot be meant in a file.
type Mistake struct {
	File    string
	Line    int    // 0 for the file as a whole
	Monitor string // empty when it is of none
	What    string
}

func (m *Mistake) Error() string {
	at := m.File
	if m.Line > 0 {
		at += ":" + strconv.Itoa(m.Line)
	}
	if m.Monitor != "" {
		at += ": " + m.Monitor
	}
	return at + ": " + m.What
}

// A Monitor is one of a file.
type Monitor struct {
	Name       string
	Definition jsontext.Value // as the API takes it

	file   string
	line   int
	places []place
}

// A place is where an option stands, or a part of one.
type place struct {
	option string // as the API names it, as in "page.include.0"
	text   string // of a text
	line   int
}

// Place is where the monitor begins, as in "monitors.yaml:3".
func (m *Monitor) Place() string { return m.file + ":" + strconv.Itoa(m.line) }

// quoted are the texts a message repeats, and named the option it is about, which it names
// first or as one that webb does not have.
var (
	quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	named  = regexp.MustCompile(`^([A-Za-z0-9_][^\s:"]*): |^webb has no option ("[^"]+")`)
)

// Mistake is what a server says of the monitor, at the line it is about: that of a text it
// repeats, of the option it names, or of the monitor.
func (m *Monitor) Mistake(what string) *Mistake {
	out := &Mistake{m.file, m.line, m.Name, what}
	var option string
	if found := named.FindStringSubmatch(what); found != nil {
		option = found[1]
		if found[2] != "" {
			option, _ = strconv.Unquote(found[2])
		}
	}
	for within := option; within != ""; {
		i := slices.IndexFunc(m.places, func(p place) bool { return p.option == within || p.option == "page."+within })
		if i >= 0 {
			option, out.Line = m.places[i].option, m.places[i].line
			break
		}
		// A server may know more of an option than the file does.
		if dot := strings.LastIndexByte(within, '.'); dot >= 0 {
			within = within[:dot]
		} else {
			within, option = "", ""
		}
	}
	for _, text := range quoted.FindAllString(what, -1) {
		text, err := strconv.Unquote(text)
		i := slices.IndexFunc(m.places, func(p place) bool {
			return p.text == text && (option == "" || p.option == option || strings.HasPrefix(p.option, option+"."))
		})
		if err == nil && text != "" && i >= 0 {
			out.Line = m.places[i].line
			return out
		}
	}
	// An address is spoken of by its host.
	host, _, _ := strings.Cut(what, " ")
	i := slices.IndexFunc(m.places, func(p place) bool { return option == "" && strings.Contains(p.text, "://"+host) })
	if i >= 0 {
		out.Line = m.places[i].line
	}
	return out
}

// Read reads the monitors of a file, in their order, and all mistakes that can be told
// without a server.
func Read(file string, text []byte) ([]*Monitor, []*Mistake) {
	r := &reader{file: file}
	document, second, err := documents(text)
	switch wrong, ok := errors.AsType[*yaml.LoadError](err); {
	case ok:
		r.wrong(wrong.Mark.Line, "%s%s", wrong.Message, hint(text, wrong.Mark.Line))
		return nil, r.mistakes
	case err != nil:
		r.wrong(0, "%v", err)
		return nil, r.mistakes
	case second != nil:
		r.wrong(second.Line, "a second document begins here; a file has one")
	}
	var out []*Monitor
	for _, top := range r.members(document, 0) {
		if top.name != "monitors" {
			r.wrong(top.line, "webb knows no %q here; monitors stand under \"monitors\"", top.name)
			continue
		}
		if followed(top.value).ShortTag() == "!!null" {
			continue
		}
		for _, one := range r.members(top.value, 1) {
			r.of = &Monitor{Name: one.name, file: file, line: one.line}
			before := len(r.mistakes)
			if one.name == "" {
				r.wrong(one.line, "a monitor without a name")
			}
			r.of.Definition = r.object(one.value, "", 2)
			if len(r.mistakes) == before {
				out = append(out, r.of)
			}
			r.of = nil
		}
	}
	if len(out) == 0 && len(r.mistakes) == 0 {
		r.wrong(0, "%v", errNone)
	}
	return out, r.mistakes
}

// documents are what the first two documents of a file hold, nil for one that is not there.
func documents(text []byte) (first, second *yaml.Node, err error) {
	from, err := yaml.NewLoader(bytes.NewReader(text))
	if err != nil {
		return nil, nil, err
	}
	first, second = new(yaml.Node), new(yaml.Node)
	if err := from.Load(first); errors.Is(err, io.EOF) {
		return nil, nil, errNone
	} else if err != nil {
		return nil, nil, err
	}
	if err := from.Load(second); errors.Is(err, io.EOF) {
		return first.Content[0], nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	return first.Content[0], second, nil
}

var errNone = errors.New("the file has no monitors")

// hint helps where YAML takes something for one of its marks.
func hint(text []byte, line int) string {
	lines := strings.Split(string(text), "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	at := lines[line-1]
	if indent := at[:len(at)-len(strings.TrimLeft(at, " \t"))]; strings.Contains(indent, "\t") {
		return "; lines are indented with spaces, and not with tabs"
	}
	_, value, _ := strings.Cut(at, ": ")
	if value = strings.TrimSpace(cmp.Or(value, strings.TrimLeft(at, " -"))); value != "" && strings.Contains("*&@%`!|>", value[:1]) {
		return "; a text that begins with " + value[:1] + " stands in quotation marks"
	}
	return ""
}

type reader struct {
	file     string
	of       *Monitor // the one being read
	nodes    int
	mistakes []*Mistake
}

func (r *reader) wrong(line int, format string, args ...any) {
	name := ""
	if r.of != nil {
		name = r.of.Name
	}
	r.mistakes = append(r.mistakes, &Mistake{r.file, line, name, fmt.Sprintf(format, args...)})
}

// A member is one of an object.
type member struct {
	name  string
	value *yaml.Node
	line  int
}

// far reports that a file is larger than one that somebody wrote, once.
func (r *reader) far(n *yaml.Node, depth int) bool {
	r.nodes++
	if r.nodes == maxNodes || r.nodes < maxNodes && depth > maxDepth {
		r.wrong(n.Line, "the file holds too much, or an alias of itself")
		r.nodes = maxNodes
	}
	return r.nodes >= maxNodes
}

// followed is what a node stands for.
func followed(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// members are those of an object: its own, and those it takes from others by <<.
func (r *reader) members(at *yaml.Node, depth int) []member {
	n := followed(at)
	if r.far(n, depth) {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		r.wrong(at.Line, "names are expected here, each with a colon behind it")
		return nil
	}
	var out []member
	has := map[string]bool{}
	var usual []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := followed(n.Content[i]), n.Content[i+1]
		switch {
		case key.ShortTag() == "!!merge" && followed(value).Kind == yaml.SequenceNode:
			usual = append(usual, followed(value).Content...)
		case key.ShortTag() == "!!merge":
			usual = append(usual, value)
		case key.Kind != yaml.ScalarNode:
			r.wrong(key.Line, "a name is expected here")
		case has[key.Value]:
			r.wrong(key.Line, "%q is there twice", key.Value)
		default:
			has[key.Value] = true
			out = append(out, member{key.Value, value, n.Content[i].Line})
		}
	}
	for _, other := range usual {
		for _, m := range r.members(other, depth+1) {
			if !has[m.name] {
				has[m.name] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// object writes an object of a definition as JSON.
func (r *reader) object(n *yaml.Node, option string, depth int) jsontext.Value {
	out := []byte{'{'}
	for _, m := range r.members(n, depth) {
		name, _ := jsontext.AppendQuote(nil, m.name)
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(append(out, name...), ':')
		at := m.name
		if option != "" {
			at = option + "." + m.name
		}
		r.of.places = append(r.of.places, place{option: at, line: m.line})
		out = append(out, r.value(m.value, at, depth+1)...)
	}
	return append(out, '}')
}

// value writes a value of a definition as JSON.
func (r *reader) value(at *yaml.Node, option string, depth int) jsontext.Value {
	n := followed(at)
	switch n.Kind {
	case yaml.MappingNode:
		return r.object(at, option, depth)
	case yaml.SequenceNode:
		if r.far(n, depth) {
			return nil
		}
		out := []byte{'['}
		for i, one := range n.Content {
			if i > 0 {
				out = append(out, ',')
			}
			at := option + "." + strconv.Itoa(i)
			r.of.places = append(r.of.places, place{option: at, line: one.Line})
			out = append(out, r.value(one, at, depth+1)...)
		}
		return append(out, ']')
	}
	if r.far(n, depth) {
		return nil
	}
	text, err := scalar(n)
	if err != nil {
		r.wrong(at.Line, "%s: %s", option, err)
	}
	if n.ShortTag() == "!!str" {
		r.of.places = append(r.of.places, place{option, n.Value, at.Line})
	}
	return text
}

// scalar is a single value as JSON.
func scalar(n *yaml.Node) (jsontext.Value, error) {
	var v any
	var err error
	switch n.ShortTag() {
	case "!!str", "!!timestamp": // JSON has no times
		v = n.Value
	case "!!bool":
		var b bool
		err, v = n.Decode(&b), b
	case "!!int":
		var i int64
		err, v = n.Decode(&i), i
	case "!!float":
		var f float64
		if err, v = n.Decode(&f), f; math.IsInf(f, 0) || math.IsNaN(f) {
			err = errors.New("no number")
		}
	case "!!null":
		return nil, errors.New("this option has no value; one that begins with # stands in quotation marks")
	default:
		return nil, fmt.Errorf("webb does not know the tag %s", n.ShortTag())
	}
	if err != nil {
		return nil, errors.New("this is no number webb can read; a text stands in quotation marks")
	}
	return json.Marshal(v)
}
