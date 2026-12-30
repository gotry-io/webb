package content

import "testing"

func TestWhatATextHasOtherwise(t *testing.T) {
	const at = "https://example.com/"
	for name, test := range map[string]struct{ page, want string }{
		"icons beside words": {
			`<p>Free<img src="/new.png" alt="">for all</p><p><a href="/a">Docs<img src="/out.svg" alt=""></a></p>`, "Free for all\n\n[Docs](" + at + "a)"},
		"icons that say what they are": {
			`<p><img src="/a.png" alt="" width="24" height="24"></p><p><img src="/b.png" aria-hidden="true"></p><p><img src="/dot.gif" width="1" height="30"></p><p>Text</p>`, "Text"},
		"pictures without words": {
			`<p><img src="/a.png" alt=""></p><figure><img src="/b.png" alt="" width="50">A photo</figure><p>See <img src="/c.png"> and <img src="/d.png" alt="D" width="16"></p><p><img src="/e.png" alt=""><br>Below</p><h2><img src="/f.png" alt="" width="450"> Chapter 2</h2>`,
			"![](" + at + "a.png)\n\n![](" + at + "b.png)A photo\n\nSee ![](" + at + "c.png) and ![D](" + at + "d.png)\n\n![](" + at + "e.png)  \nBelow\n\n## ![](" + at + "f.png) Chapter 2"},

		"a price for the eye and one for the ear": {
			`<div>Now <span class="sr-only">$12.99</span><span aria-hidden="true">$<div>12.</div><div>99</div></span></div>`, "Now $12.99"},
		"a count for the eye beside the words for it": {
			`<p>Issues <span aria-hidden="true">12</span><span class="sr-only">12 open</span></p>`, "Issues 12 open"},
		"a sign for the eye that is not said": {
			`<p>Up <span aria-hidden="true">12</span><span>120 more</span></p>`, "Up 12120 more"},
		"titles that repeat the text": {
			`<p><a href="/a" title="Data scraping">data scraping</a> <a href="/b" title="Web crawler">crawl</a> <img src="/c.png" alt="Map" title="Map"></p>`,
			"[data scraping](" + at + `a) [crawl](` + at + `b "Web crawler") ![Map](` + at + "c.png)"},

		"a card that is a link": {
			`<a href="/a"><div><img src="/a.png" alt="Shoe"></div><div><h3>Runner</h3><p>Light</p><p>$110</p></div></a>`,
			"![Shoe](" + at + "a.png)\n\n### [Runner](" + at + "a)\n\nLight\n\n$110"},
		"a card without a heading": {
			`<ul><li><a href="/a"><img src="/a.png" alt="Shoe"><div><span>Runner</span> <b>new</b></div><div>$110</div></a></li></ul>`,
			"- ![Shoe](" + at + "a.png)\n\n  [Runner **new**](" + at + "a)\n\n  $110"},
		"a link around a picture alone": {
			`<a href="/a"><div><img src="/a.png" alt="Shoe"></div></a>`, "[![Shoe](" + at + "a.png)](" + at + "a)"},
		"a link in a heading": {
			`<h2><a href="/a"><div>News</div></a></h2>`, "## [News](" + at + "a)"},

		"numbers that are raised or lowered": {
			`<p>10<sup>-6</sup> m<sup>2</sup>, H<sub>2</sub>O, x<sub>i+1</sub>, 2<sup>n</sup>, said<sup>1, 3–4</sup></p>`, "10⁻⁶ m², H₂O, xᵢ₊₁, 2ⁿ, said¹, ³–⁴"},
		"others that are": {
			`<p>4<sup>th</sup> a<sup><a href="/n">1</a></sup> <code>2<sup>8</sup></code> b<sup>, </sup></p>`, "4th a[¹](" + at + "n) `28` b,"},
		"numbers raised in elements": {
			`<p>40.5<sup><a href="/n">1</a></sup>, 40.5<sup><span>2</span></sup>, 5<sup>
<a href="/n">1</a>,
<a href="/m">2</a>
</sup>, 7<sup><code>8</code></sup>, 9<sup>[<a href="/n">1</a>]</sup></p>`,
			"40.5[¹](" + at + "n), 40.5², 5[¹](" + at + "n), [²](" + at + "m), 7`8`, 9[[1](" + at + "n)]"},

		"links and buttons that touch": {
			`<p><a href="/a">One</a><a href="/b">Two</a><button>Save</button><button>Share</button></p>`, "[One](" + at + "a) [Two](" + at + "b) Save Share"},
		"labels that touch": {
			`<fieldset><legend>Size</legend><input type="radio" id="s"><label for="s">s</label><input type="radio" id="m"><label for="m">m</label></fieldset>`, "Size\n\ns m"},
		"an anchor around a heading": {
			`<a name="a"><h2>News</h2></a><a><p>One</p><ul><li>Two</li></ul></a>`, "## News\n\nOne\n\n- Two"},
		"an anchor beside a word": {`<p>One<a id="a"></a>two <a>three</a><button>four</button></p>`, "Onetwo three four"},
		"lines of their own": {
			`Before<details><summary>More</summary>Text</details><center>In the middle</center>after`, "Before\n\nMore\n\nText\n\nIn the middle\n\nafter"},
		"a link in a word": {
			`<p><a href="/a">scraper</a>s, <a href="/b"></a><a href="/a">un</a>done</p>`, "[scraper](" + at + "a)s, [un](" + at + "a)done"},
		"links in a script without spaces": {
			`<p><a href="/a">網路</a><a href="/b">爬蟲</a></p>`, "[網路](" + at + "a)[爬蟲](" + at + "b)"},
		"quotations in a line": {`<p>He said <q>don't go <i>on</i>, <q>as they say</q></q>. <q>“So”</q> <q></q></p>`, "He said “don't go *on*, ‘as they say’”. “So”"},
		"words that a style hides": {`<p>7 June 1954<span style="display: none">(1954-06-07)</span>, <span style="display:none">(<b>1912-06-23</b>)</span>23 June<span style="display:none"></span>s</p>`,
			"7 June 1954 (1954-06-07), (**1912-06-23**) 23 Junes"},
		"words that are only heard": {
			`<p><a href="/a">Terms<span class="visually-hidden">Opens in a new window</span></a>of use</p>`, "[Terms Opens in a new window](" + at + "a) of use"},

		"angle brackets": {
			`<p>a &lt; b &gt; c -&gt; d, f&lt;T&gt; and 1 &lt;2</p><p>&gt; no quotation &gt;</p><p>&lt;!-- &lt;</p>`,
			"a < b > c -> d, f\\<T> and 1 <2\n\n\\> no quotation >\n\n\\<!-- <"},
		"two lists": {`<ul><li>a</li></ul><ul><li>b</li></ul>`, "- a\n\n- b"},

		"columns and rows that hold nothing": {
			`<table><tr><th>Plan</th><th></th><th colspan="2">Price</th></tr><tr><td>Pro</td><td><img src="/v.png" alt="" width="9"></td><td></td><td>$10</td></tr><tr><td></td><td></td></tr></table>`,
			"| Plan | Price |\n|---|---|\n| Pro | $10 |"},
		"a table whose cells span rows": {
			`<table><tr><td rowspan="2">A</td><td></td><td>1</td></tr><tr><td></td><td>2</td></tr></table>`,
			"|  |  |  |\n|---|---|---|\n| A |  | 1 |\n| A |  | 2 |"},
		"a table with one column that holds something": {
			`<table><tr><td></td><td>One</td></tr><tr><td></td><td>Two</td></tr></table>`, "One\n\nTwo"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}
