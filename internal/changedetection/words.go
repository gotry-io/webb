package changedetection

import (
	"strings"

	"github.com/gotry-io/webb/internal/chars"
)

// words has the server's language model judge and summarize the changes that one judged and
// summarized in changedetection.io.
func (d *draft) words() {
	if d.pictured() {
		for _, name := range []string{"llm_intent", "llm_change_summary"} {
			if d.asked(name) != "" {
				d.leave(name, "webb's language model is not shown what a page looks like, so the monitor tells of every change")
			}
		}
		return
	}
	if d.NotifyAbout = d.asked("llm_intent"); d.NotifyAbout != "" {
		beside := ""
		if d.NotifyWhen != nil {
			beside = ", and also when notify_when is met, where changedetection.io asks for both"
		}
		d.say("llm_intent", "webb tells of a change when your language model finds that it matters%s. For a server without one, take notify_about out, to be told of every change", beside)
	}
	if d.asked("llm_change_summary") != "" {
		d.NotifySummary = true
		d.leave("the wording of llm_change_summary", "webb's summary is a sentence or two in a form of its own, and the difference stands below it")
	}
}

// asked is what a language model was asked for a watch: by itself, or else by the first of
// its groups that asks for something.
func (d *draft) asked(name string) string {
	for _, o := range append([]options{d.options}, d.groups...) {
		if text := strings.Join(strings.Fields(chars.Clean(o.text(name))), " "); text != "" {
			return text
		}
	}
	return ""
}
