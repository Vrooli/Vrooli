package appinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
)

func TestFailureCodeOfIsStrictBoundedSet(t *testing.T) {
	allowed := map[FailureCode]bool{
		FailureNone: true, FailureBusy: true, FailurePlanChanged: true, FailureBlocked: true, FailureNeedsPerson: true,
		FailureRefused: true, FailurePermission: true, FailureMissing: true, FailureDesktopPath: true,
		FailureTimeout: true, FailureCanceled: true, FailureReturned: true, FailureUnknown: true,
	}
	secret := `C:\Users\alice\private.key`
	for _, tc := range []struct {
		name string
		err  error
		want FailureCode
	}{
		{"nil", nil, FailureNone},
		{"busy", fmt.Errorf("apply: %w", ErrBusy), FailureBusy},
		{"appdata busy", fmt.Errorf("apply: %w", appdata.ErrBusy), FailureBusy},
		{"plan changed", fmt.Errorf("apply: %w", ErrPlanChanged), FailurePlanChanged},
		{"blocked", ErrBlocked, FailureBlocked},
		{"needs person", ErrNeedsPerson, FailureNeedsPerson},
		{"typed detail", &DetailError{Sentence: "The app files could not be checked.", Detail: errors.New("open " + secret)}, FailureRefused},
		{"permission", fmt.Errorf("open %s: %w", secret, fs.ErrPermission), FailurePermission},
		{"missing", fmt.Errorf("open %s: %w", secret, fs.ErrNotExist), FailureMissing},
		{"desktop path", &appdata.DesktopPathError{Stage: appdata.DesktopStagePaths, Role: appdata.DesktopRoleHome, Check: appdata.DesktopCheckMissing, Err: fs.ErrNotExist}, FailureDesktopPath},
		{"timeout", context.DeadlineExceeded, FailureTimeout},
		{"canceled", context.Canceled, FailureCanceled},
		{"unknown", errors.New("open " + secret + ": access denied"), FailureUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := FailureCodeOf(tc.err)
			if got != tc.want {
				t.Fatalf("code = %q, want %q", got, tc.want)
			}
			if !allowed[got] {
				t.Fatalf("code %q escaped the closed set", got)
			}
		})
	}
	if allowed[FailureCode("app_failure_user_value")] {
		t.Fatalf("an arbitrary code was accepted")
	}
}
