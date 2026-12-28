package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
)

const described = "internal/api/openapi.json"

// What of OpenAPI the description of the API uses, in the order it is written in. It is
// read strictly, so that what the reference does not show is a mistake.
type (
	description struct {
		Version string `json:"openapi"`
		Info    struct {
			Title       string         `json:"title"`
			Version     string         `json:"version"`
			Summary     string         `json:"summary"`
			Description prose          `json:"description"`
			License     jsontext.Value `json:"license"`
		} `json:"info"`
		More    jsontext.Value `json:"externalDocs"`
		Servers []struct {
			URL         string `json:"url"`
			Description string `json:"description"`
		} `json:"servers"`
		Security jsontext.Value `json:"security"`
		Tags     []struct {
			Name        string `json:"name"`
			Description prose  `json:"description"`
		} `json:"tags"`
		Paths      named[named[operation]] `json:"paths"`
		Components struct {
			Schemes named[struct {
				Type        string `json:"type"`
				Scheme      string `json:"scheme"`
				Description prose  `json:"description"`
			}] `json:"securitySchemes"`
			Parameters named[parameter] `json:"parameters"`
			Headers    named[parameter] `json:"headers"`
			Examples   named[example]   `json:"examples"`
			Responses  named[response]  `json:"responses"`
			Schemas    named[schema]    `json:"schemas"`
		} `json:"components"`
	}
	operation struct {
		ID          string         `json:"operationId"`
		Tags        []string       `json:"tags"`
		Summary     string         `json:"summary"`
		Description prose          `json:"description"`
		Security    jsontext.Value `json:"security"`
		Parameters  []parameter    `json:"parameters"`
		Request     struct {
			Required bool         `json:"required"`
			Content  named[media] `json:"content"`
		} `json:"requestBody"`
		Responses named[response] `json:"responses"`
	}
	parameter struct {
		Ref         string         `json:"$ref"`
		Name        string         `json:"name"`
		In          string         `json:"in"`
		Description prose          `json:"description"`
		Required    bool           `json:"required"`
		Schema      schema         `json:"schema"`
		Example     jsontext.Value `json:"example"`
	}
	response struct {
		Ref         string           `json:"$ref"`
		Description prose            `json:"description"`
		Headers     named[parameter] `json:"headers"`
		Content     named[media]     `json:"content"`
	}
	media struct {
		Schema   schema         `json:"schema"`
		Examples named[example] `json:"examples"`
	}
	example struct {
		Ref     string         `json:"$ref"`
		Summary string         `json:"summary"`
		Value   jsontext.Value `json:"value"`
	}
	schema struct {
		Ref           string           `json:"$ref"`
		Type          string           `json:"type"`
		Description   prose            `json:"description"`
		Properties    named[schema]    `json:"properties"`
		Required      []string         `json:"required"`
		Additional    *schema          `json:"additionalProperties"`
		Unevaluated   *bool            `json:"unevaluatedProperties"`
		MinProperties *int             `json:"minProperties"`
		MaxProperties *int             `json:"maxProperties"`
		Items         *schema          `json:"items"`
		MinItems      *int             `json:"minItems"`
		MaxItems      *int             `json:"maxItems"`
		UniqueItems   bool             `json:"uniqueItems"`
		AllOf         []schema         `json:"allOf"`
		OneOf         []schema         `json:"oneOf"`
		Enum          []string         `json:"enum"`
		Const         string           `json:"const"`
		Minimum       *int             `json:"minimum"`
		Maximum       *int             `json:"maximum"`
		MaxLength     *int             `json:"maxLength"`
		Pattern       string           `json:"pattern"`
		Format        string           `json:"format"`
		Default       jsontext.Value   `json:"default"`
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

// prose is Markdown in the description, and where in the file it stands.
type prose struct {
	text  string
	place int64
}

func (p *prose) UnmarshalJSONFrom(from *jsontext.Decoder) error {
	p.place = from.InputOffset()
	return json.UnmarshalDecode(from, &p.text)
}

// find is the part of the description that a reference names.
func find[T any](w *writer, among named[T], ref string) T {
	part, ok := among.get(nameOf(ref))
	if !ok {
		w.problems = append(w.problems, fmt.Errorf("%s refers to %s, which it does not have", described, ref))
	}
	return part
}

func nameOf(ref string) string { return ref[strings.LastIndexByte(ref, '/')+1:] }

// unquoted is a value as it stands in an address: a string without its quotes.
func unquoted(v jsontext.Value) string {
	if v.Kind() != '"' {
		return string(v)
	}
	s, err := jsontext.AppendUnquote(nil, v)
	if err != nil {
		panic(err) // it has been read
	}
	return string(s)
}

// layout writes JSON as a person would: what fits on a line stands on one, after so many
// characters that are there already.
func layout(v jsontext.Value, indent string, before int) string {
	const width = 88
	line := slices.Clone(v)
	if err := line.Format(jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true), jsontext.Multiline(false)); err != nil {
		panic(err) // it has been read
	}
	if before+len(line) <= width || v.Kind() != '{' && v.Kind() != '[' {
		return string(line)
	}
	from := jsontext.NewDecoder(bytes.NewReader(v))
	open, _ := from.ReadToken()
	object := open.Kind() == '{'
	var b strings.Builder
	b.WriteString(open.String())
	for first := true; from.PeekKind() != '}' && from.PeekKind() != ']'; first = false {
		if !first {
			b.WriteByte(',')
		}
		below, name := indent+"  ", ""
		if object {
			v, _ := from.ReadValue()
			name = string(v) + ": "
		}
		value, _ := from.ReadValue()
		b.WriteString("\n" + below + name + layout(value, below, len(below+name)))
	}
	shut, _ := from.ReadToken()
	return b.String() + "\n" + indent + shut.String()
}
