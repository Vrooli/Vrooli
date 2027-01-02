package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
)

type failingApplyPackages struct {
	appinstall.Operator
	err error
}

func (p failingApplyPackages) Apply(context.Context, appinstall.Wish, string, func(appinstall.Progress)) (appinstall.Outcome, error) {
	return appinstall.Outcome{}, p.err
}

func TestPackageApplyFailuresNeverExposeRawDetails(t *testing.T) {
	secret := `C:\Users\alice\private.key`
	detail := &appinstall.DetailError{
		Sentence: "The app files could not be checked.",
		Detail:   errors.New("open " + secret),
	}
	unknown := errors.New("open " + secret)
	for _, tc := range []struct {
		name string
		err  error
		want string
		code string
	}{
		{"person detail", detail, "The app files could not be checked.", "app_failure_refused"},
		{"busy", appinstall.ErrBusy, "This app is being changed right now. Try again in a moment.", "app_failure_busy"},
		{"unknown", unknown, "Vrooli could not check this app change. Nothing was changed.", "app_failure_unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			before := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(before) })
			previous := doors.Packages
			doors.Packages = func() appinstall.Operator { return failingApplyPackages{err: tc.err} }
			t.Cleanup(func() { doors.Packages = previous })
			err := (ControlPlane{}).ChangePackage(context.Background(), appinstall.Wish{Action: appinstall.ActionAdd, App: "nooch"}, "digest")
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "private.key") || strings.Contains(err.Error(), secret) {
				t.Fatalf("error exposed raw details: %v", err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("error lost its original cause: %v", err)
			}
			if out := log.String(); !strings.Contains(out, "code="+tc.code) {
				t.Fatalf("log = %q, want code %q", out, tc.code)
			} else {
				for _, private := range []string{"alice", "private.key", "nooch", "C:\\Users"} {
					if strings.Contains(out, private) {
						t.Fatalf("log leaked %q: %q", private, out)
					}
				}
			}
		})
	}
}
