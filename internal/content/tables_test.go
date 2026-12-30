package content

import "testing"

func TestTheLinesOfACell(t *testing.T) {
	const head = "<table><tr><th>A<th>B<tr><td>1<td>"
	const row = "| A | B |\n|---|---|\n| 1 | "
	inMarkdown{
		"that begin with a format or a link": {head + `<ul><li><a href="https://example.com/a">a</a></li><li><a href="https://example.com/b"><b>b</b></a></li><li><b>c</b> d</li></ul></table>`,
			row + "[a](https://example.com/a)<br />[**b**](https://example.com/b)<br />**c** d |"},
		"in a link and in a format": {head + `x <b><i></i><div>a</div><div><i>b</i></div></b></table>`,
			row + "x<br />**a**<br />***b*** |"},
		"code and images":       {head + `<pre><i>a</i>` + "\n" + `<i>b</i></pre><p><code>c</code><p><img src="https://example.com/d.png" alt="d"></table>`, row + "a<br />b<br />`c`<br />![d](https://example.com/d.png) |"},
		"headings, one of them": {head + `<h3><a></a></h3><h3><a>a</a></h3><p>b</table>`, row + "**a**<br />b |"},
	}.try(t)
}

func TestATableIsWrittenAsItStands(t *testing.T) {
	inMarkdown{
		"names of columns": {`<table><caption>Plans <b>now</b> </caption><tr><td><th>Pro<th align="Right">Team<tr><th>Price<td>1<td align="left">2</table>`,
			"Plans **now**\n\n|  | Pro | Team |\n|---|---|--:|\n| Price | 1 | 2 |"},
		"names of rows": {`<table><tr><th>Price<td>1<tr><th>Seats<td>2</table>`,
			"|  |  |\n|---|---|\n| Price | 1 |\n| Seats | 2 |"},
		"a name of one row further down": {`<table><tr><td>a<td>1<tr><th>b<td>2</table>`,
			"|  |  |\n|---|---|\n| a | 1 |\n| b | 2 |"},
		"the last rows before the others, and the first behind them": {`<table><tfoot><tr><td>Sum<td>3</tfoot><tbody><tr><td>a<td>1<tr><td>b<td>2</tbody><thead><tr><td>Name<td>Number</thead><thead><tr><td>c<td>4</thead></table>`,
			"| Name | Number |\n|---|---|\n| a | 1 |\n| b | 2 |\n| c | 4 |\n| Sum | 3 |"},
		"cells over rows and columns": {`<table><tr><th rowspan=2>a<th colspan=2>b<th>c<tr><th>d<th>e<th>f<tr><td>1<td rowspan=2 colspan=2>2<td>3<tr><td>4<td>5</table>`,
			"| a | b |  | c |\n|---|---|---|---|\n| a | d | e | f |\n| 1 | 2 |  | 3 |\n| 4 | 2 |  | 5 |"},
		"cells over rows of which some have fewer cells": {`<table><tr><td rowspan=4><a href="https://example.com/a">a</a><td>1<td rowspan=2>2<tr><td>3<tr><td>4<tr></table>`,
			"|  |  |  |\n|---|---|---|\n| [a](https://example.com/a) | 1 | 2 |\n| [a](https://example.com/a) | 3 | 2 |\n| [a](https://example.com/a) | 4 |  |\n| [a](https://example.com/a) |  |  |"},
		"a cell over more rows than its part has": {`<table><thead><tr><th rowspan=3>a<th>b</thead><tr><td>1<td>2</table>`,
			"| a | b |\n|---|---|\n| 1 | 2 |"},
		"the sign between cells": {`<table><tr><th>a | b<th>c<tr><td><code>d | e</code> <a href="https://example.com/a|b" title="f | g">|</a><td><img src="https://example.com/c.png" alt="h|i"> \|</table>`,
			"| a \\| b | c |\n|---|---|\n| `d \\| e` [\\|](https://example.com/a%7Cb \"f \\| g\") | ![h\\|i](https://example.com/c.png) \\\\\\| |"},
	}.try(t)
}
