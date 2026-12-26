// Package connectretry owns interpretation of Connect Retry-After metadata.
package connectretry

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
)

// RetryAfter returns a Connect error's non-negative Retry-After seconds.
// It returns zero when the error has no Connect envelope or the header is
// missing, malformed, or negative; callers own their default and maximum.
func RetryAfter(err error) time.Duration {
	var failure *connect.Error
	if !errors.As(err, &failure) {
		return 0
	}
	seconds, parseErr := strconv.Atoi(strings.TrimSpace(failure.Meta().Get("Retry-After")))
	if parseErr != nil || seconds < 0 {
		return 0
	}
	if int64(seconds) > (1<<63-1)/int64(time.Second) {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration(seconds) * time.Second
}
