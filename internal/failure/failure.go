// Package failure names the ways reading a page can fail (docs/design/reading.md,
// Failures). A page that could not be read has one of these codes, and never content.
package failure

import (
	"errors"
	"fmt"
	"time"
)

// A Code says what kind of failure it is. Codes are part of the API.
type Code string

// The codes.
const (
	InvalidRequest    Code = "invalid_request"
	AddressNotAllowed Code = "address_not_allowed"
	Network           Code = "network"
	Timeout           Code = "timeout"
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
	Robots            Code = "robots"
	Internal          Code = "internal"
)

// An Error is a failure to read a page. Its JSON is the API's.
type Error struct {
	Code    Code      `json:"code"`
	Message string    `json:"message"`
	Status  int       `json:"status,omitzero"`   // the page's HTTP status, 0 when it gave none
	RetryAt time.Time `json:"retry_at,omitzero"` // when the site asks to be asked again, zero when it does not say
	Err     error     `json:"-"`                 // the cause, nil when the message says it all
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// New returns a failure whose message is formatted as fmt.Errorf does, a %w among its
// verbs being its cause.
func New(code Code, format string, args ...any) *Error {
	err := fmt.Errorf(format, args...)
	return &Error{Code: code, Message: err.Error(), Err: errors.Unwrap(err)}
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
