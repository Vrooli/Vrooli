package generation

import (
	"context"
	"errors"
)

var (
	ErrDrawingBudget    = errors.New("paid drawing would exceed the monthly limit. Check Making logos in Settings")
	ErrImageRateLimited = errors.New("Image Tools is rate limited. Wait before trying again.")
)

// ImageFailureMessage is shared by partial exploration results and direct
// operation failures. Provider messages can include submitted prompts, paths
// or command output. Never interpolate them into a public warning.
func ImageFailureMessage(err error) string {
	switch {
	case errors.Is(err, ErrDrawingBudget):
		return "This drawing would exceed the monthly limit. Check Making logos in Settings."
	case errors.Is(err, ErrImageRateLimited):
		return ErrImageRateLimited.Error()
	case errors.Is(err, context.Canceled):
		return "Drawing interrupted. Check Ideas before starting another round."
	case errors.Is(err, context.DeadlineExceeded):
		return "Drawing timed out. Check Image Tools before starting another round."
	}
	if _, ok := errors.AsType[ErrImageBackendUnavailable](err); ok {
		return "Image Tools is unavailable. Check its connection and running status."
	}
	if _, ok := errors.AsType[ErrImageBackendNotReady](err); ok {
		return "Image Tools cannot run this operation yet. Check model readiness and provider settings."
	}
	return "Image Tools could not return the artwork. Check the job in Image Tools before starting another."
}
