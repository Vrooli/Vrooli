package kept

import (
	"errors"

	"connectrpc.com/connect"

	"data-backup-manager/internal/connecterrors"
)

// ToConnectError gives callers a code they can act on.
func ToConnectError(err error) error {
	var notKept ErrNotKept
	var inUse ErrInUse
	if errors.As(err, &notKept) || errors.As(err, &inUse) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connecterrors.ToConnectError[ErrInvalid, ErrNotFound](err)
}
