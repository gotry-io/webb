package content

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

func parsed(t *testing.T, page string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// matched are the elements a selector matches, by webb and by cascadia.
func matched(t *testing.T, doc *html.Node, text string) (ours, theirs []*html.Node) {
	t.Helper()
	s, err := ParseSelector(text)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	for n := range doc.Descendants() {
		if s.Match(t.Context(), n) {
			ours = append(ours, n)
		}
	}
	return ours, cascadia.QueryAll(doc, mustGroup(text))
}

func mustGroup(text string) cascadia.SelectorGroup {
	g, err := cascadia.ParseGroup(text)
	if err != nil {
		panic(err)
	}
	return g
}

func equal(a, b []*html.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSelectorsAreReadAsCascadiaReadsThem(t *testing.T) {
	doc := parsed(t, `<div id="1a" class="a>b"><p title="x, y ) z">One <b>in</b></p><!-- c --> text <p lang="en">Two (2)</p><i></i><input disabled><b class="sm@lg">3</b></div><p>it's</p>`)
	for text, want := range map[string]int{
		`p`: 3, `*`: 11, ` div /* a > b */ p `: 2, `div>p`: 2, `p+p`: 1, `p~i , p ~ b`: 2, `p/**/b`: 1,
		`#\31 a`: 1, `#\31 a > p`: 2, `#\000031a p`: 2, `.a\>b p`: 2, `.sm\@lg`: 1, `[class="a>b"] b`: 2, `p[title='x, y ) z'] b`: 1, `[title="\"a\" ]"], i`: 1,
		`p:contains("two (")`: 1, `p:contains(two)`: 1, `p:matches(\([0-9]\))`: 1, `p:matches(it's), i`: 2, `p:matches([(]2[)])`: 1,
		`div > :not(p):not(i, b)`: 1, `p:not( div  p )`: 1, `:has(b)`: 4, `div:has( p + p ) > i`: 1, `DIV:NOT(.x):Has(P)`: 1,
		`p:nth-child( 2n + 1 )`: 1, `p:first-child b`: 1, `p:lang(en)`: 1, `body>*`: 2, `:not(:not(p))`: 3, `:has(:not(:contains("x"))) > input:disabled`: 1,
	} {
		ours, theirs := matched(t, doc, text)
		if !equal(ours, theirs) || len(ours) != want {
			t.Errorf("%s: %d elements match, and cascadia finds %d; want %d", text, len(ours), len(theirs), want)
		}
	}
	for text, says := range map[string]string{
		"": "", "a >": "", "> a": "", "a,,b": "", "//a": "XPath", "(//a)[1]": "XPath", "xpath:a": "XPath", ":scope": "", "a@href": "", "a::before": "", ":has(": "", "a)": "",
		"a:not(b": "ends where", "a:not()": "\")\" is not", ":has(> > a)": "\">\" is not", "a:not(> b)": "\">\" is not", ":has(a:not(> b))": "\">\" is not", "a:has(>)": "\")\" is not", "a:haschild(b)": ":has(> a)",
		":has(a:has(b))": "holds another", ":has(a:not(:has(b)))": "holds another", strings.Repeat("a", 2001): "more than 2000 characters",
	} {
		if s, err := ParseSelector(text); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%.40q: got %v, %v, want an error that says %q", text, s, err, says)
		}
	}
}

// Whatever is written, webb takes for a selector what cascadia does, but for the :has() of
// one.
func TestWhatIsASelector(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	parts := []string{"a", "b", ".x", "#i", "*", " ", " ", ",", ">", "+", "~", "(", ")", "[", "]", "[a]", `[a="b"]`, `"`, "'", `\`, `\31 `, "/", "/* c */", "/*", "*/", "|", "=", "@", "1", ":", "::", ":not(", ":has(", ":contains(", ":matches(a", ":first-child", ":nth-child(2n)", "é"}
	taken := 0
	for range 200_000 {
		text := ""
		for range 1 + r.IntN(8) {
			text += parts[r.IntN(len(parts))]
		}
		_, ours := ParseSelector(text)
		_, theirs := cascadia.ParseGroup(text)
		if ours == nil {
			taken++
		}
		if (ours == nil) != (theirs == nil) && !strings.Contains(text, ":has(") {
			t.Fatalf("%q: %v, and cascadia says %v", text, ours, theirs)
		}
	}
	if taken < 1000 {
		t.Errorf("only %d were selectors, which proves little", taken)
	}
}

func TestWhichSelectorsABrowserKnows(t *testing.T) {
	for text, own := range map[string]bool{".a:not(b) > c:has(d):nth-child(2)": false, "a:contains('b')": true, "p, :not(a:matches(b))": true, "a:has(> b, + c)": false, "[title=':contains(a)']": false} {
		if s, err := ParseSelector(text); err != nil || s.Own != own {
			t.Errorf("%s: got %+v, %v, want own %t", text, s, err, own)
		}
	}
}

// Whatever a selector is made of, it matches what cascadia, trying every way, finds.
func TestSelectorsMatchWhatCascadiaFinds(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	pick := func(from ...string) string { return from[r.IntN(len(from))] }
	var tree func(depth int) string
	tree = func(depth int) string {
		var b strings.Builder
		for range r.IntN(4) {
			name := pick("i", "b", "u")
			b.WriteString("<" + name + pick("", " class=x", " class=y") + ">" + pick("", "text"))
			if depth > 0 {
				b.WriteString(tree(depth - 1))
			}
			b.WriteString("</" + name + ">")
		}
		return b.String()
	}
	var selector func(steps, depth int, has bool) string
	selector = func(steps, depth int, has bool) string {
		var b strings.Builder
		for i := range 1 + r.IntN(steps) {
			if i > 0 {
				b.WriteString(pick(" ", " ", ">", " + ", "~"))
			}
			b.WriteString(pick("i", "b", "u", "*", ".x", ".y", "i.x"))
			if depth > 0 && r.IntN(4) == 0 {
				if has || r.IntN(2) == 0 {
					b.WriteString(":not(" + selector(5, depth-1, has) + ")")
				} else { // cascadia lets several steps begin above the element
					b.WriteString(":has(" + selector(1, depth-1, true) + ")")
				}
			}
		}
		if r.IntN(6) == 0 {
			b.WriteString(", " + selector(steps, 0, has))
		}
		return b.String()
	}
	some := 0
	for range 300 {
		page := "<section>" + tree(5) + "</section>"
		doc := parsed(t, page)
		for range 20 {
			text := selector(5, 2, false)
			ours, theirs := matched(t, doc, text)
			if !equal(ours, theirs) {
				t.Fatalf("%s in %s: %d elements match, and cascadia finds %d", text, page, len(ours), len(theirs))
			}
			if len(ours) > 0 && strings.ContainsAny(text, " >+~") {
				some++
			}
		}
	}
	if some < 500 {
		t.Errorf("only %d selectors matched something, which proves little", some)
	}
}

// What a :has() names stands to its element as CSS says. A browser would find the same by
// looking from the element itself, which :scope is there and a mark of its own here.
func TestWhatAnElementHas(t *testing.T) {
	doc := parsed(t, `<main><ul id=1><li id=2 class=x><b id=3></b><i id=4 class=x><b id=5></b></i></li><li id=6><i id=7></i></li></ul><p id=8></p><ul id=9><li id=10><b id=11></b></li></ul></main>`)
	matched := 0
	for _, has := range []string{"b", "> b", "> i", ">i > b", "> i b", "i b", "li b", "ul b", "+ li", "+ ul", "+ p", "+ p + ul", "~ ul", "~ ul b", "~ ul > b", "~ p ~ ul > li", "+ i", "+ i > b",
		"> li + li", "> li ~ li > i", ".x .x", "li .x b", "> :not(b)", "> li:not(.x)", "main b", "b, + p", "> p, > b"} {
		s, err := ParseSelector(":has(" + has + ")")
		if err != nil {
			t.Fatal(err)
		}
		for n := range doc.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			n.Attr = append(n.Attr, html.Attribute{Key: "scope"})
			var from []string
			for part := range strings.SplitSeq(has, ",") {
				from = append(from, "[scope] "+part)
			}
			want := len(cascadia.QueryAll(doc, mustGroup(strings.Join(from, ", ")))) > 0
			n.Attr = n.Attr[:len(n.Attr)-1]
			if got := s.Match(t.Context(), n); got != want {
				t.Errorf(":has(%s) at %s %v: %t, want %t", has, n.Data, n.Attr, got, want)
			} else if got {
				matched++
			}
		}
	}
	if matched < 50 {
		t.Errorf("only %d elements have what was asked for, which proves little", matched)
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

func TestAMatchEndsWithItsTime(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := mustSelector("body:has(b)")
	for n := range parsed(t, "<b>").Descendants() {
		if s.Match(ctx, n) {
			t.Error("it matches after its time")
		}
	}
}
