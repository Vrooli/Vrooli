package connecterrors

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
)

func TestToConnectError(t *testing.T) {
	if got := ToConnectError(nil, func(error) connect.Code { return connect.CodeInternal }); got != nil {
		t.Fatalf("nil error = %v, want nil", got)
	}

	original := connect.NewError(connect.CodePermissionDenied, errors.New("denied"))
	if got := ToConnectError(original, func(error) connect.Code { return connect.CodeInternal }); got != original {
		t.Fatalf("existing Connect error = %v, want original error", got)
	}

	domainErr := errors.New("domain failure")
	got := ToConnectError(domainErr, func(err error) connect.Code {
		if err != domainErr {
			t.Fatalf("mapper error = %v, want domain error", err)
		}
		return connect.CodeUnavailable
	})
	if connect.CodeOf(got) != connect.CodeUnavailable {
		t.Fatalf("mapped code = %v, want Unavailable", connect.CodeOf(got))
	}
}
