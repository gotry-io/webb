package document

import (
	"context"
	"errors"
	"strings"
)

func powerPoint(ctx context.Context, body []byte, p *page) error {
	a, err := unpack(ctx, body)
	if err != nil {
		return err
	}
	const main = "ppt/presentation.xml"
	doc, err := a.part(main)
	if err != nil {
		return err
	}
	if doc == nil {
		return errors.New("it has no presentation part")
	}
	parts, err := a.relations(main)
	if err != nil {
		return err
	}
	p.title = a.title()
	for id := range doc.at("sldIdLst").all("sldId") {
		if !p.Goes() {
			break
		}
		// The slide's own number is an "id" too; the relation's is in a namespace.
		var name string
		for _, at := range id.attr {
			if at.Name.Local == "id" && at.Name.Space != "" {
				name = parts[at.Value].from(main)
			}
		}
		slide, err := a.part(name)
		if err != nil {
			return err
		}
		if slide == nil || slide.get("show") == "0" {
			continue
		}
		links, err := a.relations(name)
		if err != nil {
			return err
		}
		shapes(slide.at("cSld", "spTree"), links, p)
	}
	return nil
}

// shapes writes what a slide's shapes say, in their order, which is that of the slide's
// outline.
func shapes(tree *node, links map[string]relation, p *page) {
	if tree == nil {
		return
	}
	for _, s := range tree.kids {
		switch s.name {
		case "grpSp":
			shapes(s, links, p)
		case "sp":
			place := s.at("nvSpPr", "nvPr", "ph").get("type")
			switch place {
			case "title", "ctrTitle":
				p.element("h2", oneLine(s.at("txBody").content()))
			case "sldNum", "dt", "ftr", "hdr":
			default:
				said(s.at("txBody"), links, p, place == "body" || place == "" && s.at("nvSpPr", "nvPr", "ph") != nil)
			}
		case "graphicFrame":
			for _, t := range s.within("tbl") {
				var rows [][]string
				for row := range t.all("tr") {
					var cells []string
					for c := range row.all("tc") {
						var lines []string
						for line := range c.at("txBody").all("p") {
							lines = append(lines, line.content())
						}
						cells = append(cells, strings.Join(lines, "\n"))
					}
					rows = append(rows, cells)
				}
				if len(rows) > 0 {
					p.table(rows)
				}
			}
		}
	}
}

// said writes a shape's paragraphs. Those of the slide's body are points of a list.
func said(text *node, links map[string]relation, p *page, points bool) {
	var lines []string
	for para := range text.all("p") {
		line := page{Budget: p.Budget}
		for _, k := range para.kids {
			switch k.name {
			case "r", "fld":
				to := links[k.at("rPr", "hlinkClick").get("id")]
				if to.external {
					line.link(to.target)
				}
				line.text(k.at("t").content())
				if to.external {
					line.tag("</a>")
				}
			case "br":
				line.tag("<br>")
			}
		}
		if s := strings.TrimSpace(line.body.String()); s != "" {
			lines = append(lines, s)
		}
	}
	if len(lines) == 0 {
		return
	}
	before, between, after := "<p>", "</p>\n<p>", "</p>\n"
	if points && len(lines) > 1 {
		before, between, after = "<ul><li>", "</li>\n<li>", "</li></ul>\n"
	}
	p.tag(before)
	for i, line := range lines {
		if i > 0 {
			p.tag(between)
		}
		p.move(line)
	}
	p.tag(after)
}
