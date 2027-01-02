package fullsetup

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeDriver struct {
	sources           []Source
	inspection        Inspection
	plan              Plan
	outcome           Outcome
	readiness         Readiness
	transitionPlan    TransitionPlan
	transitionOutcome TransitionOutcome
	err               error
	reviews           []Request
	confirms          []struct {
		request Request
		digest  string
	}
	reviewedUpgrade *Request
	upgradeConfirms []struct {
		request Request
		digest  string
	}
	rollbackReviews  int
	rollbackConfirms []string
}

func (f *fakeDriver) Sources() []Source { return f.sources }
func (f *fakeDriver) Inspect(context.Context) (Inspection, error) {
	return f.inspection, f.err
}
func (f *fakeDriver) Review(_ context.Context, request Request) (Plan, error) {
	f.reviews = append(f.reviews, request)
	return f.plan, f.err
}
func (f *fakeDriver) Confirm(_ context.Context, request Request, digest string) (Outcome, error) {
	f.confirms = append(f.confirms, struct {
		request Request
		digest  string
	}{request, digest})
	return f.outcome, f.err
}
func (f *fakeDriver) Verify(context.Context) (Readiness, error) {
	return f.readiness, f.err
}
func (f *fakeDriver) ReviewUpgrade(_ context.Context, request Request) (TransitionPlan, error) {
	copy := request
	f.reviewedUpgrade = &copy
	if f.err != nil {
		return TransitionPlan{}, f.err
	}
	return f.transitionPlan, nil
}
func (f *fakeDriver) ConfirmUpgrade(_ context.Context, request Request, digest string) (TransitionOutcome, error) {
	f.upgradeConfirms = append(f.upgradeConfirms, struct {
		request Request
		digest  string
	}{request, digest})
	if f.err != nil {
		return TransitionOutcome{}, f.err
	}
	if digest != f.transitionPlan.ReviewSHA256 || (f.reviewedUpgrade != nil && request != *f.reviewedUpgrade) {
		return TransitionOutcome{}, &RefusedError{Message: "the reviewed full setup upgrade, location, release or cost changed. Review the new plan"}
	}
	return f.transitionOutcome, nil
}
func (f *fakeDriver) ReviewRollback(context.Context) (TransitionPlan, error) {
	f.rollbackReviews++
	if f.err != nil {
		return TransitionPlan{}, f.err
	}
	return f.transitionPlan, nil
}
func (f *fakeDriver) ConfirmRollback(_ context.Context, digest string) (TransitionOutcome, error) {
	f.rollbackConfirms = append(f.rollbackConfirms, digest)
	if f.err != nil {
		return TransitionOutcome{}, f.err
	}
	if digest != f.transitionPlan.ReviewSHA256 {
		return TransitionOutcome{}, &RefusedError{Message: "the reviewed retained generation changed. Review rollback again"}
	}
	return f.transitionOutcome, nil
}

func sources() []Source {
	return []Source{{ID: "signed", Name: "Signed", ReleaseURL: "https://example.test/releases"}}
}

func TestReviewAcceptsOnlyServerConfiguredSourcesAndClosedSelection(t *testing.T) {
	driver := &fakeDriver{sources: sources(), plan: Plan{Operation: Operation, State: StateFresh, ReviewSHA256: strings.Repeat("a", 64)}}
	service := &Service{Driver: driver}
	plan, err := service.Review(t.Context(), Request{SourceID: "signed", Version: "v1.2.3", Revision: " abc ", Publisher: " sha256:" + strings.Repeat("b", 64) + " ", Profile: "development", RunSetup: true})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Operation != Operation || plan.ReviewSHA256 == "" {
		t.Fatalf("plan = %+v", plan)
	}
	if len(driver.reviews) != 1 || driver.reviews[0].Version != "v1.2.3" || driver.reviews[0].Revision != "abc" || driver.reviews[0].Profile != ProfileDevelopment || !driver.reviews[0].RunSetup {
		t.Fatalf("driver request = %+v", driver.reviews)
	}
	for name, request := range map[string]Request{
		"missing source":   {Version: "v1.2.3", Profile: "production"},
		"path as source":   {SourceID: `C:\Users\person\release`, Version: "v1.2.3", Profile: "production"},
		"unknown source":   {SourceID: "other", Version: "v1.2.3", Profile: "production"},
		"floating version": {SourceID: "signed", Version: "latest", Profile: "production"},
		"partial version":  {SourceID: "signed", Version: "v1.2", Profile: "production"},
		"prerelease":       {SourceID: "signed", Version: "v1.2.3-beta.1", Profile: "production"},
		"minimal profile":  {SourceID: "signed", Version: "v1.2.3", Profile: "minimal"},
		"profile alias":    {SourceID: "signed", Version: "v1.2.3", Profile: "presence"},
		"unknown profile":  {SourceID: "signed", Version: "v1.2.3", Profile: "custom"},
		"bad publisher":    {SourceID: "signed", Version: "v1.2.3", Profile: "production", Publisher: "abc"},
		"bad digest":       {SourceID: "signed", Version: "v1.2.3", Profile: "production", Publisher: "sha256:xyz"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.Review(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	if len(driver.reviews) != 1 {
		t.Fatalf("invalid requests reached the owner: %+v", driver.reviews)
	}
}

func TestIncompleteConfiguredSourceIsUnavailableNotSilentlyGuessed(t *testing.T) {
	driver := &fakeDriver{sources: []Source{{ID: "broken", Name: "Broken"}}}
	service := &Service{Driver: driver}
	_, err := service.Review(t.Context(), Request{SourceID: "broken", Version: "v1.2.3", Profile: "production"})
	var unavailable *UnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("error = %v, want UnavailableError", err)
	}
	if len(driver.reviews) != 0 {
		t.Fatal("incomplete source reached the owner")
	}
}

func TestConfirmRequiresAuthorityExactDigestAndRejectsStaleSelection(t *testing.T) {
	digest := strings.Repeat("a", 64)
	driver := &fakeDriver{sources: sources(), outcome: Outcome{
		Plan:         Plan{ReviewSHA256: digest, State: StateFresh},
		Verification: Readiness{SchemaVersion: 1, State: "ready", Ready: true},
		Complete:     true, Message: "Installed the reviewed full local files.",
	}}
	refused := errors.New("a person has to say yes")
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return refused }}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: digest}); !errors.Is(err, refused) {
		t.Fatalf("authority refusal = %v", err)
	}
	if len(driver.confirms) != 0 {
		t.Fatal("unauthorized confirmation reached the owner")
	}
	service.Authorize = func(context.Context) error { return nil }
	for name, request := range map[string]ConfirmRequest{
		"no review":  {Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}},
		"short":      {Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: "abc"},
		"uppercase":  {Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: strings.Repeat("A", 64)},
		"not hex":    {Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: strings.Repeat("z", 64)},
		"minimal":    {Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "minimal"}, ReviewSHA256: digest},
		"bad source": {Request: Request{SourceID: "missing", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: digest},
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
		t.Fatal("invalid confirmation reached the owner")
	}
	// The owner re-plans and refuses a changed selection for a stale digest.
	driver.err = &RefusedError{Message: "the reviewed full setup, location, release or cost changed. Review the new plan"}
	_, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "production"}, ReviewSHA256: digest})
	var stale *RefusedError
	if !errors.As(err, &stale) || len(driver.confirms) != 1 || driver.confirms[0].digest != digest {
		t.Fatalf("stale approval = %v, calls = %+v", err, driver.confirms)
	}
	driver.err = nil
	outcome, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "development"}, ReviewSHA256: digest})
	if err != nil || !outcome.Complete || outcome.Verification.State != "ready" {
		t.Fatalf("confirm = %+v, %v", outcome, err)
	}
	if driver.confirms[len(driver.confirms)-1].request.Profile != ProfileDevelopment {
		t.Fatalf("confirm profile = %q", driver.confirms[len(driver.confirms)-1].request.Profile)
	}
}

func TestUnavailableOwnerAndGenuineAuthorityFailClosed(t *testing.T) {
	var nilService Service
	if _, err := nilService.Review(t.Context(), Request{}); err == nil {
		t.Fatal("nil owner was usable")
	} else {
		var unavailable *UnavailableError
		if !errors.As(err, &unavailable) {
			t.Fatalf("nil owner error = %v, want UnavailableError", err)
		}
	}
	driver := &LocalDriver{Home: t.TempDir(), Release: sources(), Anchor: func() []byte { return nil }}
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return nil }}
	for name, call := range map[string]func() error{
		"review": func() error {
			_, err := service.Review(t.Context(), Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"})
			return err
		},
		"confirm": func() error {
			_, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: strings.Repeat("a", 64)})
			return err
		},
		"verify": func() error { _, err := service.Verify(t.Context()); return err },
	} {
		t.Run(name, func(t *testing.T) {
			err := call()
			var unavailable *UnavailableError
			if !errors.As(err, &unavailable) {
				t.Fatalf("error = %v, want UnavailableError", err)
			}
		})
	}
}

func TestPartialOutcomeIsRetryableAndReadinessReportsMissingDependencies(t *testing.T) {
	driver := &fakeDriver{sources: sources(), outcome: Outcome{
		Plan: Plan{ReviewSHA256: strings.Repeat("b", 64), State: StateRecovering},
		Verification: Readiness{
			SchemaVersion: 1, State: "installed", FullHost: false, Ready: false,
			MissingDependencies: []string{"go", "node"},
			Message:             "Installed the reviewed full local files; required tools are still missing: go, node",
		},
		Complete: false, Message: "The full setup did not complete. Retry the same reviewed plan to recover installed files.",
	}}
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return nil }}
	outcome, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Complete || outcome.Verification.Ready || outcome.Verification.FullHost || len(outcome.Verification.MissingDependencies) != 2 {
		t.Fatalf("partial outcome = %+v", outcome)
	}
	driver.outcome = Outcome{
		Plan:         Plan{ReviewSHA256: strings.Repeat("b", 64), State: StateFresh},
		Verification: Readiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true},
		Complete:     true, Message: "Installed the reviewed full local Vrooli host with the recorded profile.",
	}
	outcome, err = service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "production"}, ReviewSHA256: strings.Repeat("b", 64)})
	if err != nil || !outcome.Complete || !outcome.Verification.FullHost || !outcome.Verification.Ready {
		t.Fatalf("retry outcome = %+v, %v", outcome, err)
	}
}

func transitionFixture(operation, digest string) TransitionPlan {
	return TransitionPlan{
		SchemaVersion: 1, Operation: operation, Supported: true, State: StateFresh,
		From:    Release{Version: "v1.2.3", Revision: strings.Repeat("1", 40), Channel: "release", ManifestSHA256: strings.Repeat("a", 64)},
		Release: Release{Version: "v1.2.4", Revision: strings.Repeat("2", 40), Channel: "release", ManifestSHA256: strings.Repeat("b", 64)},
		Target:  Target{OS: "linux", Arch: "amd64"},
		Account: "person", Profile: ProfileDevelopment,
		CurrentGeneration:  GenerationRef{ManifestSHA256: strings.Repeat("a", 64), Version: "v1.2.3", Profile: ProfileDevelopment},
		RetainedGeneration: GenerationRef{ManifestSHA256: strings.Repeat("b", 64), Version: "v1.2.4", Profile: ProfileDevelopment},
		ReviewSHA256:       digest,
	}
}

func TestUpgradeReviewAndConfirmRequireFreshConsentAndClosedSelection(t *testing.T) {
	digest := strings.Repeat("e", 64)
	driver := &fakeDriver{
		sources: sources(), transitionPlan: transitionFixture("full_setup_upgrade", digest),
		transitionOutcome: TransitionOutcome{
			Plan:         transitionFixture("full_setup_upgrade", digest),
			Verification: Readiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true},
			Complete:     true, Message: "Upgraded the verified full local Vrooli host.",
		},
	}
	refused := errors.New("a person has to say yes")
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return refused }}
	if _, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development"}, ReviewSHA256: digest}); !errors.Is(err, refused) || len(driver.upgradeConfirms) != 0 {
		t.Fatalf("authority refusal = %v confirms=%+v", err, driver.upgradeConfirms)
	}
	service.Authorize = func(context.Context) error { return nil }
	for name, request := range map[string]ConfirmRequest{
		"no digest":  {Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development"}},
		"short":      {Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development"}, ReviewSHA256: "abc"},
		"minimal":    {Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "minimal"}, ReviewSHA256: digest},
		"bad source": {Request: Request{SourceID: "missing", Version: "v1.2.4", Profile: "development"}, ReviewSHA256: digest},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.ConfirmUpgrade(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	if len(driver.upgradeConfirms) != 0 {
		t.Fatal("invalid upgrade confirmation reached owner")
	}
	for name, request := range map[string]Request{
		"minimal":    {SourceID: "signed", Version: "v1.2.4", Profile: "minimal"},
		"floating":   {SourceID: "signed", Version: "latest", Profile: "development"},
		"bad source": {SourceID: `C:\release`, Version: "v1.2.4", Profile: "development"},
	} {
		t.Run("review "+name, func(t *testing.T) {
			_, err := service.ReviewUpgrade(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	plan, err := service.ReviewUpgrade(t.Context(), Request{SourceID: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true})
	if err != nil || plan.Operation != "full_setup_upgrade" || plan.ReviewSHA256 != digest {
		t.Fatalf("review upgrade = %+v, %v", plan, err)
	}
	// Changed selection and stale digest are refused at point of use.
	if _, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.5", Profile: "development"}, ReviewSHA256: digest}); err == nil {
		t.Fatal("changed version was accepted")
	} else {
		var refusedErr *RefusedError
		if !errors.As(err, &refusedErr) {
			t.Fatalf("changed selection error = %v, want RefusedError", err)
		}
	}
	if _, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true}, ReviewSHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("stale digest was accepted")
	} else {
		var refusedErr *RefusedError
		if !errors.As(err, &refusedErr) {
			t.Fatalf("stale digest error = %v, want RefusedError", err)
		}
	}
	outcome, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true}, ReviewSHA256: digest})
	if err != nil || !outcome.Complete || !outcome.Verification.FullHost || len(driver.upgradeConfirms) != 3 {
		t.Fatalf("upgrade confirm = %+v, %v, calls %+v", outcome, err, driver.upgradeConfirms)
	}
}

func TestRollbackReviewAndConfirmAreScopedAndRequireFreshDigest(t *testing.T) {
	digest := strings.Repeat("f", 64)
	driver := &fakeDriver{
		transitionPlan: transitionFixture("full_setup_rollback", digest),
		transitionOutcome: TransitionOutcome{
			Plan:         transitionFixture("full_setup_rollback", digest),
			Verification: Readiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true},
			Complete:     true, Message: "Restored the retained signed full local generation.",
		},
	}
	refused := errors.New("a person has to say yes")
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return refused }}
	if _, err := service.ConfirmRollback(t.Context(), TransitionConfirmRequest{ReviewSHA256: digest}); !errors.Is(err, refused) || len(driver.rollbackConfirms) != 0 {
		t.Fatalf("authority refusal = %v confirms=%+v", err, driver.rollbackConfirms)
	}
	service.Authorize = func(context.Context) error { return nil }
	for name, request := range map[string]TransitionConfirmRequest{
		"no digest": {},
		"short":     {ReviewSHA256: "abc"},
		"uppercase": {ReviewSHA256: strings.Repeat("A", 64)},
		"not hex":   {ReviewSHA256: strings.Repeat("z", 64)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.ConfirmRollback(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	if len(driver.rollbackConfirms) != 0 {
		t.Fatal("invalid rollback confirmation reached owner")
	}
	plan, err := service.ReviewRollback(t.Context())
	if err != nil || plan.Operation != "full_setup_rollback" || plan.ReviewSHA256 != digest || driver.rollbackReviews != 1 {
		t.Fatalf("review rollback = %+v, %v, reviews %d", plan, err, driver.rollbackReviews)
	}
	if _, err := service.ConfirmRollback(t.Context(), TransitionConfirmRequest{ReviewSHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("stale rollback digest was accepted")
	} else {
		var refusedErr *RefusedError
		if !errors.As(err, &refusedErr) {
			t.Fatalf("stale rollback error = %v, want RefusedError", err)
		}
	}
	outcome, err := service.ConfirmRollback(t.Context(), TransitionConfirmRequest{ReviewSHA256: digest})
	if err != nil || !outcome.Complete || outcome.Message == "" || len(driver.rollbackConfirms) != 2 {
		t.Fatalf("rollback confirm = %+v, %v", outcome, err)
	}
}

func TestTransitionUnavailableGenuineAuthorityFailsClosed(t *testing.T) {
	driver := &LocalDriver{Home: t.TempDir(), Release: sources(), Anchor: func() []byte { return nil }}
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return nil }}
	for name, call := range map[string]func() error{
		"review upgrade": func() error {
			_, err := service.ReviewUpgrade(t.Context(), Request{SourceID: "signed", Version: "v1.2.4", Profile: "development"})
			return err
		},
		"confirm upgrade": func() error {
			_, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development"}, ReviewSHA256: strings.Repeat("a", 64)})
			return err
		},
		"review rollback": func() error { _, err := service.ReviewRollback(t.Context()); return err },
		"confirm rollback": func() error {
			_, err := service.ConfirmRollback(t.Context(), TransitionConfirmRequest{ReviewSHA256: strings.Repeat("a", 64)})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := call()
			var unavailable *UnavailableError
			if !errors.As(err, &unavailable) {
				t.Fatalf("error = %v, want UnavailableError", err)
			}
		})
	}
}
