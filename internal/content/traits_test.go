package content

import (
	"slices"
	"testing"
)

func TestWhatAPageIsBuiltOf(t *testing.T) {
	for name, c := range map[string]struct {
		page string
		want []string
	}{
		"its classes, numbers set aside": {`<body class="post postid-1234"><p class="lead">One<p class="lead">Two`,
			[]string{"class post", "class postid-0", "class lead"}},
		"the scripts it loads, without their versions": {`<p>One<script src="/app.js?v=1"></script><script src="../lib.js"></script><script>go()</script><script type="application/json" src="/data"></script>`,
			[]string{"script https://example.com/app.js", "script https://example.com/lib.js"}},
		"what stands empty": {`<div id="1"><!-- filled by a script --></div><p class="price"> </p><img class="photo" src="/a.png"><td class="none"></td>`,
			[]string{"empty div", "empty p", "class price", "empty .price", "class photo"}},
		"no pictures' parts": {`<p>One<svg class="icon"><path class="line"></path></svg>`, nil},
	} {
		got, err := Of(t.Context(), []byte("<title>T</title>"+c.page), "text/html", "https://example.com/docs/", Selection{Traits: true}, false)
		if err != nil || !slices.Equal(got.Traits, c.want) {
			t.Errorf("%s: %q, %v, want %q", name, got.Traits, err, c.want)
		}
	}
	if got, err := Of(t.Context(), []byte(`<p class="lead">One`), "text/html", "https://example.com", Selection{}, false); err != nil || got.Traits != nil {
		t.Errorf("not asked for: %q, %v", got.Traits, err)
	}
}
