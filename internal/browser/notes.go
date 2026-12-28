package browser

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/chromedp/cdproto/emulation"
)

// A note is what a start is for that only learns the browser's name (start).
type note struct {
	Agent   string                       `json:"user_agent"`
	Hints   *emulation.UserAgentMetadata `json:"hints,omitzero"`
	Version string                       `json:"version"` // of the browser whose it is
}

// recall takes the browser's name from the notes of an earlier webb. When it was updated
// since, the next start finds that out.
func (b *Browser) recall() {
	var n note
	text, err := os.ReadFile(b.o.Notes)
	if err == nil && json.Unmarshal(text, &n) == nil && n.Agent != "" && (n.Hints != nil || b.own != nil) {
		b.name, b.version = name{b.named(n.Agent), n.Hints}, n.Version
	}
}

// note keeps the name for the next webb, which learns it anew when that fails.
func (b *Browser) note() {
	if b.o.Notes == "" {
		return
	}
	if text, err := json.Marshal(note{b.name.agent, b.name.hints, b.version}); err == nil && os.MkdirAll(filepath.Dir(b.o.Notes), 0o700) == nil {
		os.WriteFile(b.o.Notes, append(text, '\n'), 0o600)
	}
}
