// Package buildadmission says why a program can't be built now, once for every
// builder that asks the computer for room first.
package buildadmission

import (
	"log/slog"

	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// RefusedError is a build that wasn't started. Its text is for a person; what
// was asked and answered goes to the log.
type RefusedError struct{ Verdict capacity.Verdict }

func (e *RefusedError) Error() string {
	// A build asks for memory and nothing else, so these two are about memory.
	switch kernel.Refusal(e.Verdict.Refusal) {
	case kernel.Pressured, kernel.Insufficient:
		return "This computer has too little free memory right now. Try again in a while."
	case kernel.Unsensed:
		return "Vrooli can't see how much memory is free on this computer, so it didn't start. Try again in a while."
	}
	return "This computer can't take on this work right now. Try again in a while."
}

// Refused logs the answer in full and returns the error for a person.
func Refused(log *slog.Logger, program string, verdict capacity.Verdict) error {
	log.Warn("build admission "+verdict.Kind, "program", program, "refusal", verdict.Refusal, "reason", verdict.Reason)
	return &RefusedError{Verdict: verdict}
}
