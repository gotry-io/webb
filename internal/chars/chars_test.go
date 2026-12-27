package chars

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestClean(t *testing.T) {
	for given, want := range map[string]string{
		"":                            "",
		"plain, tabs\tand\n\nlines\n": "plain, tabs\tand\n\nlines\n",
		// What a terminal would do: change its title, clear the screen, color, erase.
		"a\x1b]0;title\x07b\x1b[2Jc\u009b31md\b\b\x00e\x7f": "a]0;titleb[2Jc31mde",
		"one\r\ntwo\rthree\r\r\nfour":                       "one\ntwo\nthree\n\nfour",
		"page\fnext\vline\u0085end":                         "page next line end",
		// Turned around, "exe.fdp" is read as "pdf.exe".
		"annual\u202Efdp.exe\u202C \u202Dx": "annualfdp.exe\u202C x",
		// Marks, embeddings and isolates that right-to-left text is written with.
		"\u200Fשלום (\u2066HTML\u2069) \u202Babc\u202C\u200E\u061C": "\u200Fשלום (\u2066HTML\u2069) \u202Babc\u202C\u200E\u061C",
		// What compares pages passes over, and what an emoji is made of.
		"co\u00ADop \u200Bx\uFEFF 👩\u200D💻 🏴\U000E0067\U000E007F \u00A0": "co\u00ADop \u200Bx\uFEFF 👩\u200D💻 🏴\U000E0067\U000E007F \u00A0",
		"\x9b1m \xff\xfe é \uFFFD": "\uFFFD1m \uFFFD\uFFFD é \uFFFD",
	} {
		if got := Clean(given); got != want {
			t.Errorf("%q: got %q, want %q", given, got, want)
		}
	}
}

func TestCleanAddress(t *testing.T) {
	for given, want := range map[string]string{
		"https://example.com/é?q=a b":        "https://example.com/é?q=a b",
		"/a\x1b[2J\u009b?\x00\u202E\r\x9b\t": "/a%1B[2J%C2%9B?%00%E2%80%AE%0D\uFFFD\t",
	} {
		if got := CleanAddress(given); got != want {
			t.Errorf("%q: got %q, want %q", given, got, want)
		}
	}
}

func TestCleanName(t *testing.T) {
	for given, want := range map[string]string{
		"my-element": "my-element", "ключ": "ключ",
		"scr\x01ipt": "scr\uFFFDipt", "a\vonclick": "a\uFFFDonclick", "a\u0085b\u202e\xff": "a\uFFFDb\uFFFD\uFFFD",
	} {
		if got := CleanName(given); got != want {
			t.Errorf("%q: got %q, want %q", given, got, want)
		}
	}
}

func FuzzClean(f *testing.F) {
	f.Add("a\x1b[2J\r\n\u202E\x9b")
	f.Fuzz(func(t *testing.T, given string) {
		got := Clean(given)
		if !utf8.ValidString(got) || strings.ContainsFunc(got, func(r rune) bool { return unicode.IsControl(r) && r != '\t' && r != '\n' }) {
			t.Fatalf("%q: got %q", given, got)
		}
		if Clean(got) != got {
			t.Fatalf("%q: got %q, and from that %q", given, got, Clean(got))
		}
	})
}
