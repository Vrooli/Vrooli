// Package rpcerr maps infrastructure failures at the Connect boundary.
// Each handler translates its own domain errors before falling back here.
package rpcerr

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
)

// Failure preserves cancellation semantics and keeps storage paths, queries,
// remote bodies and command output out of the response.
func Failure(logger *log.Logger, operation string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	}
	if logger == nil {
		logger = log.Default()
	}
	logger.Printf("%s: %v", operation, err)
	return connect.NewError(connect.CodeInternal, errors.New("Brand Manager could not complete "+operation+". Check the service logs before retrying."))
}
