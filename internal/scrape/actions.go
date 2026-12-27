package scrape

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/wire"
)

// The limits of actions.
const (
	maxActions = 50
	maxTimes   = 100 // clicks and windows of one action
	maxTyped   = 2_000
)

// An Action is something done to a page in Chromium before it is read
// (docs/design/actions.md). One of the members of the first group says what.
type Action struct {
	Click     string        `json:"click,omitzero"`
	ClickEach string        `json:"click_each,omitzero"`
	Fill      string        `json:"fill,omitzero"`
	Select    string        `json:"select,omitzero"`
	Press     string        `json:"press,omitzero"`
	Scroll    int           `json:"scroll,omitzero"` // down so many windows at most
	WaitFor   string        `json:"wait_for,omitzero"`
	Wait      time.Duration `json:"wait,omitzero"`

	Times    *int   `json:"times,omitzero"`     // of Click, once when nil
	ThenEach string `json:"then_each,omitzero"` // of ClickEach, after each of its clicks
	Keep     string `json:"keep,omitzero"`      // of ClickEach, a tab's panel when empty
	With     string `json:"with,omitzero"`      // what Fill types, which may be secret
	Option   string `json:"option,omitzero"`    // what Select chooses
	In       string `json:"in,omitzero"`        // what Scroll scrolls, the page when empty
	Optional bool   `json:"optional,omitzero"`
}

// Panel is what ClickEach keeps when it does not say.
const Panel = "[role=tabpanel]"

// Selectors are those of the elements an action is about, by the names of the members.
func (a *Action) Selectors() map[string]string {
	return map[string]string{
		"click": a.Click, "click_each": a.ClickEach, "then_each": a.ThenEach, "keep": a.Keep,
		"fill": a.Fill, "select": a.Select, "wait_for": a.WaitFor, "in": a.In,
	}
}

// Keys are the names of the keys that are no characters.
var Keys = []string{
	"Enter", "Tab", "Escape", "Backspace", "Delete", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight",
	"PageUp", "PageDown", "Home", "End", "Space",
}

// names are those of the things an action is to do.
func (a *Action) names() []string {
	var out []string
	for _, one := range []struct {
		name  string
		given bool
	}{
		{"click", a.Click != ""}, {"click_each", a.ClickEach != ""}, {"fill", a.Fill != ""}, {"select", a.Select != ""}, {"press", a.Press != ""},
		{"scroll", a.Scroll != 0}, {"wait_for", a.WaitFor != ""}, {"wait", a.Wait != 0},
	} {
		if one.given {
			out = append(out, one.name)
		}
	}
	return out
}

// String is the action in a few words, without what it types.
func (a Action) String() string {
	switch {
	case a.Click != "":
		return fmt.Sprintf("click %q", a.Click)
	case a.ClickEach != "":
		return fmt.Sprintf("click_each %q", a.ClickEach)
	case a.Fill != "":
		return fmt.Sprintf("fill %q", a.Fill)
	case a.Select != "":
		return fmt.Sprintf("select %q", a.Select)
	case a.Press != "":
		return "press " + a.Press
	case a.Scroll != 0:
		return fmt.Sprintf("scroll %d", a.Scroll)
	case a.WaitFor != "":
		return fmt.Sprintf("wait_for %q", a.WaitFor)
	}
	return "wait " + wire.Duration(a.Wait)
}

// compile checks an action by itself.
func (a *Action) compile(at string) error {
	invalid := func(format string, args ...any) error {
		return failure.New(failure.InvalidRequest, at+format, args...)
	}
	does := a.names()
	if len(does) == 0 {
		return invalid(": say what to do: click, click_each, fill, select, press, scroll, wait_for or wait")
	}
	if len(does) > 1 {
		return invalid(": an action does one thing, and this one names %s", strings.Join(does, " and "))
	}
	for _, beside := range []struct {
		name  string
		given bool
		of    []string
	}{
		{"times", a.Times != nil, []string{"click"}},
		{"then_each", a.ThenEach != "", []string{"click_each"}},
		{"keep", a.Keep != "", []string{"click_each"}},
		{"with", a.With != "", []string{"fill"}},
		{"option", a.Option != "", []string{"select"}},
		{"in", a.In != "", []string{"scroll"}},
		{"optional", a.Optional, []string{"click", "click_each", "fill", "select"}},
	} {
		if beside.given && !slices.Contains(beside.of, does[0]) {
			return invalid(".%s: this is for %s, and not for %s", beside.name, strings.Join(beside.of, ", "), does[0])
		}
	}
	switch {
	case a.Fill != "" && a.With == "":
		return invalid(".with: say what to type")
	case utf8.RuneCountInString(a.With) > maxTyped:
		return invalid(".with: at most %d characters are typed", maxTyped)
	case a.Select != "" && a.Option == "":
		return invalid(".option: say which option to choose")
	case a.Times != nil && (*a.Times < 1 || *a.Times > maxTimes):
		return invalid(".times: %d is not between 1 and %d", *a.Times, maxTimes)
	case a.Scroll < 0 || a.Scroll > maxTimes:
		return invalid(".scroll: %d is not between 1 and %d", a.Scroll, maxTimes)
	case a.Press != "" && !slices.Contains(Keys, a.Press) && !character(a.Press):
		return invalid(".press: webb has no key %q; it has the characters, and %s", a.Press, strings.Join(Keys, ", "))
	case a.Wait < 0:
		return invalid(".wait: %s is less than 0s", wire.Duration(a.Wait))
	}
	for name, selector := range a.Selectors() {
		if err := known(at+"."+name, selector); err != nil {
			return err
		}
	}
	return nil
}

// character reports whether a text is a single one that a key types.
func character(text string) bool {
	r, size := utf8.DecodeRuneInString(text)
	return size == len(text) && r != ' ' && unicode.IsPrint(r)
}

// known checks a selector that the browser looks for. The empty one is none.
func known(name, selector string) error {
	if selector == "" {
		return nil
	}
	s, err := content.ParseSelector(selector)
	if err != nil {
		return failure.New(failure.InvalidRequest, "%s: %q is not a selector: %w", name, selector, err)
	}
	if s.Own {
		return failure.New(failure.InvalidRequest, "%s: %q holds what only webb's own selectors have, and the browser looks for this one", name, selector)
	}
	return nil
}

// act checks the actions, and the times to wait together.
func (o *Options) act() error {
	if len(o.Actions) > maxActions {
		return failure.New(failure.InvalidRequest, "actions: at most %d are done, and not %d", maxActions, len(o.Actions))
	}
	waits := o.Wait
	for i := range o.Actions {
		if err := o.Actions[i].compile(fmt.Sprintf("actions.%d", i)); err != nil {
			return err
		}
		waits += o.Actions[i].Wait
	}
	if o.Wait < 0 || waits > maxWait || waits >= o.Timeout {
		what := "wait:"
		if waits != o.Wait {
			what = "actions and wait: all their waiting,"
		}
		return failure.New(failure.InvalidRequest, "%s %s is not between 0s and %s, and less than the timeout", what, wire.Duration(waits), wire.Duration(maxWait))
	}
	return nil
}
