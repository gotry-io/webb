package content

import "testing"

func TestTheLinesOfACell(t *testing.T) {
	const head = "<table><tr><th>A<th>B<tr><td>1<td>"
	const row = "| A | B |\n|---|---|\n| 1 | "
	inMarkdown{
		"that begin with a format or a link": {head + `<ul><li><a href="https://example.com/a">a</a></li><li><a href="https://example.com/b"><b>b</b></a></li><li><b>c</b> d</li></ul></table>`,
			row + "[a](https://example.com/a)  <br />[**b**](https://example.com/b)  <br />**c** d |"},
		"in a link and in a format": {head + `x <b><i></i><div>a</div><div><i>b</i></div></b></table>`,
			row + "x  <br />**a**  <br />***b*** |"},
		"code and images":       {head + `<pre><i>a</i>` + "\n" + `<i>b</i></pre><p><code>c</code><p><img src="https://example.com/d.png" alt="d"></table>`, row + "a  <br />b  <br />`c`  <br />![d](https://example.com/d.png) |"},
		"headings, one of them": {head + `<h3><a></a></h3><h3><a>a</a></h3><p>b</table>`, row + "**a**  <br />b |"},
	}.try(t)
}
