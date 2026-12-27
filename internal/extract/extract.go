package extract

import (
	"bytes"
	"cmp"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/failure"
)

// The limits of what a page gives.
const (
	maxEntries = 100_000
	maxValues  = 32 << 20 // bytes of names and values
)

// A Response is a body and the type its server names.
type Response struct {
	Body []byte
	Type string
	Err  error // why a document was not turned into a page, nil when it was

	Asked string // the address it answers, where that may be another than it came from
}

// Values are what fields hold, by name, each as JSON. One that holds nothing is null.
type Values map[string]jsontext.Value

// MarshalJSON writes the values in the order of their names, whoever asks, so that the
// same page gives the same answer to the byte.
func (v Values) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]jsontext.Value(v), json.Deterministic(true))
}

// A Result is what rules gave. Its JSON is the API's.
type Result struct {
	Product  *Product         `json:"product,omitzero"`
	Fields   Values           `json:"fields,omitzero"`
	Entries  []Values         `json:"entries,omitzero"` // nil when they were not asked for
	Keys     []string         `json:"-"`                // what tells each entry from the others, in their order
	Warnings failure.Warnings `json:"-"`
}

// Of applies the rules to a response. sent is the response as it was sent, and page the
// same one, or the page that a document or a feed was turned into: what content.Of is
// given. address is where it came from. A rule that finds nothing, where it is to find
// something, is a failure.
func (x *Extraction) Of(ctx context.Context, sent, page Response, address string) (*Result, error) {
	r := &reading{ctx: ctx, sent: sent, page: page, address: address}
	out := &r.out
	if x.product {
		if err := r.product(); err != nil {
			return nil, err
		}
	}
	if x.fields != nil {
		in, err := r.whole(x.json)
		if err != nil {
			return nil, err
		}
		if out.Fields, err = r.values(in, x.fields); err != nil {
			return nil, err
		}
		if out.Fields.Held() == 0 {
			const none = "none of the fields matched anything: the page has another form, or the rules are wrong"
			if m := r.missed; m != nil {
				return nil, failure.New(failure.Empty, none+"; %s is not in “%s”", m.pattern, failure.Said(m.text))
			}
			return nil, failure.New(failure.Empty, none)
		}
	}
	if e := x.entries; e != nil {
		take := r.ruled
		if e.selector == nil && e.path == nil {
			take = r.listed
		}
		if err := take(e); err != nil {
			return nil, err
		}
		if len(out.Entries) == 0 {
			if !e.allowEmpty {
				return nil, failure.New(failure.Empty, "the list has no entries: the page has another form, or the rule is wrong; allow_empty says that it may be")
			}
			out.Entries = []Values{}
		}
		r.warn(failure.WarnEntries, repeated(out.Keys))
	}
	return out, nil
}

// warn adds what a reader should know, as far as there is anything.
func (r *reading) warn(code failure.WarningCode, notes ...string) {
	for _, note := range notes {
		if note != "" {
			r.out.Warnings.Add(code, note)
		}
	}
}

// repeated says how many keys stand for more than one entry.
func repeated(keys []string) string {
	seen := map[string]bool{}
	for _, k := range keys {
		seen[k] = true
	}
	switch n := len(keys) - len(seen); n {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("1 of the %d entries has the key of another", len(keys))
	default:
		return fmt.Sprintf("%d of the %d entries have the key of another", n, len(keys))
	}
}

// A reading is the state of applying rules to one response.
type reading struct {
	ctx        context.Context
	sent, page Response
	address    string

	doc  *html.Node     // the page, once it was asked for
	base *url.URL       // what its addresses are relative to
	json jsontext.Value // the response, once it was asked for
	size int            // of the values so far
	out  Result

	spans map[*html.Node]span                // of the page's elements, once they were asked for
	over  map[*content.Selector][]*html.Node // what is looked for above entries, in the page's order

	missed *missed // the first pattern that was not where it was looked for, nil for none
}

// A missed is a pattern and the text that does not have it.
type missed struct{ pattern, text string }

// A place is where values are looked for: an element, or JSON when there is none.
type place struct {
	node *html.Node
	json jsontext.Value
	in   *enclosure // what is around the JSON of an entry
	// A section is the element and these behind it, and the element itself may match too.
	section   bool
	following []*html.Node
}

// An enclosure is a value of JSON that a path led through.
type enclosure struct {
	json jsontext.Value
	in   *enclosure
	held map[string]jsontext.Value // of the fields that were looked for here, nil for none
}

// whole is the response as rules look at it.
func (r *reading) whole(asJSON bool) (place, error) {
	switch {
	case asJSON && r.json == nil:
		body := jsontext.Value(bytes.TrimSpace(content.Decode(r.sent.Body, r.sent.Type)))
		if !body.IsValid(lenient) {
			return place{}, failure.New(failure.UnsupportedType, "the response is not JSON, which a path without a selector reads; for JSON within a page, name its element with a selector")
		}
		r.json = body
	case !asJSON && r.page.Err != nil:
		return place{}, r.page.Err
	case !asJSON && r.doc == nil:
		body, kind := r.page.Body, r.page.Type
		if isMarkdown(content.TypeOf(body, kind)) {
			var err error
			if body, err = document.OfMarkdown(r.ctx, content.Decode(body, kind)); err != nil {
				return place{}, err
			}
			kind = "text/html; charset=utf-8"
		}
		doc, base, err := content.Parse(content.NewBudget(r.ctx, content.MaxBuilt), body, kind, r.address)
		if err != nil {
			return place{}, err
		}
		// What a template holds is not on the page until a script puts it there.
		for n := range doc.Descendants() {
			if n.DataAtom == atom.Template {
				n.FirstChild, n.LastChild = nil, nil
			}
		}
		r.doc, r.base = doc, base
	}
	if asJSON {
		return place{json: r.json}, nil
	}
	return place{node: r.doc}, nil
}

// isMarkdown reports whether a text of a type may be Markdown, which many servers call plain.
func isMarkdown(kind string) bool {
	return kind == "text/markdown" || kind == "text/x-markdown" || kind == "text/plain"
}

// late is a failure when the page's time is up.
func (r *reading) late() error {
	if r.ctx.Err() != nil {
		return failure.New(failure.Timeout, "taking values from the page took longer than allowed")
	}
	return nil
}

// null is the value of a field that holds nothing.
var null = jsontext.Value("null")

// Held counts the fields that hold something.
func (v Values) Held() int {
	held := 0
	for _, value := range v {
		if value.Kind() != 'n' {
			held++
		}
	}
	return held
}

// values are those of the fields in a place.
func (r *reading) values(in place, fields []field) (Values, error) {
	out := make(Values, len(fields))
	for _, f := range fields {
		v, err := r.value(in, f)
		if err != nil {
			return nil, err
		}
		if f.match != nil && !f.all && v != nil {
			whole := v
			if v, err = r.part(f, whole); err != nil {
				return nil, err
			}
			if v == nil && f.required {
				return nil, failure.New(failure.Empty, "%s is required, and %s is not in “%s”: the page has another form, or the pattern is wrong", f.name, f.match, failure.Said(begins(textOf(whole))))
			}
		}
		if v == nil {
			if v = null; f.required {
				return nil, failure.New(failure.Empty, "%s is required and matched nothing: the page has another form, or the rule is wrong", f.name)
			}
		}
		counted := v
		if f.all {
			counted = nil // its values were, one by one
		}
		if err := r.count(f.name, counted); err != nil {
			return nil, err
		}
		out[f.name] = v
	}
	return out, nil
}

// part is what a field's pattern takes of a value, nil when it is not there.
func (r *reading) part(f field, v jsontext.Value) (jsontext.Value, error) {
	text := textOf(v)
	v = quoted(f.match.Part(r.ctx, text))
	if v == nil && r.missed == nil {
		r.missed = &missed{f.match.String(), begins(text)}
	}
	return v, r.late()
}

// begins is a text that does not have a pattern, as far as it is said.
func begins(text string) string {
	const most = 100
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most-1]) + "…"
	}
	return text
}

// textOf is a value as a text: a text as it is, and any other as JSON.
func textOf(v jsontext.Value) string {
	if text, err := jsontext.AppendUnquote(nil, v); err == nil {
		return string(text)
	}
	return v.String()
}

// count adds a value to what the page gives.
func (r *reading) count(name string, v jsontext.Value) error {
	if r.size += len(name) + len(v); r.size > maxValues {
		return failure.New(failure.TooLarge, "the values are larger than %d MB together", maxValues>>20)
	}
	return nil
}

// value is that of a field in a place, nil when it holds nothing.
func (r *reading) value(in place, f field) (jsontext.Value, error) {
	if f.all {
		return r.every(in, f)
	}
	var out jsontext.Value
	err := r.find(in, f, func(v jsontext.Value) bool {
		out = v
		return v == nil && f.path != nil // an element without a text is the one that was meant
	})
	return out, err
}

// every is the list of all that a field leads to in a place, nil when there is none.
func (r *reading) every(in place, f field) (jsontext.Value, error) {
	var list []jsontext.Value
	var failed error
	err := r.find(in, f, func(v jsontext.Value) bool {
		if f.match != nil && v != nil {
			v, failed = r.part(f, v)
		}
		if v != nil && failed == nil {
			list = append(list, v)
			failed = r.count("", v)
		}
		return failed == nil
	})
	if err = cmp.Or(failed, err); err != nil || list == nil {
		return nil, err
	}
	return json.Marshal(list)
}

// find visits what a field leads to in a place, in its order, until visit wants no more: the
// values that a path leads to, and otherwise that of each element, nil for one that holds
// nothing.
func (r *reading) find(in place, f field, visit func(jsontext.Value) (more bool)) error {
	leads := func(v jsontext.Value, _ *enclosure) (bool, error) {
		v, err := clean(v)
		return err == nil && visit(v), err
	}
	switch {
	case in.node == nil && f.above:
		v, err := r.outer(in.in, f)
		if v != nil {
			visit(v)
		}
		return err
	case in.node == nil:
		_, err := r.walk(in.json, f.path, nil, leads)
		return err
	}
	look := func(n *html.Node) (bool, error) {
		if f.path != nil {
			return r.walk(held(n, f.attribute), f.path, nil, leads)
		}
		text := attribute(n, f.attribute)
		switch {
		case f.attribute != "":
		case f.selector == nil:
			text = content.TextOf(n, in.following...)
		default:
			text = content.TextOf(n)
		}
		return visit(quoted(text)), nil
	}
	switch {
	case f.selector == nil:
		_, err := look(in.node)
		return err
	case f.above:
		n, err := r.above(in.node, f.selector)
		if n != nil {
			_, err = look(n)
		}
		return err
	}
	return r.within(in, f.selector, look)
}

// outer is what a field's path leads to in the nearest value around an entry that has
// something there, nil for none.
func (r *reading) outer(in *enclosure, f field) (jsontext.Value, error) {
	for ; in != nil; in = in.in {
		v, known := in.held[f.name]
		if !known {
			_, err := r.walk(in.json, f.path, nil, func(found jsontext.Value, _ *enclosure) (bool, error) {
				var err error
				v, err = clean(found)
				return err == nil && v == nil, err
			})
			if err != nil {
				return nil, err
			}
			if in.held == nil {
				in.held = map[string]jsontext.Value{}
			}
			in.held[f.name] = v
		}
		if v != nil {
			return v, nil
		}
	}
	return nil, nil
}

// within visits the elements of a place that a selector matches, as each does.
func (r *reading) within(in place, s *content.Selector, visit func(*html.Node) (more bool, err error)) error {
	if !in.section {
		return r.each(in.node, s, visit)
	}
	more := true
	once := func(n *html.Node) (bool, error) {
		var err error
		more, err = visit(n)
		return more, err
	}
	for i := -1; i < len(in.following) && more; i++ {
		n := in.node
		if i >= 0 {
			n = in.following[i]
		}
		if s.Match(r.ctx, n) {
			if _, err := once(n); err != nil || !more {
				return err
			}
		}
		if err := r.each(n, s, once); err != nil {
			return err
		}
	}
	return r.late()
}

// each visits the elements within one that a selector matches, in the page's order,
// until visit wants no more of them.
func (r *reading) each(root *html.Node, s *content.Selector, visit func(*html.Node) (more bool, err error)) error {
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if err := r.late(); err != nil {
			return err
		}
		if s.Match(r.ctx, n) {
			if more, err := visit(n); !more || err != nil {
				return err
			}
		}
	}
	return r.late() // a match that ran out of time is none
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

// quoted is a text as JSON, nil when it is empty.
func quoted(text string) jsontext.Value {
	if text = chars.Clean(text); text == "" {
		return nil
	}
	v, _ := jsontext.AppendQuote(nil, text) // it fails only on what is no UTF-8
	return v
}

// lenient reads JSON as browsers do, which take the last of the members of one name.
var lenient = json.JoinOptions(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

// held is the JSON that an element's text or attribute is, nil when it is none.
func held(n *html.Node, name string) jsontext.Value {
	text := attribute(n, name)
	if name == "" {
		var b strings.Builder
		for c := range n.Descendants() {
			if c.Type == html.TextNode {
				b.WriteString(c.Data)
			}
		}
		text = b.String()
	}
	if v := jsontext.Value(strings.TrimSpace(text)); v.IsValid(lenient) {
		return v
	}
	return nil
}

// clean is a value on its own, written in one way. It is nil for null and an empty text.
func clean(v jsontext.Value) (jsontext.Value, error) {
	switch v.Kind() {
	case 'n':
		return nil, nil
	case '"':
		// It fails only on what is no UTF-8, which it replaces.
		text, _ := jsontext.AppendUnquote(nil, v)
		return quoted(string(text)), nil
	}
	v = v.Clone()
	if err := v.Compact(lenient); err != nil {
		return nil, err
	}
	v, err := cleanTexts(v)
	if err != nil || v.IsValid() {
		return v, err
	}
	return strict(v)
}

// cleanTexts is a value whose names and texts hold only what a text may. What is written
// some other way than webb would write it stays as it is.
func cleanTexts(v jsontext.Value) (jsontext.Value, error) {
	var out jsontext.Value
	d, from := jsontext.NewDecoder(bytes.NewBuffer(v), lenient), 0
	for {
		if d.PeekKind() != '"' {
			if _, err := d.ReadToken(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, err
			}
			continue
		}
		raw, err := d.ReadValue()
		if err != nil {
			return nil, err
		}
		text, wrong := jsontext.AppendUnquote(nil, raw) // it fails only on what is no UTF-8, which it replaces
		if clean := chars.Clean(string(text)); wrong != nil || clean != string(text) {
			end := int(d.InputOffset())
			out = append(out, v[from:end-len(raw)]...)
			out, _ = jsontext.AppendQuote(out, clean)
			from = end
		}
	}
	if from == 0 {
		return v, nil
	}
	return append(out, v[from:]...), nil
}

// maxMembers is how many members and items a value may hold that is written anew: they
// take 100 bytes each and more.
const maxMembers = 2_000_000

// strict writes a value anew that names a member twice, which no answer may hold. The
// first version of the package takes it apart: the second adds the members of one name
// together.
func strict(v jsontext.Value) (jsontext.Value, error) {
	// A comma within a text counts too.
	if bytes.Count(v, []byte(","))+bytes.Count(v, []byte("["))+bytes.Count(v, []byte("{")) > maxMembers {
		return nil, failure.New(failure.TooLarge, "the JSON names a member twice, and holds more than %d members and items, too many to put that right", maxMembers)
	}
	d := jsonv1.NewDecoder(bytes.NewReader(v))
	d.UseNumber()
	var all any
	if err := d.Decode(&all); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	e := jsonv1.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err := e.Encode(all)
	return bytes.TrimSpace(out.Bytes()), err
}

// walk visits the values a path leads to in JSON, in its order and each with what it is in,
// until visit wants no more of them. It reports whether more are wanted.
func (r *reading) walk(v jsontext.Value, p path, in *enclosure, visit func(jsontext.Value, *enclosure) (more bool, err error)) (bool, error) {
	if v == nil {
		return true, nil
	}
	if len(p) == 0 {
		return visit(v, in)
	}
	in = &enclosure{json: v, in: in}
	var last jsontext.Value
	more := true
	err := r.members(v, func(name string, at int, member jsontext.Value) (bool, error) {
		switch {
		case p[0].any:
			var err error
			more, err = r.walk(member, p[1:], in, visit)
			return more, err
		case at >= 0:
			if at != p[0].at {
				return at < p[0].at, nil
			}
			last = member
			return false, nil
		case name == p[0].name:
			last = member // the last of one name counts
		}
		return true, nil
	})
	if err != nil || last == nil {
		return more, err
	}
	return r.walk(last, p[1:], in, visit)
}

// members visits what a list or an object holds, with its position or with its name and
// -1, until visit wants no more.
func (r *reading) members(v jsontext.Value, visit func(name string, at int, member jsontext.Value) (more bool, err error)) error {
	d := jsontext.NewDecoder(bytes.NewBuffer(v), lenient)
	open, err := d.ReadToken()
	if err != nil {
		return err
	}
	if open.Kind() != '{' && open.Kind() != '[' {
		return nil
	}
	for i := 0; d.PeekKind() != '}' && d.PeekKind() != ']'; i++ {
		if err := r.late(); err != nil {
			return err
		}
		name, at := "", i
		if open.Kind() == '{' {
			token, err := d.ReadToken()
			if err != nil {
				return err
			}
			name, at = token.String(), -1
		}
		member, err := d.ReadValue()
		if err != nil {
			return err
		}
		// The decoder's own value lasts until it reads on, and this one as long as v.
		end := int(d.InputOffset())
		if more, err := visit(name, at, v[end-len(member):end]); !more || err != nil {
			return err
		}
	}
	return nil
}

// ruled takes the entries that rules describe.
func (r *reading) ruled(e *entries) error {
	key := e.key
	if key == nil {
		for _, f := range e.fields {
			key = append(key, f.name)
		}
	}
	add := func(in place) error {
		values, err := r.values(in, e.fields)
		if f := failure.Of(err); f != nil && f.Code == failure.Empty {
			return failure.New(failure.Empty, "entry %d of the list: %s", len(r.out.Entries)+1, failure.Said(f.Message))
		}
		if err != nil {
			return err
		}
		return r.add(values, key, e.key != nil)
	}
	in, err := r.whole(e.selector == nil)
	if err != nil {
		return err
	}
	if e.path == nil {
		if e.section {
			return r.sections(in.node, e.selector, add)
		}
		return r.each(in.node, e.selector, func(n *html.Node) (bool, error) { return true, add(place{node: n}) })
	}
	led := false // to something, a null or an empty list too
	items := func(v jsontext.Value, in *enclosure) (bool, error) {
		led = true
		switch v.Kind() {
		case 'n':
			return true, nil
		case '[':
			return true, r.members(v, func(_ string, _ int, item jsontext.Value) (bool, error) {
				return true, add(place{json: item, in: in})
			})
		}
		return true, add(place{json: v, in: in})
	}
	if e.selector == nil {
		_, err = r.walk(in.json, e.path, nil, items)
	} else {
		err = r.each(in.node, e.selector, func(n *html.Node) (bool, error) { return r.walk(held(n, ""), e.path, nil, items) })
	}
	if err == nil && !led {
		return failure.New(failure.Empty, "the path of the entries leads nowhere: the response has another form, or the rule is wrong")
	}
	return err
}

// add adds an entry, whose key the fields named are: every one of them, or those it has.
func (r *reading) add(values Values, key []string, every bool) error {
	at := len(r.out.Entries) + 1
	if at > maxEntries {
		return failure.New(failure.TooLarge, "the list holds more than %d entries", maxEntries)
	}
	parts, found := make([]jsontext.Value, len(key)), false
	for i, name := range key {
		v, ok := values[name]
		switch has := ok && v.Kind() != 'n'; {
		case has:
			found = true
		case every:
			return failure.New(failure.Empty, "entry %d of the list has no %s, which its key is made of", at, name)
		default:
			v = null
		}
		parts[i] = v
	}
	if !found {
		return failure.New(failure.Empty, "entry %d of the list has none of %s: the page has another form, or the rules are wrong", at, strings.Join(key, ", "))
	}
	r.out.Entries, r.out.Keys = append(r.out.Entries, values), append(r.out.Keys, joined(parts))
	return nil
}

// joined is a key of one text as it is, and any other as JSON.
func joined(parts []jsontext.Value) string {
	if len(parts) == 1 {
		return textOf(parts[0])
	}
	text := []byte("[")
	for i, p := range parts {
		if i > 0 {
			text = append(text, ',')
		}
		text = append(text, p...)
	}
	return string(append(text, ']'))
}
