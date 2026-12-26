package model

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

// Fake is a model that says what a test has it say. Of a page it repeats the question, and
// a change matters to it that holds the words of what it is to be about.
type Fake struct {
	Busy    error // why it cannot be asked
	Fails   error // why it says nothing of a page
	Verdict func(c Change, about string, summarize bool) *Verdict

	mu   sync.Mutex
	told []string
}

// FakeName is what a Fake goes by.
const FakeName = "a-model"

// Told are the texts it was given so far.
func (f *Fake) Told() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.told)
}

func (f *Fake) tell(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.told = append(f.told, text)
}

// Ready says why it cannot be asked.
func (f *Fake) Ready(context.Context) error { return f.Busy }

// Page answers with the question, and summarizes a page as its title.
func (f *Fake) Page(_ context.Context, title, text string, ask *Ask, summarize bool, _ time.Duration) (*Said, error) {
	f.tell(text)
	if f.Fails != nil {
		return nil, f.Fails
	}
	said := &Said{Name: FakeName, Use: Use{Input: 100, Output: 7}}
	if ask != nil {
		said.Answer, _ = json.Marshal(map[string]string{"asked": ask.Prompt})
	}
	if summarize {
		said.Summary = "About " + title
	}
	return said, nil
}

// Change says what Verdict does, unless ctx has ended by then.
func (f *Fake) Change(ctx context.Context, c Change, about string, summarize bool, _ time.Duration) (*Verdict, error) {
	f.tell(c.Text)
	v := &Verdict{Name: FakeName, Use: Use{Input: 50, Output: 5}}
	if f.Verdict != nil {
		v = f.Verdict(c, about, summarize)
	} else {
		if about != "" {
			v.Matters, v.Reason = new(strings.Contains(c.Text, about)), "It was to be about "+about+"."
		}
		if summarize {
			v.Summary = c.Title + " changed."
		}
	}
	return v, ctx.Err()
}
