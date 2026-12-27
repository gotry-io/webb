package content

import (
	"strings"
	"testing"
)

func TestAListHasTheNumbersOfThePage(t *testing.T) {
	item := strings.Repeat("<li>a", 9)
	inMarkdown{
		"ten items":              {"<ol>" + item + "<li>b<p>c</ol>", strings.Repeat("X. a\n", 9) + "10. b\n\n    c"},
		"from another one":       {`<ol start="9"><li>a<li>b</ol>`, "9. a\n10. b"},
		"down":                   {`<ol reversed><li>a<li>b<li>c</ol>`, "3. a\n2. b\n1. c"},
		"of an item":             {`<ol><li>a<li value="7">b<li>c</ol>`, "1. a\n7. b\n8. c"},
		"one that holds nothing": {`<ol><li>a<li>&nbsp;<li>c</ol>`, "1. a\n3. c"},
		"none that Markdown has": {`<ol start="-3"><li>a<li>b</ol><ol start="x"><li value="1e3">c</ol>`, "1. a\n2. b\n\n1. c"},
	}.numbered(t)
}

// numbered tries them with the numbers of the first lines written as X.
func (tests inMarkdown) numbered(t *testing.T) {
	t.Helper()
	for name, test := range tests {
		for n := '1'; strings.Contains(test.want, "X"); n++ {
			test.want = strings.Replace(test.want, "X", string(n), 1)
		}
		tests[name] = test
	}
	tests.try(t)
}

func TestBlocksWithinBlocks(t *testing.T) {
	inMarkdown{
		"lines without spaces at their ends": {`<ul><li>a<br><ul><li>b<p>c</ul><li>d</ul>`, "- a\n\n  - b\n\n    c\n- d"},
		"code in items and quotations": {"<ol><li>a<pre>b\n\n\n  c</pre></ol><blockquote><p>d<pre>e\n\nf</pre><ul><li>g<li>h</ul></blockquote>",
			"1. a\n\n   ```\n   b\n\n\n     c\n   ```\n\n> d\n>\n> ```\n> e\n>\n> f\n> ```\n>\n> - g\n> - h"},
		"what stands beside the items": {`<ul><h3>a</h3><li>b</li><ul><li>c</ul></ul>`, "- ### a\n- b\n\n  - c"},
		"quotations that hold nothing": {"<blockquote>&nbsp;</blockquote><p>a<blockquote><blockquote>b</blockquote></blockquote>", "a\n\n> > b"},
	}.try(t)
}

func TestCodeKeepsItsLines(t *testing.T) {
	inMarkdown{
		"empty ones": {"<pre>a\n\n\n\nb\n\u00a0\n  c</pre>", "```\na\n\n\n\nb\n\u00a0\n  c\n```"},
		"ticks":      {"<pre>a ```` b\n```</pre>", "`````\na ```` b\n```\n`````"},
	}.try(t)
}

// Editors write an empty paragraph for the distance, with a space in it that keeps it.
func TestLinesOnWhichNothingIsSeen(t *testing.T) {
	inMarkdown{
		"paragraphs":                {"<p>a</p><p>&nbsp;</p><p>\u200b</p><p>\ufeff &nbsp;</p><p>b</p><p>&#8203;</p>", "a\n\nb"},
		"between two breaks":        {"<p>a<br>&nbsp;<br>b<br><br>c</p>", "a\n\nb\n\nc"},
		"in blocks":                 {"<ul><li>a<p>&nbsp;<p>b<li>&#8203;</ul><blockquote>a<p>&nbsp;<p>b</blockquote>", "- a\n\n  b\n\n> a\n>\n> b"},
		"a space that is in a line": {"<p>10&nbsp;km&nbsp;<b>a</b></p>", "10\u00a0km\u00a0**a**"},
	}.try(t)
}

func TestTermsAndWhatIsSaidOfThem(t *testing.T) {
	inMarkdown{
		"pairs": {`<dl><dt>Weight</dt><dd>2 kg</dd><dt>Colors</dt><dd>red</dd><dd><p>blue</p></dd></dl><p>a`,
			"Weight  \n2 kg\n\nColors  \nred  \nblue\n\na"},
		"groups": {`<dl><div><dt><b>a</b></dt><dt>b</dt><dd>c</dd></div><div><dt>d</dt></div><div><dt></dt><dd>e</dd></div></dl>`,
			"**a**  \nb  \nc\n\nd\n\ne"},
		"longer ones": {`<dl><dt>a<dd><p>b<p>c<dd>d<dt><h3>e</h3><dd>f<dt>g<dd><ul><li>h</ul><dd>- i<dt>j<dd><pre>k</pre></dl>`,
			"a  \nb\n\nc\n\nd\n\n### e\n\nf\n\ng\n\n- h\n\n\\- i\n\nj\n\n```\nk\n```"},
		"in one another": {`<dl><dt>a<dd>b<dl><dt>c<dd>d</dl></dl>`, "a  \nb\n\nc  \nd"},
	}.try(t)
}
