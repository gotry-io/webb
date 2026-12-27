package failure

import "strings"

// A WarningCode says what a warning is about. One about the same thing as a failure has the
// failure's code. Codes are part of the API.
type WarningCode string

// The codes of warnings.
const (
	WarnAction          WarningCode = "action"
	WarnBrowser         WarningCode = "browser"
	WarnConsent         WarningCode = "consent"
	WarnEmpty           WarningCode = "empty"
	WarnEntries         WarningCode = "entries"
	WarnNoText          WarningCode = "no_text"
	WarnProduct         WarningCode = "product"
	WarnScreenshot      WarningCode = "screenshot"
	WarnSession         WarningCode = "session"
	WarnTooLarge        WarningCode = "too_large"
	WarnUnsupportedType WarningCode = "unsupported_type"
)

// A Warning is what a reader should know of a page that was read, such as that a part of it
// may be missing (docs/design/reading.md, Warnings). Its JSON is the API's.
type Warning struct {
	Code    WarningCode `json:"code"`
	Message string      `json:"message"`
}

// Warnings are those of one page, nil when there are none.
type Warnings []Warning

// Add adds one.
func (w *Warnings) Add(code WarningCode, message string) { *w = append(*w, Warning{code, message}) }

// String is what all of them say, for people, and empty when there are none.
func (w Warnings) String() string {
	var all []string
	for _, one := range w {
		all = append(all, one.Message)
	}
	return strings.Join(all, "; ")
}
