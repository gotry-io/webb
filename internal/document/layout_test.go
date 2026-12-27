package document

import (
	"context"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/content"
)

// set is a piece of text of a size at a place, as wide as such a text is.
func set(size, x, y float64, text string) piece {
	width := 0.5
	if wide([]rune(text)[0]) {
		width = 1
	}
	return piece{box: box{x, y + size, x + width*size*float64(len([]rune(text))), y}, text: text, size: size}
}

// laidOut is what is written of pages.
func laidOut(pages ...[]piece) string { return markedFrom(1, false, pages...) }

// markedFrom is what is written of pages, the first of which has a number.
func markedFrom(first int, marks bool, pages ...[]piece) string {
	p := &page{Budget: content.NewBudget(context.Background(), content.MaxHTML)}
	write(pages, first, marks, p)
	return p.body.String()
}

func TestWherePagesBegin(t *testing.T) {
	at := func(y float64, text string) piece { return set(10, 50, y, text) }
	mark := func(number string) string { return `<span role="doc-pagebreak" aria-label="` + number + `"></span>` }
	row := func(y float64) []piece {
		return []piece{set(10, 50, y, "a"), set(10, 200, y, "b"), set(10, 400, y, "c")}
	}
	for _, c := range []struct {
		name  string
		first int
		pages [][]piece
		want  string
	}{
		{"between paragraphs", 1, [][]piece{{at(700, "One.")}, {at(700, "Two.")}}, "<p>One.</p>\n" + mark("2") + "<p>Two.</p>\n"},
		{"in a paragraph", 1, [][]piece{{at(700, "It goes")}, {at(700, "on here."), at(600, "Two.")}}, "<p>It goes on here.</p>\n" + mark("2") + "<p>Two.</p>\n"},
		{"in a paragraph over three", 1, [][]piece{{at(700, "It goes")}, {at(700, "on and")}, {at(700, "on."), at(600, "Two.")}}, "<p>It goes on and on.</p>\n" + mark("3") + "<p>Two.</p>\n"},
		{"in a list", 1, [][]piece{{at(700, "1. one"), at(680, "2. two")}, {at(700, "3. three")}}, `<ol start="1"><li>one</li>` + "\n<li>two " + mark("2") + "</li>\n<li>three</li>\n</ol>\n"},
		{"in a table", 1, [][]piece{append(row(700), row(680)...), append(row(700), row(680)...)}, "<table><tr><th>a</th><th>b</th><th>c</th></tr>\n<tr><td>a</td><td>b</td><td>c</td></tr>\n</table>\n" +
			mark("2") + "<table><tr><th>a</th><th>b</th><th>c</th></tr>\n<tr><td>a</td><td>b</td><td>c</td></tr>\n</table>\n"},
		{"without a text", 1, [][]piece{{at(700, "One.")}, nil, {at(700, "Three.")}, nil}, "<p>One.</p>\n" + mark("3") + "<p>Three.</p>\n"},
		{"in the middle of a document", 7, [][]piece{{at(700, "One.")}, {at(700, "Two.")}}, mark("7") + "<p>One.</p>\n" + mark("8") + "<p>Two.</p>\n"},
	} {
		t.Run(c.name, func(t *testing.T) { same(t, markedFrom(c.first, true, c.pages...), c.want) })
	}
}

func TestColumnsOfText(t *testing.T) {
	same(t, laidOut([]piece{
		set(10, 50, 700, "The left column is read before"), set(10, 50, 688, "the right one, and a sentence"), set(10, 50, 676, "that is not at its end there"),
		set(10, 300, 700, "goes on in the right one."), set(10, 300, 676, "Another begins."),
	}), `<p>The left column is read before the right one, and a sentence that is not at its end there goes on in the right one.</p>
<p>Another begins.</p>
`)
	t.Run("drawn line by line", func(t *testing.T) {
		const left, right = "Words on the left, of which there are many enough", "and words on the right, of which there are as many"
		var page []piece
		for i := range 3 {
			page = append(page, set(10, 50, 700-12*float64(i), left), set(10, 330, 700-12*float64(i), right))
		}
		same(t, laidOut(page), "<p>"+left+" "+left+" "+left+" "+right+" "+right+" "+right+"</p>\n")
	})
}

func TestScriptsWithoutSpaces(t *testing.T) {
	same(t, laidOut([]piece{set(10, 50, 700, "一段文字到行尾不"), set(10, 50, 686, "需要空格，")}), "<p>一段文字到行尾不需要空格，</p>\n")
}

func TestTables(t *testing.T) {
	line := func(y float64, cells ...piece) []piece {
		for i := range cells {
			cells[i].top, cells[i].bottom = y+10, y
		}
		return cells
	}
	at := func(x float64, text string) piece { return set(10, x, 0, text) }
	rows := func(rows ...[]piece) string {
		var page []piece
		for _, r := range rows {
			page = append(page, r...)
		}
		return laidOut(page)
	}
	t.Run("columns close to each other", func(t *testing.T) {
		same(t, rows(
			line(700, at(50, "model"), at(102, "top-1"), at(150, "top-5")),
			line(688, at(50, "plain-34"), at(102, "28.54"), at(150, "10.02")),
			line(676, at(50, "ResNet-34"), at(102, "25.03"), at(150, "7.76")),
			line(660, at(50, "Table 3. The share of errors, in percent of the images of the set")),
		), "<table><tr><th>model</th><th>top-1</th><th>top-5</th></tr>\n<tr><td>plain-34</td><td>28.54</td><td>10.02</td></tr>\n<tr><td>ResNet-34</td><td>25.03</td><td>7.76</td></tr>\n</table>\n<p>Table 3. The share of errors, in percent of the images of the set</p>\n")
	})
	t.Run("a cell of two lines", func(t *testing.T) {
		same(t, rows(
			line(700, at(50, "Plan"), at(150, "For"), at(300, "Price")),
			line(684, at(50, "Pro"), at(150, "teams that"), at(300, "$20")),
			line(672, at(150, "grow")),
			line(656, at(50, "Free"), at(150, "everyone"), at(300, "$0")),
		), "<table><tr><th>Plan</th><th>For</th><th>Price</th></tr>\n<tr><td>Pro</td><td>teams that grow</td><td>$20</td></tr>\n<tr><td>Free</td><td>everyone</td><td>$0</td></tr>\n</table>\n")
	})
	t.Run("a list is none", func(t *testing.T) {
		same(t, rows(
			line(700, at(50, "•"), at(80, "one")), line(684, at(50, "•"), at(80, "two")), line(668, at(50, "•"), at(80, "three")),
			line(652, at(50, "o"), at(80, "four")), line(636, at(50, "7."), at(80, "seven")),
		), "<ul><li>one</li>\n<li>two</li>\n<li>three</li>\n<li>four</li>\n</ul>\n<ol start=\"7\"><li>seven</li>\n</ol>\n")
	})
}

func TestWhatFramesPages(t *testing.T) {
	var pages [][]piece
	for _, text := range []string{"One.", "Two.", "Three.", "Four."} {
		pages = append(pages, []piece{set(8, 50, 760, "Report"), set(10, 50, 400, text), set(8, 300, 30, "Page "+string(text[0]%10+'0'))})
	}
	if got := laidOut(pages...); strings.Contains(got, "Report") || strings.Contains(got, "Page") || strings.Count(got, "<p>") != 4 {
		t.Errorf("got %s", got)
	}
	// Two pages alike say nothing about what frames them.
	if got := laidOut(pages[:2]...); !strings.Contains(got, "Report") {
		t.Errorf("got %s", got)
	}
}

func TestHeadings(t *testing.T) {
	bold := func(p piece) piece { p.bold = true; return p }
	text := func(y float64) []piece {
		return []piece{set(10, 50, y, "Some text"), set(10, 50, y-12, "that is of two lines")}
	}
	var page []piece
	for _, part := range [][]piece{
		{set(20, 50, 700, "Large")}, text(680), {set(14, 50, 640, "3 Smaller")}, text(620), {bold(set(10, 50, 580, "3.1 Bold"))}, text(560),
		{bold(set(10, 50, 520, "Not one, since it is a sentence."))}, text(500),
	} {
		page = append(page, part...)
	}
	same(t, laidOut(page), strings.ReplaceAll(`<h1>Large</h1>
<p>TEXT</p>
<h2>3 Smaller</h2>
<p>TEXT</p>
<h3>3.1 Bold</h3>
<p>TEXT</p>
<p>Not one, since it is a sentence.</p>
<p>TEXT</p>
`, "TEXT", "Some text that is of two lines"))
}
