//go:build !race

package browser

import (
	"context"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/scrape"
)

// A page that holds more frames than are read is read all the same, within the
// time a page has. No other test of the browser runs beside this one, which is about that time.
func TestThousandFrames(t *testing.T) {
	large := "<p>" + strings.Repeat("Some text. ", 100_000)
	b, at := local(t, &address.Guard{Private: true}), served(t, map[string]string{
		"/":      strings.Repeat(`<iframe src="/small"></iframe>`, 1000),
		"/small": "<p>Small",
		"/turns": `<p>Turns</p><iframe src="/turns?1"></iframe><iframe src="/turns?2"></iframe>`,
		"/heavy": "<p>Heavy" + strings.Repeat(`<iframe src="/large"></iframe>`, 20),
		"/large": large,
		"/many":  `<div style="position:fixed">` + strings.Repeat("<div>", 400) + strings.Repeat(`<iframe srcdoc="<p>x"></iframe>`, 5000),
	})
	for path, most := range map[string][2]int{"/": {mostFrames, mostFrames}, "/many": {5000, 5000}, "/turns": {3, mostFrames}, "/heavy": {5, 9}} {
		ctx, cancel := context.WithTimeout(t.Context(), scrape.Defaults().Timeout)
		got, err := b.Show(ctx, view(t, at+path, scrape.Defaults()))
		cancel()
		if err != nil {
			t.Fatal(path, err)
		}
		if n := strings.Count(string(got.Body), "srcdoc="); n < most[0] || n > most[1] || len(got.Body) > content.MaxHTML {
			t.Errorf("%s: %d frames in %d bytes", path, n, len(got.Body))
		}
	}
}
