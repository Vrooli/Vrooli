package appinstall

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
)

const unsafeFolderSentence = "Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again."

func TestFailureSentenceRecognizesSharedTypedFailures(t *testing.T) {
	secret := `C:\Users\alice\AppData\Local\Vrooli\secret-token`
	pathErr := &appdata.DesktopPathError{
		Stage: appdata.DesktopStageDirectory,
		Role:  appdata.DesktopRoleApp,
		Check: appdata.DesktopCheckPrivacy,
		Err:   errors.New("open " + secret + ": access denied"),
	}
	detail := &DetailError{
		Sentence: "The package could not be read.",
		Detail:   errors.New("open " + secret),
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"private path", pathErr, unsafeFolderSentence},
		{"wrapped private path", fmt.Errorf("check app folders: %w", pathErr), unsafeFolderSentence},
		{"person detail", detail, "The package could not be read."},
		{"app refusal", fmt.Errorf("plan: %w", appdata.Refusal("This app belongs to another installation.")), "This app belongs to another installation."},
		{"busy", fmt.Errorf("apply: %w", ErrBusy), "This app is being changed right now. Try again in a moment."},
		{"plan changed", ErrPlanChanged, "Something changed since you were asked, so nothing was done. Look at the changes again."},
		{"blocked", ErrBlocked, "This cannot be done now."},
		{"needs person", ErrNeedsPerson, "A person has to say yes to this, in Vrooli."},
		{"removal changed", fmt.Errorf("remove: %w", appdata.ErrRemovalChanged), "The files changed during removal. The changed files were kept."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FailureSentence(tc.err)
			if !ok || got != tc.want {
				t.Fatalf("FailureSentence = %q, %v; want %q, true", got, ok, tc.want)
			}
			if strings.Contains(got, secret) || strings.Contains(got, "alice") {
				t.Fatalf("safe sentence leaked the raw cause: %q", got)
			}
		})
	}
}

func TestFailureSentenceLeavesUnknownErrorsOpaque(t *testing.T) {
	secret := errors.New(`open C:\Users\alice\private.key: permission denied`)
	if sentence, ok := FailureSentence(fmt.Errorf("diagnostic: %w", secret)); ok || sentence != "" {
		t.Fatalf("unknown error was classified as a refusal: %q, %v", sentence, ok)
	}
}
