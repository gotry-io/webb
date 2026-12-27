package content

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

func TestAPageThatIsSentInPieces(t *testing.T) {
	for name, test := range map[string]struct{ page, want string }{
		"what is shown until then": {
			`<main><h1>Prices</h1><!--$?--><template id="B:0"></template><p>Loading…</p><!--/$--><p>With tax</p></main>
			<div hidden id="S:0"><p>10 euros</p></div><script>$RC("B:0","S:0")</script>`,
			"# Prices\n\n10 euros\n\nWith tax"},
		"with others in it": {
			`<main><!--$?--><template id="B:0"></template><!--$--><p>Lo</p><!--/$--><!--$?--><template id="B:1"></template><p>ading</p><!--/$--><!--/$--><p>End</p></main>
			<div hidden id="S:0"><p>10 euros</p></div>`,
			"10 euros\n\nEnd"},
		"a piece within a piece, whichever comes first": {
			`<main><!--$?--><template id="B:0"></template><!--/$--></main>
			<div hidden id="S:2"><p>c</p></div>
			<div hidden id="S:0"><p>a</p><template id="P:1"></template><p>d</p></div>
			<div hidden id="S:1"><p>b</p><!--$?--><template id="B:2"></template>…<!--/$--></div>`,
			"a\n\nb\n\nc\n\nd"},
		"rows of a table": {
			`<main><table><tbody><tr><th>a</th><th>b</th></tr><template id="P:1"></template></tbody></table></main>
			<table hidden><tbody id="S:1"><tr><td>c</td><td>d</td></tr></tbody></table>`,
			"| a | b |\n|---|---|\n| c | d |"},
		"under a name of the page's own": {
			`<main><!--$?--><template id=":app-B:a"></template>…<!--/$--></main><div hidden id=":app-S:a"><p>Text</p></div><div hidden id="S:a"><p>Other</p></div>`,
			"Text"},
		"what never came": {
			`<main><p>Text</p><!--$?--><template id="B:0"></template><p>Loading…</p><!--/$--></main>`,
			"Text\n\nLoading…"},
		"a piece without a place": {
			`<main><p>Text</p></main><div hidden id="S:0"><p>Other</p></div>`, "Text"},
		"a piece in one without a place": {
			`<main><p>Text</p></main><div hidden id="S:0"><p>Other</p><template id="P:1"></template></div><div hidden id="S:1">More</div>`, "Text"},
		"a piece in its own place": {
			`<main><p>Text</p><div id="S:0"><p>Other</p><template id="P:0"></template></div></main>`, "Text\n\nOther"},
		"a page of another kind": {
			`<main><p>Text</p><template id="B:0"></template><p>Other</p></main><div hidden id="S:0">More</div>`, "Text\n\nOther"},
	} {
		c, err := Of(t.Context(), []byte("<!DOCTYPE html><body>"+test.page), "text/html", "https://example.com/", Selection{Main: true}, false)
		if err != nil || c.Markdown != test.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, c.Markdown, test.want)
		}
	}
}

// What an author can make of it has an end.
func TestPiecesWithoutAnEnd(t *testing.T) {
	var around, deep, long, back strings.Builder
	for i := range 20_000 {
		fmt.Fprintf(&around, `<div id="S:%x"><template id="P:%x"></template></div>`, i, (i+1)%20_000)
		fmt.Fprintf(&deep, `<div hidden id="S:%x"><div><template id="P:%x"></template></div></div>`, i, i+1)
		fmt.Fprintf(&long, `<div hidden id="S:%x">a<b></b><template id="P:%x"></template></div>`, i, i+1)
		fmt.Fprintf(&back, `<div hidden id="S:%x">a<b></b><template id="P:%x"></template></div>`, 20_000-i, 20_001-i)
	}
	for name, test := range map[string]struct {
		page  string
		fails bool
	}{
		"in a circle":           {around.String(), false},
		"deep in one another":   {`<template id="P:0"></template>` + deep.String(), true},
		"one behind the others": {`<template id="P:0"></template>` + long.String(), false},
		"the last one first":    {`<template id="P:1"></template>` + back.String(), false},
	} {
		began := time.Now()
		_, err := Of(t.Context(), []byte("<body>"+test.page), "text/html", "https://example.com/", Selection{}, false)
		if failure.Is(err, failure.TooLarge) != test.fails || err != nil && !test.fails && !failure.Is(err, failure.Empty) {
			t.Errorf("%s: %v", name, err)
		}
		t.Logf("%s took %v", name, time.Since(began))
	}
}
