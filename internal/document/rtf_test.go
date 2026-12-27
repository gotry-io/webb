package document

import (
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestRTF(t *testing.T) {
	const head = `{\rtf1\ansi\ansicpg1252\deff0\uc1{\fonttbl{\f0\fswiss\fcharset0 Arial;}{\f1\fcharset204 Cyr;}{\f2\fcharset2 Symbol;}{\f3\fcharset128 MS;}}{\colortbl;\red0\green0\blue0;}
{\stylesheet{\ql Normal;}{\s1\b\fs32 heading 1;}{\*\cs2 Strong;}{\s3 toc 1;}{\s4 Title;}}{\*\generator Some program;}{\info{\title A & B}{\author Ann}{\creatim\yr2026\mo3}}
{\header\pard Every page\par}
`
	for _, c := range []struct{ name, body, want string }{
		{"text", `\pard Plain, {\b loud {\i and lean}} \strike old\strike0  <tag>\line next\par\pard\par{\v hidden}{\deleted gone}\pard Last}`,
			"<p>Plain, <strong>loud </strong><strong><em>and lean</em></strong> <del>old</del> &lt;tag&gt;<br>next</p>\n<p>Last</p>\n"},
		{"headings", `{\pard\s1\b First\par}{\pard\outlinelevel1 Second\par}{\pard\s1\outlinelevel1 Own\par}{\pard\s4 Named\par}{\pard\s1{\listtext 4.\tab}Fourth\par}{\pard\s3 First\tab 1\par}\pard text\par}`,
			"<h1><strong>First</strong></h1>\n<h2>Second</h2>\n<h2>Own</h2>\n<h1>Named</h1>\n<h1>4. Fourth</h1>\n<nav><p>First\t1</p></nav>\n<p>text</p>\n"},
		{"characters", `\pard caf\'e9 \u233? \u-10179?\u-8704? \f1\'c4\'e0\f2\'b7\f3\'83A\'82\'a0\f0 \uc2\u8364\'80x\uc0\u8364 y\~z\_\emdash\{\}\\\par}`,
			"<p>café é 😀 Даアあ€€y\u00a0z-—{}\\</p>\n"},
		{"links", `\pard {\field{\*\fldinst {HYPERLINK "https://example.com/?a=1&b=2"}}{\fldrslt {\ul a {\b link}}}} {\field{\*\fldinst HYPERLINK \\l "x"}{\fldrslt within}} {\field{\*\fldinst PAGE}{\fldrslt 7}} {\field{\*\fldinst HYPERLINK "javascript:x"}{\fldrslt script}}\par{\field{\*\fldinst HYPERLINK https://example.com/}{\fldrslt one\par two\par}} three\par}`,
			`<p><a href="https://example.com/?a=1&amp;b=2">a <strong>link</strong></a> within 7 script</p>
<p><a href="https://example.com/">one</a></p>
<p><a href="https://example.com/">two</a></p>
<p>three</p>
`},
		{"lists", `{\pard{\listtext\f2\'b7\tab}\ls1 one\par}{\pard{\listtext\'95\tab}\ls1 two\par}{\pard{\listtext 1.\tab}\ls2 first\par}{\pard{\pntext a)\tab}\ls2\ilvl1 in it\par}{\pard{\pntext b)\tab}\ls2\ilvl1 too\par}\pard between\par{\pard{\listtext 2.\tab}\ls2 second\par}{\pard{\listtext\f0 o\tab}\ilvl1 below\par}}`,
			"<ul><li>one</li>\n<li>two</li></ul>\n<ol><li>first<ol><li>in it</li>\n<li>too</li></ol>\n</li></ol>\n<p>between</p>\n<ol start=\"2\"><li>second<ul><li>below</li></ul>\n</li></ol>\n"},
		{"tables", `\trowd\cellx1\cellx2\pard\intbl A\cell B\cell\row\trowd\pard\intbl one\par two\cell\pard\intbl{\listtext\bullet}x\cell\row\pard after\par\trowd\intbl C\cell\row}`,
			"<table><tr><th><p>A</p>\n</th><th><p>B</p>\n</th></tr>\n<tr><td><p>one</p>\n<p>two</p>\n</td><td><ul><li>x</li></ul>\n</td></tr>\n</table>\n<p>after</p>\n<table><tr><th><p>C</p>\n</th></tr>\n</table>\n"},
		{"notes", `\pard Said{\super\chftn}{\footnote\pard{\super\chftn} By {\i her}.{\footnote not here}\par\pard Yes.} twice{\footnote\ftnalt In print.}.\par}`,
			"<p>Said<sup>1</sup> twice<sup>2</sup>.</p>\n<hr>\n<ol><li><p>By <em>her</em>.</p>\n<p>Yes.</p></li>\n<li><p>In print.</p></li>\n</ol>\n"},
		{"what is not text", `\pard a{\pict\pngblip 89504e47}{\*\shppict{\pict 00}}{\pict\bin5 }{\\x}b{\*\bkmkstart x}{\shp{\*\shpinst{\sp{\sn name}{\sv value}}{\shptxt\pard box\par}}{\shprslt box}}{\object{\*\objdata 01}{\result shown}}\par}`,
			"<p>abbox</p>\n<p>shown</p>\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			title, got := readAll(t, []byte(head+c.body), "application/msword")
			same(t, title, "A &amp; B")
			same(t, got, c.want)
		})
	}
	fails(t, []byte(head+`\pard It ends {\b here`), "", failure.UnsupportedType, "the RTF document cannot be read: it ends before its last group does")
	fails(t, []byte(head+`{\footnote `), "", failure.UnsupportedType, "it ends before")
}
