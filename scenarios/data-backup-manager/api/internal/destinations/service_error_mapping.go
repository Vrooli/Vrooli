package destinations

import (
	"errors"

	"data-backup-manager/internal/connecterrors"
	"data-backup-manager/internal/failures"

	"connectrpc.com/connect"
)

// ToConnectError translates destination sentinels into Connect's typed error model.
func ToConnectError(err error) error {
	// Neither is a fault of the service: one was not looked at yet, the other
	// is a finding about the repository.
	if unknown, ok := errors.AsType[ErrUsageUnknown](err); ok {
		return connect.NewError(connect.CodeFailedPrecondition, unknown)
	}
	if unreadable, ok := errors.AsType[failures.StoreUnreadable](err); ok {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New(unreadable.Finding))
	}
	return connecterrors.ToConnectError[ErrInvalidDestination, ErrDestinationNotFound](err)
}
