package content

import (
	"strings"
	"testing"
)

func TestAScript(t *testing.T) {
	t.Parallel()
	for page, want := range map[string]bool{
		"<p>Text</p><script src=/a.js></script>":                                   true,
		"<SCRIPT\ntype=module>import '/a.js'</SCRIPT>":                             true,
		"<script type='text/javascript'>a()</script>":                              true,
		"<script>a()</script>":                                                     true,
		"<p>Text</p>":                                                              false,
		"<scripts>Text</scripts>":                                                  false,
		"<script type=\"application/ld+json\">{}</script><p>Text":                  false,
		"<script type=\"application/ld+json\">{}</script><p>Text<script>a()":       true,
		"<script type=\"speculationrules\">{}</script>" + strings.Repeat("x", 100): false,
	} {
		for _, long := range []int{1, 7, 1000} {
			var s Scout
			seen := false
			for rest := page; rest != ""; {
				n := min(long, len(rest))
				seen = seen || s.Sees([]byte(rest[:n]))
				rest = rest[n:]
			}
			if seen != want {
				t.Errorf("%s in parts of %d: %v", page, long, seen)
			}
		}
	}
	var endless Scout
	for range 100 {
		if endless.Sees([]byte("<script " + strings.Repeat("a", 10_000))) {
			t.Error("a tag without an end is a script")
		}
	}
	if len(endless.rest) > 2*longestTag {
		t.Errorf("%d bytes of it are kept", len(endless.rest))
	}
}
