package content

import "testing"

// ofFileInLines is what a monitor compares of a file.
func ofFileInLines(t *testing.T, kind, file string) string {
	t.Helper()
	c, err := Of(t.Context(), []byte(file), kind, "https://example.com/a.md", Selection{Lines: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	return c.Markdown
}

func TestTablesInAMarkdownFile(t *testing.T) {
	const prices = "| Model | Price |\n|---|---|\n| small | $1 |"
	for name, test := range map[string]struct{ file, want string }{
		"on one line": {"# Models\n\n<table style={{ width: \"100%\" }}><thead><tr><th><p>Model</p></th><th>Price</th></tr></thead><tbody><tr><td><p>small</p></td><td>$1</td></tr></tbody></table>\n\nText",
			"# Models\n\n" + prices + "\n\nText"},
		"a cell on each line, with blank ones": {"<table>\n<thead>\n<tr>\n<th>\n\nModel\n\n</th>\n<th>\n\nPrice\n\n</th>\n</tr>\n</thead>\n<tr>\n<td>\n\nsmall\n\n</td>\n<td>\n\n$1\n\n</td>\n</tr>\n</table>", prices},
		"beside other lines":                   {"Text\n<table><tr><th>Model<th>Price<tr><td>small<td>$1</table>\nMore", "Text\n\n" + prices + "\n\nMore"},
		"of a program's own name for it":       {"<Table><tr><th>Model</th><th>Price</th></tr><tr><td>small</td><td>$1</td></tr></Table>", prices},
		"behind another element":               {"<Tabs><Tab title=\"All\"><table><tr><th>Model<th>Price<tr><td>small<td>$1</table></Tab></Tabs>", "<Tabs><Tab title=\"All\">\n\n" + prices + "\n\n</Tab></Tabs>"},
		"two on one line":                      {"<table><tr><th>Model<th>Price<tr><td>small<td>$1</table> <table><tr><th>Model<th>Price<tr><td>small<td>$1</table>", prices + "\n\n" + prices},
		"in a quotation": {"> <table>\n>   <tr><th>Model</th><th>Price</th></tr>\n>\n>   <tr><td>small</td><td>$1</td></tr>\n> </table>\n> Text",
			"> | Model | Price |\n> |---|---|\n> | small | $1 |\n>\n> Text"},
		"in an item": {"1. <table><tr><th>Model<th>Price<tr><td>small<td>$1</table>\n2. Next", "1. | Model | Price |\n   |---|---|\n   | small | $1 |\n\n2. Next"},
		"with cells that span others": {"<table><tr><th>Kind</th><th>Size</th></tr><tr><td rowSpan={2}>image</td><td>1k</td></tr><tr><td>2k</td></tr><tr><td colSpan=\"2\">none</td></tr></table>",
			"| Kind | Size |\n|---|---|\n| image | 1k |\n| image | 2k |\n| none |  |"},
		"of one column":  {"<table><tr><td>One</td></tr><tr><td>Two</td></tr></table>", "One\n\nTwo"},
		"one in another": {"<table><tr><td>One</td></tr><tr><td><table><tr><th>Model<th>Price<tr><td>small<td>$1</table></td></tr></table>", "One\n\n" + prices},

		// What a cell holds is Markdown already.
		"with signs": {"<table><tr><th>**a\\_b**</th><th>[c](/c) and `d|e`</th></tr><tr><td>~~2~~ \\$1 *</td><td><a href=\"/f\"><strong>f</strong></a> | g &amp; h</td></tr></table>",
			"| **a\\_b** | [c](/c) and `d\\|e` |\n|---|---|\n| ~~2~~ \\$1 * | [**f**](/f) \\| g & h |"},
		"with texts that look like elements": {"<table><tr><td>`<sigh>`</td><td>0 \\<Token≤1M</td></tr><tr><td>&lt;key></td><td><Note title=\"New\">Soon</Note></td></tr></table>",
			"|  |  |\n|---|---|\n| `<sigh>` | 0 \\<Token≤1M |\n| \\<key> | \\<Note title=\"New\">Soon\\</Note> |"},
		"with paragraphs": {"<table><tr><td>\n\nOne\ntwo\n\nthree\\\nfour\n\n</td><td>5</td></tr></table>", "|  |  |\n|---|---|\n| One two<br />three<br />four | 5 |"},
		"with a picture":  {"<table><tr><td><Image src=\"/a.svg\" alt=\"\" width={28} /> A</td><td>5</td></tr></table>", "|  |  |\n|---|---|\n| ![](/a.svg) A | 5 |"},
	} {
		for _, kind := range []string{"text/markdown", "text/plain"} {
			if got := ofFileInLines(t, kind, test.file); got != test.want {
				t.Errorf("%s, as %s:\n%s\nwant\n%s", name, kind, got, test.want)
			}
		}
	}
	for name, file := range map[string]string{
		"in a block of code":        "```html\n<table><tr><td>a</td><td>b</td></tr></table>\n```",
		"in another block of code":  "~~~~\n~~~\n<table><tr><td>a</td><td>b</td></tr></table>\n~~~~",
		"with a block of code":      "<table><tr><td>a</td><td>\n\n```html\n<b>\n```\n\n</td></tr></table>",
		"within a line":             "Write `<table><tr><td>a</td><td>b</td></tr></table>` for it",
		"that only names the tags":  "- <table> begins one and </table> ends it",
		"without an end":            "<table><tr><td>a</td><td>b</td></tr>",
		"that holds nothing":        "<table><thead><tr /></thead><tbody /></table>",
		"of another name":           "<tables><tr><td>a</td><td>b</td></tr></tables>",
		"with an end that is alone": "</table>\n<tr><td>a</td><td>b</td></tr>",
	} {
		if got := ofFileInLines(t, "text/markdown", file); got != file {
			t.Errorf("%s: %q was made of %q", name, got, file)
		}
	}
	page := "<!DOCTYPE html>\n<table><tr><td>a</td><td>b</td></tr></table>"
	if got := ofFileInLines(t, "text/plain", page); got != page {
		t.Errorf("the text of a page is %q", got)
	}
	file := "<table><tr><td>a</td><td>b</td></tr></table>"
	if c, err := Of(t.Context(), []byte(file), "text/markdown", "https://example.com/a.md", Selection{}, false); err != nil || c.Markdown != file {
		t.Errorf("as it was served: %q, %v", c.Markdown, err)
	}
}
