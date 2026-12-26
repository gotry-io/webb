package address

import (
	"slices"
	"strings"
)

var tracking = []string{"gclid", "gbraid", "wbraid", "dclid", "fbclid", "msclkid", "yclid", "igshid", "mc_cid", "mc_eid", "_ga", "_gl", "ref_src"}

// Tracks says whether a query parameter tells where a visitor came from and nothing of
// the page.
func Tracks(parameter string) bool {
	return strings.HasPrefix(parameter, "utm_") || slices.Contains(tracking, parameter)
}
