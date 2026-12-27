package mcp

import (
	"fmt"
	"strings"
	"testing"
)

func TestContents(t *testing.T) {
	for _, c := range []struct {
		name  string
		parts []string
		want  string
	}{
		{"headings", []string{"\n<page 1a>\n# One\n\ntext\n\n## [Two](https://example.com/a_b)\n", "text\n#hashtag\n", "### Three #3\n"}, "Part 1: One; Two\nPart 3: Three #3"},
		{"code over two parts", []string{"````sh\n# no\n```\n", "# no\n````\n# yes\n"}, "Part 2: yes"},
		{"pages", []string{"<!-- page 2 -->\n# One\n1. a <!-- page 3 -->\n", "text", "<!-- page 4 -->"}, "Part 1, up to page 3: One\nPart 3, up to page 4"},
		{"none", []string{"text", "text"}, ""},
		{"a long one", []string{"# " + strings.Repeat("word ", 30), ""}, "Part 1: " + strings.TrimSpace(strings.Repeat("word ", 16)) + "…"},
	} {
		if got := contents(c.parts); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
	// The highest come first where there is no room for all, and each part has its place.
	var parts []string
	for n := range 300 {
		parts = append(parts, fmt.Sprintf("### One deep in %d\n### Another, with more words, in %d\n# High in %d\n", n, n, n))
	}
	got := strings.Split(contents(parts), "\n")
	if len(got) != 300 || got[0] != "Part 1: One deep in 0; High in 0; …" || got[299] != "Part 300: One deep in 299; High in 299; …" {
		t.Errorf("got %d lines, %q and %q", len(got), got[0], got[len(got)-1])
	}
}

func TestTheFirstPartSaysWhatIsInEach(t *testing.T) {
	r := newReading()
	r.add("", "page", "# One\n\n"+strings.Repeat("text ", maxPart/5)+"\n\n# Two")
	r.end("")
	r.outline()
	first, err := r.part(t.Context(), 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := quoted(t, first); len(got) != 2 || got[0] != "Part 1: One\nPart 2: Two" || !strings.HasPrefix(got[1], "# One") {
		t.Errorf("got %.300s", first)
	}
	if second, err := r.part(t.Context(), 2, 0, nil); err != nil || strings.Contains(second, "Part 1: ") {
		t.Errorf("got %.300s, %v", second, err)
	}
	r = newReading()
	r.add("", "page", "# One")
	r.end("")
	if r.outline(); strings.Contains(r.whole(), "Part 1") {
		t.Errorf("a page of one part has contents: %s", r.whole())
	}
}
