package restores

import (
	"errors"

	"data-backup-manager/internal/connecterrors"

	"connectrpc.com/connect"
)

// ToConnectError translates restore sentinels into Connect's typed error model.
func ToConnectError(err error) error {
	var tooBig ErrTooBigToTest
	if errors.As(err, &tooBig) {
		return connect.NewError(connect.CodeFailedPrecondition, tooBig)
	}
	return connecterrors.ToConnectError[ErrInvalidRestore, ErrRestoreNotFound](err)
}
