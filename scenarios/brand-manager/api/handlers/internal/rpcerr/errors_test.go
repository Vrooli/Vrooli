package rpcerr_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"

	"brand-manager/handlers/internal/rpcerr"
	"brand-manager/internal/generation"
	"connectrpc.com/connect"
)

func TestClientGetsRecoveryWithoutBackendDetails(t *testing.T) {
	const details = "disk /private/workspace/library.db"
	for _, tc := range []struct {
		name  string
		cause error
		code  connect.Code
		help  string
	}{
		{"cancelled", context.Canceled, connect.CodeCanceled, "canceled"},
		{"timeout", context.DeadlineExceeded, connect.CodeDeadlineExceeded, "deadline"},
		{"storage", errors.New(details), connect.CodeInternal, "logs"},
		{"connection", generation.ErrImageBackendUnavailable{Detail: details}, connect.CodeUnavailable, "connection"},
		{"model", generation.ErrImageBackendNotReady{Hint: details}, connect.CodeFailedPrecondition, "model"},
		{"job", generation.ErrImageJobFailed{Detail: details}, connect.CodeInternal, "job"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			err := rpcerr.Image(log.New(&logs, "", 0), "GenerateBrandImage", fmt.Errorf("upstream %s: %w", details, tc.cause))
			if connect.CodeOf(err) != tc.code || !strings.Contains(err.Error(), tc.help) || strings.Contains(err.Error(), details) {
				t.Fatalf("unexpected public response %v", err)
			}
			if tc.code == connect.CodeInternal && !strings.Contains(logs.String(), details) {
				t.Fatal("lost the internal cause")
			}
		})
	}
}
