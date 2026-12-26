package main

import (
	"strings"
	"testing"
)

// The same documents are read on GitHub, so a link to a section has to work there and
// on the website. The anchors here are those GitHub gives these headings.
func TestAnchorsAreGitHubs(t *testing.T) {
	text := `# Guide
## 1. Install webb
## A price falls, or a product is back
## Coming from changedetection.io
## ` + "`notify_when`: what counts" + `
## What's new?
## C++ / C#
## Zürich, 東京 and Ⅷ
## Read *both* [ways](x.md)
## Q&amp;A
## Options
## Options
## Options-1
### Options
`
	want := []string{"guide", "1-install-webb", "a-price-falls-or-a-product-is-back", "coming-from-changedetectionio", "notify_when-what-counts", "whats-new", "c--c", "zürich-東京-and-", "read-both-ways", "qa", "options", "options-1", "options-1-1", "options-2"}
	got := parse("guide.md", []byte(text)).anchors
	for _, id := range want {
		if !got[id] {
			t.Errorf("there is no anchor %q among %v", id, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d anchors, want %d: %v", len(got), len(want), got)
	}
}

func TestADocument(t *testing.T) {
	d := parse("guide.md", []byte("# The `webb` guide\n\nHello.\n\n## Read a *page*\n\n### Below\n\n```bash\n# no heading\n```\n"))
	if d.title != "The webb guide" {
		t.Errorf("the title is %q", d.title)
	}
	if len(d.sections) != 1 || d.sections[0].ID != "read-a-page" || d.sections[0].Title != "Read a page" {
		t.Errorf("the sections are %v", d.sections)
	}
	has(t, string(d.html()), "<p>Hello.</p>", `<h2 id="read-a-page">Read a <em>page</em> <a class="here" href="#read-a-page"`, `<h3 id="below">`)
	if strings.Contains(string(d.html()), "guide") {
		t.Errorf("the title is in the text too: %s", d.html())
	}
}

func TestCodeSaysWhatItIs(t *testing.T) {
	for language, want := range map[string]string{
		"bash":     `<pre class="command" tabindex="0"><code class="language-bash">a &amp;&amp; b &lt; c` + "\n</code></pre>",
		"yaml":     `<pre class="file" tabindex="0"><code class="language-yaml">`,
		"json":     `<pre class="output" tabindex="0"><code class="language-json">`,
		"markdown": `<pre class="output" tabindex="0"><code class="language-markdown">`,
		"":         `<pre class="output" tabindex="0"><code>`,
	} {
		d := parse("a.md", []byte("```"+language+"\na && b < c\n```\n"))
		has(t, string(d.html()), want)
	}
	has(t, string(code("text", "Pro\n- $20\n+ $25 <b>\n  same\n  - $1\n")), "Pro\n<del>- $20</del>\n<ins>+ $25 &lt;b&gt;</ins>\n  same\n  <del>- $1</del>\n")
	has(t, string(code("json", "- 1\n")), ">- 1\n<")
}

// Code stays on one line, and only what is too long for a phone may be broken.
func TestLongCodeSaysSo(t *testing.T) {
	d := parse("a.md", []byte("Try `--dry-run <b>`, then\n`webb monitor add prices --schedule daily`.\n"))
	has(t, string(d.html()), `<code>--dry-run &lt;b&gt;</code>, then`, `<code class="long">webb monitor add prices --schedule daily</code>.`)
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("there is no\n%s\nin\n%s", part, text)
		}
	}
}
