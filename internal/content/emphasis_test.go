package content

import "testing"

func TestSignsStandWhereTheyMeanSomething(t *testing.T) {
	inMarkdown{
		"formats":           {`<p>a <b>b</b> <i>c</i> <s>d</s> <strong>e</strong> <em>f</em> <del>g</del>`, "a **b** *c* ~~d~~ **e** *f* ~~g~~"},
		"in one another":    {`<p><b>a <i>b</i></b> <i><b>c</b></i> <b><b>d</b></b>`, "**a *b c* d**"},
		"spaces at the end": {`<p>a<b> b </b>c<i>&nbsp;d</i>`, "a **b** c\u00a0*d*"},
		"several elements":  {`<p><b>Re</b><b>ad</b> <b>this</b> <b></b>now`, "**Read this** now"},
		"only a space":      {`<p>a<b> </b>b<b>&#8203;</b>`, "a b\u200b"},
		"across a link":     {`<p><b>See:</b> <a href="/a"><b>a</b></a><b>.</b>`, "**See: [a](https://example.com/a).**"},
		"a link alone":      {`<p>a <a href="/a"><b>a</b></a>, <b><a href="/b">b</a></b>`, "a [**a**](https://example.com/a), [**b**](https://example.com/b)"},
		"a part of a link":  {`<p><a href="/a"><b>a</b> b</a><b> c</b>`, "[**a** b](https://example.com/a) **c**"},
		"code":              {`<p><b>the <code>a</code></b> <i><code>b</code></i> <b><code>c</code></b>d`, "**the `a`** *`b`* `c`d"},
		"spaces in code":    {`<p>a<code> b </code>c`, "a `b` c"},
		"spaces in a link":  {`<p>a<a href="/b"><i> b </i></a>c`, "a [*b*](https://example.com/b) c"},
		"images":            {`<p><b><img src="/a.png" alt="A"></b> <b><img src="/b.png" alt="B"> b</b>`, "![A](https://example.com/a.png) ![B](https://example.com/b.png) **b**"},

		"between a letter and punctuation": {`<p><b>Note:</b>now a<b>(b)</b> c<i>'s</i> d<i>.</i> e`, "**Note**:now a(**b)** c'*s* d. e"},
		"beside punctuation":               {`<p>(<b>a:</b>) “<i>b</i>”: <i>c</i>.`, "(**a:**) “*b*”: *c*."},
		"in a word":                        {`<p>a<b>b</b>c 中<b>文</b>字`, "a**b**c 中**文**字"},
		"struck beside a letter":           {`<p>EUR<s><b>20</b></s>15`, "EUR~~20~~15"},

		"that overlap": {`<p><b>a <i>b</b> c</i> d`, "**a *b*** *c* d"},
		"lines":        {`<p><b>a<br>b</b><ul><li><b>c</b><li><b>d</b></ul>`, "**a**  \n**b**\n\n- **c**\n- **d**"},
		"blocks":       {`<b><h2>a</h2><p>b</p><pre>c</pre></b>d`, "## **a**\n\n**b**\n\n```\nc\n```\n\nd"},
		"a table":      {`<b><table><tr><th>a<th>b<tr><td>1<td>2</table></b>`, "| **a** | **b** |\n|---|---|\n| **1** | **2** |"},
	}.try(t)
}
