package main

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// What the template of the reference is given.
type (
	reference struct {
		Server   string
		About    template.HTML
		Token    template.HTML
		Groups   []group
		Failures []answer
		Types    []kind
	}
	group struct {
		ID, Name string
		About    template.HTML
		Calls    []call
	}
	// A call is an operation of the API.
	call struct {
		ID, Name, Method, Path string
		About, Request         template.HTML
		Parameters, Options    []row
		Samples                []sample
		Answers                []answer
	}
	// A row is a parameter, an option or a member of an answer.
	row struct {
		ID, Name         string
		Type, About      template.HTML
		Limits           string
		Required         bool
		Default, Example template.HTML // code, or nothing
	}
	sample struct {
		Name            string
		Request, Answer template.HTML
	}
	answer struct {
		ID, Name, Status string
		About, Body      template.HTML
		Headers          []row
		Example          template.HTML
	}
	// A kind is a type that several operations share, or one of the forms it has.
	kind struct {
		Name         string
		About, Type  template.HTML
		Limits       string
		Members      []row
		Alternatives []kind
		Beside       template.HTML // the types whose members it has too
	}
)

// sections are the parts of the reference, and the operations in them.
func (r *reference) sections() []section {
	var all []section
	for _, g := range r.Groups {
		s := section{ID: g.ID, Title: g.Name}
		for _, c := range g.Calls {
			s.Sections = append(s.Sections, section{ID: c.ID, Title: c.Name})
		}
		all = append(all, s)
	}
	return append(all, section{ID: "errors", Title: "Errors"}, section{ID: "types", Title: "Types"})
}

// A writer makes the reference of a description.
type writer struct {
	*site
	description
	source []byte
	homes  map[string]operation // the first that takes a type of request, by the type
	linked map[string]bool      // the types that something leads to
	status map[string]string    // of the failures, by their names
}

// reference makes the API's reference of its description.
func (s *site) reference() (*reference, error) {
	source, err := fs.ReadFile(s.repository, described)
	if err != nil {
		return nil, err
	}
	w := &writer{site: s, source: source, homes: map[string]operation{}, linked: map[string]bool{}, status: map[string]string{}}
	if err := json.Unmarshal(source, &w.description, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%s: %w", described, err)
	}
	if len(w.Servers) == 0 {
		return nil, fmt.Errorf("%s names no server", described)
	}
	r := &reference{Server: w.Servers[0].URL, About: w.about(w.Info.Description)}
	for _, scheme := range w.Components.Schemes {
		r.Token += w.about(scheme.Value.Description)
	}
	shown := map[string]bool{}
	for _, tag := range w.Tags {
		g := group{ID: strings.ToLower(tag.Name), Name: tag.Name, About: w.about(tag.Description)}
		for _, route := range w.Paths {
			for _, method := range route.Value {
				if slices.Contains(method.Value.Tags, tag.Name) {
					g.Calls = append(g.Calls, w.call(strings.ToUpper(method.Name), route.Name, method.Value))
					shown[method.Value.ID] = true
				}
			}
		}
		r.Groups = append(r.Groups, g)
	}
	for _, route := range w.Paths {
		for _, method := range route.Value {
			if id := method.Value.ID; !shown[id] {
				w.problems = append(w.problems, fmt.Errorf("%s: the operation %s has none of the tags, so the reference does not show it", described, id))
			}
		}
	}
	for _, failure := range w.Components.Responses {
		r.Failures = append(r.Failures, w.failure(failure.Name, failure.Value))
	}
	r.Types = w.types()
	return r, nil
}

// about is a text of the description on its own: paragraphs, and a phrase as a sentence.
func (w *writer) about(p prose) template.HTML {
	text := w.html(p)
	if text == "" || strings.HasPrefix(string(text), "<p>") {
		return text
	}
	return "<p>" + template.HTML(strings.TrimSuffix(string(text), ".")) + ".</p>"
}

// html is Markdown of the description, with links that lead to pages.
func (w *writer) html(p prose) template.HTML {
	d := parse(described, []byte(p.text))
	d.line = 1 + bytes.Count(w.source[:p.place], []byte("\n"))
	w.follow(d, "../")
	return d.html()
}

// quoted is a value as code, if there is one.
func quoted(value jsontext.Value) template.HTML {
	if value == nil {
		return ""
	}
	return inline(string(value))
}

func (w *writer) call(method, path string, o operation) call {
	c := call{ID: o.ID, Name: o.Summary, Method: method, Path: path, About: w.about(o.Description)}
	address := w.Servers[0].URL + path
	var query []string
	for _, p := range o.Parameters {
		if p.Ref != "" {
			p = find(w, w.Components.Parameters, p.Ref)
		}
		row := w.row(o.ID, p.Name, p.Schema, p.Required)
		row.About, row.Example = w.html(p.Description), quoted(p.Example)
		c.Parameters = append(c.Parameters, row)
		switch {
		case p.In == "path":
			address = strings.Replace(address, "{"+p.Name+"}", unquoted(p.Example), 1)
		case p.Example != nil:
			query = append(query, p.Name+"="+unquoted(p.Example))
		}
	}
	if query != nil {
		address = "'" + address + "?" + strings.Join(query, "&") + "'"
	}

	var requests named[example]
	for _, content := range o.Request.Content {
		name := nameOf(content.Value.Schema.Ref)
		requests = content.Value.Examples
		if home, ok := w.homes[name]; ok {
			c.Request = template.HTML(fmt.Sprintf(`<p>The options are those of <a href="#%s">%s</a>.</p>`, home.ID, html.EscapeString(home.Summary)))
			continue
		}
		w.homes[name] = o
		form := find(w, w.Components.Schemas, content.Value.Schema.Ref)
		c.Request, c.Options = w.about(form.Description), w.rows(o.ID, w.whole(form))
	}

	var answers named[example]
	for _, r := range o.Responses {
		if r.Value.Ref != "" {
			name := nameOf(r.Value.Ref)
			w.status[name] = r.Name
			failure := find(w, w.Components.Responses, r.Value.Ref)
			c.Answers = append(c.Answers, answer{ID: "errors." + name, Status: r.Name, About: w.html(failure.Description), Headers: w.headers(failure)})
			continue
		}
		a := answer{Status: r.Name, About: w.html(r.Value.Description), Headers: w.headers(r.Value)}
		for _, content := range r.Value.Content {
			a.Body = w.typeOf(content.Value.Schema)
			for _, e := range content.Value.Examples {
				if e.Value.Ref != "" {
					e.Value = find(w, w.Components.Examples, e.Value.Ref)
				}
				answers = append(answers, e)
			}
		}
		c.Answers = append(c.Answers, a)
	}
	c.Samples = samples(method, address, requests, answers)
	return c
}

// samples put each example of a request beside the answer of the same name. The first
// ones belong together, whatever their names.
func samples(method, address string, requests, answers named[example]) []sample {
	if len(requests) == 0 {
		requests = named[example]{{}}
	}
	var all []sample
	shown := map[string]bool{}
	for i, r := range requests {
		s := sample{Name: r.Value.Summary, Request: code("bash", curl(method, address, r.Value.Value))}
		a, ok := answers.get(r.Name)
		name := r.Name
		if i == 0 && !ok && len(answers) > 0 {
			a, name, ok = answers[0].Value, answers[0].Name, true
		}
		if ok {
			s.Name, s.Answer, shown[name] = cmp.Or(s.Name, a.Summary), result(a.Value), true
		}
		all = append(all, s)
	}
	for _, a := range answers {
		if !shown[a.Name] {
			all = append(all, sample{Name: a.Value.Summary, Answer: result(a.Value.Value)})
		}
	}
	return all
}

func curl(method, address string, body jsontext.Value) string {
	b := "curl "
	if method != "GET" && (method != "POST" || body == nil) {
		b += "-X " + method + " "
	}
	b += address
	if body != nil {
		b += " -d '"
		b += strings.ReplaceAll(layout(body, "", len(b)), "'", `'\''`) + "'"
	}
	return b + "\n"
}

// result shows an answer: JSON, or the text of a file.
func result(v jsontext.Value) template.HTML {
	if v.Kind() == '"' {
		return code("", unquoted(v)+"\n")
	}
	return code("json", layout(v, "", 0)+"\n")
}

func (w *writer) headers(r response) []row {
	var rows []row
	for _, h := range r.Headers {
		p := h.Value
		if p.Ref != "" {
			p = find(w, w.Components.Headers, p.Ref)
		}
		rows = append(rows, row{Name: h.Name, About: w.html(p.Description)})
	}
	return rows
}

func (w *writer) failure(name string, r response) answer {
	a := answer{ID: "errors." + name, Name: words(name), Status: w.status[name], About: w.about(r.Description), Headers: w.headers(r)}
	var lines []string
	for _, content := range r.Content {
		w.link(nameOf(content.Value.Schema.Ref)) // so that its type is shown
		for _, e := range content.Value.Examples {
			lines = append(lines, layout(e.Value.Value, "", 0)+"\n")
		}
	}
	a.Example = code("json", strings.Join(lines, ""))
	return a
}

// words are those a name such as UnknownCrawl is made of.
func words(name string) string {
	return strings.ToLower(strings.TrimSpace(capital.ReplaceAllString(name, " $0")))
}

var capital = regexp.MustCompile(`[A-Z]`)

// whole is a type with the members of all it is made of.
func (w *writer) whole(s schema) schema {
	if s.Ref != "" {
		return w.whole(find(w, w.Components.Schemas, s.Ref))
	}
	for _, part := range s.AllOf {
		part = w.whole(part)
		s.Properties = append(s.Properties, part.Properties...)
		s.Required = append(s.Required, part.Required...)
	}
	s.AllOf = nil
	return s
}

// rows are the members of a type. Those of a member that has no type of its own follow
// it, under both names.
func (w *writer) rows(id string, s schema) []row {
	var rows []row
	for _, member := range s.Properties {
		r := w.row(id, member.Name, member.Value, slices.Contains(s.Required, member.Name))
		rows = append(rows, r)
		inner := member.Value
		if inner.Items != nil {
			inner = *inner.Items
		}
		for _, below := range w.rows(r.ID, inner) {
			below.Name = member.Name + "." + below.Name
			rows = append(rows, below)
		}
	}
	return rows
}

func (w *writer) row(id, name string, s schema, required bool) row {
	r := row{ID: id + "." + name, Name: name, Type: w.typeOf(s), Limits: limits(s), Required: required, Default: quoted(s.Default)}
	about := s.Description
	if about.text == "" && s.Ref != "" {
		about = find(w, w.Components.Schemas, s.Ref).Description
	}
	r.About = w.html(about)
	if len(s.Examples) > 0 {
		r.Example = quoted(s.Examples[0])
	}
	return r
}

// duration is how the description writes one.
const duration = `^([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+$`

// typeOf says what a value is. A type with a name is said by a link to it.
func (w *writer) typeOf(s schema) template.HTML {
	several := func(s schema) template.HTML {
		one := w.typeOf(s)
		if string(one) == s.Type {
			return one + "s"
		}
		return one
	}
	var forms []string
	switch {
	case s.Ref != "":
		return w.link(nameOf(s.Ref))
	case s.OneOf != nil:
		for _, form := range s.OneOf {
			forms = append(forms, string(w.typeOf(form)))
		}
		return template.HTML(strings.Join(forms, " or "))
	case s.Items != nil:
		return "list of " + several(*s.Items)
	case s.Additional != nil && s.Additional.Ref+s.Additional.Type != "":
		return "object of " + several(*s.Additional)
	case s.Enum != nil:
		for _, value := range s.Enum {
			forms = append(forms, string(inline(value)))
		}
		return template.HTML(strings.Join(forms, ", "))
	case s.Const != "":
		return inline(s.Const)
	case s.Pattern == duration:
		return "duration"
	case s.Format == "date-time":
		return "time"
	case s.Format == "binary":
		return "file"
	}
	return template.HTML(html.EscapeString(cmp.Or(s.Type, "any value")))
}

func (w *writer) link(name string) template.HTML {
	id := name
	if home, ok := w.homes[name]; ok {
		id = home.ID
	} else {
		w.linked[name] = true
	}
	return template.HTML(fmt.Sprintf(`<a href="#%s">%s</a>`, id, html.EscapeString(name)))
}

// limits says which values of a type are taken.
func limits(s schema) string {
	between := func(low, high *int, of string) string {
		switch {
		case low != nil && high != nil:
			return number(*low) + " to " + number(*high) + of
		case high != nil:
			return "at most " + number(*high) + of
		case low != nil:
			return "at least " + number(*low) + of
		}
		return ""
	}
	all := []string{between(s.Minimum, s.Maximum, ""), between(nil, s.MaxLength, " characters"), between(s.MinItems, s.MaxItems, ""), between(s.MinProperties, s.MaxProperties, "")}
	if s.UniqueItems {
		all = append(all, "each once")
	}
	if s.Items != nil {
		if of := limits(*s.Items); of != "" {
			all = append(all, "each "+of)
		}
	}
	return strings.Join(slices.DeleteFunc(all, func(s string) bool { return s == "" }), ", ")
}

// number writes 100000 as 100,000.
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// types are those that something leads to, in the order of the description.
func (w *writer) types() []kind {
	made := map[string]kind{}
	for len(made) < len(w.linked) {
		for _, name := range slices.Sorted(maps.Keys(w.linked)) {
			if _, ok := made[name]; !ok {
				made[name] = w.kind(name, find(w, w.Components.Schemas, name))
			}
		}
	}
	var all []kind
	for _, s := range w.Components.Schemas {
		if k, ok := made[s.Name]; ok {
			all = append(all, k)
		}
	}
	return all
}

func (w *writer) kind(name string, s schema) kind {
	k := kind{Name: name, About: w.about(s.Description), Limits: limits(s), Members: w.rows(name, s)}
	var beside []string
	for _, part := range s.AllOf {
		if part.Ref != "" {
			beside = append(beside, string(w.link(nameOf(part.Ref))))
		}
		k.Members = append(k.Members, w.rows(name, part)...)
	}
	k.Beside = template.HTML(strings.Join(beside, " and "))
	for _, form := range s.OneOf {
		k.Alternatives = append(k.Alternatives, w.kind(name, form))
	}
	if k.Members == nil && k.Alternatives == nil {
		k.Type = w.typeOf(s)
	}
	for _, value := range s.Enum { // a list of what the values mean leads to each
		k.About = template.HTML(strings.Replace(string(k.About), "<li><code>"+value+"</code>", `<li id="`+name+"."+value+`"><code>`+value+"</code>", 1))
	}
	return k
}
