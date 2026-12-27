package fetch

import (
	"bytes"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/gotry-io/webb/internal/failure"
)

// marks are texts that only the challenge pages of protection services hold, never the
// pages they protect.
var marks = []struct{ service, text string }{
	{"Cloudflare", "window._cf_chl_opt"},
	{"Cloudflare", "<title>Just a moment...</title>"},
	{"AWS WAF", "window.gokuProps"},
	{"Imperva", "Incapsula incident ID"},
	{"DataDome", "captcha-delivery.com"},
	{"HUMAN", `id="px-captcha"`},
	{"DuckDuckGo", `id="challenge-form" action="//duckduckgo.com/anomaly.js`},
	{"Alibaba Cloud", "/_____tmd_____/punish"},
	{"Tencent EdgeOne", "window.EOJsChallengeSDK){try{var s=new window.EOJsChallengeSDK("},
	{"Vercel", "<title>Vercel Security Checkpoint</title>"},
	{"Google reCAPTCHA", "productName: 'RecaptchaChallengePageUi'"},
	{"Tencent Cloud", `loadXMLDoc("/WafCaptcha"`},
}

// Check is the failure a response stands for, nil for a page. The client that read it, or
// whose gate it came through, leaves its host alone for as long as it asks.
func (c *Client) Check(r *Response) error {
	host := r.URL
	if u, err := url.Parse(r.URL); err == nil {
		host = u.Hostname()
	}
	asked := c.turns.hold(host, r)
	if service := challenge(r); service != "" {
		return failure.New(failure.Challenge, "%s answers with a challenge of %s", host, service).WithStatus(r.Status)
	}
	if asked != nil {
		return asked
	}
	switch r.Status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusUnavailableForLegalReasons:
		return failure.New(failure.Refused, "%s refused the request: status %d", host, r.Status).WithStatus(r.Status)
	case http.StatusNotFound, http.StatusGone:
		return failure.New(failure.NotFound, "the page does not exist: status %d", r.Status).WithStatus(r.Status)
	}
	if r.Status < 200 || r.Status > 299 {
		return failure.New(failure.HTTPError, "%s answered with status %d", host, r.Status).WithStatus(r.Status)
	}
	return nil
}

// challenge names the service whose challenge a response is, or is empty. Only an HTML
// page is one: a document that quotes a mark is the site's own.
func challenge(r *Response) string {
	if t, _, _ := mime.ParseMediaType(r.Type); t != "text/html" && t != "application/xhtml+xml" {
		return ""
	}
	if u, err := url.Parse(r.URL); err == nil && strings.HasPrefix(u.Path, "/sorry/") {
		if host := u.Hostname(); host == "google.com" || strings.HasSuffix(host, ".google.com") {
			return "Google"
		}
	}
	for _, m := range marks {
		if bytes.Contains(r.Body, []byte(m.text)) {
			return m.service
		}
	}
	return ""
}
