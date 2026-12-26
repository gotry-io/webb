package changedetection

import (
	"regexp"
	"strings"
)

// jsonFilter takes the kind of a filter on JSON off it: json, jq, or none.
func jsonFilter(filter string) (kind, expression string) {
	for prefix, kind := range map[string]string{"json:": "json", "jq:": "jq", "jqraw:": "jq"} {
		if expression, ok := strings.CutPrefix(strings.TrimSpace(filter), prefix); ok {
			return kind, strings.TrimSpace(expression)
		}
	}
	return "", ""
}

var (
	// A step of a JSONPath or of a jq filter: a name, a name in brackets, or a position.
	jsonStep = regexp.MustCompile(`^(?:\.?\[(?:([0-9]{1,9})|"([^"\\]*)"|'([^'\\]*)')\]|\.([A-Za-z_][A-Za-z0-9_-]*))`)
	// What may follow such steps in jq and still takes only what they lead to: the items
	// of a list, and what a pipe makes of them.
	jqOnwards = regexp.MustCompile(`^(?:\[\]\??(?:\.[A-Za-z_][A-Za-z0-9_]*\??|\[\]\??)*)?\s*(?:\||$)`)
	// Of JSONPath: brackets, any name, and any depth.
	jsonOnwards = regexp.MustCompile(`^(?:\.?\[|\.\.|\.\*)[^|+\-/\x60]*$`)
)

// pathOf says a filter on JSON as one of webb's paths. When it does more than webb's paths
// can, the path leads to what holds all it can take, and is not exact.
func pathOf(kind, expression string) (path string, exact bool) {
	rest := expression
	if kind == "json" {
		rest = strings.TrimPrefix(rest, "$")
	}
	if rest == "." {
		return "", true
	}
	var parts []string
	for rest != "" {
		found := jsonStep.FindStringSubmatch(rest)
		if found == nil {
			break
		}
		name := found[1] + found[2] + found[3] + found[4]
		if name == "" {
			break
		}
		parts = append(parts, strings.NewReplacer(`\`, `\\`, `.`, `\.`, `*`, `\*`).Replace(name))
		rest = rest[len(found[0]):]
	}
	path = strings.Join(parts, ".")
	onwards := jsonOnwards
	if kind == "jq" {
		onwards = jqOnwards
	}
	switch {
	case strings.TrimSpace(rest) == "":
		return path, true
	case onwards.MatchString(rest):
		return path, false
	}
	return "", false
}
