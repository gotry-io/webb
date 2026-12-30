// Package failure names the ways reading a page can fail (docs/design/reading.md,
// Failures). A page that could not be read has one of these codes, and never content.
package failure

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/chars"
)

// A Code says what kind of failure it is. Codes are part of the API.
type Code string

// The codes.
const (
	InvalidRequest    Code = "invalid_request"
	AddressNotAllowed Code = "address_not_allowed"
	Network           Code = "network"
	Timeout           Code = "timeout"
	Busy              Code = "busy"
	RateLimited       Code = "rate_limited"
	Refused           Code = "refused"
	Challenge         Code = "challenge"
	NotFound          Code = "not_found"
	HTTPError         Code = "http_error"
	TooLarge          Code = "too_large"
	UnsupportedType   Code = "unsupported_type"
	Empty             Code = "empty"
	Browser           Code = "browser"
	Action            Code = "action"
	Session           Code = "session"
	Model             Code = "model"
	Robots            Code = "robots"
	Internal          Code = "internal"
)

// An Error is a failure to read a page. Its JSON is the API's.
type Error struct {
	Code    Code      `json:"code"`
	Message string    `json:"message"`
	Status  int       `json:"status,omitzero"`   // the page's HTTP status, 0 when it gave none
	RetryAt time.Time `json:"retry_at,omitzero"` // when the site asks to be asked again, zero when it does not say
	Ways    []Way     `json:"ways,omitzero"`     // by which the page was asked for, when it was by more than one
	Err     error     `json:"-"`                 // the cause, nil when the message says it all

	own string // the message in webb's words alone
}

// A Way is one by which a page was asked for, and what came of it (docs/design/refusals.md,
// Several ways out).
type Way struct {
	Proxy string `json:"proxy"` // its name

	// What the failure was, as in an Error. The way that the page was read by has none.
	Code    Code      `json:"code,omitzero"`
	Message string    `json:"message,omitzero"`
	Status  int       `json:"status,omitzero"`
	RetryAt time.Time `json:"retry_at,omitzero"`
}

// maxSaid is how much a message holds of what came from outside, in characters.
const maxSaid = 500

// left stands in webb's own words where something from outside is left out.
const left = "…"

// Said is text of a message that came from outside: what a site sent, or what broke on it.
type Said string

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// Own is the message in webb's words alone, in which nobody else can speak to who reads it.
// What came from outside is left out: what is Said, and the words of errors that are no
// failures, which may repeat what a site sent. It is empty when webb cannot tell, as of a
// failure that was read from JSON.
func (e *Error) Own() string { return e.own }

// New returns a failure whose message is formatted as fmt.Errorf does, a %w among its
// verbs being its cause.
func New(code Code, format string, args ...any) *Error {
	whole, own := slices.Clone(args), slices.Clone(args)
	for i, a := range args {
		switch a := a.(type) {
		case Said:
			whole[i], own[i] = Said(line(string(a))), left
		case *Error:
			own[i] = errors.New(string(a.Code) + ": " + a.own)
		case error:
			whole[i], own[i] = outside{a}, errors.New(left)
		}
	}
	err := fmt.Errorf(format, whole...)
	return &Error{Code: code, Message: err.Error(), Err: errors.Unwrap(err), own: fmt.Errorf(format, own...).Error()}
}

// An outside is an error whose words are not webb's.
type outside struct{ error }

func (o outside) Error() string { return line(o.error.Error()) }

func (o outside) Unwrap() error { return o.error }

// line is a text from outside as a message holds it: on one line, and not for ever.
func line(text string) string {
	text = strings.NewReplacer("\n", " ", "\t", " ").Replace(chars.Clean(text))
	if runes := []rune(text); len(runes) > maxSaid {
		return string(runes[:maxSaid-1]) + "…"
	}
	return text
}

// Add adds to the message, which is formatted as that of New.
func (e *Error) Add(format string, args ...any) {
	more := New(e.Code, format, args...)
	e.Message, e.own = e.Message+more.Message, e.own+more.own
}

// By is the way out by which a failure came about, or by which there was none when e is nil.
func (e *Error) By(proxy string) Way {
	if e == nil {
		return Way{Proxy: proxy}
	}
	return Way{proxy, e.Code, e.Message, e.Status, e.RetryAt}
}

// WithStatus returns the failure with the page's HTTP status.
func (e *Error) WithStatus(status int) *Error {
	e.Status = status
	return e
}

// Of is err's failure, or nil when err is none.
func Of(err error) *Error {
	e, _ := errors.AsType[*Error](err)
	return e
}

// Is reports whether err is a failure of one of the codes.
func Is(err error, codes ...Code) bool {
	e := Of(err)
	if e == nil {
		return false
	}
	for _, c := range codes {
		if e.Code == c {
			return true
		}
	}
	return false
}
