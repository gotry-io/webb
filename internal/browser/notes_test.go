package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/scrape"
)

// The browser's name is learned once, by a start of its own, and again after an update.
func TestTheNameIsNoted(t *testing.T) {
	t.Parallel()
	file, s := filepath.Join(t.TempDir(), "webb", "browser.json"), newSite(t)
	shown := func() (agent string, left note) {
		b := local(t, &address.Guard{Private: true})
		b.o.Notes = file
		if _, err := b.Show(t.Context(), view(t, s.URL+"/tall", scrape.Defaults())); err != nil {
			t.Fatal(err)
		}
		text, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(text, &left) != nil {
			t.Fatalf("the note: %q, %v", text, err)
		}
		return s.header("/tall").Get("User-Agent"), left
	}
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	real, learned := shown()
	if learned.Agent != real || !strings.HasPrefix(learned.Version, "Chrome/") && !strings.HasPrefix(learned.Version, "HeadlessChrome/") {
		t.Errorf("%+v is noted of %q", learned, real)
	}
	noted, _ := json.Marshal(note{Agent: "Mozilla/5.0 Chrome/noted webb/0.9", Version: learned.Version})
	write(string(noted))
	if got, _ := shown(); got != "Mozilla/5.0 Chrome/noted webb/1.0" {
		t.Errorf("with a note the browser is named %q", got)
	}
	for name, text := range map[string]string{"of a browser before its update": `{"user_agent":"Mozilla/5.0 Chrome/1","version":"Chrome/1.0.0.0"}`, "that is broken": `{"user_agent":"Moz`} {
		write(text)
		if got, left := shown(); got != real || left != learned {
			t.Errorf("a note %s: named %q, and %+v is noted", name, got, left)
		}
	}
}
