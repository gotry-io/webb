package pattern

import (
	"context"
	"strings"
	"testing"
	"time"
)

func parse(t *testing.T, text string) *Pattern {
	t.Helper()
	p, err := Parse(text)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return p
}

func TestATextOrAnExpression(t *testing.T) {
	for _, test := range []struct {
		pattern, line string
		in            bool
	}{
		{"Sold out", "Pro: SOLD OUT today", true},
		{" sold   out\n", "sold out", true},
		{"Sold out", "sold", false},
		{"ÄRMEL", "zwei ärmel", true},
		{"/usr/bin", "in /USR/bin", true}, // what stands behind the last slash is no flag
		{"/", "a/b", true},
		{"//", "https://example.com", true},
		{"24/7", "open 24/7", true},
		{"a (b) [c] $5 5* x.y (?)", "A (B) [C] $5 5* X.Y (?)", true},
		{"/sold out/", "Sold out", false},
		{"/sold out/i", "Sold out", true},
		{`/^v\d+\./`, "v2.4", true},
		{`/^v\d+\./`, "of v2.4", false},
		{"/a|b$/", "x b", true},
		{"/https://[a-z]+/", "at https://example.com", true},
		{`/a\/b/`, "a/b", true},
		{"/(?i)x/", "X", true},
	} {
		if got := parse(t, test.pattern).In(t.Context(), test.line); got != test.in {
			t.Errorf("%q in %q is %t, want %t", test.pattern, test.line, got, test.in)
		}
	}
	for text, want := range map[string]string{
		"":                      "it is empty",
		" \n":                   "it is empty",
		"/(/":                   "/(/ is no regular expression: missing closing )",
		"/(?=a)b/":              "is no regular expression: invalid or unsupported Perl syntax",
		"/a/g":                  "behind the last slash of a pattern stands i, for capital and small letters alike, or nothing, and not g",
		"/a/im":                 "and not im",
		`\d+ people`:            `it looks like a pattern, which stands between slashes: /\d+ people/`,
		`v2\.4`:                 `between slashes: /v2\.4/`,
		"price.*€":              "/price.*€/",
		"(?i)recall":            "/(?i)recall/",
		"/a{1000}(b{1000}){1}/": "",
		"/" + strings.Repeat("[a-z]{900}", 12) + "/":        "takes more than 10,000 steps",
		"/" + strings.Repeat(`\pL?`, 200) + `\d{900}` + "/": "",
		strings.Repeat("ä", 1001):                           "more than 1,000 characters",
	} {
		_, err := Parse(text)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%.40q: %v, want one with %q", text, err, want)
		}
	}
}

func TestAPart(t *testing.T) {
	for _, test := range []struct{ pattern, text, want string }{
		{`/v([\d.]+)/`, "Release v2.4.1 (stable) of v3", "2.4.1"},
		{`/[\d.]+/`, "Release v2.4.1", "2.4.1"},
		{`/(?:only|just) (\d+)/`, "only 3 left", "3"},
		{`/in stock( at \d+ shops)?/`, "in stock", ""},
		{"/x/", "abc", ""},
	} {
		p := parse(t, test.pattern)
		if p.Groups() > 1 {
			t.Errorf("%s has %d groups", test.pattern, p.Groups())
		}
		if got := p.Part(t.Context(), test.text); got != test.want {
			t.Errorf("%s of %q is %q, want %q", test.pattern, test.text, got, test.want)
		}
		long := strings.Repeat("ß ", 20_000) + test.text
		if got := p.Part(t.Context(), long); got != test.want {
			t.Errorf("%s of a long text is %q, want %q", test.pattern, got, test.want)
		}
	}
	if n := parse(t, "/(a)(b)/").Groups(); n != 2 {
		t.Errorf("there are %d groups, want 2", n)
	}
	if !IsExpression("/a/") || IsExpression("a") || IsExpression("/usr/bin") {
		t.Error("an expression is not told from a text")
	}
}

// A line may have megabytes, and an expression be made to take its time.
func TestASearchEndsWithItsTime(t *testing.T) {
	p, line := parse(t, "/(a?){1000}b/"), strings.Repeat("a", 5<<20)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if p.In(ctx, line) || p.Part(ctx, line) != "" {
		t.Error("it is found")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
}
