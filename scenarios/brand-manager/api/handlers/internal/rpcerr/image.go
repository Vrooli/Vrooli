package rpcerr

import (
	"errors"
	"log"

	"connectrpc.com/connect"

	"brand-manager/internal/generation"
)

// Image is shared by candidate refinement and direct image operations.
// The upstream detail and hint may contain a complete provider response.
func Image(logger *log.Logger, operation string, err error) error {
	mapped := func(code connect.Code) error {
		return connect.NewError(code, errors.New(generation.ImageFailureMessage(err)))
	}
	if errors.Is(err, generation.ErrImageRateLimited) || errors.Is(err, generation.ErrDrawingBudget) {
		return mapped(connect.CodeResourceExhausted)
	}
	if _, ok := errors.AsType[generation.ErrImageBackendUnavailable](err); ok {
		return mapped(connect.CodeUnavailable)
	}
	if _, ok := errors.AsType[generation.ErrImageBackendNotReady](err); ok {
		return mapped(connect.CodeFailedPrecondition)
	}
	if _, ok := errors.AsType[generation.ErrImageJobFailed](err); ok {
		if logger == nil {
			logger = log.Default()
		}
		logger.Printf("%s: %v", operation, err)
		return mapped(connect.CodeInternal)
	}
	return Failure(logger, operation, err)
}
