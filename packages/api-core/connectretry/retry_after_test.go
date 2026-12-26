package connectretry

import (
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
)

func TestRetryAfterReadsNonNegativeConnectHeader(t *testing.T) {
	withHeader := func(value string) error {
		err := connect.NewError(connect.CodeUnavailable, errors.New("busy"))
		if value != "" {
			err.Meta().Set("Retry-After", value)
		}
		return err
	}
	for _, test := range []struct {
		name string
		err  error
		want time.Duration
	}{
		{name: "seconds", err: withHeader("7"), want: 7 * time.Second},
		{name: "missing", err: withHeader(""), want: 0},
		{name: "malformed", err: withHeader("soon"), want: 0},
		{name: "negative", err: withHeader("-3"), want: 0},
		{name: "duration overflow", err: withHeader("999999999999999999"), want: time.Duration(1<<63 - 1)},
		{name: "non-connect", err: errors.New("busy"), want: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := RetryAfter(test.err); got != test.want {
				t.Fatalf("RetryAfter() = %v, want %v", got, test.want)
			}
		})
	}
}
