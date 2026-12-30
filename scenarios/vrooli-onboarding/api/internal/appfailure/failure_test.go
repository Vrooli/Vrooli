package appfailure

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/appinstall"
)

const unsafeFolder = "Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again."

func TestTypedAppFailuresKeepOnlyTheSafeSentence(t *testing.T) {
	secret := `C:\Users\alice\AppData\Local\Vrooli\secret-token`
	pathErr := &appdata.DesktopPathError{
		Stage: appdata.DesktopStageDirectory,
		Role:  appdata.DesktopRoleApp,
		Check: appdata.DesktopCheckPrivacy,
		Err:   errors.New("open " + secret + ": access denied"),
	}
	detail := &appinstall.DetailError{
		Sentence: appdata.Refusal("The package could not be read."),
		Detail:   errors.New("open " + secret),
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"private path", pathErr, unsafeFolder},
		{"wrapped private path", fmt.Errorf("check app folders: %w", pathErr), unsafeFolder},
		{"person detail", detail, "The package could not be read."},
		{"app refusal", fmt.Errorf("plan: %w", appdata.Refusal("This app belongs to another installation.")), "This app belongs to another installation."},
		{"busy", fmt.Errorf("apply: %w", appinstall.ErrBusy), busySentence},
		{"plan changed", appinstall.ErrPlanChanged, planChangedSentence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Sentence(tc.err)
			if !ok || got != tc.want {
				t.Fatalf("Sentence = %q, %v; want %q, true", got, ok, tc.want)
			}
			if strings.Contains(got, secret) || strings.Contains(got, "alice") {
				t.Fatalf("safe sentence leaked the raw cause: %q", got)
			}
			safe := Fail(tc.err)
			if safe.Error() != tc.want {
				t.Fatalf("Fail = %q; want %q", safe, tc.want)
			}
			if !errors.Is(safe, tc.err) && !errors.As(safe, new(*appdata.DesktopPathError)) && !errors.As(safe, new(*appinstall.DetailError)) {
				t.Fatalf("Fail dropped the original cause for %s", tc.name)
			}
		})
	}
}

func TestUnknownAppFailuresStayErrorsWithoutExposingTheirCause(t *testing.T) {
	secret := errors.New(`open C:\Users\alice\private.key: permission denied`)
	if sentence, ok := Sentence(fmt.Errorf("diagnostic: %w", secret)); ok || sentence != "" {
		t.Fatalf("unknown error was classified as a refusal: %q, %v", sentence, ok)
	}
	safe := Fail(secret)
	if safe == nil || strings.Contains(safe.Error(), "alice") || strings.Contains(safe.Error(), "private.key") || safe.Error() != unknownSentence {
		t.Fatalf("unknown error exposed its cause: %v", safe)
	}
	if !errors.Is(safe, secret) {
		t.Fatalf("unknown error lost its cause: %v", safe)
	}
}
