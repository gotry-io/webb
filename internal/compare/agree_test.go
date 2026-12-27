package compare

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func agreed(t *testing.T, held, a, b string) (string, agreement) {
	t.Helper()
	names := table{}
	got := agree(names.lines(held), names.lines(a), names.lines(b))
	return join(got.lines), got
}

func TestAgree(t *testing.T) {
	for _, c := range []struct{ name, held, a, b, want string }{
		{"both say the same", "a\nb\nc", "a\nx\nc", "a\nx\nc", "a\nx\nc"},
		{"one is as held", "a\nb\nc", "a\nb\nc", "a\nx\nc", "a\nb\nc"},
		{"one lacks a block", "a\nb\nc\nd", "a\nd", "a\nb\nc\nd", "a\nb\nc\nd"},
		{"one has an advertisement", "a\nb", "a\nad\nb", "a\nb", "a\nb"},
		{"each has its own", "a\nAnna\nb", "a\nBob\nb", "a\nCarl\nb", "a\nAnna\nb"},
		{"two are gone where each has its own", "a\nx\nAnna\nb", "a\nBob\nb", "a\nCarl\nb", "a\nb"},
		{"a counter in a sentence", "Join 1,203 readers today", "Join 1,204 readers today", "Join 1,207 readers today", "Join 1,203 readers today"},
		{"a time in the same hour", "It is 16:42:21 here", "It is 17:14:16 here", "It is 17:20:49 here", "It is 16:42:21 here"},
		{"a price in the sentence of a counter", "Pro is $20, chosen by 1,203 readers", "Pro is $25, chosen by 1,204 readers", "Pro is $25, chosen by 1,207 readers", "Pro is $25, chosen by 1,204 readers"},
		{"a price above a counter", "Pro\n$20\n1,203 readers\nTeam", "Pro\n$25\n1,204 readers\nTeam", "Pro\n$25\n1,207 readers\nTeam", "Pro\n$25\n1,203 readers\nTeam"},
		{"a price below a counter", "Pro\n1,203 readers\n$20\nTeam", "Pro\n1,204 readers\n$25\nTeam", "Pro\n1,207 readers\n$25\nTeam", "Pro\n1,203 readers\n$25\nTeam"},
		{"a new line beside a counter", "Pro\n1,203 readers", "Pro\n1,204 readers\nSold out", "Pro\n1,207 readers\nSold out", "Pro\n1,203 readers\nSold out"},
		{"a new design around a counter", "a\nb\n1,203 readers", "x\ny\n1,204 readers\nz", "x\ny\n1,207 readers\nz", "x\ny\n1,203 readers\nz"},
		{"an experiment in an address", "[Post](https://example.com/post?at_exp=DO117.B)", "[Post](https://example.com/post?at_exp=DO116.A)", "[Post](https://example.com/post?at_exp=DO116.C)", "[Post](https://example.com/post?at_exp=DO117.B)"},
		{"another file beside a signature", "[Get](https://example.com/v2.zip?sig=a-1)", "[Get](https://example.com/v3.zip?sig=b-2)", "[Get](https://example.com/v3.zip?sig=b-3)", "[Get](https://example.com/v3.zip?sig=b-2)"},
		{"a list in random order", "1\n2\n3\n4\n5", "3\n1\n5\n2\n4", "2\n5\n4\n1\n3", "1\n2\n3\n4\n5"},
		{"an entry more in random order", "1\n2\n3\n4", "3\nnew\n1\n4\n2", "2\n4\n1\n3\nnew", "new\n1\n2\n3\n4"},
		{"an entry less in random order", "1\n2\n3\n4", "3\n1\n4", "4\n1\n3", "1\n3\n4"},
		{"both moved a line", "a\nb\nc\nd", "b\nc\nd\na", "b\nc\nd\na", "b\nc\nd\na"},
		{"two prices changed places beside a counter", "A\n$1\nB\n$2\n5 readers", "A\n$2\nB\n$1\n6 readers", "A\n$2\nB\n$1\n7 readers", "A\n$2\nB\n$1\n5 readers"},
	} {
		if got, _ := agreed(t, c.held, c.a, c.b); got != c.want {
			t.Errorf("%s: agree on\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

// What any two readings agree on: all of them where they are the same, nothing new where
// one is as held, and never a line that fewer than two of the three have.
func FuzzAgree(f *testing.F) {
	f.Add("abc", "bca", "cab")
	r := rand.New(rand.NewPCG(5, 6))
	for range 2000 {
		var texts [3]string
		for i := range texts {
			for range r.IntN(9) {
				texts[i] += string(rune('a' + r.IntN(6)))
			}
		}
		f.Add(texts[0], texts[1], texts[2])
	}
	f.Fuzz(func(t *testing.T, held, a, b string) {
		var in [3]string
		for i, text := range []string{held, a, b} {
			in[i] = strings.Join(strings.Split(text, ""), "\n")
		}
		names := table{}
		h, la, lb := names.lines(in[0]), names.lines(in[1]), names.lines(in[2])
		for _, c := range []struct {
			name string
			b    []line
			want []line
		}{{"the same", la, la}, {"held", h, h}} {
			if got := agree(h, la, c.b).lines; !slices.Equal(keys(got), keys(c.want)) {
				t.Fatalf("held %q: readings %q and %s one agree on %q", held, a, c.name, join(got))
			}
		}
		if got := agree(h, h, lb).lines; !slices.Equal(keys(got), keys(h)) {
			t.Fatalf("held %q, read again and then %q: agree on %q", held, b, join(got))
		}
		inH, inA, inB, got := count(keys(h)), count(keys(la)), count(keys(lb)), count(keys(agree(h, la, lb).lines))
		for _, l := range slices.Concat(h, la, lb) {
			k := l.key
			n := []int{inH[k], inA[k], inB[k]}
			slices.Sort(n)
			// A held line may stay without a reading that has it, where each has another.
			if got[k] < n[1] || got[k] > max(n[1], inH[k]) {
				t.Fatalf("held %q, read %q and %q: %q is there %d times", held, a, b, l.text, got[k])
			}
		}
	})
}
