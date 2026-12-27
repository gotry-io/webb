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
	expr, err := Compile(expression, new(maxSteps))
	switch {
	case errors.Is(err, ErrSteps):
		return nil, fmt.Errorf("%s takes more than 10,000 steps, with all that is repeated in it written out", text)
	case err != nil:
		return nil, fmt.Errorf("%s is no regular expression: %s", text, strings.TrimPrefix(err.Error(), "error parsing regexp: "))
	}
	return &Pattern{said: text, expr: expr}, nil
}

// ErrSteps is returned for an expression that takes more steps than are left.
var ErrSteps = errors.New("with all that is repeated in it written out, it takes too many steps")

// Compile compiles an expression that somebody else wrote, and takes its steps off those that
// are left: with {1000} behind it, a line of 2,000 characters takes a hundred megabytes. All
// that are kept together share what is left.
func Compile(expression string, left *int) (*regexp.Regexp, error) {
	tree, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		return nil, err
	}
	if *left -= steps(tree); *left < 0 {
		return nil, ErrSteps
	}
	return regexp.Compile(expression)
}

// steps are about as many as the instructions of an expression once it is compiled. A class
// counts for the room its letters take too: \pL has 1,300 ends of ranges.
func steps(tree *syntax.Regexp) int {
	n := 1
	switch tree.Op {
	case syntax.OpLiteral:
		n = len(tree.Rune)
	case syntax.OpCharClass:
		n += len(tree.Rune) / 100
	}
	for _, part := range tree.Sub {
		n += steps(part)
	}
	if tree.Op == syntax.OpRepeat {
		n *= max(tree.Min, tree.Max, 1)
	}
	return n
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
