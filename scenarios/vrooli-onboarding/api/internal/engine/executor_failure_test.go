package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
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
	pathErr := &appdata.DesktopPathError{
		Stage: appdata.DesktopStageDirectory,
		Role:  appdata.DesktopRoleApp,
		Check: appdata.DesktopCheckPrivacy,
		Err:   errors.New("open " + secret + ": access denied"),
	}
	detail := &appinstall.DetailError{
		Sentence: appdata.Refusal("The app files could not be checked."),
		Detail:   errors.New("open " + secret),
	}
	unknown := errors.New("open " + secret)
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"private path", pathErr, "Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again."},
		{"person detail", detail, "The app files could not be checked."},
		{"unknown", unknown, "Vrooli could not check this app change. Nothing was changed."},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
		})
	}
}
