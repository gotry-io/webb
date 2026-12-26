package content

import "testing"

func TestBlocksOfCode(t *testing.T) {
	const code, want = "a := 1", "\na := 1\n```"
	for name, test := range map[string]struct{ page, want string }{
		"a language in the class of the code":  {`<pre><code class="language-go">` + code + `</code></pre>`, "```go" + want},
		"in an attribute":                      {`<figure data-language="go"><pre>` + code + `</pre></figure>`, "```go" + want},
		"in the class of an element around it": {`<div class="language-go highlight"><pre><span></span><code>` + code + `</code></pre></div>`, "```go" + want},
		"as GitHub names it": {`<div class="highlight highlight-source-go notranslate"><pre>` + code + `</pre></div>
			<div class="highlight highlight-text-html-basic notranslate"><pre>&lt;p&gt;</pre></div>`, "```go" + want + "\n\n```html\n<p>\n```"},
		"as GitHub names it for others": {`<pre lang="shell">` + code + `</pre><pre lang="en">` + code + `</pre>`, "```shell" + want + "\n\n```" + want},
		"as Sphinx names it": {`<div class="highlight-go notranslate"><div class="highlight"><pre>` + code + `</pre></div></div>
			<div class="highlight-default notranslate"><div class="highlight"><pre>` + code + `</pre></div></div>`, "```go" + want + "\n\n```" + want},
		"as others name it": {`<pre class="brush: go notranslate">` + code + `</pre><pre class="brush:go;">` + code + `</pre><pre><code class="hljs go">` + code + `</code></pre><pre class="sourceCode go">` + code + `</pre>`,
			"```go" + want + "\n\n```go" + want + "\n\n```go" + want + "\n\n```go" + want},
		"two blocks do not take the language of what holds both": {
			`<div class="language-go"><pre>` + code + `</pre><pre>` + code + `</pre></div>`, "```" + want + "\n\n```" + want},
		"what names no language": {`<pre class="language-none">` + code + `</pre><pre data-lang="a b">` + code + `</pre>`, "```" + want + "\n\n```" + want},

		"buttons and a label around it": {
			`<p>First:</p><div><div><span>go</span><button>Copy</button></div><pre data-lang="go"><div class="buttons"><button>Run</button></div>` + code + `</pre></div>`,
			"First:\n\n```go" + want},
		"the name of a file, and what leads somewhere, stay": {
			`<div><div>main.go <div role="button">Copy</div></div><pre>` + code + `</pre><a role="button" href="/x">Try it</a></div>`,
			"main.go\n\n```" + want + "\n\n[Try it](https://example.com/x)"},
		"tabs, and buttons that open something, stay": {
			`<div><div><button role="tab">macOS</button></div><h3><button aria-expanded="true">How?</button></h3><pre>` + code + `</pre></div>`,
			"macOS\n\n### How?\n\n```" + want},
		"a button that holds the code": {`<button><pre>` + code + `</pre></button>`, "```" + want},
		"a word of the code that is a button": {
			`<pre><button>Copy</button><code>login -u <span role="button">your-key</span>: now</code></pre><pre>key <b><button>your-key</button></b> now<button>Copy</button></pre>`,
			"```\nlogin -u your-key: now\n```\n\n```\nkey your-key now\n```"},
		"buttons of a longer text stay": {
			`<div><p>What the code is for, in a sentence of its own that says more.</p><button>Buy</button><pre>` + code + `</pre></div>`,
			"What the code is for, in a sentence of its own that says more.\n\nBuy\n\n```" + want},

		"numbers of the lines in a column": {
			"<table><tr><td class=linenos><pre>1\n2</pre></td><td><pre>a := 1\nb := 2</pre></td></tr></table>", "```\na := 1\nb := 2\n```"},
		"the number of the only line": {
			`<table><tr><td class="gutter">1</td><td><pre>` + code + `</pre></td></tr></table>`, "```" + want},
		"numbers of the lines within it": {
			`<pre><span class="ln">1</span>a := 1` + "\n" + `<span class="ln">2</span>b := 2</pre>`, "```\na := 1\nb := 2\n```"},
		"numbers that are a result stay": {
			`<table><tr><th>Code</th><th>Gives</th></tr><tr><td><pre>1+1</pre></td><td>2</td></tr></table>`, "| Code | Gives |\n|---|---|\n| 1+1 | 2 |"},

		"lines that are elements": {
			`<pre><code><span class="line">a := 1</span><span class="line"></span><span class="line">b := 2</span></code></pre>`, "```\na := 1\n\nb := 2\n```"},
		"lines that are elements and end": {
			`<pre><span class="line">a := 1</span>` + "\n" + `<span class="line"></span>` + "\n" + `<span class="line">b := 2</span>` + "\n</pre>", "```\na := 1\n\nb := 2\n```"},
		"lines that are blocks": {
			`<pre><div>a := 1<br></div><div><br></div><div>b := 2</div></pre>`, "```\na := 1\n\nb := 2\n```"},

		"a text field that shows a file": {
			`<h1>f.go</h1><textarea readonly>` + "a := 1\n\nb := 2\n" + `</textarea><div aria-hidden="true"><div>1</div><div>2</div><div>3</div><div>a := 1</div><div></div><div>b := 2</div></div>`,
			"# f.go\n\n```\na := 1\n\nb := 2\n```"},
		"a text area to write in": {`<p>Try:</p><textarea spellcheck=false>` + code + `</textarea><textarea> </textarea>`, "Try:\n\n```" + want},
		"text areas nobody sees": {
			`<p>Ask:</p><textarea hidden readonly>a</textarea><textarea style="display: none">b</textarea><textarea aria-hidden="true">c</textarea><input value="d">`, "Ask:"},
		"a text area behind its picture": {
			`<div><pre aria-hidden="true"><b>a</b> := 1</pre><textarea>` + code + `</textarea></div>`, "```" + want},
		"a text area beside the same block of code": {
			`<pre class="language-go">` + code + `</pre><textarea>` + code + `</textarea><pre>b := 2</pre><textarea>b := 2</textarea><pre class="language-go">b := 2</pre>`,
			"```go" + want + "\n\n```\nb := 2\n```\n\n```go\nb := 2\n```"},
		"what says more than the text field stays": {
			`<textarea readonly>` + code + `</textarea><div aria-hidden="true">a := 1 is code</div>`, "```" + want + "\n\na := 1 is code"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
	c := of(t, `<div class="highlight-go notranslate"><pre>`+code+`</pre></div>`, selection(t, true, []string{"pre"}, nil))
	if c.Markdown != "```go"+want {
		t.Errorf("a block of code that is selected: %q", c.Markdown)
	}
	if c := of(t, `<p>a</p><pre>`+code+`</pre><textarea>`+code+`</textarea><textarea hidden>b</textarea>`, selection(t, true, []string{"textarea"}, nil)); c.Markdown != "```"+want {
		t.Errorf("a text area that is selected: %q", c.Markdown)
	}
}
