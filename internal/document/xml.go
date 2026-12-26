package document

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"iter"
	"path"
	"strings"

	"golang.org/x/net/html/charset"
)

const (
	maxDepth = 200       // how deep the elements of a part may be in one another
	maxNodes = 2_000_000 // elements and texts in a part, which take 100 bytes each and more
)

// A node is an element of an XML part, known by its name without its namespace, or a
// piece of text, whose name is empty.
type node struct {
	name string
	attr []xml.Attr
	text string
	kids []*node
}

// parse reads an XML part.
func parse(r io.Reader) (*node, error) {
	d := xml.NewDecoder(r)
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset.NewReaderLabel
	root := &node{}
	open := []*node{root}
	for count := 0; ; count++ {
		if count > 2*maxNodes { // each element also ends
			return nil, fmt.Errorf("a part of it holds more than %d elements", maxNodes)
		}
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		top := open[len(open)-1]
		switch t := token.(type) {
		case xml.StartElement:
			if len(open) > maxDepth {
				return nil, errors.New("its elements are nested too deep")
			}
			n := &node{name: t.Name.Local, attr: append([]xml.Attr(nil), t.Attr...)}
			top.kids = append(top.kids, n)
			open = append(open, n)
		case xml.EndElement:
			if len(open) > 1 {
				open = open[:len(open)-1]
			}
		case xml.CharData:
			top.kids = append(top.kids, &node{text: string(t)})
		}
	}
	for _, n := range root.kids {
		if n.name != "" {
			return n, nil
		}
	}
	return nil, errors.New("it holds no element")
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
	for _, k := range n.kids {
		if k.name == name {
			out = append(out, k)
		} else {
			out = append(out, k.within(name)...)
		}
	}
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
	for _, k := range n.kids {
		b.WriteString(k.content())
	}
	return b.String()
}

// An archive is an Office document's ZIP file.
type archive struct {
	files map[string]*zip.File
	left  int64 // how much may still be unpacked
}

func unpack(body []byte) (*archive, error) {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	a := &archive{files: map[string]*zip.File{}, left: maxUnpacked}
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
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	limited := &io.LimitedReader{R: r, N: a.left}
	n, err := parse(limited)
	if a.left = limited.N; a.left <= 0 {
		return nil, fmt.Errorf("its parts unpack to more than %d MB", maxUnpacked>>20)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return n, nil
}

// A relation is what a part refers to by a name of its own.
type relation struct {
	target   string
	external bool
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
		to := relation{target: r.get("Target"), external: r.get("TargetMode") == "External"}
		if !to.external {
			if strings.HasPrefix(to.target, "/") {
				to.target = to.target[1:]
			} else {
				to.target = path.Join(dir, to.target)
			}
		}
		out[r.get("Id")] = to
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
