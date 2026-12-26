package file

import (
	"bytes"
	"encoding/json/jsontext"
	"io"
	"strings"

	"go.yaml.in/yaml/v4"
)

// A Shown is a monitor to be written into a file.
type Shown struct {
	Name       string
	Definition jsontext.Value
	About      []string // lines about it, written as comments
	// Out is that nobody is to watch it as it is. It is written as comments, each line
	// with a # before it and no space, so that whoever takes these away has it.
	Out bool
}

// Write writes monitors so that Read reads them. about are lines at the top of the file,
// written as comments.
func Write(w io.Writer, about []string, monitors []Shown) error {
	var out strings.Builder
	comment(&out, "", about)
	out.WriteString("monitors:\n")
	for i, m := range monitors {
		if i > 0 {
			out.WriteByte('\n')
		}
		comment(&out, "  ", m.About)
		definition, err := node(jsontext.NewDecoder(bytes.NewReader(m.Definition)))
		if err != nil {
			return err
		}
		text, err := yaml.Dump(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{text(m.Name), definition}}, yaml.WithLineWidth(-1))
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(text)) {
			switch {
			case m.Out:
				line = "  #" + line
			case line != "\n":
				line = "  " + line
			}
			out.WriteString(line)
		}
	}
	_, err := io.WriteString(w, out.String())
	return err
}

// comment writes lines as comments. A line of theirs cannot end the comment.
func comment(out *strings.Builder, indent string, lines []string) {
	for _, line := range lines {
		out.WriteString(strings.TrimRight(indent+"# "+strings.Join(strings.Fields(line), " "), " ") + "\n")
	}
}

func text(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// node is the next value of a JSON text. An option without a value says nothing, and is
// left out.
func node(from *jsontext.Decoder) (*yaml.Node, error) {
	token, err := from.ReadToken()
	if err != nil {
		return nil, err
	}
	switch token.Kind() {
	case '{', '[':
		out := &yaml.Node{Kind: yaml.MappingNode}
		if token.Kind() == '[' {
			out.Kind = yaml.SequenceNode
		}
		for from.PeekKind() != '}' && from.PeekKind() != ']' {
			var name *yaml.Node
			if out.Kind == yaml.MappingNode {
				if name, err = node(from); err != nil {
					return nil, err
				}
			}
			value, err := node(from)
			if err != nil {
				return nil, err
			}
			if value == nil {
				continue
			}
			if name != nil {
				out.Content = append(out.Content, name)
			}
			out.Content = append(out.Content, value)
		}
		_, err := from.ReadToken()
		if out.Content == nil {
			out.Style = yaml.FlowStyle
		}
		return out, err
	case '"':
		return text(token.String()), nil
	case 'n':
		return nil, nil
	}
	tag := "!!bool"
	if token.Kind() == '0' {
		tag = "!!float"
		if !strings.ContainsAny(token.String(), ".eE") {
			tag = "!!int"
		}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: token.String()}, nil
}
