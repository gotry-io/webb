//go:build !race

package content

import (
	"context"
	"fmt"
	"runtime"
	"runtime/metrics"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// numbered are texts with a number each.
func numbered(format string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, format, i)
	}
	return b.String()
}

// ticks are some, in runs of each length.
func ticks(n int) string {
	var b strings.Builder
	for run := 1; b.Len() < n; run++ {
		b.WriteString(strings.Repeat("`", run) + " ")
	}
	return b.String()
}

// heap is how many MB are in use while something is done, at most.
func heap(do func()) int {
	used := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	runtime.GC()
	most, done, ended := uint64(0), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			metrics.Read(used)
			most = max(most, used[0].Value.Uint64())
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	do()
	close(done)
	<-ended
	return int(most >> 20)
}

// A page of some KB can ask for gigabytes and for hours. What it gets is an answer or a
// failure, soon, and out of little memory.
func TestPagesThatAskForMuch(t *testing.T) {
	r := strings.Repeat
	const large, late = failure.TooLarge, failure.Timeout
	for _, c := range []struct {
		name, page string
		ends       []failure.Code // none for a page that is read
	}{
		{"elements that are repeated in each paragraph", "<p>" + numbered("<i a=%d>", 450) + "</p>" + r("<p>x", 4000), []failure.Code{large}},
		{"attributes that are repeated in each paragraph", "<p><b" + numbered(" a%d", 4000) + "></p>" + r("<p>x", 4000), []failure.Code{large}},
		{"elements that are repeated where they are closed", "<p>" + r(r("<b>", 60)+r("<div>", 300)+r("</b>", 60)+r("</div>", 300), 4), nil},
		{"attributes added to the body", "<body" + numbered(" a%d", 4000) + ">" + r("<body a>", 1000), []failure.Code{large}},
		{"links in one another", "<p>text<svg>" + numbered("<a href=/%d>", 480) + r("word ", 40_000), []failure.Code{large}},
		{"links to a long address", "<base href=http://example.com/" + r("a", 100_000) + "/>" + r("<a href=b>c</a>", 2000), []failure.Code{large}},
		{"quotations in one another", r("<blockquote>", 400) + r("a<br>", 100_000), []failure.Code{large, late}},
		{"lists in one another", r("<ul><li>", 200) + r("a<br>", 100_000), []failure.Code{large, late}},
		{"terms in one another", r("<dl><dd>", 200) + r("a<br>", 100_000), []failure.Code{large, late, ""}},
		{"code in items of items", r("<ol><li>", 100) + "<pre>" + r("\n", 500_000) + "a", nil},
		{"drawings on one line", "<p>" + r("<i role=img aria-label='a b'></i>", 100_000), nil},
		{"drawings in cells", "<table>" + r("<tr><td><svg aria-label=a><path/></svg><td>b", 50_000) + "</table>", nil},
		{"quotations in a line in one another", r("<p><q>", 400) + r("<q>a</q>", 100_000), nil},
		{"elements that others look for around them", r("<div><b>", 200) + r("<i>a</i>", 100_000), []failure.Code{large, late, ""}},
		{"code in code", r("<code><u>", 240) + r("<br>", 500_000) + "x", []failure.Code{large, late}},
		{"tables in one another", r("<table><tr><td>", 120) + r("a<br>", 50_000), []failure.Code{large, late, ""}},
		{"a wide row over many narrow ones", "<table><tr>" + r("<td>x", 10_000) + r("<tr><td>x<td>y", 10_000) + "</table>", []failure.Code{large}},
		{"a long cell over many rows", "<table><tr><td rowspan=2000><a href=/" + r("a", 50_000) + ">x</a><td>y" + r("<tr><td>y", 2000) + "</table>", []failure.Code{large}},
		{"links in drawings", "<p>" + r("<svg><a href=/a aria-label=a></a></svg>", 50_000) + "a", nil},
		{"links in a drawing", "<p>a<svg>" + numbered("<a href=/%d><title>a</title></a>", 100_000), nil},
		{"cells across a table that is not as wide", "<table><tr>" + r("<td colspan=1000 rowspan=65534>x", 3000) + r("<tr><td>x<td>y", 300) + "</table>", nil},
		{"cells over the many rows below", "<table>" + numbered("<tr><td rowspan=%d>x", 140) + r("<tr><td>x<td>y", 100_000) + "</table>", nil},
		{"elements too deep in one another", r("<div>", 5000), []failure.Code{large}},
		{"brackets that nothing closes", "<p>" + r("[", 200_000), nil},
		{"brackets that one closes", "<p>" + r("[", 200_000) + "]", nil},
		{"formats by turns", "<p>" + r("<b>a<i>b</b>!</i><s>c </s>", 50_000), nil},
		{"formats that begin and end in links", "<p><b>" + r("<a href=/a>a<i>b </i></a>", 50_000), nil},
		{"punctuation", "<p><b>" + r("!", 400_000) + "</b>", nil},
		{"comments between texts", r("a<!---->", 50_000), nil},
		{"texts like signs", "<p>" + r("*a_ ~b` [c](d) &amp;lt; \\* <i>!</i>", 30_000), nil},
		{"runs of ticks of each length", "<p>" + ticks(500_000) + "<code>a</code>", nil},
		{"code with runs of ticks of each length", r("<p>`<code>"+ticks(5000)+"</code>", 100), nil},
		{"lines like items", "<p>" + r("- - > 1. # a<br>", 50_000), nil},
		{"lines of spaces", "<pre>" + r(" ", 200_000) + "a" + r("\n ", 200_000), nil},
		{"titles in one another", "<title>a b</title><main>" + r("<h2><div>", 200) + r("a ", 400_000) + "</main>" + r("<h1>a</h1>", 50_000), nil},
		{"links to other languages in one another", r("<div><a href=/a hreflang=de>a</a><a href=/b hreflang=fr>b</a>", 400) + "<p>" + r("<a href=/c hreflang=es>c</a> ", 100_000), nil},
		{"links over a card", "<div>" + r("<a href=/a aria-label=a></a><b>a</b>", 100_000), nil},
		{"links over cards in one another", r("<div><a href=/a aria-label=b></a>", 400) + r("<b>a</b>", 100_000), nil},
		{"links to edit the page", r("<p><b><a href='?action=edit'>a</a></b> ", 100_000), nil},
		{"hidden elements behind one another", r("<p hidden>a</p><button aria-expanded>b</button>", 100_000) + r("a ", 400_000), nil},
		{"hidden texts in a row", "<p>" + r("<i aria-hidden=true>1h</i>", 200_000) + "<b>1 hour</b>", nil},
		{"hidden texts beside long ones", r("<div><i aria-hidden=true>a</i><div>", 200) + r("a ", 1_000_000), nil},
		{"links around blocks", r("<a href=/a><div><h2>a</h2><p>b</div></a>", 50_000), nil},
		{"links that touch", "<p>" + r("<a href=/a title=a>a</a>", 100_000), nil},
		{"icons on one line", "<p>" + r("<img src=a alt=''>", 100_000) + "a", nil},
		{"blocks of code in one element", "<div class=language-go>" + r("<i></i>", 100_000) + r("<pre>a</pre>", 50_000), nil},
		{"lines of code that are elements", "<pre>" + r("<div class=gutter>", 200) + r("<span class=line>a</span>", 100_000), nil},
		{"text areas beside what may be their picture", r("<textarea>a b c</textarea><p aria-hidden=true>abd</p><pre>abc</pre>", 50_000), nil},
		{"a text area before many pictures", "<textarea>" + r("a", 1_000_000) + "</textarea>" + r("<p aria-hidden=true>a</p>", 100_000), nil},
		{"blocks of code in one another", r("<pre>a", 400) + r("<textarea>a</textarea>", 100_000), nil},
		{"formulas in one another", "<p><math>" + r("<msup><mrow><mi>a</mi>", 200) + r("<mfrac><mi>a</mi><mi>b</mi></mfrac>", 50_000), nil},
		{"formulas beside pictures", "<p>" + r("<b><math><mi>a</mi></math></b><i aria-hidden=true>a</i>", 50_000), nil},
		{"a table with an empty column", "<table>" + r("<tr><td><td>a<td>b", 50_000) + "</table>", nil},
		{"frames of other sites in forms", r("<form>a<iframe src=https://other.example/></iframe></form>", 50_000), nil},
		{"frames written out in the page", r("<iframe srcdoc='<p>a'></iframe>", 100_000), nil},
		{"frames in one another", r("<iframe srcdoc='", 1) + r("<div>", 300) + r("<iframe srcdoc=&quot;"+r("<p>", 300)+"&quot;></iframe>", 5000) + "'>", nil},
		{"links to a long address in a frame", "<iframe srcdoc='<base href=http://example.com/" + r("a", 100_000) + "/>" + r("<a href=b>c</a>", 2000) + "'>", []failure.Code{large}},
		{"JSON of many things", `<script type="application/ld+json">[` + r("{},", 200_000) + "{}]</script>a", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			limit := time.Minute
			if slices.Contains(c.ends, late) {
				limit = time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			defer cancel()
			start := time.Now()
			var err error
			most := heap(func() {
				_, err = Of(ctx, []byte(c.page), "text/html", "https://example.com/", Selection{Main: true}, false)
			})
			took := time.Since(start)
			code := failure.Code("")
			if f := failure.Of(err); f != nil {
				code = f.Code
			} else if err != nil {
				t.Fatal(err)
			}
			if c.ends == nil {
				c.ends = []failure.Code{""}
			}
			t.Logf("%d KB: %q after %v and %d MB", len(c.page)>>10, code, took.Round(time.Millisecond), most)
			if !slices.Contains(c.ends, code) {
				t.Errorf("it ends with %q, want one of %q", code, c.ends)
			}
			if took > limit+10*time.Second || most > 800 {
				t.Errorf("it took %v and %d MB", took, most)
			}
		})
	}
}

// A page may be one long line, of anything, and so may a value.
func TestALongLineTakesNoLongTime(t *testing.T) {
	var ticks strings.Builder
	for run := 1; ticks.Len() < 500_000; run++ {
		ticks.WriteString(strings.Repeat("`", run) + " ")
	}
	lines := []string{ticks.String()}
	for _, part := range []string{"a", "&", "*", "`a", "~~", "[", "![", "\\", "<", "*a `` ", "$", "1 000 ", "111 ", "1,111"} {
		lines = append(lines, strings.Repeat(part, 500_000/len(part))+"1")
	}
	for _, line := range lines {
		start := time.Now()
		seen(line)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("a line of %.10q takes %v", line, took)
		}
	}
}

// A page can be made so that a selector takes long: here every step but the first finds
// what it looks for, everywhere.
func TestSelectorsOnPagesMadeForThem(t *testing.T) {
	deep, wide := strings.Repeat("<div>", 500)+"<b>", strings.Repeat("<div></div>", 40_000)+"<b>"
	for name, c := range map[string]struct{ page, selector string }{
		"six steps down":          {deep, "z div div div div div b"},
		"twenty steps down":       {deep, "z" + strings.Repeat(" div", 19) + " b"},
		"six steps down, partly":  {deep, "z > div div > div div > div b"},
		"six steps beside":        {wide, "z ~ div ~ div ~ div ~ div ~ b"},
		"steps beside, then down": {wide, "z div ~ div div ~ div ~ b"},
		"in a condition":          {deep, "b:not(z div div div div div b)"},
		"in what an element has":  {deep, "body:has(z div div div div div b)"},
	} {
		doc := parsed(t, c.page)
		s, err := ParseSelector(c.selector)
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		for n := range doc.Descendants() {
			if n.Data == "b" || n.Data == "body" {
				s.Match(t.Context(), n)
			}
		}
		if took := time.Since(started); took > time.Second {
			t.Errorf("%s: %s took %s", name, c.selector, took)
		}
	}
}

func TestChoosingLinesEndsWithItsTime(t *testing.T) {
	c, err := ChooseLines(nil, []string{"/(a?){1000}b/"})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"one line": strings.Repeat("a", 5<<20), "many lines": strings.Repeat(strings.Repeat("a", 1000)+"\n", 5<<10)} {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		start := time.Now()
		_, _, err := c.Of(ctx, text)
		cancel()
		if took := time.Since(start); !failure.Is(err, failure.Timeout) || took > 30*time.Second {
			t.Errorf("%s: %v after %v, want a timeout", name, err, took)
		}
	}
}

// What a file repeats takes no longer than it is.
func TestManyTablesInAMarkdownFileTakeNoLongTime(t *testing.T) {
	r := strings.Repeat
	for name, file := range map[string]string{
		"many of them":               r("<table><tr><td>a<td>b</table>\n", 40_000),
		"many on one line":           r("<table><tr><td>a<td>b</table>", 40_000),
		"many without a row":         r("<table>", 500_000) + r("</table>", 500_000),
		"many that do not end":       r("<table>\n", 1_000_000),
		"many that end":              r("</table>\n", 1_000_000),
		"many in one another":        r("<table><tr><td>", 300_000) + r("</table>", 300_000),
		"ticks without an end":       "<table><tr><td>" + r("` ``  ", 1_000_000) + "</table>",
		"comments without an end":    "<table><tr><td>a<td>" + r("<!--", 2_000_000) + "</table>",
		"blocks of code":             r("```\n<table>\n", 500_000),
		"quotations in one another":  r("> ", 100_000) + "<table><tr><td>a<td>b" + r("\n"+r("> ", 100), 10_000) + "</table>",
		"cells that say they span":   "<table>" + r("<tr><td rowSpan={9999} colSpan={9999}>a<td>b", 50_000) + "</table>",
		"a table of very many cells": "<table>" + r("<tr>"+r("<td>a", 10), 100_000) + "</table>",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		start := time.Now()
		c, err := Of(ctx, []byte(file), "text/markdown", "https://example.com/a.md", Selection{Lines: true}, false)
		if took := time.Since(start); err != nil {
			t.Errorf("%s: %v after %s", name, err, took)
		} else if c.Markdown == "" {
			t.Errorf("%s: nothing is left", name)
		}
		cancel()
	}
}
