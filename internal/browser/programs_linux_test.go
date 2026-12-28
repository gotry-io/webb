package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// A page may lead to an address that is for another program, as mailto: is for the mail. None
// is started on the user's machine. A page that leaves for the mail itself is gone, but not in a
// headless shell, and every other is read as it stands. On Linux the browser asks xdg-open for
// one, in whose place the test puts its own. Elsewhere the program itself would come up on the
// screen of whoever runs the tests, so no test there has such an address.
func TestAPageStartsNoOtherProgram(t *testing.T) {
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\necho \"$@\" >> '"+started+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>Plans</title><p>Its own text.</p>%s`, r.URL.Query().Get("then"))
	}))
	defer s.Close()
	guard := &address.Guard{Hosts: []string{"127.0.0.1"}}
	clicked, shell := local(t, guard), strings.Contains(installed(t), "headless-shell")
	for name, test := range map[string]struct {
		then  string
		click string
		gone  bool
	}{
		"a script":               {then: `<script>location.href = "mailto:script@example.com"</script>`, gone: true},
		"a refresh":              {then: `<meta http-equiv="refresh" content="0; url=mailto:refresh@example.com">`, gone: true},
		"a frame":                {then: `<iframe src="mailto:frame@example.com"></iframe>`},
		"a window":               {then: `<script>open("mailto:window@example.com")</script>`},
		"a link that is clicked": {then: `<a href="mailto:link@example.com">Write to us</a>`, click: "a", gone: true},
		"a window by a click":    {then: `<button onclick="window.open('mailto:button@example.com')">Write to us</button>`, click: "button"},
		"a call":                 {then: `<a href="tel:+123">Call us</a>`, click: "a"},
		"a program of its own":   {then: `<a href="webb-test:open">Open</a>`, click: "a"},
	} {
		t.Run(name, func(t *testing.T) {
			o, b := scrape.Defaults(), clicked
			if test.click != "" {
				o.Actions = []scrape.Action{{Click: test.click}}
			} else {
				b = local(t, guard) // a browser starts one program, and others when somebody clicked
			}
			got, err := b.Show(t.Context(), view(t, s.URL+"/?then="+url.QueryEscape(test.then), o))
			gone := test.gone && !shell
			switch {
			case gone && !(failure.Is(err, failure.Browser) && strings.Contains(err.Error(), "left for mailto:")):
				t.Errorf("read %v: %v", got, err)
			case !gone && err != nil:
				t.Error(err)
			case !gone && !strings.Contains(string(got.Body), "Its own text."):
				t.Errorf("read %s: %.300s", got.URL, got.Body)
			}
			time.Sleep(time.Second) // the program may be started when the page is read already
			if text, err := os.ReadFile(started); err == nil {
				t.Errorf("it started another program for %s", text)
				os.Remove(started)
			}
		})
	}
}
