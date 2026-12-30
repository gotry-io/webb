package main

import (
	"os"
	"strings"
	"testing"
)

func TestTheLibraryHasWhatTheDescriptionSays(t *testing.T) {
	text, err := os.ReadFile(described)
	if err != nil {
		t.Fatal(err)
	}
	want, err := generate(text)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(written); err != nil || string(got) != string(want) {
		t.Errorf("clients/typescript/src/api.ts is not what internal/api/openapi.json says now (%v); run: go generate ./clients/typescript/generate", err)
	}
}

// about is a description with one operation, whose parts are given.
func about(operation, schemas string) []byte {
	return []byte(`{"openapi": "3.1.0", "paths": {"/v1/things/{id}": {"get": {"operationId": "listThings", ` + operation + `}}},
		"components": {"schemas": {"Failure": {"type": "object", "properties": {"code": {"type": "string", "enum": ["busy"]}}, "required": ["code"]}, ` + schemas + `}}}`)
}

const things = `"ThingList": {"type": "object", "properties": {
	"things": {"type": "array", "items": {"$ref": "#/components/schemas/Thing"}}, "next_cursor": {"type": "string"}}, "required": ["things"]},
	"Thing": {"type": "object", "description": "A thing, by */*", "properties": {
		"kind": {"type": "string", "enum": ["a", "b"]}, "size": {"type": "integer", "description": "How large it is"},
		"parts": {"type": "array", "items": {"oneOf": [{"type": "string"}, {"$ref": "#/components/schemas/Rule"}]}}}, "required": ["kind"]},
	"Rule": {"type": "object", "properties": {"mode": {"type": "string", "enum": ["x", "y"], "default": "x"}, "any": {}}},
	"Unused": {"type": "string"}`

func TestWhatIsWritten(t *testing.T) {
	out, err := generate(about(`"summary": "List them", "parameters": [
		{"name": "id", "in": "path", "required": true, "description": "Whose", "schema": {"type": "string"}},
		{"name": "cursor", "in": "query", "schema": {"type": "string"}},
		{"name": "rule", "in": "query", "description": "Which", "schema": {"$ref": "#/components/schemas/Rule"}}],
		"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/ThingList"}}}}, "404": {}}`, things))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  /**\n   * List them\n   *\n   * @param id Whose\n   */\n  listThings(id: string, options: ListThingsOptions = {}): Parts<ThingList, Thing> {\n",
		"path: `/v1/things/${segment(id)}`, query: { cursor: options.cursor, rule: options.rule }, as: \"json\" }, options, { items: \"things\", endless: false, waits: false });",
		"export interface ListThingsOptions extends RequestOptions {\n  cursor?: string | undefined;\n  /** Which */\n  rule?: Rule | undefined;\n}\n",
		// What is answered has room for values of a later server, and what is sent has not.
		"/** A thing, by *\\/* */\nexport interface Thing {\n  kind: \"a\" | \"b\" | (string & {});\n  /** How large it is */\n  size?: number;\n  parts?: (string | Rule)[];\n}\n",
		"export interface Rule {\n  /** @default \"x\" */\n  mode?: \"x\" | \"y\" | undefined;\n  any?: unknown | undefined;\n}\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("this is missing:\n%s\nin:\n%s", want, out)
		}
	}
	if strings.Contains(string(out), "Unused") {
		t.Error("a type that no operation uses is written")
	}
}

func TestWhatTheGeneratorDoesNotKnowIsAnError(t *testing.T) {
	const answer = `"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}}}`
	for name, c := range map[string]struct{ operation, schemas, want string }{
		"a keyword":            {answer, `"Thing": {"type": "object", "patternProperties": {}}`, "patternProperties"},
		"a type":               {answer, `"Thing": {"type": "null"}`, `the type "null" is not known`},
		"a schema":             {answer, `"Other": {"type": "string"}`, "there is no #/components/schemas/Thing"},
		"a parameter's place":  {`"parameters": [{"name": "a", "in": "header", "schema": {"type": "string"}}], ` + answer, things, `in "header"`},
		"an option of its own": {`"parameters": [{"name": "signal", "in": "query", "schema": {"type": "string"}}], ` + answer, things, "option of the library's own"},
		"a list":               {`"parameters": [{"name": "cursor", "in": "query", "schema": {"type": "string"}}], ` + answer, things, "answers no list"},
		"an answer":            {`"responses": {"200": {"content": {"text/csv": {"schema": {"type": "array"}}}}}`, things, "no answer that can be read"},
	} {
		if _, err := generate(about(c.operation, c.schemas)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error with %q", name, err, c.want)
		}
	}
}
