package changedetection

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/gotry-io/webb/internal/content"
)

// A selector is what a filter of changedetection.io is in CSS.
type selector struct {
	css       string
	attribute string // the filter takes this one and not the element
	ofText    bool   // it takes the text in the element, and not the element
	anyCase   bool   // it looks for a text, which CSS does in any case
}

// selectorOf says a filter in CSS: one that is CSS, or XPath in one of the forms of
// docs/design/import.md. It is false for all others, about which nothing is guessed.
func selectorOf(filter string) (selector, bool) {
	var out selector
	filter = strings.TrimSpace(filter)
	xpath, marked := strings.CutPrefix(filter, "xpath:")
	if !marked {
		xpath, marked = strings.CutPrefix(filter, "xpath1:")
	}
	if marked || strings.HasPrefix(filter, "/") {
		s := &scanner{strings.TrimSpace(xpath)}
		var ok bool
		if out, ok = s.union(); !ok {
			return out, false
		}
	} else {
		out.css = strings.ReplaceAll(filter, ":-soup-contains(", ":contains(")
		out.anyCase = strings.Contains(out.css, ":contains(")
	}
	_, err := content.ParseSelector(out.css)
	return out, err == nil
}

// A scanner reads an XPath from its beginning.
type scanner struct{ rest string }

func (s *scanner) take(text string) bool {
	rest, ok := strings.CutPrefix(s.rest, text)
	if ok {
		s.rest = rest
	}
	return ok
}

func (s *scanner) space() { s.rest = strings.TrimLeft(s.rest, " \t\r\n") }

func (s *scanner) match(form *regexp.Regexp) string {
	found := form.FindString(s.rest)
	s.rest = s.rest[len(found):]
	return found
}

var (
	xpathName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*`)
	xpathPosition = regexp.MustCompile(`^[1-9][0-9]{0,4}`)
	xpathLiteral  = regexp.MustCompile(`^(?:"[^"]+"|'[^']+')`)
	cssIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// union reads paths with | between them, all of the text.
func (s *scanner) union() (selector, bool) {
	var out selector
	var all []string
	for {
		one, ok := s.path()
		if !ok {
			return out, false
		}
		all = append(all, one.css)
		out.attribute += one.attribute
		out.ofText, out.anyCase = out.ofText || one.ofText, out.anyCase || one.anyCase
		if s.space(); s.rest == "" {
			break
		}
		if !s.take("|") {
			return out, false
		}
		s.space()
	}
	out.css = strings.Join(all, ", ")
	return out, out.attribute == "" || len(all) == 1
}

// path reads one from the page's root or from anywhere in it.
func (s *scanner) path() (selector, bool) {
	var out selector
	for first := true; ; first = false {
		how := ""
		switch {
		case s.take("//"):
			how = " "
		case s.take("/"):
			how = " > "
		default:
			return out, !first
		}
		if !first && s.take("text()") {
			out.ofText = true
			return out, true
		}
		if !first && how == " > " && s.take("@") {
			out.attribute = s.match(xpathName)
			return out, out.attribute != ""
		}
		one, anyCase, ok := s.step()
		if !ok || first && how == " > " && one != "html" {
			return out, false
		}
		if first {
			how = ""
		}
		out.css += how + one
		out.anyCase = out.anyCase || anyCase
	}
}

// step reads what one element must be.
func (s *scanner) step() (css string, anyCase, ok bool) {
	name := "*"
	if !s.take("*") {
		if name = s.match(xpathName); name == "" || strings.HasPrefix(s.rest, ":") || strings.HasPrefix(s.rest, "(") {
			return "", false, false
		}
	}
	direct := true // nothing stands between the name and what comes
	for ; s.take("["); direct = false {
		s.space()
		position, last := s.match(xpathPosition), false
		if position == "" {
			last = s.take("last()")
		}
		switch {
		case (position != "" || last) && !direct:
			return "", false, false
		case last && name == "*":
			css += ":last-child"
		case last:
			css += ":last-of-type"
		case position != "" && name == "*":
			css += ":nth-child(" + position + ")"
		case position != "":
			css += ":nth-of-type(" + position + ")"
		default:
			for {
				one, text, ok := s.test()
				if !ok {
					return "", false, false
				}
				css, anyCase = css+one, anyCase || text
				if s.space(); !s.take("and ") {
					break
				}
				s.space()
			}
		}
		if s.space(); !s.take("]") {
			return "", false, false
		}
	}
	if name != "*" || css == "" {
		css = name + css
	}
	return css, anyCase, true
}

// test reads what stands in brackets: an attribute, or a text the element holds.
func (s *scanner) test() (css string, anyCase, ok bool) {
	if s.take("@") {
		name := s.match(xpathName)
		if name == "" {
			return "", false, false
		}
		if s.space(); !s.take("=") {
			return "[" + name + "]", false, true
		}
		s.space()
		value := literal(s.match(xpathLiteral))
		if name == "id" && cssIdentifier.MatchString(value) {
			return "#" + value, false, true
		}
		return "[" + name + "=" + cssString(value) + "]", false, value != ""
	}
	operator := "^="
	if s.take("contains(") {
		operator = "*="
	} else if !s.take("starts-with(") {
		return "", false, false
	}
	s.space()
	of, name := "", ""
	switch {
	case s.take("@"):
		if name = s.match(xpathName); name == "" {
			return "", false, false
		}
	case operator == "*=" && s.take("text()"):
		of = "text()"
	case operator == "*=" && s.take("."):
		of = "."
	default:
		return "", false, false
	}
	if s.space(); !s.take(",") {
		return "", false, false
	}
	s.space()
	value := literal(s.match(xpathLiteral))
	if s.space(); value == "" || !s.take(")") {
		return "", false, false
	}
	switch holds := ":contains(" + cssString(value) + ")"; of {
	case "text()": // the innermost elements that say it
		return holds + ":not(:has(" + holds + "))", true, true
	case ".":
		return holds, true, true
	}
	return "[" + name + operator + cssString(value) + "]", false, true
}

// literal is a text without its quotation marks, empty when it is none that CSS can say.
func literal(quoted string) string {
	if quoted == "" || strings.ContainsFunc(quoted, unicode.IsControl) {
		return ""
	}
	return quoted[1 : len(quoted)-1]
}

// cssString is a text in quotation marks, as CSS has it.
func cssString(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}
