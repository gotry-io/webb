package main

import (
	"bytes"
	"embed"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	tables "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/text"
)

// source is where the files are that the website has no page for.
const source = "https://github.com/gotry-io/webb/blob/main/"

// look holds all that decides how the website looks: the templates, the style sheet and
// what they use.
//
//go:embed look
var look embed.FS

// A site is the website while it is made.
type site struct {
	repository fs.FS
	address    string // where it will be, with a slash at its end, or nothing
	documents  map[string]*document
	summaries  map[string]string // of documents, by their files
	files      map[string][]byte
	problems   []error
}

// A page is what the templates are given.
type page struct {
	Path     string // where it is, as in design/reading/
	Root     string // what leads from it to the front page
	Address  string // its whole address, when the website has one
	Title    string
	Summary  string
	Source   string // the file it is made from, and
	Markdown string // where that is on the website
	Sections []section
	Body     template.HTML
	API      *reference
}

// build makes the website's files, by their paths, from those of the repository. Its
// error names everything that is wrong with them.
func build(repository fs.FS, address string) (map[string][]byte, error) {
	if address != "" {
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("%q is not the address of a website, such as https://webb.example.com", address)
		}
		address = strings.TrimSuffix(address, "/") + "/"
	}
	s := &site{repository: repository, address: address, documents: map[string]*document{}, summaries: map[string]string{}, files: map[string][]byte{}}
	if err := s.read(); err != nil {
		return nil, err
	}
	for _, file := range slices.Sorted(maps.Keys(s.documents)) {
		s.check(s.documents[file])
	}
	if err := s.write(); err != nil {
		return nil, err
	}
	return s.files, errors.Join(s.problems...)
}

// read takes the documents of docs/, and those beside it, whose links are checked too.
func (s *site) read() error {
	names, err := fs.Glob(s.repository, "*.md")
	if err != nil {
		return err
	}
	err = fs.WalkDir(s.repository, "docs", func(name string, _ fs.DirEntry, err error) error {
		if strings.HasSuffix(name, ".md") {
			names = append(names, name)
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, name := range names {
		text, err := fs.ReadFile(s.repository, name)
		if err != nil {
			return err
		}
		s.documents[name] = parse(name, text)
	}
	return nil
}

func (s *site) problem(d *document, place int, format string, args ...any) {
	s.problems = append(s.problems, fmt.Errorf("%s:%d: %s", d.file, d.lineAt(place), fmt.Sprintf(format, args...)))
}

// place is where the page of a document is. The list of all documents has none: the
// website has its front page for that.
func place(file string) (string, bool) {
	name, inDocs := strings.CutPrefix(file, "docs/")
	name, isDocument := strings.CutSuffix(name, ".md")
	if !inDocs || !isDocument || name == "README" {
		return "", false
	}
	if folder, ok := strings.CutSuffix(name, "README"); ok {
		return folder, true
	}
	return name + "/", true
}

// root leads from a page to the front page, so that the website works wherever it is put.
func root(place string) string {
	if place == "" {
		return "./"
	}
	return strings.Repeat("../", strings.Count(place, "/"))
}

// check follows the links of a document and says what is wrong with it. The links lead
// to pages from then on.
func (s *site) check(d *document) {
	at, isPage := place(d.file)
	if isPage && d.title == "" {
		s.problem(d, 0, "the document has no title")
	}
	for n := range nodes(d.tree) {
		switch n := n.(type) {
		case *ast.HTMLBlock, *ast.RawHTML, *ast.Image:
			if isPage {
				s.problem(d, n.Pos(), "the website shows no pictures and no HTML of a document")
			}
		case *tables.TableRow:
			s.summarize(d, n)
		}
	}
	copied := s.follow(d, root(at))
	if isPage {
		s.files[strings.TrimPrefix(d.file, "docs/")] = copied
	}
}

// follow has the links of a document lead to pages of the website or, where a file has
// none, into the repository. One that says the name of a document's file says its title. It
// gives the document's text, with links that work beside the other documents.
func (s *site) follow(d *document, root string) []byte {
	type edit struct {
		text.Index
		to string
	}
	edits := map[int]edit{}
	for n := range nodes(d.tree) {
		link, ok := n.(*ast.Link)
		if !ok {
			continue
		}
		index := link.Destination.Index()
		to, err := s.resolve(d, link.Destination.Value(d.text))
		if err != nil {
			s.problem(d, index.Start, "%v", err)
			continue
		}
		if to.outside && !to.absolute {
			edits[index.Start] = edit{index, to.href}
		}
		if !to.outside && !strings.HasPrefix(to.href, "#") {
			to.href = root + to.href
		}
		link.Destination = text.NewSingleLineValueFromString(to.href, text.IdentityDecoder)
		if to.page != "" && path.Base(plain(link, d.text)) == path.Base(to.page) {
			link.RemoveChildren()
			link.AppendChild(ast.NewText(text.NewSingleLineValueFromString(s.documents[to.page].title, text.IdentityDecoder)))
		}
	}
	var copied []byte
	end := 0
	for _, start := range slices.Sorted(maps.Keys(edits)) {
		copied = append(append(copied, d.text[end:start]...), edits[start].to...)
		end = edits[start].Stop
	}
	return append(copied, d.text[end:]...)
}

// A target is what a link leads to.
type target struct {
	href     string // from the front page, or a whole address
	outside  bool   // of the website
	absolute bool   // as it was written
	page     string // the document's file, when it leads to another one's page
}

// resolve finds what a link of a document leads to. One that names a file of the
// repository by its address on GitHub is as good as one that names it by its path.
func (s *site) resolve(d *document, link string) (target, error) {
	file, anchor, _ := strings.Cut(link, "#")
	name, onGitHub := strings.CutPrefix(file, source)
	if !onGitHub {
		if u, err := url.Parse(link); err != nil || u.Scheme != "" {
			return target{href: link, outside: true, absolute: true}, err
		}
		name = path.Join(path.Dir(d.file), file)
		if file == "" {
			name = d.file
		}
	}
	if _, err := fs.Stat(s.repository, name); err != nil {
		return target{}, fmt.Errorf("the link %s leads to %s, which is not there", link, name)
	}
	if anchor != "" {
		if to := s.documents[name]; to != nil && !to.anchors[anchor] {
			return target{}, fmt.Errorf("the link %s leads to a section that %s does not have", link, name)
		}
		anchor = "#" + anchor
	}
	at, isPage := place(name)
	switch {
	case file == "":
		return target{href: anchor}, nil
	case isPage:
		return target{href: at + anchor, page: name}, nil
	}
	return target{href: source + name + anchor, outside: true, absolute: onGitHub}, nil
}

// summarize takes what a list of documents, such as docs/README.md, says of each: the
// second cell of a row whose first cell leads to it.
func (s *site) summarize(d *document, row *tables.TableRow) {
	first := row.FirstChild()
	if path.Base(d.file) != "README.md" || first == nil || first.NextSibling() == nil {
		return
	}
	for n := range nodes(first) {
		if link, ok := n.(*ast.Link); ok {
			s.summaries[path.Join(path.Dir(d.file), link.Destination.Value(d.text))] = plain(first.NextSibling(), d.text)
			return
		}
	}
}

// summary is a line on a document: what the list of the documents says of it, or what it
// has sections on.
func (s *site) summary(d *document) string {
	if text, ok := s.summaries[d.file]; ok {
		return text
	}
	var titles []string
	for _, part := range d.sections {
		titles = append(titles, part.Title)
	}
	return strings.Join(titles, "; ")
}

// tagline is what webb is, as the README begins.
func (s *site) tagline() string {
	if d := s.documents["README.md"]; d != nil {
		for n := range nodes(d.tree) {
			if n.Kind() == ast.KindBlockquote {
				return plain(n, d.text)
			}
		}
	}
	return ""
}

// write makes the pages and what stands beside them.
func (s *site) write() error {
	files, err := fs.Sub(look, "look")
	if err != nil {
		return err
	}
	base, err := template.ParseFS(files, "base.html")
	if err != nil {
		return err
	}
	show := func(name, file string, p page) error {
		t, err := base.Clone()
		if err != nil {
			return err
		}
		if t, err = t.ParseFS(files, name); err != nil {
			return err
		}
		var b bytes.Buffer
		if err := t.Execute(&b, p); err != nil {
			return err
		}
		s.files[file] = b.Bytes()
		return nil
	}
	var places []string
	add := func(name string, p page) error {
		places = append(places, p.Path)
		p.Root = root(p.Path)
		if s.address != "" {
			p.Address = s.address + p.Path
		}
		return show(name, p.Path+"index.html", p)
	}

	if err := add("front.html", page{Summary: s.tagline()}); err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(s.documents)) {
		at, isPage := place(file)
		if !isPage {
			continue
		}
		d := s.documents[file]
		p := page{Path: at, Title: d.title, Summary: s.summary(d), Source: source + file, Markdown: strings.TrimPrefix(file, "docs/"), Sections: d.sections, Body: d.html()}
		if err := add("document.html", p); err != nil {
			return err
		}
	}
	api, err := s.reference()
	if err != nil {
		return err
	}
	if err := add("reference.html", page{Path: "api/", Title: "API reference", Summary: "Every operation of webb's HTTP API, with its options, examples, answers and errors", Source: source + described, Sections: api.sections(), API: api}); err != nil {
		return err
	}

	// A server gives this page at whatever address nothing is, so its links are whole.
	home := "/"
	if u, err := url.Parse(s.address); err == nil && u.Path != "" {
		home = u.Path
	}
	if err := show("missing.html", "404.html", page{Root: home, Title: "There is no such page"}); err != nil {
		return err
	}

	for _, name := range []string{"style.css", "icon.svg", "literata.woff2", "literata.txt"} {
		if s.files[name], err = fs.ReadFile(files, name); err != nil {
			return err
		}
	}
	if s.files["openapi.json"], err = fs.ReadFile(s.repository, described); err != nil {
		return err
	}
	s.files["llms.txt"] = s.list()
	if s.address != "" {
		s.files["sitemap.xml"], err = sitemap(s.address, places)
	}
	return err
}

// list is llms.txt, the list of the pages for language models (https://llmstxt.org).
func (s *site) list() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# webb\n\n> %s\n", s.tagline())
	part := func(title string, belongs func(place string) bool) {
		fmt.Fprintf(&b, "\n## %s\n\n", title)
		for _, file := range slices.Sorted(maps.Keys(s.documents)) {
			if at, isPage := place(file); isPage && belongs(at) {
				d := s.documents[file]
				fmt.Fprintf(&b, "- [%s](%s%s)", d.title, s.address, strings.TrimPrefix(file, "docs/"))
				if about := s.summary(d); !strings.HasSuffix(d.title, about) {
					fmt.Fprintf(&b, ": %s", about)
				}
				b.WriteString("\n")
			}
		}
	}
	use := func(place string) bool {
		return slices.Contains([]string{"guide/", "install/", "mcp/"}, place) || strings.HasPrefix(place, "recipes/")
	}
	part("Using webb", use)
	fmt.Fprintf(&b, "- [The HTTP API in OpenAPI](%sopenapi.json): Every operation, with its options, examples, answers and errors\n", s.address)
	decision := func(place string) bool { return strings.HasPrefix(place, "adr/") }
	part("How it works", func(place string) bool { return !use(place) && !decision(place) })
	part("Why it is so", decision)
	return b.Bytes()
}

// sitemap is the list of the pages for search engines (https://www.sitemaps.org).
func sitemap(address string, places []string) ([]byte, error) {
	type entry struct {
		Address string `xml:"loc"`
	}
	list := struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		Entries []entry  `xml:"url"`
	}{}
	for _, place := range places {
		list.Entries = append(list.Entries, entry{address + place})
	}
	text, err := xml.MarshalIndent(list, "", "  ")
	return append([]byte(xml.Header), append(text, '\n')...), err
}

// Part is the part of the website a page belongs to: guide, recipes, design.
func (p page) Part() string { return strings.SplitN(p.Path, "/", 2)[0] }
