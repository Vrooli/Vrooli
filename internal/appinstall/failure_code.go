package appinstall

import (
	"context"
	"errors"
	"io/fs"

	"github.com/vrooli/vrooli/internal/appdata"
)

// FailureCode is a bounded, stable diagnostic for an app change that did not finish.
// Logs keep only this code, never the raw cause, a path, an app id or anything
// a person kept in the app.
type FailureCode string

const (
	FailureNone        FailureCode = "app_failure_none"
	FailureBusy        FailureCode = "app_failure_busy"
	FailurePlanChanged FailureCode = "app_failure_plan_changed"
	FailureBlocked     FailureCode = "app_failure_blocked"
	FailureNeedsPerson FailureCode = "app_failure_needs_person"
	FailureRefused     FailureCode = "app_failure_refused"
	FailurePermission  FailureCode = "app_failure_permission"
	FailureMissing     FailureCode = "app_failure_missing"
	FailureDesktopPath FailureCode = "app_failure_desktop_path"
	FailureTimeout     FailureCode = "app_failure_timeout"
	FailureCanceled    FailureCode = "app_failure_canceled"
	FailureReturned    FailureCode = "app_failure_returned"
	FailureUnknown     FailureCode = "app_failure_unknown"
)

// FailureCodeOf maps an app change failure through the shared typed app failure
// classification. Anything unrecognized stays opaque.
func FailureCodeOf(err error) FailureCode {
	if err == nil {
		return FailureNone
	}
	switch {
	case errors.Is(err, ErrBusy) || errors.Is(err, appdata.ErrBusy):
		return FailureBusy
	case errors.Is(err, ErrPlanChanged):
		return FailurePlanChanged
	case errors.Is(err, ErrBlocked):
		return FailureBlocked
	case errors.Is(err, ErrNeedsPerson):
		return FailureNeedsPerson
	case errors.Is(err, context.DeadlineExceeded):
		return FailureTimeout
	case errors.Is(err, context.Canceled):
		return FailureCanceled
	}
	if errors.As(err, new(*appdata.DesktopPathError)) {
		return FailureDesktopPath
	}
	switch {
	case errors.Is(err, fs.ErrPermission):
		return FailurePermission
	case errors.Is(err, fs.ErrNotExist):
		return FailureMissing
	}
	if _, ok := FailureSentence(err); ok {
		return FailureRefused
	}
	return FailureUnknown
}
