package content

import (
	"strings"
	"testing"
)

func TestWhereAnImageIs(t *testing.T) {
	const at = "https://example.com/"
	inMarkdown{
		"one that loads late, behind what stands in for it": {
			`<p><img src="/grey.gif" data-src="/a.jpg" alt="A"> <img src="/grey.gif" data-lazy-src="/b.jpg" alt="B"> <img src="/grey.gif" data-original="/c.jpg" alt="C"> <img data-lazy="d.jpg" alt="D"></p>`,
			"![A](" + at + "a.jpg) ![B](" + at + "b.jpg) ![C](" + at + "c.jpg) ![D](" + at + "docs/d.jpg)"},
		"late values that are no address": {
			`<p><img src="/a.jpg" data-src='{"src":"/b.jpg"}' alt="A"> <img src="/b.jpg" data-src="/b_{width}.jpg" alt="B"> <img src="/c.jpg" data-lazy="true" alt="C"> <img src="/d.jpg" data-src="data:image/gif;base64,R0lGOD" alt="D"></p>`,
			"![A](" + at + "a.jpg) ![B](" + at + "b.jpg) ![C](" + at + "c.jpg) ![D](" + at + "d.jpg)"},
		"the largest of several": {
			`<p><img srcset="/a,w_300.jpg 300w, /a,w_900.jpg 900w,/a,w_600.jpg 600w" alt="A"> <img src="/grey.gif" data-srcset="/b.jpg, /b2.jpg 2x" alt="B"> <img srcset="/c.jpg" alt="C"> <img srcset=" , " alt="D"></p>`,
			"![A](" + at + "a,w_900.jpg) ![B](" + at + "b2.jpg) ![C](" + at + "c.jpg) D"},
		"of the picture around it": {
			`<picture><source srcset="/a.webp 1x, /a2.webp 2x"><source srcset="/a.jpg"><img alt="A"></picture>`, "![A](" + at + "a2.webp)"},
		"one that says where it is": {
			`<picture><source srcset="/a.webp 2x"><img src="/a.jpg" srcset="/a3.jpg 3x" alt="A"></picture>`, "![A](" + at + "a.jpg)"},
		"none": {
			`<p>Before<img alt="A chart">after <a href="/b"><img alt="B"></a></p>`, "Before A chart after [B](" + at + "b)"},
	}.try(t)
}

func TestAnImageWithoutAWord(t *testing.T) {
	const at = "https://example.com/"
	inMarkdown{
		"whose file is all it names": {
			`<p><img src="/up/IMG%204711.JPG?w=9" alt="img 4711.jpg"></p><p><img src="/b.png" alt="Its file name is b.png"></p><p><img src="/c" alt="c"></p>`,
			"![](" + at + "up/IMG%204711.JPG?w=9)\n\n![](" + at + "b.png)\n\n![c](" + at + "c)"},
		"that was shown before": {
			`<p><img src="/play.png"></p><h2><img src="/play.png">One</h2><p><img src="/play.png"></p><p>Two<img src="/play.png">three</p>`,
			"![](" + at + "play.png)\n\n## One\n\nTwo three"},
		"in cells and links, where it says something": {
			`<table><tr><td>A</td><td><img src="/yes.png" width="99"></td></tr><tr><td>B</td><td><img src="/yes.png" width="99"></td></tr></table><p><a href="/a"><img src="/yes.png"></a> <a href="/b"><img src="/yes.png">b</a></p>`,
			"|  |  |\n|---|---|\n| A | ![](" + at + "yes.png) |\n| B | ![](" + at + "yes.png) |\n\n[![](" + at + "yes.png)](" + at + "a) [b](" + at + "b)"},
	}.try(t)
}

func TestTheWordsOfAnImageAreSaidOnce(t *testing.T) {
	const page = `<div><a href="/a"><img src="/a.jpg" alt="A story of some length"></a><h2>A story of  some length</h2><p>Told by <img src="/b.jpg" alt="Ann"> Ann</p></div>
		<p><a href="/c"><img src="/c.jpg" alt="Another story of some length">Read</a></p><p>Another story of some length</p>
		<table><tr><td>Pro</td><td><img src="/v.png" alt="Another story of some length"></td></tr></table>`
	s := selection(t, true, nil, nil)
	s.Unlinked, s.Unpictured = false, true
	want := `[A story of some length](https://example.com/a)

## A story of some length

Told by Ann Ann

[Read](https://example.com/c)

Another story of some length

|  |  |
|---|---|
| Pro | Another story of some length |`
	if got := of(t, page, s).Markdown; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestASetOfManyImagesTakesNoLongTime(t *testing.T) {
	const many = 200_000
	if got := largest(strings.Repeat("/a.jpg 1w,", many) + "/b.jpg 2w"); got != "/b.jpg" {
		t.Errorf("the largest is %.20q", got)
	}
	if got := largest(strings.Repeat(",", many) + strings.Repeat("a ", many)); got != "" {
		t.Errorf("the largest is %.20q", got)
	}
}

func TestADrawingWithAName(t *testing.T) {
	const at = "https://example.com/"
	inMarkdown{
		"all that a cell holds": {`<table><tr><th>Wi-Fi<th>Fan<th>Hub<tr><td><svg aria-label="Yes"><path d="M1"/></svg><td><div><svg><title>No</title><path/></svg></div><td><svg aria-label="Info"></svg>4</table>`,
			"| Wi-Fi | Fan | Hub |\n|---|---|---|\n| Yes | No | 4 |"},
		"stars": {`<p><a href="/a"><b>A lamp</b><i role="img" aria-label="4.5 out of 5 stars"><svg></svg><svg></svg></i>(7)</a></p>`,
			"[**A lamp** 4.5 out of 5 stars (7)](" + at + "a)"},
		"all that a link shows": {`<p><a href="/a">a</a><a href="https://social.example/a"><span role="img" aria-label="Our news"></span></a></p>`,
			"[a](" + at + "a) [Our news](https://social.example/a)"},
		"that a text beside it says as well": {`<p>Rated 5 of 5 <b role="img" aria-label="rated 5"></b></p><p><b role="img" aria-label="Good"></b> <b role="img" aria-label="Good"></b></p>`,
			"Rated 5 of 5\n\nGood"},
		"an icon": {`<p>a<svg aria-label="Flame"></svg><i role="img" aria-label="arrow-right"></i><i role="img" aria-label="user" class="icon icon-user"></i><i role="img" aria-label=" "></i></p>`, "a"},
		"that nobody hears, or that shows something itself": {`<p>a <span aria-hidden="true"><i role="img" aria-label="b"></i></span><span role="img" aria-label="fire">🔥</span></p>`, "a 🔥"},
		"on a button, and behind a heading":                 {`<h2>a <a href="#a"><i role="img" aria-label="Link"></i></a></h2><p id="a">b <button><i role="img" aria-label="Close"></i></button></p>`, "## a\n\nb"},
	}.try(t)
	inMarkdown{
		"a number that rolls in":          {`<p>WER <x-text role="img" aria-label="0.195"><span>0.195</span><span>0.195</span></x-text></p>`, "WER 0.195"},
		"a link whose words change place": {`<p>a <a href="/a" aria-label="Our news"><span>Our news</span><span><b>Our</b> news</span></a></p>`, "a [Our news](" + at + "a)"},
		"with a picture":                  {`<p><a href="/a" aria-label="Ha"><img src="/b.png" alt="c">Ha<b>Ha</b></a></p>`, "[![c](" + at + "b.png)Ha**Ha**](" + at + "a)"},
		"a chart, known by the words in it": {`<p>a</p><div><svg role="img" aria-label="Speed: A 1.2 s, B 0.9 s"><text>0 s</text></svg><svg role="img" aria-label="Speed: A 1.2 s, B 0.9 s"><text>0 s</text></svg></div><svg><title>Price by size</title><g><text>$1</text></g></svg>`,
			"a\n\nSpeed: A 1.2 s, B 0.9 s\n\nPrice by size"},
		"a chart that nobody hears": {`<p>a</p><svg aria-hidden="true" aria-label="b"><text>c</text></svg><div aria-hidden="true"><svg aria-label="d"><text>e</text></svg></div><svg aria-label="Flame"><text> </text></svg>`, "a"},
		"a name that is said once":  {`<p><b aria-label="Pro">Pro</b> <i aria-label="Pro">Pro plan</i> <b aria-label="">x</b></p>`, "**Pro** *Pro plan* **x**"},
	}.try(t)
	c := of(t, `<p>a <a href="https://social.example/a"><i role="img" aria-label="Our news"></i></a></p>`, selection(t, true, nil, nil))
	if len(c.Links) != 1 || c.Links[0].Text != "Our news" {
		t.Errorf("the links are %+v", c.Links)
	}
}
