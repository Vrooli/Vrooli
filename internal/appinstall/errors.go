package appinstall

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"

	"github.com/vrooli/vrooli/internal/appdata"
)

// SilentError is a start that failed without the app taking a request at any
// moment. Only then is what the app left thrown away.
type SilentError struct{ Err error }

func (e *SilentError) Error() string { return e.Err.Error() }
func (e *SilentError) Unwrap() error { return e.Err }

// DetailError says for a person what went wrong, and keeps what the system said
// about it for somebody who looks closer.
type DetailError struct {
	Sentence appdata.Refusal
	Detail   error
}

func (e *DetailError) Error() string   { return e.Sentence.Error() }
func (e *DetailError) Unwrap() []error { return []error{e.Sentence, e.Detail} }

// roomToFinish is enough to end a change that a full disk cut off, and for the
// app to start after it. Nothing is copied for that.
const roomToFinish = 50 << 20

// whenFull says what a full disk means after something was changed already.
func whenFull(err error) error {
	if !errors.Is(err, syscall.ENOSPC) || errors.As(err, new(*DetailError)) {
		return err
	}
	return &DetailError{Detail: err, Sentence: appdata.Refusal(fmt.Sprintf(
		"The disk is full, so Vrooli could not finish. Make %s of room, then try again or start the app. Vrooli will resume the change.", Size(roomToFinish)))}
}

const (
	busySentence           = "This app is being changed right now. Try again in a moment."
	planChangedSentence    = "Something changed since you were asked, so nothing was done. Look at the changes again."
	blockedSentence        = "This cannot be done now."
	needsPersonSentence    = "A person has to say yes to this, in Vrooli."
	removalChangedSentence = "The files changed during removal. The changed files were kept."
)

// FailureSentence returns the owner-approved sentence for a supported typed
// app failure. It never derives text from an unknown error's message, so paths
// and secrets in an unwrapped cause stay hidden.
func FailureSentence(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	var pathErr *appdata.DesktopPathError
	if errors.As(err, &pathErr) {
		return pathErr.Error(), true
	}
	var detail *DetailError
	if errors.As(err, &detail) && detail.Sentence != "" {
		return detail.Sentence.Error(), true
	}
	var refusal appdata.Refusal
	if errors.As(err, &refusal) && refusal != "" {
		return refusal.Error(), true
	}
	switch {
	case errors.Is(err, ErrBusy):
		return busySentence, true
	case errors.Is(err, ErrPlanChanged):
		return planChangedSentence, true
	case errors.Is(err, ErrBlocked):
		return blockedSentence, true
	case errors.Is(err, ErrNeedsPerson):
		return needsPersonSentence, true
	case errors.Is(err, appdata.ErrRemovalChanged):
		return removalChangedSentence, true
	}
	return "", false
}

var (
	// ErrPlanChanged means that something moved between Plan and Apply.
	ErrPlanChanged = errors.New("something changed since you were asked, so nothing was done")
	// ErrBlocked wraps the sentence in Plan.Blocked.
	ErrBlocked = errors.New("this cannot be done")
	// ErrNeedsPerson refuses a caller that says it is an agent.
	ErrNeedsPerson = errors.New("a person has to say yes to this")
	// ErrBusy means that another change to the same app is under way.
	ErrBusy = appdata.ErrBusy
)

// Windows can refuse replacement even for the owner while another program
// holds a reader (sometimes even with FILE_SHARE_DELETE). Do not force-close it,
// delete the old file or retry in a loop. Keep the original error available.
func retryWhenClosed(err error) error {
	if runtime.GOOS != "windows" || errors.As(err, new(*DetailError)) {
		return err
	}
	const sharingViolation = syscall.Errno(32)
	const lockViolation = syscall.Errno(33)
	if errors.Is(err, sharingViolation) || errors.Is(err, lockViolation) {
		return &DetailError{Detail: err, Sentence: "Another program is using an app file. Close the program and try again."}
	}
	// Directory swaps and renames can also return ERROR_ACCESS_DENIED.
	// Do not mistake unrelated permission failures for a sharing conflict.
	var moved *os.LinkError
	if errors.As(err, &moved) && moved.Op == "rename" && errors.Is(moved.Err, windowsAccessDenied) {
		return switchDenied(err)
	}
	return err
}

const windowsAccessDenied = syscall.Errno(5)

func switchDenied(err error) error {
	return &DetailError{Detail: err, Sentence: "Windows denied the switch. Check write access, close programs using this app’s files and try again."}
}

// MOVEFILE_REPLACE_EXISTING may return access denied for an open handle
// or a real permission failure. Keep both possibilities explicit.
func pointerFailure(err error) error {
	if runtime.GOOS == "windows" && errors.Is(err, windowsAccessDenied) {
		return switchDenied(err)
	}
	return retryWhenClosed(err)
}
