package main

import (
	"html"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const smallest = `{"openapi": "3.1.1", "servers": [{"url": "http://127.0.0.1:9322"}]}`

// repository is one with these files, and the few that every one has.
func repository(files map[string]string) fs.FS {
	all := fstest.MapFS{
		"README.md":       {Data: []byte("# webb\n\n> webb reads the web for you.\n\n## Install\n")},
		"docs/README.md":  {Data: []byte("# Documentation\n\n| Document | Contents |\n|---|---|\n| [guide.md](guide.md) | The way *in* |\n")},
		"docs/guide.md":   {Data: []byte("# Guide\n\n## Read a page\n")},
		described:         {Data: []byte(smallest)},
		"cmd/webb/run.go": {Data: []byte("package main\n")},
	}
	for name, text := range files {
		all[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return all
}

func TestLinksLeadToPages(t *testing.T) {
	const from = "docs/design/reading.md"
	for link, want := range map[string]struct{ page, markdown string }{
		"#limits":                       {"#limits", "#limits"},
		"api.md":                        {"../../design/api/", "api.md"},
		"api.md#errors":                 {"../../design/api/#errors", "api.md#errors"},
		"../guide.md#read-a-page":       {"../../guide/#read-a-page", "../guide.md#read-a-page"},
		"README.md":                     {"../../design/", "README.md"},
		"../../README.md#install":       {source + "README.md#install", source + "README.md#install"},
		"../README.md":                  {source + "docs/README.md", source + "docs/README.md"},
		"../../cmd/webb/run.go":         {source + "cmd/webb/run.go", source + "cmd/webb/run.go"},
		source + "docs/guide.md":        {"../../guide/", source + "docs/guide.md"},
		source + "cmd/webb/run.go":      {source + "cmd/webb/run.go", source + "cmd/webb/run.go"},
		"https://example.com/a.md#b":    {"https://example.com/a.md#b", "https://example.com/a.md#b"},
		"mailto:security@example.com":   {"mailto:security@example.com", "mailto:security@example.com"},
		"https://github.com/gotry-io/x": {"https://github.com/gotry-io/x", "https://github.com/gotry-io/x"},
	} {
		files, err := build(repository(map[string]string{
			from:                    "# Reading\n\n[Before](api.md), [this](" + link + ") and [after](../../README.md).\n\n## Limits\n",
			"docs/design/api.md":    "# API\n\n## Errors\n",
			"docs/design/README.md": "# Design\n",
		}), "")
		if err != nil {
			t.Errorf("%s: %v", link, err)
			continue
		}
		has(t, string(files["design/reading/index.html"]), `<a href="`+want.page+`">this</a>`)
		has(t, string(files["design/reading.md"]), "[Before](api.md), [this]("+want.markdown+") and [after]("+source+"README.md).\n")
	}
}

// The documents name each other by their files, which a reader of the website never sees.
func TestADocumentIsNamedByItsTitle(t *testing.T) {
	files, err := build(repository(map[string]string{
		"docs/design/a.md": "# A\n\n[../guide.md](../guide.md), [docs/guide.md](../guide.md#read-a-page), [`guide.md`](../guide.md), [the way in](../guide.md), [README.md](../../README.md).\n",
	}), "")
	if err != nil {
		t.Fatal(err)
	}
	has(t, string(files["design/a/index.html"]), `<p><a href="../../guide/">Guide</a>, <a href="../../guide/#read-a-page">Guide</a>, <a href="../../guide/">Guide</a>, `+
		`<a href="../../guide/">the way in</a>, <a href="`+source+`README.md">README.md</a>.</p>`)
	has(t, string(files["design/a.md"]), "[../guide.md](../guide.md), [docs/guide.md](../guide.md#read-a-page)")
}

func TestMistakesHaveTheirPlace(t *testing.T) {
	for name, c := range map[string]struct {
		file, text string
		want       string
	}{
		"no file":                 {"docs/a.md", "# A\n\nSee\n[b](b.md).\n", "docs/a.md:4: the link b.md leads to docs/b.md, which is not there"},
		"no file outside docs":    {"docs/a.md", "# A\n\n[b](../cmd/b.go)\n", "docs/a.md:3: the link ../cmd/b.go leads to cmd/b.go, which is not there"},
		"outside the repository":  {"docs/a.md", "# A\n\n[b](../../b.md)\n", "docs/a.md:3: the link ../../b.md leads to ../b.md, which is not there"},
		"no section":              {"docs/a.md", "# A\n\n[b](guide.md#start)\n", "docs/a.md:3: the link guide.md#start leads to a section that docs/guide.md does not have"},
		"no section of its own":   {"docs/a.md", "# A\n\n- [b](#b)\n", "docs/a.md:3: the link #b leads to a section that docs/a.md does not have"},
		"no section beside docs":  {"docs/a.md", "# A\n\n[b](../README.md#use)\n", "docs/a.md:3: the link ../README.md#use leads to a section that README.md does not have"},
		"in a file beside docs":   {"CONTRIBUTING.md", "# A\n\n[b](docs/b.md)\n", "CONTRIBUTING.md:3: the link docs/b.md leads to docs/b.md, which is not there"},
		"an address on GitHub":    {"docs/a.md", "# A\n\n[b](" + source + "docs/b.md)\n", "docs/a.md:3: the link " + source + "docs/b.md leads to docs/b.md, which is not there"},
		"no title":                {"docs/a.md", "Text.\n\n## Section\n", "docs/a.md:1: the document has no title"},
		"a picture":               {"docs/a.md", "# A\n\n![a lamp](https://example.com/lamp.png)\n", "docs/a.md:3: the website shows no pictures and no HTML of a document"},
		"HTML":                    {"docs/a.md", "# A\n\nText\n\n<table>\n</table>\n", "docs/a.md:5: the website shows no pictures and no HTML of a document"},
		"in the description":      {described, "{\"openapi\": \"3.1.1\",\n\"info\": {\n\"description\": \"One\\n\\n[b](" + source + "docs/b.md)\"},\n\"servers\": [{\"url\": \"http://127.0.0.1:9322\"}]}", described + ":3: the link " + source + "docs/b.md leads to docs/b.md, which is not there"},
		"an unknown keyword":      {described, `{"openapi": "3.1.1", "webhooks": {}}`, `unknown object member name "webhooks"`},
		"a reference to nothing":  {described, `{"openapi": "3.1.1", "servers": [{"url": "http://127.0.0.1:9322"}], "tags": [{"name": "Reading"}], "paths": {"/a": {"get": {"tags": ["Reading"], "responses": {"200": {"$ref": "#/components/responses/Read"}}}}}}`, described + ` refers to #/components/responses/Read, which it does not have`},
		"an operation nowhere":    {described, `{"openapi": "3.1.1", "servers": [{"url": "http://127.0.0.1:9322"}], "tags": [{"name": "Reading"}], "paths": {"/a": {"get": {"operationId": "read", "tags": ["reading"]}}}}`, described + `: the operation read has none of the tags`},
		"a description of nobody": {described, `{"openapi": "3.1.1"}`, described + ` names no server`},
	} {
		_, err := build(repository(map[string]string{c.file: c.text}), "")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: the error is\n%v\nand not\n%s", name, err, c.want)
		}
	}
}

func TestAllMistakesAreNamedAtOnce(t *testing.T) {
	_, err := build(repository(map[string]string{"docs/a.md": "[b](b.md)\n[c](c.md)\n", "docs/z.md": "# Z\n\n[b](b.md)\n"}), "")
	if err == nil || strings.Count(err.Error(), "\n") != 3 {
		t.Errorf("there are four mistakes, and the error is\n%v", err)
	}
}

func TestTheListForLanguageModels(t *testing.T) {
	files, err := build(repository(map[string]string{
		"docs/recipes/README.md": "# Recipes\n",
		"docs/recipes/watch.md":  "# Watch\n\n## A price falls\n\n## A new release\n",
		"docs/adr/README.md":     "# Decisions\n\n| No. | Decision |\n|---|---|\n| [0001](0001-go.md) | Go |\n",
		"docs/adr/0001-go.md":    "# 0001. Go\n",
		"docs/design/README.md":  "# Design\n",
	}), "https://webb.example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := `# webb

> webb reads the web for you.

## Using webb

- [Guide](https://webb.example.com/guide.md): The way in
- [Recipes](https://webb.example.com/recipes/README.md)
- [Watch](https://webb.example.com/recipes/watch.md): A price falls; A new release
- [The HTTP API in OpenAPI](https://webb.example.com/openapi.json): Every operation, with its options, examples, answers and errors

## How it works

- [Design](https://webb.example.com/design/README.md)

## Why it is so

- [0001. Go](https://webb.example.com/adr/0001-go.md)
- [Decisions](https://webb.example.com/adr/README.md)
`
	if got := string(files["llms.txt"]); got != want {
		t.Errorf("llms.txt is\n%s\nand not\n%s", got, want)
	}
}

func TestTheAddressOfTheWebsite(t *testing.T) {
	for address, want := range map[string]struct{ guide, home string }{
		"":                              {"", "/"},
		"https://webb.example.com":      {"https://webb.example.com/guide/", "/"},
		"https://example.com/projects/": {"https://example.com/projects/guide/", "/projects/"},
	} {
		files, err := build(repository(nil), address)
		if err != nil {
			t.Fatal(err)
		}
		list, listed := files["sitemap.xml"]
		if listed != (address != "") {
			t.Errorf("%q: there is a sitemap: %t", address, listed)
		}
		if address != "" {
			has(t, string(list), "<loc>"+want.guide+"</loc>")
			has(t, string(files["guide/index.html"]), `<link rel="canonical" href="`+want.guide+`">`)
		} else if strings.Contains(string(files["guide/index.html"]), "canonical") {
			t.Error("a page names an address that nobody gave")
		}
		has(t, string(files["404.html"]), `href="`+want.home+`guide/"`, `href="`+want.home+`style.css"`)
	}
	for _, address := range []string{"webb.example.com", "ftp://example.com", "https://example.com/?a", "https://"} {
		if _, err := build(repository(nil), address); err == nil {
			t.Errorf("%q is taken for the address of a website", address)
		}
	}
}

var (
	links   = regexp.MustCompile(` (?:href|src)="([^"]*)"`)
	ids     = regexp.MustCompile(` id="([^"]*)"`)
	loaded  = regexp.MustCompile(`<(script|iframe|object|embed)\b|<(?:img|link)[^>]*="(?:https?:)?//|@import|url\(["']?(?:https?:)?//`)
	written = regexp.MustCompile(`\]\(([^)\s]+)\)`)
)

// This is the website of this repository, as it would be published.
func TestTheWebsite(t *testing.T) {
	repository := os.DirFS("..")
	files, err := build(repository, "")
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]map[string]bool{}
	for name, text := range files {
		if loaded.Match(text) && !strings.HasSuffix(name, ".md") {
			t.Errorf("%s runs a script, or loads something from another host: %s", name, loaded.Find(text))
		}
		anchors[name] = map[string]bool{}
		for _, id := range ids.FindAllSubmatch(text, -1) {
			if strings.HasSuffix(name, ".html") && anchors[name][string(id[1])] {
				t.Errorf("%s has two places called %s", name, id[1])
			}
			anchors[name][string(id[1])] = true
		}
	}
	follow := func(from, link string) {
		file, anchor, _ := strings.Cut(html.UnescapeString(link), "#")
		if strings.Contains(file, ":") {
			return
		}
		to := path.Join(path.Dir(from), file)
		if from == "404.html" {
			to = strings.TrimPrefix(file, "/")
		}
		if file == "" {
			to = from
		} else if to == "" || to == "." || strings.HasSuffix(file, "/") {
			to = path.Join(to, "index.html")
		}
		switch {
		case files[to] == nil:
			t.Errorf("%s has a link to %s, and there is no %s", from, link, to)
		case strings.HasSuffix(to, ".html") && anchor != "" && !anchors[to][anchor]:
			t.Errorf("%s has a link to %s, and %s has no such place", from, link, to)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		switch path.Ext(name) {
		case ".html":
			for _, link := range links.FindAllSubmatch(files[name], -1) {
				follow(name, string(link[1]))
			}
		case ".md", ".txt":
			for _, link := range written.FindAllSubmatch(files[name], -1) {
				if to := string(link[1]); strings.HasSuffix(to, ".md") || strings.Contains(to, ".md#") {
					follow(name, to)
				}
			}
		}
	}

	documents, err := fs.Glob(repository, "docs/*/*.md")
	if err != nil || len(documents) < 20 {
		t.Fatalf("only %d documents were found: %v", len(documents), err)
	}
	for _, file := range documents {
		at, _ := place(file)
		if files[at+"index.html"] == nil || files[strings.TrimPrefix(file, "docs/")] == nil {
			t.Errorf("%s is not on the website", file)
		}
		if !strings.Contains(string(files["llms.txt"]), "("+strings.TrimPrefix(file, "docs/")+")") {
			t.Errorf("llms.txt does not list %s", file)
		}
	}
}
