// Package audioerrors translates audio-tools failures into Connect errors.
package audioerrors

import (
	"errors"

	"connectrpc.com/connect"

	"swarm-manager/integrations/audiotools"
)

// Map converts normalized audio-tools errors to stable Connect status codes.
func Map(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, audiotools.ErrTimeout):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	case errors.Is(err, audiotools.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, audiotools.ErrFailedPrecondition):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, audiotools.ErrInsufficientCredits):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, audiotools.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	return connect.NewError(connect.CodeInternal, err)
}
