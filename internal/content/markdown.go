package content

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/strikethrough"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// markdown writes the elements as Markdown. It changes them.
func markdown(roots []*html.Node, keepImages bool) (string, error) {
	links := commonmark.NewCommonmarkPlugin(commonmark.WithLinkEmptyHrefBehavior(commonmark.LinkBehaviorSkip), commonmark.WithLinkEmptyContentBehavior(commonmark.LinkBehaviorSkip))
	conv := converter.NewConverter(converter.WithPlugins(base.NewBasePlugin(), links, strikethrough.NewStrikethroughPlugin(),
		table.NewTablePlugin(table.WithNewlineBehavior(table.NewlineBehaviorPreserve), table.WithCellPaddingBehavior(table.CellPaddingBehaviorMinimal))))
	if len(roots) != 1 || roots[0].Type != html.DocumentNode {
		roots = standing(roots)
	}
	var parts []string
	for _, root := range roots {
		if !keepImages {
			embedded(root)
		}
		readyTables(root)
		out, err := conv.ConvertNode(root)
		if err != nil {
			return "", err
		}
		if out = bytes.TrimSpace(out); len(out) > 0 {
			parts = append(parts, string(out))
		}
	}
	return gaps.ReplaceAllString(strings.Join(parts, "\n\n"), "\n\n"), nil
}

var gaps = regexp.MustCompile(`\n{3,}`)

// embedded writes each image that is held in the page itself as what it says it shows:
// its data is long and means nothing in a text.
func embedded(root *html.Node) {
	var images []*html.Node
	for n := range root.Descendants() {
		if n.DataAtom == atom.Img && strings.HasPrefix(attribute(n, "src"), "data:") {
			images = append(images, n)
		}
	}
	for _, n := range images {
		if alt := strings.TrimSpace(attribute(n, "alt")); alt != "" {
			n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: alt}, n)
		}
		n.Parent.RemoveChild(n)
	}
}
