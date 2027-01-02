package main

import (
	"bytes"
	"strings"
	"testing"
)

// Exercise the embedded manifest and handler together. An undeclared flag
// panics on FlagProvided even when the caller did not pass it.
func TestGoCacheCommandSchema(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"enforce", "--time-budget", "1s"}, "enforce uses the default cache"},
		{[]string{"reclaim", "--time-budget", "invalid"}, "--time-budget must be a positive duration"},
		{[]string{"plan", "--target-bytes", "invalid"}, "--target-bytes requires a non-negative byte count"},
		{[]string{"status", "--target-bytes", "0"}, "--target-bytes applies to plan and reclaim"},
	} {
		var out, diagnostics bytes.Buffer
		code := run(append([]string{"host", "go-cache"}, tc.args...), &out, &diagnostics)
		if code == 0 || !strings.Contains(diagnostics.String(), tc.want) {
			t.Errorf("%v: code %d, stdout %q, stderr %q, want usage error containing %q", tc.args, code, out.String(), diagnostics.String(), tc.want)
		}
	}
}
