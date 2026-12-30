// Command generate writes the part of the library for TypeScript that the API's description
// decides: a method for each operation, and the types of what is sent and answered
// (docs/design/typescript.md).
package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
)

//go:generate go run .

const (
	described = "../../../internal/api/openapi.json"
	written   = "../src/api.ts"
)

func main() {
	log.SetFlags(0)
	text, err := os.ReadFile(described)
	if err != nil {
		log.Fatal(err)
	}
	out, err := generate(text)
	if err != nil {
		log.Fatal(described, ": ", err)
	}
	if err := os.WriteFile(written, out, 0o644); err != nil {
		log.Fatal(err)
	}
}

// What the generator uses of a description. It is read strictly, so that a keyword which
// would change what is written is not passed over.
type (
	description struct {
		Paths      named[named[operation]] `json:"paths"`
		Components struct {
			Schemas    named[*schema]   `json:"schemas"`
			Parameters named[parameter] `json:"parameters"`
			Rest       jsontext.Value   `json:",embed"`
		} `json:"components"`
		Rest jsontext.Value `json:",embed"`
	}
	operation struct {
		ID          string      `json:"operationId"`
		Summary     string      `json:"summary"`
		Description string      `json:"description"`
		Parameters  []parameter `json:"parameters"`
		Body        struct {
			Required bool         `json:"required"`
			Content  named[media] `json:"content"`
		} `json:"requestBody"`
		Responses named[struct {
			Content named[media]   `json:"content"`
			Rest    jsontext.Value `json:",embed"`
		}] `json:"responses"`
		Tags     []string       `json:"tags"`
		Security jsontext.Value `json:"security"`
	}
	parameter struct {
		Ref         string         `json:"$ref"`
		Name        string         `json:"name"`
		In          string         `json:"in"`
		Description string         `json:"description"`
		Required    bool           `json:"required"`
		Schema      *schema        `json:"schema"`
		Example     jsontext.Value `json:"example"`
	}
	media struct {
		Schema *schema        `json:"schema"`
		Rest   jsontext.Value `json:",embed"`
	}
	schema struct {
		Ref         string         `json:"$ref"`
		Type        string         `json:"type"`
		Description string         `json:"description"`
		Properties  named[*schema] `json:"properties"`
		Required    []string       `json:"required"`
		Additional  *schema        `json:"additionalProperties"`
		Items       *schema        `json:"items"`
		AllOf       []*schema      `json:"allOf"`
		OneOf       []*schema      `json:"oneOf"`
		Enum        []string       `json:"enum"`
		Const       string         `json:"const"`
		Default     jsontext.Value `json:"default"`

		// Known, and nothing that a type says.
		Unevaluated   *bool            `json:"unevaluatedProperties"`
		MinProperties *int             `json:"minProperties"`
		MaxProperties *int             `json:"maxProperties"`
		MinItems      *int             `json:"minItems"`
		MaxItems      *int             `json:"maxItems"`
		UniqueItems   bool             `json:"uniqueItems"`
		Minimum       *float64         `json:"minimum"`
		Maximum       *float64         `json:"maximum"`
		MaxLength     *int             `json:"maxLength"`
		Pattern       string           `json:"pattern"`
		Format        string           `json:"format"`
		Examples      []jsontext.Value `json:"examples"`
	}
)

// named are the members of an object in the order they are written in, which is that of
// their use.
type named[T any] []struct {
	Name  string
	Value T
}

func (n *named[T]) UnmarshalJSONFrom(from *jsontext.Decoder) error {
	if _, err := from.ReadToken(); err != nil {
		return err
	}
	for from.PeekKind() != '}' {
		name, err := from.ReadToken()
		if err != nil {
			return err
		}
		*n = append(*n, struct {
			Name  string
			Value T
		}{Name: name.String()})
		if err := json.UnmarshalDecode(from, &(*n)[len(*n)-1].Value); err != nil {
			return err
		}
	}
	_, err := from.ReadToken()
	return err
}

func (n named[T]) get(name string) (value T, ok bool) {
	for _, m := range n {
		if m.Name == name {
			return m.Value, true
		}
	}
	return value, false
}

func nameOf(ref string) string { return ref[strings.LastIndexByte(ref, '/')+1:] }

// A generator writes one file, and keeps what it met on the way that it cannot write.
type generator struct {
	d        description
	out      strings.Builder
	sent     map[string]bool // the names of the schemas a request may hold
	answered map[string]bool // and of those an answer may
	only     bool            // what is being written is answered only
	problems []error
}

func (g *generator) problem(format string, args ...any) {
	g.problems = append(g.problems, fmt.Errorf(format, args...))
}

func (g *generator) line(format string, args ...any) { fmt.Fprintf(&g.out, format+"\n", args...) }

func generate(text []byte) ([]byte, error) {
	g := &generator{sent: map[string]bool{}, answered: map[string]bool{}}
	if err := json.Unmarshal(text, &g.d, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	g.line("// Code generated by go generate ./clients/typescript/generate; DO NOT EDIT.\n")
	g.line("import { Client, segment } from \"./client.ts\";")
	g.line("import type { Parts, RequestOptions } from \"./client.ts\";\n")
	g.line("/**\n * A webb server. Each method is an operation of its [API](https://github.com/gotry-io/webb/blob/main/docs/design/api.md).\n */")
	g.line("export class Webb extends Client {")
	var options strings.Builder
	first := true
	for _, path := range g.d.Paths {
		for _, op := range path.Value {
			if !first {
				g.line("")
			}
			first = false
			options.WriteString(g.method(strings.ToUpper(op.Name), path.Name, op.Value))
		}
	}
	g.line("}")
	g.out.WriteString(options.String())
	g.reach(&schema{Ref: "#/components/schemas/Failure"}, g.answered) // that of an error
	for _, s := range g.d.Components.Schemas {
		if g.sent[s.Name] || g.answered[s.Name] {
			g.declare(s.Name, s.Value)
		}
	}
	return []byte(g.out.String()), errors.Join(g.problems...)
}

// method writes one operation, and returns the declaration of its options.
func (g *generator) method(verb, path string, op operation) (options string) {
	title := strings.ToUpper(op.ID[:1]) + op.ID[1:]
	doc := []string{op.Summary, op.Description}
	var arguments, query []string
	route, asked := path, g.doc("", "Options of `"+op.ID+"`")+"export interface "+title+"Options extends RequestOptions {\n"
	has := map[string]bool{}
	for _, p := range op.Parameters {
		if p.Ref != "" {
			p, _ = g.d.Components.Parameters.get(nameOf(p.Ref))
		}
		if p.Schema == nil {
			g.problem("%s has a parameter without a schema", op.ID)
			continue
		}
		g.reach(p.Schema, g.sent)
		switch p.In {
		case "path":
			arguments = append(arguments, p.Name+": "+g.typeOf(p.Schema, "  "))
			route = strings.ReplaceAll(route, "{"+p.Name+"}", "${segment("+p.Name+")}")
			if p.Description != "" {
				doc = append(doc, "@param "+p.Name+" "+p.Description)
			}
		case "query":
			has[p.Name] = true
			if p.Name == "signal" || p.Name == "retries" {
				g.problem("%s has a parameter %q, which is an option of the library's own", op.ID, p.Name)
			}
			query = append(query, p.Name+": options."+p.Name)
			asked += g.doc("  ", p.Description, defaultOf(p.Schema)) + "  " + p.Name + "?: " + g.typeOf(p.Schema, "  ") + " | undefined;\n"
		default:
			g.problem("%s has a parameter in %q", op.ID, p.In)
		}
	}
	call := fmt.Sprintf("name: %q, method: %q, path: `%s`", op.ID, verb, route)
	if len(query) > 0 {
		call += ", query: { " + strings.Join(query, ", ") + " }"
		options = "\n" + asked + "}\n"
	}
	if body, ok := op.Body.Content.get("application/json"); ok {
		g.reach(body.Schema, g.sent)
		arguments = append(arguments, "request: "+g.typeOf(body.Schema, "  "))
		call += ", body: request"
	} else if len(op.Body.Content) > 0 {
		g.problem("%s is sent something else than JSON", op.ID)
	}

	kind, answer, whole := g.answer(op)
	call += fmt.Sprintf(", as: %q", kind)
	if options == "" {
		arguments = append(arguments, "options?: RequestOptions")
	} else {
		arguments = append(arguments, "options: "+title+"Options = {}")
	}
	ask, returns := "ask", "Promise<"+answer+">"
	extra := ""
	if has["cursor"] {
		key, item, endless := g.listed(op.ID, whole)
		ask, returns = "list", "Parts<"+answer+", "+item+">"
		extra = fmt.Sprintf(", { items: %q, endless: %t, waits: %t }", key, endless, has["wait"])
	}
	g.out.WriteString(g.doc("  ", doc...))
	g.line("  %s(%s): %s {", op.ID, strings.Join(arguments, ", "), returns)
	g.line("    return this.%s({ %s }, options%s);", ask, call, extra)
	g.line("  }")
	return options
}

// answer says how an operation's answer is read, as what type, and by which schema.
func (g *generator) answer(op operation) (kind, typ string, whole *schema) {
	for _, r := range op.Responses {
		if r.Name[0] != '2' {
			continue
		}
		if len(r.Value.Content) == 0 {
			return "nothing", "void", nil
		}
		content := r.Value.Content[0]
		switch {
		case content.Name == "application/json":
			g.reach(content.Value.Schema, g.answered)
			return "json", g.typeOf(content.Value.Schema, "  "), g.follow(content.Value.Schema)
		case content.Value.Schema.Format == "binary":
			return "file", "Blob", nil
		case content.Value.Schema.Type == "string":
			return "text", "string", nil
		}
	}
	g.problem("%s has no answer that can be read", op.ID)
	return "nothing", "void", nil
}

// listed says under which name an answer has a part of a list, of what, and whether the list
// goes on for good, as one does whose answers lead to a next one always.
func (g *generator) listed(id string, answer *schema) (key, item string, endless bool) {
	if answer != nil {
		for _, p := range answer.Properties {
			if p.Value.Type == "array" {
				if key != "" {
					g.problem("the answer of %s has two lists", id)
				}
				key, item = p.Name, g.typeOf(p.Value.Items, "  ")
			}
		}
		if _, ok := answer.Properties.get("next_cursor"); ok && key != "" {
			return key, item, slices.Contains(answer.Required, "next_cursor")
		}
	}
	g.problem("%s takes a cursor and answers no list", id)
	return "", "never", false
}

func (g *generator) follow(s *schema) *schema {
	if s.Ref == "" {
		return s
	}
	target, ok := g.d.Components.Schemas.get(nameOf(s.Ref))
	if !ok {
		g.problem("there is no %s", s.Ref)
		return &schema{}
	}
	return target
}

// reach notes the names of the schemas that one is made of.
func (g *generator) reach(s *schema, into map[string]bool) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		if name := nameOf(s.Ref); !into[name] {
			into[name] = true
			g.reach(g.follow(s), into)
		}
		return
	}
	for _, p := range s.Properties {
		g.reach(p.Value, into)
	}
	g.reach(s.Items, into)
	g.reach(s.Additional, into)
	for _, part := range slices.Concat(s.AllOf, s.OneOf) {
		g.reach(part, into)
	}
}

// declare writes the type of a schema that has a name.
func (g *generator) declare(name string, s *schema) {
	g.only = !g.sent[name]
	defer func() { g.only = false }()
	g.line("")
	g.out.WriteString(g.doc("", s.Description))
	if len(s.Properties) > 0 && len(s.AllOf) == 0 {
		g.line("export interface %s %s", name, g.members("", s))
		return
	}
	// An interface shows in an editor by its name, where a type made of others is spelled out.
	var parents []string
	own := &schema{}
	for _, part := range s.AllOf {
		if part.Ref != "" {
			parents = append(parents, nameOf(part.Ref))
		} else if len(part.Properties) > 0 {
			own.Properties = append(own.Properties, part.Properties...)
			own.Required = append(own.Required, part.Required...)
		} else {
			g.problem("%s is made of parts that no interface has", name)
		}
	}
	if len(parents) > 0 {
		g.line("export interface %s extends %s %s", name, strings.Join(parents, ", "), g.members("", own))
		return
	}
	g.line("export type %s = %s;", name, g.typeOf(s, ""))
}

func (g *generator) members(indent string, s *schema) string {
	var b strings.Builder
	b.WriteString("{\n")
	for _, p := range s.Properties {
		b.WriteString(g.doc(indent+"  ", p.Value.Description, defaultOf(p.Value)))
		typ := g.typeOf(p.Value, indent+"  ")
		mark := ":"
		if !slices.Contains(s.Required, p.Name) {
			mark = "?:"
			if !g.only { // so that a program can hand on what it may not have
				typ += " | undefined"
			}
		}
		fmt.Fprintf(&b, "%s  %s%s %s;\n", indent, p.Name, mark, typ)
	}
	return b.String() + indent + "}"
}

// typeOf is a schema as an expression.
func (g *generator) typeOf(s *schema, indent string) string {
	switch {
	case s.Ref != "":
		return nameOf(s.Ref)
	case len(s.OneOf) > 0:
		var types []string
		for _, one := range s.OneOf {
			types = append(types, g.typeOf(one, indent))
		}
		return strings.Join(types, " | ")
	case len(s.AllOf) > 0:
		g.problem("a type made of others needs a name")
		return "never"
	case s.Const != "":
		return fmt.Sprintf("%q", s.Const)
	case len(s.Enum) > 0:
		var values []string
		for _, v := range s.Enum {
			values = append(values, fmt.Sprintf("%q", v))
		}
		if g.only {
			// A later server may answer others. Written so, an editor still proposes these.
			values = append(values, "(string & {})")
		}
		return strings.Join(values, " | ")
	}
	switch s.Type {
	case "":
		return "unknown"
	case "string", "boolean":
		return s.Type
	case "integer", "number":
		return "number"
	case "array":
		item := g.typeOf(s.Items, indent)
		if strings.Contains(item, " | ") {
			item = "(" + item + ")"
		}
		return item + "[]"
	case "object":
		if len(s.Properties) > 0 {
			return g.members(indent, s)
		}
		if s.Additional != nil {
			return "Record<string, " + g.typeOf(s.Additional, indent) + ">"
		}
		return "Record<string, unknown>"
	}
	g.problem("the type %q is not known", s.Type)
	return "never"
}

func defaultOf(s *schema) string {
	if s.Default == nil {
		return ""
	}
	return "@default " + s.Default.String()
}

// doc is a comment of paragraphs, without the empty ones.
func (g *generator) doc(indent string, paragraphs ...string) string {
	paragraphs = slices.DeleteFunc(slices.Clone(paragraphs), func(p string) bool { return p == "" })
	if len(paragraphs) == 0 {
		return ""
	}
	text := strings.ReplaceAll(strings.Join(paragraphs, "\n\n"), "*/", `*\/`)
	if !strings.Contains(text, "\n") {
		return indent + "/** " + text + " */\n"
	}
	var b strings.Builder
	b.WriteString(indent + "/**\n")
	for line := range strings.SplitSeq(text, "\n") {
		b.WriteString(strings.TrimRight(indent+" * "+line, " ") + "\n")
	}
	return b.String() + indent + " */\n"
}
