package library

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

const desktopUnsafeFolder = "Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again."

type failingPackages struct{ err error }

func (p failingPackages) Plan(context.Context, appinstall.Wish) (appinstall.Plan, error) {
	return appinstall.Plan{}, p.err
}

func desktopWish(id string) []*libraryv1.Wish {
	return []*libraryv1.Wish{setMode(id, libraryv1.Mode_MODE_WHEN_NEEDED)}
}

func TestPrivateFolderRefusalBecomesAnActionablePlanBlocker(t *testing.T) {
	w := newWorld(t)
	w.offer("nooch", "Vrooli", "", appinstall.UpdateNone, 40)
	secret := `C:\Users\alice\AppData\Local\Vrooli\apps\nooch`
	pathErr := &appdata.DesktopPathError{
		Stage: appdata.DesktopStageDirectory,
		Role:  appdata.DesktopRoleApp,
		Check: appdata.DesktopCheckPrivacy,
		Err:   errors.New("open " + secret + ": access denied"),
	}
	p := planner(w)
	p.Packages = failingPackages{err: fmt.Errorf("verify private access: %w", pathErr)}
	plan, err := p.Plan(t.Context(), desktopWish("nooch"))
	if err != nil {
		t.Fatalf("typed refusal escaped as an error: %v", err)
	}
	if len(plan.Blockers) != 1 || plan.Blockers[0] != desktopUnsafeFolder {
		t.Fatalf("blockers = %v, want the owner-approved refusal", plan.Blockers)
	}
	if len(plan.Steps) != 0 || len(plan.Lifts) != 0 {
		t.Fatalf("unsafe refusal created changes or fallbacks: steps=%v lifts=%v", plan.Steps, plan.Lifts)
	}
	said := strings.Join(append(append([]string{}, plan.Blockers...), plan.Warnings...), " ")
	if strings.Contains(said, "alice") || strings.Contains(said, "access denied") || strings.Contains(said, secret) {
		t.Fatalf("plan exposed the raw cause: %q", said)
	}
}

func TestOtherTypedAppFailuresBecomeSafeBlockers(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "detail error",
			err: &appinstall.DetailError{
				Sentence: appdata.Refusal("The app files could not be checked."),
				Detail:   errors.New("raw detail C:\\private\\token"),
			},
			want: "The app files could not be checked.",
		},
		{
			name: "appdata refusal",
			err:  fmt.Errorf("ownership: %w", appdata.Refusal("This app belongs to another installation.")),
			want: "This app belongs to another installation.",
		},
		{
			name: "busy",
			err:  appinstall.ErrBusy,
			want: "This app is being changed right now. Try again in a moment.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.offer("nooch", "Vrooli", "", appinstall.UpdateNone, 40)
			p := planner(w)
			p.Packages = failingPackages{err: tc.err}
			plan, err := p.Plan(t.Context(), desktopWish("nooch"))
			if err != nil {
				t.Fatalf("typed failure escaped as an error: %v", err)
			}
			if len(plan.Blockers) != 1 || plan.Blockers[0] != tc.want {
				t.Fatalf("blockers = %v, want %q", plan.Blockers, tc.want)
			}
			if len(plan.Steps) != 0 || len(plan.Lifts) != 0 {
				t.Fatalf("typed refusal created changes or fallbacks: steps=%v lifts=%v", plan.Steps, plan.Lifts)
			}
		})
	}
}

func TestUnknownAppFailureRemainsAnErrorWithoutRawDetails(t *testing.T) {
	w := newWorld(t)
	w.offer("nooch", "Vrooli", "", appinstall.UpdateNone, 40)
	cause := errors.New(`open C:\Users\alice\private.key: permission denied`)
	p := planner(w)
	p.Packages = failingPackages{err: fmt.Errorf("check app folders: %w", cause)}
	plan, err := p.Plan(t.Context(), desktopWish("nooch"))
	if err == nil {
		t.Fatalf("unknown failure became a plan: blockers=%v", plan.Blockers)
	}
	if len(plan.Blockers) != 0 {
		t.Fatalf("unknown failure was presented as a refusal: %v", plan.Blockers)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("unknown failure lost its cause: %v", err)
	}
	if strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "private.key") {
		t.Fatalf("unknown failure exposed raw details: %v", err)
	}
	if err.Error() != "Vrooli could not check this app change. Nothing was changed." {
		t.Fatalf("unknown failure text = %q", err.Error())
	}
}
