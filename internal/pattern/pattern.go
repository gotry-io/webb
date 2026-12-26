// Package pattern is what a user looks for in a line or a value: a text, or a regular
// expression between slashes (docs/design/extraction.md, Texts and patterns).
package pattern

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"
)

// The limits of a pattern.
const (
	maxLength = 1_000  // characters
	maxSteps  = 10_000 // instructions, of which each may be taken for each character
)

// A Pattern is a text or an expression that was checked. It is safe for concurrent use.
type Pattern struct {
	said string         // as it was written
	text string         // in lower case
	expr *regexp.Regexp // nil for a text
}

func (p *Pattern) String() string { return p.said }

var (
	// between is an expression with what stands behind it. Letters that are no flags in any
	// language, as in /usr/bin, belong to a text.
	between = regexp.MustCompile(`(?s)^/(.+)/([a-z]*)$`)
	flags   = regexp.MustCompile(`^[gimsuxy]*$`)
	// signs are those that only an expression has.
	signs = regexp.MustCompile(`\\[AbBdDsSwWz.+*?()\[\]{}|^$]|\.\*|\(\?[a-zA-Z:=!<]`)
)

// split takes an expression out of its slashes.
func split(text string) (expression, behind string, ok bool) {
	parts := between.FindStringSubmatch(text)
	if parts == nil || !flags.MatchString(parts[2]) {
		return "", "", false
	}
	return parts[1], parts[2], true
}

// IsExpression reports whether a text is written as an expression.
func IsExpression(text string) bool {
	_, _, ok := split(text)
	return ok
}

// Parse reads what a user looks for. Its errors say what is wrong with it, for the one who
// knows where it stands to put a name before.
func Parse(text string) (*Pattern, error) {
	if utf8.RuneCountInString(text) > maxLength {
		return nil, errors.New("it has more than 1,000 characters")
	}
	expression, behind, ok := split(text)
	switch {
	case !ok && signs.MatchString(text):
		return nil, fmt.Errorf("it looks like a pattern, which stands between slashes: /%s/", text)
	case !ok:
		said := strings.ToLower(oneLine(text))
		if said == "" {
			return nil, errors.New("it is empty")
		}
		return &Pattern{said: text, text: said}, nil
	case behind == "i":
		expression = "(?i)" + expression
	case behind != "":
		return nil, fmt.Errorf("behind the last slash of a pattern stands i, for capital and small letters alike, or nothing, and not %s", behind)
	}
	expr, err := regexp.Compile(expression)
	if err != nil {
		return nil, fmt.Errorf("%s is no regular expression: %s", text, strings.TrimPrefix(err.Error(), "error parsing regexp: "))
	}
	if steps(expression) > maxSteps {
		return nil, fmt.Errorf("%s takes more than 10,000 steps, with all that is repeated in it written out", text)
	}
	return &Pattern{said: text, expr: expr}, nil
}

// steps are the instructions of an expression that can be compiled.
func steps(expression string) int {
	tree, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		return 0
	}
	program, err := syntax.Compile(tree.Simplify())
	if err != nil {
		return 0
	}
	return len(program.Inst)
}

// longLine is a line that an expression is looked for in with an eye on the time.
const longLine = 10_000

// In reports whether a line has the text, or something the expression describes. It is not
// to be used once ctx is done.
func (p *Pattern) In(ctx context.Context, line string) bool {
	switch {
	case p.expr == nil:
		return strings.Contains(strings.ToLower(line), p.text)
	case len(line) <= longLine:
		return p.expr.MatchString(line)
	}
	return p.expr.MatchReader(&timed{Reader: strings.NewReader(line), ctx: ctx})
}

// Groups are the parts of an expression that are to be taken.
func (p *Pattern) Groups() int { return p.expr.NumSubexp() }

// Part is what an expression's first group matches in a text, or all of the match where it
// has none. It is empty where nothing does, and not to be used once ctx is done.
func (p *Pattern) Part(ctx context.Context, text string) string {
	var at []int
	if len(text) <= longLine {
		at = p.expr.FindStringSubmatchIndex(text)
	} else {
		at = p.expr.FindReaderSubmatchIndex(&timed{Reader: strings.NewReader(text), ctx: ctx})
	}
	if len(at) > 2 {
		at = at[2:]
	}
	if at == nil || at[0] < 0 {
		return ""
	}
	return strings.TrimSpace(text[at[0]:at[1]])
}

// A timed text ends when its time does: an expression of 20 characters can take a fifth of
// a second for 10 KB.
type timed struct {
	*strings.Reader
	ctx  context.Context
	read int
}

func (t *timed) ReadRune() (rune, int, error) {
	if t.read++; t.read%256 == 0 && t.ctx.Err() != nil {
		return 0, 0, io.EOF
	}
	return t.Reader.ReadRune()
}

// oneLine is a text with its white space collapsed.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
