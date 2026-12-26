package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/scrape"
)

// written is a site of one page.
func written(t *testing.T, html string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/" {
			fmt.Fprint(w, html)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL + "/"
}

// What webb asks of a page is answered by the browser, whatever the page's scripts have made
// of its own.
func TestAPageDoesNotAnswerForTheBrowser(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	o := scrape.Defaults()
	o.Actions = []scrape.Action{{Click: "button"}}
	o.WaitFor = "#clicked"
	got, err := b.Show(t.Context(), view(t, written(t, `<button onclick="this.id = 'clicked'">Go</button><script>
		const no = () => { throw new Error("no") };
		for (const of of [Document, Element]) for (const name of ["querySelector", "querySelectorAll"]) of.prototype[name] = no;
		Object.defineProperty(document.documentElement, "outerHTML", {get: () => "<p>another page</p>"});
		Object.defineProperty(document, "contentType", {get: () => "application/pdf"});
		JSON.stringify = Object.entries = Array.prototype.find = no;
	</script>`), o))
	if err != nil || !strings.Contains(string(got.Body), `<button onclick="this.id = 'clicked'" id="clicked">`) {
		t.Errorf("%v, %v; want the page as it is", got, err)
	}
}
