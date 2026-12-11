package audioerrors

import (
	"errors"
	"testing"

	"connectrpc.com/connect"

	"swarm-manager/integrations/audiotools"
)

func TestMap(t *testing.T) {
	if Map(nil) != nil {
		t.Fatal("Map(nil) should be nil")
	}
	cases := []struct {
		name string
		in   error
		want connect.Code
	}{
		{"timeout", audiotools.ErrTimeout, connect.CodeDeadlineExceeded},
		{"unavailable", audiotools.ErrUnavailable, connect.CodeUnavailable},
		{"failed precondition", audiotools.ErrFailedPrecondition, connect.CodeFailedPrecondition},
		{"insufficient credits", audiotools.ErrInsufficientCredits, connect.CodeResourceExhausted},
		{"invalid argument", audiotools.ErrInvalidArgument, connect.CodeInvalidArgument},
		{"unknown", errors.New("boom"), connect.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := connect.CodeOf(Map(tc.in)); got != tc.want {
				t.Fatalf("Map(%v) code = %v, want %v", tc.in, got, tc.want)
			}
		})
	}

	wrapped := connect.NewError(connect.CodeAlreadyExists, errors.New("duplicate"))
	if got := Map(wrapped); got != wrapped {
		t.Fatalf("pre-wrapped Connect error was not returned unchanged: %v", got)
	}
}
