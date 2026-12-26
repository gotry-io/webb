package changedetection

import (
	"strings"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/scrape"
)

const maxSteps = 100 // that changedetection.io takes

// steps are the browser steps that do something.
func (d *draft) steps() []options {
	all, _ := d.options["browser_steps"].([]any)
	var out []options
	for _, one := range all[:min(len(all), maxSteps)] {
		step, _ := one.(map[string]any)
		switch does := options(step).text("operation"); {
		case does == "" || does == "Choose one":
		case does == "Goto site" && out == nil: // where it is already
		default:
			out = append(out, step)
		}
	}
	return out
}

// element is a step's selector as the browser that webb uses knows it.
func element(selector string) (string, bool) {
	selector = strings.TrimSuffix(strings.TrimSpace(selector), ">> nth=0")
	selector = strings.TrimSpace(strings.TrimPrefix(selector, "css="))
	if xpath, ok := strings.CutPrefix(selector, "xpath="); ok {
		selector = "xpath:" + xpath
	}
	in, ok := selectorOf(selector)
	if !ok || in.attribute != "" || strings.Contains(selector, ">>") {
		return "", false
	}
	known, err := content.ParseSelector(in.css)
	return in.css, err == nil && !known.Own
}

// do adds what a step is in webb.
func (d *draft) do(step options) {
	does, value := step.text("operation"), step.text("optional_value")
	at := "browser_steps, “" + said(does) + "”"
	selector, ok := element(step.text("selector"))
	if strings.HasSuffix(does, "heck checkbox") && strings.Contains(selector, ",") {
		ok = false // what is put behind it would be of the last alone
	}
	switch does {
	case "Click element", "Click element if exists", "Enter text in field", "Select by label", "<select> by option text",
		"Check checkbox", "Uncheck checkbox", "Wait for text in element", "Remove elements":
		if ok {
			break
		}
		if optional := does == "Click element if exists"; optional || does == "Remove elements" {
			d.leave(at, "webb has no counterpart of the selector %s", quoted(step.text("selector")))
		} else {
			d.stop(at, "webb has no counterpart of the selector %s, and without this step the page is another", quoted(step.text("selector")))
		}
		return
	}
	var out scrape.Action
	switch does {
	case "Click element":
		out.Click = selector
	case "Click element if exists":
		out.Click, out.Optional = selector, true
	case "Check checkbox":
		out.Click, out.Optional = selector+":not(:checked)", true
	case "Uncheck checkbox":
		out.Click, out.Optional = selector+":checked", true
	case "Enter text in field":
		if value == "" {
			d.leave(at, "it types nothing")
			return
		}
		out.Fill, out.With = selector, hidden
		d.hidden, d.login = true, true
		d.say(at, "fill in what is typed into %s. What was there may be secret and is not shown", quoted(selector))
	case "Select by label", "<select> by option text":
		out.Select, out.Option = selector, value
	case "Press Enter":
		out.Press = "Enter"
	case "Scroll down":
		out.Scroll = 1
	case "Wait for seconds":
		seconds, given := step.number("optional_value")
		if !given {
			seconds = 1
		}
		if out.Wait = d.wait(at, seconds); out.Wait == 0 {
			return
		}
	case "Wait for text in element":
		out.WaitFor = selector
		d.say(at, "webb waits for the element, and not for the text %s in it", quoted(value))
	case "Remove elements":
		d.Page.Exclude = append(d.Page.Exclude, selector)
		return
	case "Click element containing text if exists":
		d.leave(at, "webb clicks what a selector names, and this names the text %s", quoted(value))
		return
	case "Wait for text":
		d.leave(at, "webb waits for an element, which page.wait_for names. This waits for the text %s", quoted(value))
		return
	case "Make all child elements visible":
		d.leave(at, "webb reads what a page holds, whether it is shown or not")
		return
	case "Click element containing text":
		d.stop(at, "webb clicks what a selector names, and this names the text %s. Without this step the page is another", quoted(value))
		return
	default: // Click X,Y, Execute JS, Goto URL, and those of a later version
		d.stop(at, "webb has nothing like it, and without this step the page is another. page.actions click, type, choose, press, scroll and wait")
		return
	}
	d.Page.Actions = append(d.Page.Actions, out)
}
