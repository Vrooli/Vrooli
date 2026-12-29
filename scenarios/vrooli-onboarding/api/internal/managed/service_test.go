package managed

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakeDriver struct {
	inspection          Inspection
	sources             []Source
	reviews             []Request
	confirms            []ConfirmRequest
	rollbacks           []RollbackConfirm
	plan                Plan
	outcome             Outcome
	rollback            RollbackPlan
	version             Version
	err                 error
	removalPlan         RemovalPlan
	removalOutcome      RemovalOutcome
	removalVerification RemovalVerification
	removalConfirms     []RemovalConfirm
}

func (f *fakeDriver) Sources() []Source { return f.sources }
func (f *fakeDriver) Inspect(context.Context) (Inspection, error) {
	return f.inspection, f.err
}
func (f *fakeDriver) Review(_ context.Context, request Request) (Plan, error) {
	f.reviews = append(f.reviews, request)
	return f.plan, f.err
}
func (f *fakeDriver) Confirm(_ context.Context, request ConfirmRequest) (Outcome, error) {
	f.confirms = append(f.confirms, request)
	return f.outcome, f.err
}
func (f *fakeDriver) ReviewRollback(context.Context) (RollbackPlan, error) {
	return f.rollback, f.err
}
func (f *fakeDriver) ConfirmRollback(_ context.Context, request RollbackConfirm) (Version, error) {
	f.rollbacks = append(f.rollbacks, request)
	return f.version, f.err
}
func (f *fakeDriver) ReviewRemoval(context.Context) (RemovalPlan, error) {
	return f.removalPlan, f.err
}
func (f *fakeDriver) ConfirmRemoval(_ context.Context, request RemovalConfirm) (RemovalOutcome, error) {
	f.removalConfirms = append(f.removalConfirms, request)
	return f.removalOutcome, f.err
}
func (f *fakeDriver) VerifyRemoval(context.Context, string) (RemovalVerification, error) {
	return f.removalVerification, f.err
}

func actionFor(t *testing.T, status Status, id string) Action {
	t.Helper()
	for _, action := range status.Actions {
		if action.ID == id {
			return action
		}
	}
	t.Fatalf("action %q missing from %+v", id, status.Actions)
	return Action{}
}

func TestStatusExplainsEveryPhaseAndUnavailableChoice(t *testing.T) {
	previous := &Version{Version: "v1.0.0", ManifestSHA256: "a"}
	for name, test := range map[string]struct {
		inspection Inspection
		state      string
		available  map[string]bool
		detail     string
	}{
		"fresh": {Inspection{Supported: true}, StateNone, map[string]bool{ActionInstall: true}, "optional"},
		"installed with predecessor": {
			Inspection{Supported: true, Managed: true, Verified: true, Current: &Version{Version: "v1.0.1"}, Previous: previous, RemovalAvailable: true},
			StateInstalled, map[string]bool{ActionUpdate: true, ActionRollback: true, ActionRemove: true}, "verified",
		},
		"installed with damaged predecessor": {
			Inspection{Supported: true, Managed: true, Verified: true, PreviousProblem: "The earlier release is not intact."},
			StateInstalled, map[string]bool{ActionUpdate: true}, "verified",
		},
		"damaged": {
			Inspection{Supported: true, Managed: true, Current: &Version{Version: "v1.0.1"}, Previous: previous},
			StateDamaged, map[string]bool{ActionRepair: true, ActionRollback: true}, "missing or damaged",
		},
		"external": {
			Inspection{Supported: true, External: true, ExternalReason: "This account already has a source installation."},
			StateExternal, map[string]bool{}, "source installation",
		},
		"unsupported": {
			Inspection{Supported: false, Platform: Platform{OS: "linux", Arch: "amd64"}},
			StateUnsupported, map[string]bool{}, "Windows x64",
		},
	} {
		t.Run(name, func(t *testing.T) {
			service := &Service{Driver: &fakeDriver{inspection: test.inspection, sources: []Source{{ID: "signed"}}}}
			status, err := service.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if status.State != test.state || len(status.Actions) != 5 {
				t.Fatalf("status = %+v", status)
			}
			for _, id := range []string{ActionInstall, ActionUpdate, ActionRepair, ActionRollback, ActionRemove} {
				action := actionFor(t, status, id)
				if action.Available != test.available[id] {
					t.Errorf("%s available = %v, want %v (%s)", id, action.Available, test.available[id], action.Reason)
				}
				if action.Reason == "" {
					t.Errorf("%s has no explanation", id)
				}
			}
			if !strings.Contains(status.Detail, test.detail) {
				t.Errorf("detail = %q, want %q", status.Detail, test.detail)
			}
		})
	}
}

func TestReviewResolvesAFixedReleaseAndConfiguredSourceOnly(t *testing.T) {
	driver := &fakeDriver{sources: []Source{{ID: "signed"}, {ID: "media"}}, plan: Plan{Version: "v1.2.3", ReviewSHA256: "abc"}}
	service := &Service{Driver: driver}
	plan, err := service.Review(t.Context(), Request{Version: "v1.2.3"})
	if err != nil || plan.Version != "v1.2.3" || len(driver.reviews) != 1 || driver.reviews[0].SourceID != "signed" {
		t.Fatalf("review = %+v, calls %+v, %v", plan, driver.reviews, err)
	}
	if _, err := service.Review(t.Context(), Request{Version: "v1.2.3", SourceID: "media"}); err != nil || driver.reviews[1].SourceID != "media" {
		t.Fatal(err)
	}
	for name, request := range map[string]Request{
		"floating": {Version: "latest"},
		"partial":  {Version: "v1.2"},
		"path":     {Version: "v1.2.3", SourceID: `C:\Users\person\release`},
		"unknown":  {Version: "v1.2.3", SourceID: "other"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.Review(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	if len(driver.reviews) != 2 {
		t.Fatalf("invalid requests reached the driver: %+v", driver.reviews)
	}
}

func TestConfirmNeedsCurrentAccountAuthorityAndExactReview(t *testing.T) {
	digest := strings.Repeat("a", 64)
	driver := &fakeDriver{sources: []Source{{ID: "signed"}}, outcome: Outcome{
		Plan: &Plan{Version: "v1.2.3"}, Installed: &Version{Version: "v1.2.3", ManifestSHA256: digest},
	}}
	refusedByPerson := errors.New("a person has to say yes")
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return refusedByPerson }}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Version: "v1.2.3", Repair: true}, ReviewSHA256: digest}); !errors.Is(err, refusedByPerson) {
		t.Fatalf("authority refusal = %v", err)
	}
	if len(driver.confirms) != 0 {
		t.Fatal("unconfirmed request reached the installer")
	}
	var authorized bool
	service.Authorize = func(context.Context) error { authorized = true; return nil }
	for name, request := range map[string]ConfirmRequest{
		"no review":  {Request: Request{Version: "v1.2.3"}},
		"short":      {Request: Request{Version: "v1.2.3"}, ReviewSHA256: "abc"},
		"uppercase":  {Request: Request{Version: "v1.2.3"}, ReviewSHA256: strings.Repeat("A", 64)},
		"not hex":    {Request: Request{Version: "v1.2.3"}, ReviewSHA256: strings.Repeat("z", 64)},
		"bad source": {Request: Request{Version: "v1.2.3", SourceID: "missing"}, ReviewSHA256: digest},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.Confirm(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	if len(driver.confirms) != 0 {
		t.Fatal("invalid confirmation reached the installer")
	}
	outcome, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Version: "v1.2.3", Repair: true}, ReviewSHA256: digest})
	if err != nil || !authorized || outcome.Installed.Version != "v1.2.3" || len(driver.confirms) != 1 {
		t.Fatalf("confirm = %+v, authorized %v, calls %+v, %v", outcome, authorized, driver.confirms, err)
	}
	if got := driver.confirms[0]; !got.Repair || got.ReviewSHA256 != digest || got.SourceID != "signed" {
		t.Fatalf("confirm request = %+v", got)
	}
}

func TestConfirmRefusesIncompleteInstallerOutcomeAndRollbackDigest(t *testing.T) {
	digest := strings.Repeat("b", 64)
	driver := &fakeDriver{sources: []Source{{ID: "signed"}}, outcome: Outcome{}}
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return nil }}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Version: "v1.2.3"}, ReviewSHA256: digest}); err == nil {
		t.Fatal("empty installer outcome was accepted")
	}
	if _, err := service.ConfirmRollback(t.Context(), RollbackConfirm{CurrentManifestSHA256: digest, PreviousManifestSHA256: digest, ReviewSHA256: digest}); err == nil {
		t.Fatal("rollback to the same release digest was accepted")
	}
	if len(driver.rollbacks) != 0 {
		t.Fatal("invalid rollback reached the installer")
	}
	previous := strings.Repeat("c", 64)
	driver.version = Version{Version: "v1.0.0", ManifestSHA256: previous}
	installed, err := service.ConfirmRollback(t.Context(), RollbackConfirm{CurrentManifestSHA256: digest, PreviousManifestSHA256: previous, ReviewSHA256: digest})
	if err != nil || installed.Version != "v1.0.0" || !slices.EqualFunc(driver.rollbacks, []RollbackConfirm{{CurrentManifestSHA256: digest, PreviousManifestSHA256: previous, ReviewSHA256: digest}}, func(a, b RollbackConfirm) bool { return a == b }) {
		t.Fatalf("rollback = %+v, calls %+v, %v", installed, driver.rollbacks, err)
	}
}

func TestRemovalRequiresSeparateApprovalAuthorizationAndExactReview(t *testing.T) {
	digest := strings.Repeat("a", 64)
	driver := &fakeDriver{removalPlan: RemovalPlan{Version: "v1.2.3", ReviewSHA256: digest}, removalOutcome: RemovalOutcome{Complete: true, Plan: RemovalPlan{ReviewSHA256: digest}}, removalVerification: RemovalVerification{Complete: true}}
	refused := errors.New("not this person")
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return refused }}
	if _, err := service.ConfirmRemoval(t.Context(), RemovalConfirm{ReviewSHA256: digest, ApproveIrreversible: true}); !errors.Is(err, refused) || len(driver.removalConfirms) != 0 {
		t.Fatalf("authorization refusal = %v calls %d", err, len(driver.removalConfirms))
	}
	service.Authorize = func(context.Context) error { return nil }
	if _, err := service.ConfirmRemoval(t.Context(), RemovalConfirm{ReviewSHA256: digest}); err == nil || len(driver.removalConfirms) != 0 {
		t.Fatal("removal without separate explicit approval reached the owner")
	}
	if _, err := service.ConfirmRemoval(t.Context(), RemovalConfirm{ReviewSHA256: "wrong", ApproveIrreversible: true}); err == nil || len(driver.removalConfirms) != 0 {
		t.Fatal("removal with a bad review digest reached the owner")
	}
	outcome, err := service.ConfirmRemoval(t.Context(), RemovalConfirm{ReviewSHA256: digest, ApproveIrreversible: true})
	if err != nil || !outcome.Complete || len(driver.removalConfirms) != 1 {
		t.Fatalf("outcome = %+v, calls %+v, err %v", outcome, driver.removalConfirms, err)
	}
	if plan, err := service.ReviewRemoval(t.Context()); err != nil || plan.ReviewSHA256 != digest {
		t.Fatalf("review = %+v, %v", plan, err)
	}
	if verify, err := service.VerifyRemoval(t.Context(), digest); err != nil || !verify.Complete {
		t.Fatalf("verify = %+v, %v", verify, err)
	}
}
