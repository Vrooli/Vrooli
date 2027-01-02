// Package appfailure is the single authority for turning app installer and
// app data failures into text that is safe to show a person. A typed refusal
// keeps its owner-written sentence; an unknown error stays an error and its
// raw cause, paths and credentials are never shown.
package appfailure

import (
	"github.com/vrooli/vrooli/internal/appinstall"
)

const unknownSentence = "Vrooli could not check this app change. Nothing was changed."

// Sentence returns the owner-approved sentence of a supported typed app
// failure. It never derives text from an unknown error's message.
func Sentence(err error) (string, bool) {
	return appinstall.FailureSentence(err)
}

// Error carries a person-safe sentence while keeping the original cause for
// internal classification and logs.
type Error struct {
	sentence string
	cause    error
}

func (e *Error) Error() string { return e.sentence }
func (e *Error) Unwrap() error { return e.cause }

// Fail returns a person-safe error for a typed app failure, or an opaque safe
// error for anything else. The cause is retained for errors.Is and errors.As.
func Fail(err error) error {
	if err == nil {
		return nil
	}
	if sentence, ok := Sentence(err); ok {
		return &Error{sentence: sentence, cause: err}
	}
	return &Error{sentence: unknownSentence, cause: err}
}

// Text returns an error with a sentence already written for a person.
func Text(sentence string) error {
	return &Error{sentence: sentence}
}
