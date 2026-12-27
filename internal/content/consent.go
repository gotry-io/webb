package content

import (
	"context"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// What asks a visitor whether the site may keep track of them (docs/design/consent.md).

// ConsentMark is the attribute of an element that a browser found to be a consent banner.
const ConsentMark = "data-webb-consent"

// ConsentPlatforms selects what the platforms put on a page that make consent banners for
// others, each by the name that its documentation or its own script has.
var ConsentPlatforms = strings.Join([]string{
	`#onetrust-consent-sdk`,
	`[id^="sp_message_container_"]`, // Sourcepoint
	`#didomi-host`,
	`#usercentrics-root, #usercentrics-cmp-ui`,
	`#CybotCookiebotDialog, #CybotCookiebotDialogBodyUnderlay`,
	`#cmpwrapper`,        // consentmanager
	`#qc-cmp2-container`, // InMobi, once Quantcast
	`.fc-consent-root`,   // Google's Funding Choices
	`#iubenda-cs-banner`,
	`#hs-eu-cookie-confirmation`,               // HubSpot
	`.cky-consent-container, .cky-overlay`,     // CookieYes
	`#consent_blackbar, #truste-consent-track`, // TrustArc
	`.osano-cm-window`,
	`#termly-code-snippet-support`,
	`#axeptio_overlay`,
	`#lanyard_root`, // Ketch
	`#transcend-consent-manager`,
	`#cookie-information-template-wrapper`,
	`.cookiefirst-root`,
	`#ccm_notification_host`,                 // CCM19
	`#ccc-module, #ccc-notify, #ccc-overlay`, // Civic
	`#pandectes-banner`,
	`#shopify-pc__banner, #shopify-pc__prefs`,
	`#cmplz-cookiebanner-container`, // Complianz
	`#BorlabsCookieBox`,
	`#tarteaucitronRoot`,
	`.klaro .cookie-notice, .klaro .cookie-modal`,
	`#cc-main .cm-wrapper, #cc-main .pm-wrapper`, // CookieConsent
	`.cc-window[aria-describedby="cookieconsent:desc"], .cc_banner-wrapper`, // the one of Insites
}, ", ")

var consents = mustSelector(ConsentPlatforms + ", [" + ConsentMark + "]")

// withoutConsent takes the consent banners out of a page, but for one that the selection
// asks for: all that a selector of Include matches stands in it.
func (s Selection) withoutConsent(ctx context.Context, doc *html.Node) {
	if s.Banners {
		return
	}
	found := outermost(ctx, doc, consents)
	if s.Banner != nil {
		if one := outermost(ctx, doc, s.Banner); len(one) == 1 && !slices.Contains(found, one[0]) {
			found = append(found, one[0])
		}
	}
	for _, m := range s.Include {
		wanted := map[*html.Node]bool{}
		for _, n := range outermost(ctx, doc, m) {
			in := slices.IndexFunc(found, func(banner *html.Node) bool { return holds(banner, n) })
			if in < 0 {
				wanted = nil
				break
			}
			wanted[found[in]] = true
		}
		found = slices.DeleteFunc(found, func(banner *html.Node) bool { return wanted[banner] })
	}
	remove(found)
}

// holds reports whether an element is another one, or that is in it.
func holds(n, inner *html.Node) bool {
	for ; inner != nil; inner = inner.Parent {
		if inner == n {
			return true
		}
	}
	return false
}
