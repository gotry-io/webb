package content

import "encoding/json/jsontext"

// inLines is JSON with each value on a line of its own and the names of an object in
// their order, so that lines tell what changed (docs/design/monitoring.md, JSON). What is
// no JSON, and what would be too large, stays as it is.
func inLines(text []byte) []byte {
	if !fitsInLines(text) {
		return text
	}
	out, err := jsontext.AppendFormat(nil, text, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true),
		jsontext.ReorderRawObjects(true), jsontext.Multiline(true), jsontext.WithIndent(indent))
	if err != nil {
		return text
	}
	return out
}

const indent = "  "

// fitsInLines counts what JSON takes in lines, which can be a thousand times what it takes
// on one, before any of it is written.
func fitsInLines(text []byte) bool {
	size, depth, quoted := 0, 0, false
	for i := 0; i < len(text) && size <= MaxHTML; i++ {
		size++
		switch c := text[i]; {
		case quoted && c == '\\':
			size++
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			depth++
			size += 1 + depth*len(indent)
		case c == '}' || c == ']':
			depth--
			size += 1 + depth*len(indent)
		case c == ',':
			size += 1 + depth*len(indent)
		}
	}
	return size <= MaxHTML
}
