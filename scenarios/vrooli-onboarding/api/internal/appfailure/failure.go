// Package appfailure is the single authority for turning app installer and
// app data failures into text that is safe to show a person. A typed refusal
// keeps its owner-written sentence; an unknown error stays an error and its
// raw cause, paths and credentials are never shown.
package appfailure

import (
	"errors"

	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/appinstall"
)

const (
	busySentence           = "This app is being changed right now. Try again in a moment."
	planChangedSentence    = "Something changed since you were asked, so nothing was done. Look at the changes again."
	blockedSentence        = "This cannot be done now."
	needsPersonSentence    = "A person has to say yes to this, in Vrooli."
	removalChangedSentence = "The files changed during removal. The changed files were kept."
	unknownSentence        = "Vrooli could not check this app change. Nothing was changed."
)

// Sentence returns the owner-approved sentence of a supported typed app
// failure. It never derives text from an unknown error's message.
func Sentence(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	var pathErr *appdata.DesktopPathError
	if errors.As(err, &pathErr) {
		return pathErr.Error(), true
	}
	var detail *appinstall.DetailError
	if errors.As(err, &detail) && detail.Sentence != "" {
		return detail.Sentence.Error(), true
	}
	var refusal appdata.Refusal
	if errors.As(err, &refusal) && refusal != "" {
		return refusal.Error(), true
	}
	switch {
	case errors.Is(err, appinstall.ErrBusy):
		return busySentence, true
	case errors.Is(err, appinstall.ErrPlanChanged):
		return planChangedSentence, true
	case errors.Is(err, appinstall.ErrBlocked):
		return blockedSentence, true
	case errors.Is(err, appinstall.ErrNeedsPerson):
		return needsPersonSentence, true
	case errors.Is(err, appdata.ErrRemovalChanged):
		return removalChangedSentence, true
	}
	return "", false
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
