package workspace

import (
	"errors"

	"connectrpc.com/connect"
)

func ToConnectError(err error) error {
	var invalid ErrInvalidProfile
	var invalidAvailability ErrInvalidAvailability
	var invalidPreferences ErrInvalidPreferences
	if errors.As(err, &invalid) || errors.As(err, &invalidAvailability) || errors.As(err, &invalidPreferences) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if errors.As(err, new(ErrRevisionConflict)) || errors.As(err, new(ErrPreferencesRevisionConflict)) {
		return connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}
