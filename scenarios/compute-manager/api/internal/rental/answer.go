package rental

import (
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

// Answered turns what the engine returned into the answer a caller gets. A
// refusal keeps its words. A fault is logged and not shown.
func Answered(err error) error {
	var refusal *Refusal
	var bad *InvalidError
	var already *connect.Error
	var needed *PersonNeeded
	switch {
	case err == nil:
		return nil
	case errors.As(err, &already):
		return err
	case errors.As(err, &needed):
		return connect.NewError(connect.CodeUnauthenticated, err)
	case errors.As(err, &refusal):
		said := connect.NewError(connect.CodeFailedPrecondition, err)
		if detail, err := connect.NewErrorDetail(&rentalv1.RefusalDetail{Gate: refusal.Gate, Code: refusal.Code, Subject: refusal.Subject, Detail: refusal.Detail}); err == nil {
			said.AddDetail(detail)
		}
		return said
	case errors.Is(err, ErrReviewChanged):
		// Not a no. The same change can be reviewed again.
		return connect.NewError(connect.CodeAborted, err)
	case errors.As(err, &bad):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, ErrKeyReused):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, ErrForbidden):
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	slog.Error("a rental request failed", "error", err)
	return connect.NewError(connect.CodeUnavailable, errors.New("this could not be read or written down just now. Look at the operation before you try again"))
}
