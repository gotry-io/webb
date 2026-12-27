package scrape

import (
	"bytes"
	"net/url"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// What a page's consent banner leaves of it (docs/design/consent.md, When nothing is left).

// answering is what helps where a page waits for an answer.
const answering = "webb gives no answer in your name; an action can press the button you choose, and webb session login keeps the answer you give"

// gate is the failure of a page that asks for consent in the place of the one asked for: the
// address says that it does so, and it leads back, or speaks as consent platforms agreed to.
func gate(asked *url.URL, resp *fetch.Response) error {
	at, err := url.Parse(resp.URL)
	if err != nil || place(asked) == place(at) || !asksConsent(at) || asksConsent(asked) {
		return nil
	}
	back := false
	for _, values := range at.Query() {
		back = back || slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, address.Site(asked.Hostname())) })
	}
	if !back && !bytes.Contains(resp.Body, []byte("__tcfapi")) {
		return nil
	}
	f := failure.New(failure.Refused, "the site asks for consent before it shows the page, at %s; %s", failure.Said(resp.URL), answering)
	return f.WithStatus(resp.Status)
}

func asksConsent(u *url.URL) bool {
	return slices.Contains(strings.Split(u.Hostname(), "."), "consent") || slices.Contains(strings.Split(u.Path, "/"), "consent")
}
