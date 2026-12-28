package main

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

// shop is a description with one of each: what others are made of, named and shared
// parts, and examples that belong together.
const shop = `{
"openapi": "3.1.1",
"servers": [{"url": "http://127.0.0.1:9322"}],
"tags": [{"name": "Lamps", "description": "What gives light"}],
"paths": {
	"/v1/lamps": {"post": {
		"operationId": "addLamp", "tags": ["Lamps"], "summary": "Add a lamp", "description": "Adds a lamp, as the [guide](https://github.com/gotry-io/webb/blob/main/docs/guide.md#read-a-page) says.",
		"requestBody": {"content": {"application/json": {
			"schema": {"$ref": "#/components/schemas/NewLamp", "unevaluatedProperties": false},
			"examples": {
				"arc": {"summary": "A lamp that isn't cheap", "value": {"name": "Arc", "size": {"height": 48}}},
				"bare": {"summary": "A name alone", "value": {"name": "it's"}},
				"red": {"summary": "A red one", "value": {"name": "Red"}}
			}}}},
		"responses": {
			"201": {"description": "It was added", "headers": {"Location": {"$ref": "#/components/headers/Location"}}, "content": {"application/json": {
				"schema": {"$ref": "#/components/schemas/Lamp"},
				"examples": {"added": {"value": {"name": "Arc", "state": "on"}}, "red": {"value": {"name": "Red", "state": "off"}}, "broken": {"summary": "One that broke", "value": {"name": "Broken", "state": "off"}}}}}},
			"422": {"$ref": "#/components/responses/NotALamp"}
		}}},
	"/v1/lamps/{name}": {"put": {
		"operationId": "putLamp", "tags": ["Lamps"], "summary": "Write a lamp",
		"parameters": [{"$ref": "#/components/parameters/Name"}, {"name": "on", "in": "query", "schema": {"type": "boolean", "default": false}, "example": true}],
		"requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/NewLamp"}}}},
		"responses": {"200": {"description": "The picture", "content": {"*/*": {"schema": {"type": "string", "format": "binary"}, "examples": {"one": {"value": "<svg/>"}}}}}}
	}}
},
"components": {
	"parameters": {"Name": {"name": "name", "in": "path", "required": true, "description": "The lamp's name", "schema": {"type": "string"}, "example": "arc"}},
	"headers": {"Location": {"description": "Where it is", "schema": {"type": "string"}}},
	"responses": {"NotALamp": {"description": "This gives no light", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Mistake"}, "examples": {"chair": {"value": {"code": "chair"}}}}}}},
	"schemas": {
		"Size": {"type": "object", "properties": {"height": {"type": "integer", "minimum": 1, "maximum": 10000, "description": "In centimeters"}}},
		"NewLamp": {"description": "A lamp to add", "allOf": [
			{"type": "object", "properties": {"name": {"type": "string", "maxLength": 100}}, "required": ["name"]},
			{"$ref": "#/components/schemas/Options"}]},
		"Options": {"type": "object", "properties": {
			"size": {"$ref": "#/components/schemas/Size", "description": "How big it is"},
			"colors": {"type": "array", "maxItems": 3, "uniqueItems": true, "items": {"type": "string", "maxLength": 20}, "default": ["white"], "examples": [["red", "blue"]]},
			"parts": {"type": "array", "items": {"type": "object", "properties": {"weight": {"type": "integer"}}, "required": ["weight"]}},
			"rules": {"type": "object", "additionalProperties": {"$ref": "#/components/schemas/Rule"}},
			"dimmed": {"type": "string", "pattern": "^([0-9]+(\\.[0-9]+)?(ns|us|ms|s|m|h))+$"}}},
		"Rule": {"description": "A text, or an object", "oneOf": [{"type": "string"}, {"type": "object", "properties": {"when": {"type": "string", "format": "date-time"}}}]},
		"Lamp": {"description": "A lamp as it is", "allOf": [{"$ref": "#/components/schemas/NewLamp"}, {"type": "object", "properties": {"state": {"$ref": "#/components/schemas/State"}}}]},
		"State": {"type": "string", "enum": ["on", "off"], "description": "Whether it gives light:\n\n- \u0060on\u0060: it does\n- \u0060off\u0060: it does not"},
		"Mistake": {"type": "object", "properties": {"code": {"type": "string"}}},
		"Unused": {"type": "object"}
	}
}}`

func TestTheReference(t *testing.T) {
	files, err := build(repository(map[string]string{described: shop}), "")
	if err != nil {
		t.Fatal(err)
	}
	text := string(files["api/index.html"])
	for what, parts := range map[string][]string{
		"operations by tag": {`<h2 id="lamps">Lamps`, "<p>What gives light.</p>", `<h3 id="addLamp">Add a lamp`, "<b>POST</b> <code>/v1/lamps</code>",
			`<li><a href="#lamps">Lamps</a><ul>` + "\n" + `<li><a href="#addLamp">Add a lamp</a></li>`},
		"links to pages": {`<p>Adds a lamp, as the <a href="../guide/#read-a-page">guide</a> says.</p>`},
		"options of all the parts": {"<p>A lamp to add.</p>",
			`<tr id="addLamp.name"><td><code>name</code>`, `<td>string, at most 100 characters, required</td>`,
			`<tr id="addLamp.size"><td><code>size</code>`, `<td><a href="#Size">Size</a></td><td>How big it is</td>`,
			`<td>list of strings, at most 3, each once, each at most 20 characters, default <code>["white"]</code></td><td>Example: <code>["red", "blue"]</code></td>`,
			`<td>object of <a href="#Rule">Rule</a></td>`, `<td>duration</td>`},
		"members of a member": {`<tr id="addLamp.parts.weight"><td><code>parts.weight</code>`},
		"options once":        {`<p>The options are those of <a href="#addLamp">Add a lamp</a>.</p>`},
		"an example with its answer": {`<code class="language-bash">curl http://127.0.0.1:9322/v1/lamps -d '{"name": "Arc", "size": {"height": 48}}'` + "\n</code></pre>\n" +
			`<pre class="output" tabindex="0"><code class="language-json">{"name": "Arc", "state": "on"}`},
		"an answer by its name": {`<summary>A red one</summary>`, `-d '{"name": "Red"}'` + "\n</code></pre>\n" + `<pre class="output" tabindex="0"><code class="language-json">{"name": "Red", "state": "off"}`},
		"an answer of its own":  {"<summary>One that broke</summary>"},
		"a quote in a command":  {`-d '{"name": "it'\''s"}'`},
		"parameters":            {`curl -X PUT 'http://127.0.0.1:9322/v1/lamps/arc?on=true'`, `<tr id="putLamp.name"><td><code>name</code>`, `<td>string, required</td><td>The lamp's name. Example: <code>"arc"</code></td>`},
		"an answer as a file":   {"The picture: file", `<code>&lt;svg/&gt;`},
		"answers":               {`<td>201</td><td>It was added: <a href="#Lamp">Lamp</a>. With the header <code>Location</code>: Where it is</td>`, `<a href="#errors.NotALamp">422</a></td><td>This gives no light</td>`},
		"errors":                {`<h3 id="errors.NotALamp">422 not a lamp`, `{"code": "chair"}`},
		"types": {`<h3 id="Size">Size`, "integer, 1 to 10,000", `<h3 id="Rule">Rule`, "<p>Type: string</p>", `<tr id="Rule.when">`, "<td>time</td>",
			`<h3 id="State">State`, `<li id="State.off"><code>off</code>: it does not</li>`, "<p>Type: <code>on</code>, <code>off</code></p>"},
		"a type made of another": {`<p>It has what <a href="#addLamp">NewLamp</a> has, and:</p>`, `<tr id="Lamp.state">`, `<td><a href="#State">State</a></td>`},
	} {
		for _, part := range parts {
			if !strings.Contains(text, part) {
				t.Errorf("%s: there is no %s", what, part)
			}
		}
	}
	for _, id := range []string{`id="Unused"`, `id="NewLamp"`, `id="Options"`} {
		if strings.Contains(text, id) {
			t.Errorf("nothing leads to the type with %s, and it is shown", id)
		}
	}
}

func TestLayout(t *testing.T) {
	long := strings.Repeat("a", 60)
	for in, want := range map[string]string{
		`{}`:                         `{}`,
		`{"a":[1,2],"b":{"c":null}}`: `{"a": [1, 2], "b": {"c": null}}`,
		`"` + long + long + `"`:      `"` + long + long + `"`,
		`{"z":"` + long + `","a":[1,"` + long + `"]}`: "{\n  \"z\": \"" + long + "\",\n  \"a\": [1, \"" + long + "\"]\n}",
		`{"a":{"b":["` + long + `","` + long + `"]}}`: "{\n  \"a\": {\n    \"b\": [\n      \"" + long + "\",\n      \"" + long + "\"\n    ]\n  }\n}",
	} {
		if got := layout(jsontext.Value(in), "", 0); got != want {
			t.Errorf("%s is written\n%s\nand not\n%s", in, got, want)
		}
	}
	if got := layout(jsontext.Value(`{"a": 1}`), "", 85); got != "{\n  \"a\": 1\n}" {
		t.Errorf("after 85 characters, 8 more are written as %s", got)
	}
}
