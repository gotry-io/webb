package document

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"iter"
	"path"
	"slices"
	"strings"

	"golang.org/x/net/html/charset"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

const (
	maxDepth = 200              // how deep the elements of a part may be in one another
	maxNodes = content.MaxNodes // elements, texts and attributes in the parts read at a time, which take 100 bytes each and more
)

func tooLarge(format string, args ...any) error {
	return failure.New(failure.TooLarge, "the document "+format, args...)
}

func tooManyNodes() error { return tooLarge("has more than %d elements", maxNodes) }

func tooDeep() error { return tooLarge("has elements nested too deep in one another") }

// decoder reads XML. The library reads a tag in one piece, whatever it holds, and is
// stopped within one that has more attributes than a part may.
func decoder(r io.Reader) *xml.Decoder {
	d := xml.NewDecoder(&tags{Reader: bufio.NewReader(r)})
	d.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		decoded, err := charset.NewReaderLabel(label, r)
		if err != nil {
			return nil, err
		}
		return &tags{Reader: bufio.NewReader(decoded)}, nil
	}
	return d
}

// tags is XML that breaks off in a tag of too many attributes. White space or an equals
// sign comes with each of them.
type tags struct {
	*bufio.Reader
	within bool
	marks  int
}

func (t *tags) ReadByte() (byte, error) {
	c, err := t.Reader.ReadByte()
	switch c {
	case '<':
		t.within, t.marks = true, 0
	case '>':
		t.within = false
	case ' ', '\t', '\n', '\r', '=':
		if t.marks++; t.within && t.marks > maxNodes {
			return 0, tooManyNodes()
		}
	}
	return c, err
}

// A node is an element of an XML part, known by its name without its namespace, or a
// piece of text, whose name is empty.
type node struct {
	name string
	attr []xml.Attr
	text string
	kids []*node
}

// parse reads an XML part of at most so many elements, texts and attributes, and says how
// many it has.
func parse(ctx context.Context, r io.Reader, most int) (n *node, count int, err error) {
	d := decoder(r)
	d.Strict = false
	d.Entity = xml.HTMLEntity
	root := &node{}
	open := []*node{root}
	for {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		if count > most {
			return nil, 0, tooManyNodes()
		}
		if count > content.LargeNodes {
			if err := content.Turn(ctx); err != nil {
				return nil, 0, err
			}
		}
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		top := open[len(open)-1]
		switch t := token.(type) {
		case xml.StartElement:
			if len(open) > maxDepth {
				return nil, 0, tooDeep()
			}
			count += 1 + len(t.Attr)
			n := &node{name: t.Name.Local, attr: append([]xml.Attr(nil), t.Attr...)}
			top.kids = append(top.kids, n)
			open = append(open, n)
		case xml.EndElement:
			if len(open) > 1 {
				open = open[:len(open)-1]
			}
		case xml.CharData:
			count++
			top.kids = append(top.kids, &node{text: string(t)})
		}
	}
	for _, n := range root.kids {
		if n.name != "" {
			return n, count, nil
		}
	}
	return nil, 0, errors.New("it holds no element")
}

// get is the value of an attribute, by its name without its namespace.
func (n *node) get(name string) string {
	if n != nil {
		for _, a := range n.attr {
			if a.Name.Local == name {
				return a.Value
			}
		}
	}
	return ""
}

// at is the first element down a path of names, nil when there is none.
func (n *node) at(names ...string) *node {
	for _, name := range names {
		if n == nil {
			return nil
		}
		var next *node
		for _, k := range n.kids {
			if k.name == name {
				next = k
				break
			}
		}
		n = next
	}
	return n
}

// all are the elements of a name directly within one.
func (n *node) all(name string) iter.Seq[*node] {
	return func(yield func(*node) bool) {
		if n == nil {
			return
		}
		for _, k := range n.kids {
			if k.name == name && !yield(k) {
				return
			}
		}
	}
}

// within are the elements of a name anywhere within one, not looking into those found.
func (n *node) within(name string) []*node {
	if n == nil {
		return nil
	}
	var out []*node
	var walk func(*node)
	walk = func(n *node) {
		for _, k := range n.kids {
			if k.name == name {
				out = append(out, k)
			} else {
				walk(k)
			}
		}
	}
	walk(n)
	return out
}

// content is the text of an element.
func (n *node) content() string {
	if n == nil {
		return ""
	}
	if n.name == "" {
		return n.text
	}
	var b strings.Builder
	var walk func(*node)
	walk = func(n *node) {
		b.WriteString(n.text)
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(n)
	return b.String()
}

// spaced is the text of an element with a space wherever one of those in it ends a line.
func spaced(n *node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*node)
	walk = func(n *node) {
		b.WriteString(n.text)
		for _, k := range n.kids {
			walk(k)
		}
		switch n.name {
		case "p", "s", "tab", "line-break", "br":
			b.WriteByte(' ')
		}
	}
	walk(n)
	return b.String()
}

// blank reports whether an element holds no text but white space.
func (n *node) blank() bool {
	return strings.TrimSpace(n.text) == "" && !slices.ContainsFunc(n.kids, func(k *node) bool { return !k.blank() })
}

// An archive is the ZIP file of an Office document or a book.
type archive struct {
	ctx   context.Context // ends the reading
	files map[string]*zip.File
	left  int64 // how much may still be unpacked
	kept  int   // how many elements, texts and attributes of its parts are in memory for longer
	last  int   // and how many the part has that was read last
}

func unpack(ctx context.Context, body []byte) (*archive, error) {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	a := &archive{ctx: ctx, files: map[string]*zip.File{}, left: maxUnpacked}
	for _, f := range z.File {
		a.files[strings.TrimPrefix(f.Name, "/")] = f
	}
	return a, nil
}

// part reads a part, nil when there is none.
func (a *archive) part(name string) (*node, error) {
	f := a.files[name]
	if f == nil {
		return nil, nil
	}
	// No more is unpacked of a part than its file says.
	if used := uint64(maxUnpacked - a.left); used+f.UncompressedSize64 > content.LargeBytes {
		if err := content.Turn(a.ctx); err != nil {
			return nil, err
		}
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	limited := &io.LimitedReader{R: r, N: a.left}
	n, count, err := parse(a.ctx, limited, maxNodes-a.kept)
	if a.left = limited.N; a.left <= 0 {
		return nil, tooLarge("unpacks to more than %d MB", maxUnpacked>>20)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	a.last = count
	return n, nil
}

// keep reads a part that stays in memory while others are read, which are then to have
// that much less.
func (a *archive) keep(name string) (*node, error) {
	a.last = 0
	n, err := a.part(name)
	a.kept += a.last
	return n, err
}

// A relation is what a part refers to by a name of its own.
type relation struct {
	target   string // as the part writes it
	external bool
}

// from is the name of the part that a relation of the one named leads to.
func (r relation) from(name string) string {
	if to, whole := strings.CutPrefix(r.target, "/"); whole {
		return to
	}
	return path.Join(path.Dir(name), r.target)
}

// relations are those of a part.
func (a *archive) relations(name string) (map[string]relation, error) {
	dir, file := path.Split(name)
	n, err := a.part(dir + "_rels/" + file + ".rels")
	if err != nil || n == nil {
		return nil, err
	}
	out := map[string]relation{}
	for r := range n.all("Relationship") {
		out[r.get("Id")] = relation{target: r.get("Target"), external: r.get("TargetMode") == "External"}
	}
	return out, nil
}

// title is what an Office document calls itself.
func (a *archive) title() string {
	n, err := a.part("docProps/core.xml")
	if err != nil {
		return ""
	}
	return n.at("title").content()
}
