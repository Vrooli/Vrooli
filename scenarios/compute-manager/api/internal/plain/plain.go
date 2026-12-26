// Package plain keeps a program's own words off a person's page. An error
// written for a person says so by its type. Any other may name files, queries
// or addresses, so its text goes to the log and a sentence takes its place.
package plain

import (
	"errors"
	"fmt"
	"log/slog"

	"connectrpc.com/connect"
)

// Fault stands in where nothing better is known. It also reads well after a
// colon.
const Fault = "something went wrong, and this computer's log says what"

// Error is written for a person. Its cause, if any, is for the log.
type Error struct {
	Says  string
	Cause error
}

func (e *Error) Error() string { return e.Says }
func (e *Error) Unwrap() error { return e.Cause }

// Plain marks the text as fit for a page. Other packages mark theirs with the
// same method.
func (e *Error) Plain() string { return e.Says }

// New is a sentence for a person.
func New(says string) error { return &Error{Says: says} }

// Errorf is New with figures and names in it. What it wraps with %w becomes a
// part of the text, so that has to be plain too.
func Errorf(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	return &Error{Says: err.Error(), Cause: errors.Unwrap(err)}
}

// Of says an error in words for a person. Otherwise is said about one that was
// not written for them.
func Of(err error, otherwise string) string {
	says := otherwise
	var written interface {
		error
		Plain() string
	}
	if errors.As(err, &written) {
		says = written.Plain()
	}
	if says != err.Error() || errors.Unwrap(err) != nil {
		slog.Warn("kept the cause of a failure off the page", "says", says, "error", err, "cause", errors.Unwrap(err))
	}
	return says
}

// Failed is the answer to a call that did not work for a reason the caller can
// do nothing about.
func Failed(err error) error { return connect.NewError(connect.CodeInternal, New(Of(err, Fault))) }
