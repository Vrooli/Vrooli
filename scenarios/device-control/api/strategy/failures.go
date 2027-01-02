package strategy

import "errors"

// Failure codes are stable, machine-readable reasons a device operation could
// not proceed. Callers map a code to a recovery action instead of parsing error
// prose, which keeps the recovery path typed across transports and UI layers.
const (
	FailureDeviceLocked       = "device-locked"
	FailureScreenOff          = "screen-off"
	FailureSurfaceUnavailable = "surface-unavailable"
	FailurePrecondition       = "precondition-failed"
	FailurePostcondition      = "postcondition-failed"
)

// Failure is a typed operational failure. Message remains the human-readable
// explanation; Code is the contract.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// FailureError carries a typed Failure through errors.Is/errors.As wrapping.
type FailureError struct {
	Failure Failure
}

func (e *FailureError) Error() string {
	if e == nil {
		return ""
	}
	if e.Failure.Message != "" {
		return e.Failure.Message
	}
	return e.Failure.Code
}

// NewFailureError builds a typed failure error with a human-readable message.
func NewFailureError(code, message string) *FailureError {
	return &FailureError{Failure: Failure{Code: code, Message: message}}
}

// FailureOf extracts the first typed failure from an error chain.
func FailureOf(err error) (Failure, bool) {
	var typed *FailureError
	if errors.As(err, &typed) && typed != nil {
		return typed.Failure, true
	}
	return Failure{}, false
}
