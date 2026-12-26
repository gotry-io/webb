package changedetection

import (
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/pattern"
)

// A clause is a part of a condition. Texts that must not be there are absent.
type clause struct {
	text   string
	absent bool
}

// conditions say when the user is told. They are written when they say just what the
// watch does, and else the user is told of every change.
func (d *draft) conditions() {
	triggers, blockers := d.merged("trigger_text"), d.merged("text_should_not_be_present")
	rules := d.rules()
	var named []string
	for name, there := range map[string]bool{"conditions": len(rules) > 0, "text_should_not_be_present": len(blockers) > 0, "trigger_text": len(triggers) > 0} {
		if there {
			named = append(named, name)
		}
	}
	if named == nil {
		return
	}
	slices.Sort(named)
	what := strings.Join(named, " and ")
	tells := func(format string, args ...any) {
		if d.counts {
			delete(d.Page.Fields, "number")
		}
		d.leave(what, "webb tells of every change, since "+format, args...)
	}
	if d.inexact {
		tells("it compares more than changedetection.io here, and what is waited for may stand elsewhere on the page. Under notify_when goes what to wait for, as in page has 'In stock'")
		return
	}
	if len(d.merged("extract_text"))+len(d.merged("extract_lines_containing")) > 0 {
		tells("it does not take lines out of the page first, and what is waited for may stand in others. Under notify_when goes what to wait for, as in page has 'In stock'")
		return
	}
	if d.Page.Product {
		tells("it has words of its own for what a page says of its product. Under notify_when goes what to wait for, as in availability has 'in stock' or price below 500")
		return
	}
	about := d.subjects()
	var any [][]clause // of each group, one is enough
	all := []clause{}
	if len(triggers) > 0 {
		var one []clause
		for _, text := range triggers {
			what, ok := lookedFor(text)
			if !ok {
				tells("it cannot look for %s", quoted(text))
				return
			}
			for _, name := range about {
				one = append(one, clause{name + " has " + inQuotes(what), false})
			}
		}
		any = append(any, one)
	}
	for _, text := range blockers {
		what, ok := lookedFor(text)
		if !ok {
			tells("it cannot look for %s", quoted(text))
			return
		}
		for _, name := range about {
			all = append(all, clause{name + " lacks " + inQuotes(what), true})
		}
	}
	if len(rules) > 0 {
		var parts []clause
		for _, rule := range rules {
			c, ok := d.rule(rule, about)
			if !ok {
				tells("it has no counterpart of the condition %s", quoted(rule.text("field")+" "+rule.text("operator")+" "+anyText(rule["value"])))
				return
			}
			parts = append(parts, c)
		}
		if d.text("conditions_match_logic") == "ANY" {
			any = append(any, parts)
		} else {
			all = append(all, parts...)
		}
	}
	written, waits := combined(any, all)
	switch _, err := condition.Parse(written, d.known()); {
	case err != nil:
		tells("the conditions are more or longer than it takes")
	case !waits:
		tells("this is mostly so from the beginning, and webb tells only when something comes to be so. For who waits until it is so, this goes under notify_when: %s", said(strings.Join(written, " | ")))
	default:
		d.NotifyWhen = written
		d.say(what, "webb tells when this comes to be so, and not at each change while it is so. If --dry-run says “so already”, take notify_when out to be told of every change")
	}
}

// combined are the conditions of which one is enough, each with all that must be so
// beside it. waits reports whether each waits for something that comes.
func combined(any [][]clause, all []clause) (out []string, waits bool) {
	sets := [][]clause{nil}
	for _, group := range any {
		var next [][]clause
		for _, set := range sets {
			for _, c := range group {
				next = append(next, append(slices.Clone(set), c))
			}
		}
		if sets = next; len(sets) > condition.MaxConditions {
			break // it is refused as it is
		}
	}
	waits = true
	for _, set := range sets {
		var texts []string
		comes := false
		for _, c := range append(set, all...) {
			texts = append(texts, c.text)
			comes = comes || !c.absent
		}
		waits = waits && comes
		out = append(out, strings.Join(texts, " and "))
	}
	return out, waits
}

// subjects are what conditions look at: what changedetection.io compares as one text.
func (d *draft) subjects() []string {
	var out []string
	if d.whole {
		out = append(out, "page")
	}
	for name := range d.Page.Fields {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func (d *draft) known() condition.Names {
	n := condition.Names{Page: d.whole, Fields: map[string]bool{}}
	for name := range d.Page.Fields {
		n.Fields[name] = true
	}
	return n
}

// slashed is a regular expression where changedetection.io takes a text or one.
var slashed = regexp.MustCompile(`(?i)^/(.*?)/([a-z]*)$`)

// lookedFor is a text, or a regular expression between slashes, as webb looks for the same.
// changedetection.io looks for either in any case.
func lookedFor(text string) (string, bool) {
	parts := slashed.FindStringSubmatch(text)
	if parts == nil {
		return literally(text, true)
	}
	switch strings.ToLower(parts[2]) {
	case "", "i":
		return expression(parts[1], true)
	case "u":
		return expression(parts[1], false)
	}
	return "", false // it looks beyond a line
}

// expression is a regular expression as webb looks for it, if it can.
func expression(text string, anyCase bool) (string, bool) {
	text = "/" + text + "/"
	if anyCase {
		text += "i"
	}
	_, err := pattern.Parse(text)
	return text, err == nil && pattern.IsExpression(text) && !strings.Contains(text, `\n`)
}

// literally is what has webb look for a text as it stands, also one that looks like an
// expression.
func literally(text string, anyCase bool) (string, bool) {
	if _, err := pattern.Parse(text); anyCase && err == nil && !pattern.IsExpression(text) {
		return text, true
	}
	return expression(regexp.QuoteMeta(text), anyCase)
}

// inQuotes is a text as a condition has it.
func inQuotes(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

func anyText(value any) string {
	text, _ := value.(string)
	return text
}

// rules are those of the watch's conditions that are complete.
func (d *draft) rules() []options {
	all, _ := d.options["conditions"].([]any)
	var out []options
	for _, one := range all {
		rule, _ := one.(map[string]any)
		complete := true
		for _, name := range []string{"operator", "field", "value"} {
			value, _ := rule[name].(string)
			complete = complete && value != "" && value != "None"
		}
		if complete {
			out = append(out, rule)
		}
	}
	return out
}

// rule is one of the watch's conditions, if webb can say just the same.
func (d *draft) rule(rule options, about []string) (clause, bool) {
	operator, value := rule.text("operator"), rule.text("value")
	switch rule.text("field") {
	case "page_filtered_text":
		if len(about) != 1 {
			return clause{}, false
		}
		operator, absent := strings.CutPrefix(operator, "!")
		verb, what, ok := " has ", "", false
		if absent {
			verb = " lacks "
		}
		switch operator {
		case "in": // which minds capital letters
			what, ok = literally(value, false)
		case "contains_regex":
			what, ok = expression(value, true)
		}
		return clause{about[0] + verb + inQuotes(what), absent}, ok
	case "extracted_number":
		limit, ok := number(value)
		if !ok {
			return clause{}, false
		}
		name, ok := d.counted()
		if !ok {
			return clause{}, false
		}
		over, under := next(value, limit)
		switch operator {
		case "<":
			return clause{name + " below " + value, false}, true
		case ">":
			return clause{name + " above " + value, false}, true
		case "<=":
			return clause{name + " below " + over, false}, true
		case ">=":
			return clause{name + " above " + under, false}, true
		case "==":
			return clause{name + " above " + under + " and " + name + " below " + over, false}, true
		}
	}
	return clause{}, false
}

var decimal = regexp.MustCompile(`^-?[0-9]{1,15}(?:\.([0-9]{1,10}))?$`)

func number(text string) (*big.Rat, bool) {
	if !decimal.MatchString(text) {
		return nil, false
	}
	return new(big.Rat).SetString(text)
}

// next are the numbers right above and below one, of as many decimals as it has or a
// price does.
func next(text string, n *big.Rat) (over, under string) {
	decimals := max(2, len(decimal.FindStringSubmatch(text)[1]))
	step := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil))
	return new(big.Rat).Add(n, step).FloatString(decimals), new(big.Rat).Sub(n, step).FloatString(decimals)
}

// counted is the field with the number that changedetection.io takes from what the watch's
// one filter gives.
func (d *draft) counted() (string, bool) {
	if d.counts {
		return "number", true
	}
	if len(d.Page.Fields) == 1 && !d.whole {
		return d.subjects()[0], true
	}
	if len(d.Page.Fields) > 0 || len(d.Page.Include) != 1 || strings.Contains(d.Page.Include[0], ",") {
		return "", false
	}
	d.counts = true
	return d.field("number", extract.Field{Selector: d.Page.Include[0]}), true
}
