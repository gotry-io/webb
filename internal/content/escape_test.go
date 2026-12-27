package content

import "testing"

func TestATextIsNoSign(t *testing.T) {
	inMarkdown{
		"stars and lines": {
			"<p>5* rating, 2 * 3 and snake_case_name @name_, __init__, 7*8*9 and *so*</p>",
			`5\* rating, 2 * 3 and snake_case_name @name_, \_\_init__, 7\*8\*9 and \*so*`},
		"a star that nothing ends":     {"<p>*Data is delayed. <b>Now</b></p>", "*Data is delayed. **Now**"},
		"a star beside a format":       {"<p>*<b>Now</b> and <i>a</i>*</p>", `\***Now** and *a*\*`},
		"waves":                        {"<p>~40 and ~50</p><p><s>~60</s> and ~~70~~</p>", "~40 and ~50\n\n~~\\~60~~ and \\~\\~70~~"},
		"ticks":                        {"<p>It`s, and `so` <code>a</code></p><p>It`s</p>", "It\\`s, and \\`so\\` `a`\n\nIt`s"},
		"brackets":                     {`<p>[1] and [a](b), <a href="https://example.com/c">[c]</a></p><p>[1]</p>`, `\[1] and \[a](b), [\[c\]](https://example.com/c)` + "\n\n[1]"},
		"a mark before a link":         {`<p>Wow!<a href="https://example.com/a">a</a> so!</p>`, `Wow\![a](https://example.com/a) so!`},
		"backslashes":                  {`<p>C:\new\*.txt, \d and \</p>`, `C:\new\\*.txt, \d and \`},
		"a character by its name":      {"<p>&amp;mdash; &amp;#39; AT&amp;T; &amp; a&amp;b=1</p>", `\&mdash; \&#39; AT&T; & a&b=1`},
		"a line that begins like one":  {"<p># 1</p><p>#1</p><p>- a</p><p>+</p><p>1. a</p><p>1.5 a</p><p>1<i></i>2) a</p><p>12<i>) </i>a</p><p>| a</p><p>---</p><p>- - -</p><p>===</p><p>``` a</p><p>-1</p>", "\\# 1\n\n#1\n\n\\- a\n\n\\+\n\n1\\. a\n\n1.5 a\n\n12\\) a\n\n12\\) a\n\n\\| a\n\n\\---\n\n\\- - -\n\n\\===\n\n\\`\\`\\` a\n\n-1"},
		"after the break of a line":    {"<p>a<br># b<br>- c<br>1. d</p>", "a  \n\\# b  \n\\- c  \n1\\. d"},
		"in the middle of a line":      {"<p>No. # 1. - + | a</p>", "No. # 1. - + | a"},
		"in an item and a quotation":   {"<ul><li>- a</li><li>[ ] b</li><li>[x]</li></ul><blockquote># c</blockquote>", "- \\- a\n- \\[ ] b\n- \\[x]\n\n> \\# c"},
		"what a name would lead to":    {"<p>[a]: b</p><p>a [b]: c</p>", "\\[a]: b\n\na [b]: c"},
		"the end of a heading":         {"<h2>C# &nbsp;</h2><h2>C #</h2><h2># 1 a_b_</h2>", "## C#\n\n## C \\#\n\n## # 1 a_b_"},
		"cells":                        {"<table><tr><th>1. a</th><th># b</th></tr><tr><td>c | d</td><td>- *</td></tr></table>", "| 1. a | # b |\n|---|---|\n| c \\| d | - * |"},
		"signs of two paragraphs":      {"<p>*a</p><p>b*</p><ul><li>*c</li><li>d*</li></ul>", "*a\n\nb*\n\n- *c\n- d*"},
		"signs in code and in address": {`<p><code>*a* \* [b](c) &amp;lt;</code> <a href="https://example.com/a_b_*c*">_</a></p>`, "`*a* \\* [b](c) &lt;` [_](https://example.com/a_b_*c*)"},
	}.try(t)
}
