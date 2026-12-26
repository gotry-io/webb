// Package number reads numbers as programs and people write them
// (docs/design/monitoring.md, Numbers).
package number

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxDigits is how long a number may be. No value that is one has as many.
	maxDigits = 100
	// maxFigures are looked at in a text. One that has as many has no number.
	maxFigures = 100
)

// plain is a number as programs write it.
var plain = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// Plain is a number as programs write it, nil when the text is none.
func Plain(text string) *big.Rat {
	if len(text) > maxDigits || !plain.MatchString(text) {
		return nil
	}
	n, _ := new(big.Rat).SetString(text)
	return n
}

// Of takes the number of a JSON value that is there. written says that a program wrote it,
// for programs.
func Of(v jsontext.Value, written bool) (*big.Rat, error) {
	none := fmt.Errorf("there is no number in %s", quoted(v))
	switch v.Kind() {
	case '0':
		_, exponent, _ := strings.Cut(strings.ToLower(string(v)), "e")
		if e, err := strconv.Atoi(exponent); exponent != "" && (err != nil || max(e, -e) > maxDigits) || len(v) > maxDigits {
			return nil, none
		}
		if n, ok := new(big.Rat).SetString(string(v)); ok {
			return n, nil
		}
		return nil, none
	case '"':
		var text string
		if err := json.Unmarshal(v, &text); err != nil {
			return nil, none
		}
		text = strings.TrimSpace(text)
		if n := Plain(text); written && n != nil {
			return n, nil
		}
		return inText(text)
	}
	return nil, none
}

// most is how long a value is shown, in characters.
const most = 200

// quoted is a value as a reason names it.
func quoted(v jsontext.Value) string {
	var text string
	if json.Unmarshal(v, &text) != nil {
		text = string(v)
	}
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		text = "nothing"
	}
	if all := []rune(text); len(all) > most {
		text = string(all[:most-1]) + "…"
	}
	return "“" + text + "”"
}

// A figure is a number as it stands in a text.
type figure struct {
	value    *big.Rat // nil when its digits are none, as in a date
	currency bool     // it stands beside a sign for one
}

// inText takes the number out of a text that people read. There has to be one, or one that
// is a price.
func inText(text string) (*big.Rat, error) {
	named := func(format string) error {
		short, _ := json.Marshal(text)
		return fmt.Errorf(format, quoted(short))
	}
	found, err := figures(text)
	if err != nil {
		return nil, named(err.Error())
	}
	if slices.ContainsFunc(found, func(f figure) bool { return f.currency }) {
		found = slices.DeleteFunc(found, func(f figure) bool { return !f.currency })
	}
	for _, f := range found {
		switch {
		case f.value == nil && len(found) == 1:
			return nil, named(errNone.Error())
		case f.value == nil || f.value.Cmp(found[0].value) != 0:
			return nil, named(errSeveral.Error())
		}
	}
	if len(found) == 0 {
		return nil, named(errNone.Error())
	}
	return found[0].value, nil
}

var (
	errNone      = errors.New("there is no number in %s")
	errSeveral   = errors.New("there are several numbers in %s")
	errShortened = errors.New("the number in %s is shortened")
)

// shortened is what follows a number that stands for a larger one: 1.2k, 3 million, 2万.
var shortened = regexp.MustCompile(`^(?:[kKMB](?:[^\pL\pN]|$)|[千万萬億亿兆]|\s?(?i:thousand|million|billion|trillion|mio|mrd|mln|mlrd|bn|lakh|crore)(?:[^\pL]|$))`)

// figures finds the numbers in a text.
func figures(text string) ([]figure, error) {
	var out []figure
	for at := 0; at < len(text); {
		r, size := utf8.DecodeRuneInString(text[at:])
		if !digit(r) {
			if unicode.IsDigit(r) || r != '²' && r != '³' && unicode.IsNumber(r) {
				return nil, errNone // a digit of another script, or a fraction
			}
			at += size
			continue
		}
		groups, signs, end := grouped(text[at:])
		end += at
		if shortened.MatchString(text[end:]) {
			return nil, errShortened
		}
		before, minus := signed(text[:at])
		f := figure{value: valueOf(groups, signs), currency: currencyBeside(before, text[end:])}
		if minus && f.value != nil {
			f.value.Neg(f.value)
		}
		if out = append(out, f); len(out) > maxFigures {
			return nil, errSeveral
		}
		at = end
	}
	return out, nil
}

func digit(r rune) bool { return r >= '0' && r <= '9' }

// signed takes the minus off what stands before a number, on either side of a currency. A
// line between two words or numbers is none.
func signed(before string) (string, bool) {
	if rest, minus := minused(before); minus {
		return rest, true
	}
	currency := func(r rune) bool { return unicode.Is(unicode.Sc, r) }
	_, minus := minused(strings.TrimRightFunc(before, currency))
	return before, minus
}

func minused(before string) (string, bool) {
	rest, sign := strings.CutSuffix(before, "-")
	if !sign {
		rest, sign = strings.CutSuffix(before, "−")
	}
	last, _ := utf8.DecodeLastRuneInString(rest)
	if sign && (rest == "" || unicode.IsSpace(last) || last == '(' || unicode.Is(unicode.Sc, last)) {
		return rest, true
	}
	return before, false
}

func currencyBeside(before, after string) bool {
	last, _ := utf8.DecodeLastRuneInString(strings.TrimRightFunc(before, unicode.IsSpace))
	next, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(after, unicode.IsSpace))
	return unicode.Is(unicode.Sc, last) || unicode.Is(unicode.Sc, next)
}

// grouped takes the digits at the beginning of a text apart at the signs between them, up
// to where the number ends. All white space is one sign, and all apostrophes are.
func grouped(text string) (groups []string, signs []rune, end int) {
	run := func(from int) string {
		n := from
		for n < len(text) && digit(rune(text[n])) {
			n++
		}
		return text[from:n]
	}
	groups = []string{run(0)}
	end = len(groups[0])
	spaced := true // there is no sign but white space
	for {
		sign, size := utf8.DecodeRuneInString(text[end:])
		next := run(min(end+size, len(text)))
		switch {
		case next == "" || size == 0:
			return groups, signs, end
		case sign == '.' || sign == ',':
		case sign == '\'' || sign == '’':
			sign = '\''
		case sign == ' ' || sign == '\u00a0' || sign == '\u2009' || sign == '\u202f':
			// It is between two numbers as well, and groups thousands only.
			sign = ' '
			if len(next) != 3 || len(groups[0]) > 3 || !spaced {
				return groups, signs, end
			}
		default:
			return groups, signs, end
		}
		groups, signs, spaced = append(groups, next), append(signs, sign), spaced && sign == ' '
		end += size + len(next)
	}
}

// valueOf is the number that groups of digits make with the signs between them, nil when
// that is none.
func valueOf(groups []string, signs []rune) *big.Rat {
	whole, decimals := groups, ""
	if n := len(signs); n > 0 {
		last := signs[n-1]
		begins := last == '.' || last == ','
		if n == 1 {
			// Three digits after the only sign are a group, unless what stands before is none.
			begins = begins && (len(groups[1]) != 3 || len(groups[0]) > 3 || groups[0][0] == '0')
		} else {
			begins = begins && signs[0] != last
		}
		if begins {
			whole, decimals, signs = groups[:n], "."+groups[n], signs[:n-1]
		}
		if slices.ContainsFunc(signs, func(s rune) bool { return s != signs[0] }) || !thousands(whole) {
			return nil
		}
	}
	text := strings.Join(whole, "") + decimals
	if len(text) > maxDigits {
		return nil
	}
	value, _ := new(big.Rat).SetString(text)
	return value
}

// thousands says whether digits are grouped by threes, or, as in India, by twos before the
// last three. A number in one piece is.
func thousands(groups []string) bool {
	last := len(groups) - 1
	if last == 0 {
		return true
	}
	every := len(groups[max(last-1, 1)])
	if last == 1 {
		every = 3
	}
	for _, g := range groups[1:last] {
		if len(g) != every {
			return false
		}
	}
	return len(groups[last]) == 3 && (every == 3 || every == 2) && len(groups[0]) <= every
}
