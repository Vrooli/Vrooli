package fullsetuphandler

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/fullsetup"
	"google.golang.org/protobuf/encoding/protojson"
)

type fakeDriver struct {
	sources          []fullsetup.Source
	inspection       fullsetup.Inspection
	plan             fullsetup.Plan
	outcome          fullsetup.Outcome
	readiness        fullsetup.Readiness
	err              error
	reviewed         *fullsetup.Request
	confirms         []fullsetup.ConfirmRequest
	upgradePlan      fullsetup.TransitionPlan
	upgradeOutcome   fullsetup.TransitionOutcome
	rollbackPlan     fullsetup.TransitionPlan
	rollbackOutcome  fullsetup.TransitionOutcome
	reviewedUpgrade  *fullsetup.Request
	upgradeConfirms  []fullsetup.ConfirmRequest
	rollbackConfirms []string
}

func (f *fakeDriver) Sources() []fullsetup.Source { return f.sources }
func (f *fakeDriver) Inspect(context.Context) (fullsetup.Inspection, error) {
	return f.inspection, f.err
}
func (f *fakeDriver) Review(_ context.Context, request fullsetup.Request) (fullsetup.Plan, error) {
	copy := request
	f.reviewed = &copy
	if f.err != nil {
		return fullsetup.Plan{}, f.err
	}
	return f.plan, nil
}
func (f *fakeDriver) Confirm(_ context.Context, request fullsetup.Request, digest string) (fullsetup.Outcome, error) {
	f.confirms = append(f.confirms, fullsetup.ConfirmRequest{Request: request, ReviewSHA256: digest})
	if f.err != nil {
		return fullsetup.Outcome{}, f.err
	}
	if f.reviewed != nil && (request != *f.reviewed || digest != f.plan.ReviewSHA256) {
		return fullsetup.Outcome{}, &fullsetup.RefusedError{Message: "the reviewed full setup, location, release or cost changed. Review the new plan"}
	}
	return f.outcome, nil
}
func (f *fakeDriver) Verify(context.Context) (fullsetup.Readiness, error) {
	return f.readiness, f.err
}
func (f *fakeDriver) ReviewUpgrade(_ context.Context, request fullsetup.Request) (fullsetup.TransitionPlan, error) {
	copy := request
	f.reviewedUpgrade = &copy
	if f.err != nil {
		return fullsetup.TransitionPlan{}, f.err
	}
	return f.upgradePlan, nil
}
func (f *fakeDriver) ConfirmUpgrade(_ context.Context, request fullsetup.Request, digest string) (fullsetup.TransitionOutcome, error) {
	f.upgradeConfirms = append(f.upgradeConfirms, fullsetup.ConfirmRequest{Request: request, ReviewSHA256: digest})
	if f.err != nil {
		return fullsetup.TransitionOutcome{}, f.err
	}
	if f.reviewedUpgrade != nil && (request != *f.reviewedUpgrade || digest != f.upgradePlan.ReviewSHA256) {
		return fullsetup.TransitionOutcome{}, &fullsetup.RefusedError{Message: "the reviewed full setup upgrade, location, release or cost changed. Review the new plan"}
	}
	return f.upgradeOutcome, nil
}
func (f *fakeDriver) ReviewRollback(context.Context) (fullsetup.TransitionPlan, error) {
	if f.err != nil {
		return fullsetup.TransitionPlan{}, f.err
	}
	return f.rollbackPlan, nil
}
func (f *fakeDriver) ConfirmRollback(_ context.Context, digest string) (fullsetup.TransitionOutcome, error) {
	f.rollbackConfirms = append(f.rollbackConfirms, digest)
	if f.err != nil {
		return fullsetup.TransitionOutcome{}, f.err
	}
	if digest != f.rollbackPlan.ReviewSHA256 {
		return fullsetup.TransitionOutcome{}, &fullsetup.RefusedError{Message: "the reviewed retained generation changed. Review rollback again"}
	}
	return f.rollbackOutcome, nil
}

func computer() *libraryv1.Computer { return &libraryv1.Computer{Id: "studio", Target: "local"} }

func fixtureDriver() *fakeDriver {
	digest := strings.Repeat("a", 64)
	return &fakeDriver{
		sources: []fullsetup.Source{{ID: "signed", Name: "Signed release", Detail: "fixed signed release", ReleaseURL: "https://example.test/releases"}},
		inspection: fullsetup.Inspection{
			Supported: true, Target: fullsetup.Target{OS: "linux", Arch: "amd64"}, Detail: "no full setup yet",
			Readiness: fullsetup.Readiness{SchemaVersion: 1, State: "absent", Message: "Nothing is installed yet."},
			Recovery:  fullsetup.RecoveryStatus{SchemaVersion: 1, State: fullsetup.RecoveryStateNone},
		},
		plan: fullsetup.Plan{
			SchemaVersion: 1, Operation: fullsetup.Operation, Supported: true,
			Release: fullsetup.Release{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Channel: "release", Publisher: "sha256:" + strings.Repeat("c", 64), ManifestSHA256: strings.Repeat("d", 64)},
			Target:  fullsetup.Target{OS: "linux", Arch: "amd64"},
			Account: "person", Profile: "development",
			Location: fullsetup.Location{SourceID: "signed", ReleaseURL: "https://example.test/v1.2.3", InstallDir: "/home/person/.vrooli/bin", SourceDir: "/home/person/.vrooli/source"},
			Selection: fullsetup.Selection{
				Profile: "development", Environment: "development", InstallSource: true, InstallNodeBundle: true,
				ResourceArtifacts: true, BootstrapTools: []string{"git", "go", "node", "pnpm"},
			},
			Acquisition:        fullsetup.Acquisition{AcquiredBytes: 10, TotalBytes: 10},
			Footprint:          fullsetup.Footprint{InstalledBytes: 300, ReserveBytes: 50, Volumes: []fullsetup.Volume{{ID: "home", Uses: []string{"install"}, FreeBytes: 1000, PeakBytes: 350, ReserveBytes: 50}}, Unknowns: []fullsetup.Unknown{{Item: "service", Why: "separate approval"}}},
			Dependencies:       []fullsetup.Dependency{{Name: "go", RequiredBy: "development", Present: false}},
			ApprovalBoundaries: []fullsetup.ApprovalBoundary{{Code: "os-service", Scope: "machine", Detail: "not included", Included: false, RequiresSeparateApproval: true}},
			Removal:            fullsetup.Removal{Owner: "cliinstall ownership ledger and CLI uninstall", SeparateApproval: true, KeepsAppData: true, Detail: "separate"},
			State:              fullsetup.StateFresh, ReviewSHA256: digest,
		},
		outcome: fullsetup.Outcome{
			Plan:        fullsetup.Plan{SchemaVersion: 1, Operation: fullsetup.Operation, ReviewSHA256: digest, State: fullsetup.StateFresh, Profile: "development", Release: fullsetup.Release{Version: "v1.2.3"}},
			Result:      fullsetup.Result{InstallDir: "/home/person/.vrooli/bin", BinaryPath: "/home/person/.vrooli/bin/vrooli", SourceRoot: "/home/person/.vrooli/source", ReceiptPath: "/home/person/.vrooli/release.json", Release: fullsetup.Release{Version: "v1.2.3"}},
			ReceiptPath: "/home/person/.vrooli/release.json", SetupRan: true, SetupExitCode: 0,
			Verification: fullsetup.Readiness{SchemaVersion: 1, State: "installed", FullHost: false, Ready: false, MissingDependencies: []string{"go"}, Message: "Installed files are intact; required tools are missing: go"},
			Complete:     false, Message: "The full setup did not complete. Retry the same reviewed plan to recover installed files.",
		},
		readiness: fullsetup.Readiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true, Message: "The full local host is ready."},
	}
}

func TestFullReviewConfirmVerifyContract(t *testing.T) {
	driver := fixtureDriver()
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return nil }}
	handler := NewConnectHandler(service)

	got, err := handler.GetFullSetup(t.Context(), connect.NewRequest(&managedv1.GetFullSetupRequest{Target: "local"}))
	if err != nil {
		t.Fatal(err)
	}
	message := got.Msg
	if message.GetComputer().GetId() != "studio" || !message.GetSupported() || message.GetTargetOs() != "linux" || len(message.GetSources()) != 1 || message.GetDefaultSourceId() != "signed" || len(message.GetProfiles()) != 2 || message.GetReadiness().GetState() != "absent" {
		t.Fatalf("get response = %+v", message)
	}

	review, err := handler.ReviewFullSetup(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{
		Target: "local", SourceId: "signed", Version: "v1.2.3", Profile: "development", RunSetup: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	plan := review.Msg.GetPlan()
	if plan.GetOperation() != fullsetup.Operation || plan.GetProfile() != "development" || plan.GetSelection().GetProfile() != "development" || !plan.GetSelection().GetInstallSource() || len(plan.GetSelection().GetBootstrapTools()) != 4 || plan.GetReviewSha256() == "" {
		t.Fatalf("review plan = %+v", plan)
	}
	if plan.GetRelease().GetPublisher() == "" || plan.GetLocation().GetSourceId() != "signed" || plan.GetTarget().GetOs() != "linux" || len(plan.GetFootprint().GetVolumes()) != 1 || len(plan.GetApprovalBoundaries()) != 1 || plan.GetRemoval().GetOwner() == "" {
		t.Fatalf("review mapping = %+v", plan)
	}

	confirm, err := handler.ConfirmFullSetup(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{
		Target: "local", SourceId: "signed", Version: "v1.2.3", Profile: "development", RunSetup: true, ReviewSha256: plan.GetReviewSha256(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	outcome := confirm.Msg.GetOutcome()
	if outcome.GetComplete() || outcome.GetVerification().GetReady() || len(outcome.GetVerification().GetMissingDependencies()) != 1 || outcome.GetVerification().GetState() != "installed" || outcome.GetSetupExitCode() != 0 || !outcome.GetSetupRan() || outcome.GetResult().GetBinaryPath() == "" || outcome.GetMessage() == "" {
		t.Fatalf("partial confirm outcome = %+v", outcome)
	}

	driver.outcome = fullsetup.Outcome{
		Plan:        fullsetup.Plan{SchemaVersion: 1, Operation: fullsetup.Operation, ReviewSHA256: plan.GetReviewSha256(), State: fullsetup.StateFresh, Release: fullsetup.Release{Version: "v1.2.3"}},
		Result:      fullsetup.Result{BinaryPath: "/home/person/.vrooli/bin/vrooli", Release: fullsetup.Release{Version: "v1.2.3"}},
		ReceiptPath: "/home/person/.vrooli/release.json", SetupRan: true,
		Verification: fullsetup.Readiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true},
		Complete:     true, Message: "Installed the reviewed full local Vrooli host with the recorded profile.",
	}
	retry, err := handler.ConfirmFullSetup(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{
		Target: "", SourceId: "signed", Version: "v1.2.3", Profile: "development", RunSetup: true, ReviewSha256: plan.GetReviewSha256(),
	}))
	if err != nil || !retry.Msg.GetOutcome().GetComplete() || !retry.Msg.GetOutcome().GetVerification().GetFullHost() {
		t.Fatalf("retry confirm = %+v, %v", retry, err)
	}

	verify, err := handler.VerifyFullSetup(t.Context(), connect.NewRequest(&managedv1.VerifyFullSetupRequest{Target: "local"}))
	if err != nil || !verify.Msg.GetReadiness().GetReady() || !verify.Msg.GetReadiness().GetFullHost() {
		t.Fatalf("verify = %+v, %v", verify, err)
	}
}

func TestTamperedSelectionsAndStaleApprovalsAreRefused(t *testing.T) {
	driver := fixtureDriver()
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return nil }}
	handler := NewConnectHandler(service)
	digest := driver.plan.ReviewSHA256
	if _, err := handler.ReviewFullSetup(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development"})); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		request *managedv1.ConfirmFullSetupRequest
		code    connect.Code
	}{
		"changed profile": {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "production", ReviewSha256: digest}, connect.CodeFailedPrecondition},
		"changed version": {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development", ReviewSha256: digest}, connect.CodeFailedPrecondition},
		"changed pin":     {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development", Publisher: "sha256:" + strings.Repeat("f", 64), ReviewSha256: digest}, connect.CodeFailedPrecondition},
		"stale digest":    {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development", ReviewSha256: strings.Repeat("0", 64)}, connect.CodeFailedPrecondition},
		"bad digest":      {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development", ReviewSha256: "not-a-digest"}, connect.CodeInvalidArgument},
		"minimal profile": {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "minimal", ReviewSha256: digest}, connect.CodeInvalidArgument},
		"path source":     {&managedv1.ConfirmFullSetupRequest{SourceId: `/tmp/release`, Version: "v1.2.3", Profile: "development", ReviewSha256: digest}, connect.CodeInvalidArgument},
		"remote target":   {&managedv1.ConfirmFullSetupRequest{Target: "other-pc", SourceId: "signed", Version: "v1.2.3", Profile: "development", ReviewSha256: digest}, connect.CodeFailedPrecondition},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := handler.ConfirmFullSetup(t.Context(), connect.NewRequest(tc.request))
			if connect.CodeOf(err) != tc.code {
				t.Fatalf("error = %v (%v), want %v", err, connect.CodeOf(err), tc.code)
			}
		})
	}
}

func TestConfirmNeedsDirectLocalPersonAndUnavailableAuthorityFailsClosed(t *testing.T) {
	driver := fixtureDriver()
	digest := driver.plan.ReviewSHA256
	refused := connect.NewError(connect.CodePermissionDenied, errors.New("a verified person at this computer has to confirm"))
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return refused }}
	handler := NewConnectHandler(service)
	_, err := handler.ConfirmFullSetup(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development", ReviewSha256: digest}))
	if connect.CodeOf(err) != connect.CodePermissionDenied || len(driver.confirms) != 0 {
		t.Fatalf("authority refusal = %v, confirms %+v", err, driver.confirms)
	}
	driver.err = &fullsetup.UnavailableError{Message: "This build has no genuine compiled release authority."}
	service.Authorize = func(context.Context) error { return nil }
	handler = NewConnectHandler(service)
	if _, err := handler.ReviewFullSetup(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("unavailable review error = %v", err)
	}
	if _, err := handler.VerifyFullSetup(t.Context(), connect.NewRequest(&managedv1.VerifyFullSetupRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("unavailable verify error = %v", err)
	}
	if _, err := handler.ConfirmFullSetup(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development", ReviewSha256: digest})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("unavailable confirm error = %v", err)
	}
	if len(driver.confirms) != 1 {
		t.Fatalf("confirm reached handler owner %d times", len(driver.confirms))
	}
	if _, err := handler.ReviewFullSetup(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{Target: "other-pc", SourceId: "signed", Version: "v1.2.3", Profile: "development"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("remote review error = %v", err)
	}
}

func transitionPlanFixture(operation, digest string) fullsetup.TransitionPlan {
	return fullsetup.TransitionPlan{
		SchemaVersion: 1, Operation: operation, Supported: true, State: fullsetup.StateFresh,
		From:    fullsetup.Release{Version: "v1.2.3", Revision: strings.Repeat("1", 40), Channel: "release", Publisher: "sha256:" + strings.Repeat("c", 64), ManifestSHA256: strings.Repeat("a", 64)},
		Release: fullsetup.Release{Version: "v1.2.4", Revision: strings.Repeat("2", 40), Channel: "release", Publisher: "sha256:" + strings.Repeat("c", 64), ManifestSHA256: strings.Repeat("b", 64)},
		Target:  fullsetup.Target{OS: "linux", Arch: "amd64"},
		Account: "person", Profile: "development",
		Location:           fullsetup.Location{SourceID: "signed", ReleaseURL: "https://example.test/v1.2.4", InstallDir: "/home/person/.vrooli/bin", SourceDir: "/home/person/.vrooli/source"},
		Selection:          fullsetup.Selection{Profile: "development", Environment: "development", InstallSource: true, InstallNodeBundle: true, ResourceArtifacts: true, RunSetup: true, BootstrapTools: []string{"git", "go", "node", "pnpm"}},
		Acquisition:        fullsetup.Acquisition{AcquiredBytes: 10, TotalBytes: 10},
		Footprint:          fullsetup.Footprint{InstalledBytes: 300, ReserveBytes: 50, Volumes: []fullsetup.Volume{{ID: "home", Uses: []string{"install"}, FreeBytes: 1000, PeakBytes: 350, ReserveBytes: 50}}},
		Dependencies:       []fullsetup.Dependency{{Name: "go", RequiredBy: "development", Present: true}},
		ApprovalBoundaries: []fullsetup.ApprovalBoundary{{Code: "os-service", Scope: "machine", Detail: "not included", Included: false, RequiresSeparateApproval: true}},
		CurrentGeneration:  fullsetup.GenerationRef{ManifestSHA256: strings.Repeat("a", 64), Version: "v1.2.3", Revision: strings.Repeat("1", 40), Channel: "release", SourceDigest: strings.Repeat("5", 64), Publisher: "sha256:" + strings.Repeat("c", 64), Profile: "development", Target: fullsetup.Target{OS: "linux", Arch: "amd64"}, SourceTreeDigest: strings.Repeat("3", 64), Bytes: 100, SnapshotSHA256: strings.Repeat("4", 64)},
		RetainedGeneration: fullsetup.GenerationRef{ManifestSHA256: strings.Repeat("b", 64), Version: "v1.2.4", Revision: strings.Repeat("2", 40), Channel: "release", SourceDigest: strings.Repeat("6", 64), Publisher: "sha256:" + strings.Repeat("c", 64), Profile: "development", Target: fullsetup.Target{OS: "linux", Arch: "amd64"}, SourceTreeDigest: strings.Repeat("7", 64), Bytes: 200, SnapshotSHA256: strings.Repeat("8", 64)},
		ReviewSHA256:       digest,
	}
}

func transitionOutcomeFixture(plan fullsetup.TransitionPlan) fullsetup.TransitionOutcome {
	return fullsetup.TransitionOutcome{
		Plan:         plan,
		Result:       fullsetup.Result{InstallDir: "/home/person/.vrooli/bin", BinaryPath: "/home/person/.vrooli/bin/vrooli", SourceRoot: "/home/person/.vrooli/source", ReceiptPath: "/home/person/.vrooli/release.json", Release: plan.Release},
		ReceiptPath:  "/home/person/.vrooli/release.json",
		Verification: fullsetup.Readiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true},
		Complete:     true, Message: "Completed the reviewed full setup transition.",
	}
}

func TestUpgradeAndRollbackReviewConfirmContract(t *testing.T) {
	driver := fixtureDriver()
	upgradeDigest := strings.Repeat("7", 64)
	rollbackDigest := strings.Repeat("8", 64)
	driver.upgradePlan = transitionPlanFixture("full_setup_upgrade", upgradeDigest)
	driver.upgradeOutcome = transitionOutcomeFixture(driver.upgradePlan)
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return nil }}
	handler := NewConnectHandler(service)

	review, err := handler.ReviewFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{
		Target: "local", SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	plan := review.Msg.GetPlan()
	if plan.GetOperation() != "full_setup_upgrade" || plan.GetFrom().GetVersion() != "v1.2.3" || plan.GetRelease().GetVersion() != "v1.2.4" || plan.GetReviewSha256() != upgradeDigest {
		t.Fatalf("upgrade plan = %+v", plan)
	}
	if plan.GetCurrentGeneration().GetVersion() != "v1.2.3" || plan.GetRetainedGeneration().GetVersion() != "v1.2.4" || plan.GetRetainedGeneration().GetSnapshotSha256() == "" || plan.GetTarget().GetArch() != "amd64" || !plan.GetSelection().GetInstallSource() || len(plan.GetFootprint().GetVolumes()) != 1 || len(plan.GetApprovalBoundaries()) != 1 {
		t.Fatalf("upgrade plan mapping = %+v", plan)
	}
	for name, tc := range map[string]struct {
		request *managedv1.ConfirmFullSetupRequest
		code    connect.Code
	}{
		"changed version":   {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.5", Profile: "development", RunSetup: true, ReviewSha256: upgradeDigest}, connect.CodeFailedPrecondition},
		"changed profile":   {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "production", RunSetup: true, ReviewSha256: upgradeDigest}, connect.CodeFailedPrecondition},
		"changed run setup": {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: false, ReviewSha256: upgradeDigest}, connect.CodeFailedPrecondition},
		"stale digest":      {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true, ReviewSha256: strings.Repeat("0", 64)}, connect.CodeFailedPrecondition},
		"bad digest":        {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true, ReviewSha256: "abc"}, connect.CodeInvalidArgument},
		"minimal":           {&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "minimal", RunSetup: true, ReviewSha256: upgradeDigest}, connect.CodeInvalidArgument},
		"path source":       {&managedv1.ConfirmFullSetupRequest{SourceId: "/tmp/release", Version: "v1.2.4", Profile: "development", RunSetup: true, ReviewSha256: upgradeDigest}, connect.CodeInvalidArgument},
		"remote target":     {&managedv1.ConfirmFullSetupRequest{Target: "other-pc", SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true, ReviewSha256: upgradeDigest}, connect.CodeFailedPrecondition},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := handler.ConfirmFullSetupUpgrade(t.Context(), connect.NewRequest(tc.request))
			if connect.CodeOf(err) != tc.code {
				t.Fatalf("error = %v (%v), want %v", err, connect.CodeOf(err), tc.code)
			}
		})
	}
	// Partial observed upgrade returns typed readiness for retry/rollback review.
	driver.upgradeOutcome = fullsetup.TransitionOutcome{
		Plan:         driver.upgradePlan,
		Verification: fullsetup.Readiness{SchemaVersion: 1, State: "installed", FullHost: false, Ready: false, MissingDependencies: []string{"go"}, Message: "required tools are still missing: go"},
		Complete:     false, Message: "The upgraded full setup did not verify ready. Review rollback to the retained verified generation.",
	}
	partial, err := handler.ConfirmFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{
		Target: "local", SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true, ReviewSha256: upgradeDigest,
	}))
	if err != nil || partial.Msg.GetOutcome().GetComplete() || partial.Msg.GetOutcome().GetVerification().GetReady() || len(partial.Msg.GetOutcome().GetVerification().GetMissingDependencies()) != 1 || partial.Msg.GetOutcome().GetMessage() == "" {
		t.Fatalf("partial upgrade = %+v, %v", partial, err)
	}
	driver.upgradeOutcome = transitionOutcomeFixture(driver.upgradePlan)
	complete, err := handler.ConfirmFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{
		Target: "local", SourceId: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true, ReviewSha256: upgradeDigest,
	}))
	if err != nil || !complete.Msg.GetOutcome().GetComplete() || !complete.Msg.GetOutcome().GetVerification().GetFullHost() || complete.Msg.GetOutcome().GetResult().GetRelease().GetVersion() != "v1.2.4" {
		t.Fatalf("complete upgrade = %+v, %v", complete, err)
	}

	// Rollback review/confirm accepts only target and exact digest.
	driver.rollbackPlan = transitionPlanFixture("full_setup_rollback", rollbackDigest)
	driver.rollbackOutcome = transitionOutcomeFixture(driver.rollbackPlan)
	rollbackReview, err := handler.ReviewFullSetupRollback(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRollbackRequest{Target: "local"}))
	if err != nil {
		t.Fatal(err)
	}
	rollback := rollbackReview.Msg.GetPlan()
	if rollback.GetOperation() != "full_setup_rollback" || rollback.GetReviewSha256() != rollbackDigest || rollback.GetFrom().GetVersion() != "v1.2.3" || rollback.GetRelease().GetVersion() != "v1.2.4" || rollback.GetCurrentGeneration().GetVersion() != "v1.2.3" || rollback.GetRetainedGeneration().GetVersion() != "v1.2.4" {
		t.Fatalf("rollback plan = %+v", rollback)
	}
	for name, tc := range map[string]struct {
		request *managedv1.ConfirmFullSetupRollbackRequest
		code    connect.Code
	}{
		"stale digest":  {&managedv1.ConfirmFullSetupRollbackRequest{ReviewSha256: strings.Repeat("0", 64)}, connect.CodeFailedPrecondition},
		"bad digest":    {&managedv1.ConfirmFullSetupRollbackRequest{ReviewSha256: "abc"}, connect.CodeInvalidArgument},
		"uppercase":     {&managedv1.ConfirmFullSetupRollbackRequest{ReviewSha256: strings.Repeat("A", 64)}, connect.CodeInvalidArgument},
		"remote target": {&managedv1.ConfirmFullSetupRollbackRequest{Target: "other-pc", ReviewSha256: rollbackDigest}, connect.CodeFailedPrecondition},
	} {
		t.Run("rollback "+name, func(t *testing.T) {
			_, err := handler.ConfirmFullSetupRollback(t.Context(), connect.NewRequest(tc.request))
			if connect.CodeOf(err) != tc.code {
				t.Fatalf("error = %v (%v), want %v", err, connect.CodeOf(err), tc.code)
			}
		})
	}
	restored, err := handler.ConfirmFullSetupRollback(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRollbackRequest{Target: "local", ReviewSha256: rollbackDigest}))
	if err != nil || !restored.Msg.GetOutcome().GetComplete() || !restored.Msg.GetOutcome().GetVerification().GetReady() || restored.Msg.GetOutcome().GetResult().GetRelease().GetVersion() != "v1.2.4" {
		t.Fatalf("rollback confirm = %+v, %v", restored, err)
	}
}

func TestTransitionAuthorityUnsupportedAndUnavailableCases(t *testing.T) {
	driver := fixtureDriver()
	digest := strings.Repeat("9", 64)
	driver.upgradePlan = transitionPlanFixture("full_setup_upgrade", digest)
	driver.upgradeOutcome = transitionOutcomeFixture(driver.upgradePlan)
	driver.rollbackPlan = transitionPlanFixture("full_setup_rollback", digest)
	driver.rollbackOutcome = transitionOutcomeFixture(driver.rollbackPlan)
	refused := connect.NewError(connect.CodePermissionDenied, errors.New("a verified person at this computer has to confirm"))
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return refused }}
	handler := NewConnectHandler(service)
	if _, err := handler.ConfirmFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development", ReviewSha256: digest})); connect.CodeOf(err) != connect.CodePermissionDenied || len(driver.upgradeConfirms) != 0 {
		t.Fatalf("upgrade authority refusal = %v confirms=%+v", err, driver.upgradeConfirms)
	}
	if _, err := handler.ConfirmFullSetupRollback(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRollbackRequest{ReviewSha256: digest})); connect.CodeOf(err) != connect.CodePermissionDenied || len(driver.rollbackConfirms) != 0 {
		t.Fatalf("rollback authority refusal = %v confirms=%+v", err, driver.rollbackConfirms)
	}

	// Unsupported/blocked reviews return accessible typed blockers without mutation.
	driver.upgradePlan.Supported = false
	driver.upgradePlan.State = fullsetup.StateBlocked
	driver.upgradePlan.Blockers = []fullsetup.Blocker{{Code: "active-service", Detail: "Stop the managed service before upgrading.", Owner: "managedhost", Recoverable: true}}
	service.Authorize = func(context.Context) error { return nil }
	handler = NewConnectHandler(service)
	blocked, err := handler.ReviewFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development"}))
	if err != nil || blocked.Msg.GetPlan().GetSupported() || blocked.Msg.GetPlan().GetState() != fullsetup.StateBlocked || len(blocked.Msg.GetPlan().GetBlockers()) != 1 || blocked.Msg.GetPlan().GetBlockers()[0].GetCode() != "active-service" || blocked.Msg.GetPlan().GetBlockers()[0].GetRecoverable() != true || blocked.Msg.GetPlan().GetBlockers()[0].GetOwner() != "managedhost" {
		t.Fatalf("blocked review = %+v, %v", blocked, err)
	}
	driver.rollbackPlan.Supported = false
	driver.rollbackPlan.State = fullsetup.StateBlocked
	driver.rollbackPlan.Blockers = []fullsetup.Blocker{{Code: "no-retained-generation", Detail: "No retained owned signed generation is available.", Owner: "releaseinstall", Recoverable: false}}
	blockedRollback, err := handler.ReviewFullSetupRollback(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRollbackRequest{}))
	if err != nil || blockedRollback.Msg.GetPlan().GetSupported() || len(blockedRollback.Msg.GetPlan().GetBlockers()) != 1 || blockedRollback.Msg.GetPlan().GetBlockers()[0].GetCode() != "no-retained-generation" {
		t.Fatalf("blocked rollback = %+v, %v", blockedRollback, err)
	}

	driver.err = &fullsetup.UnavailableError{Message: "This build has no genuine compiled release authority."}
	for name, call := range map[string]func() error{
		"upgrade review": func() error {
			_, err := handler.ReviewFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development"}))
			return err
		},
		"upgrade confirm": func() error {
			_, err := handler.ConfirmFullSetupUpgrade(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development", ReviewSha256: digest}))
			return err
		},
		"rollback review": func() error {
			_, err := handler.ReviewFullSetupRollback(t.Context(), connect.NewRequest(&managedv1.ReviewFullSetupRollbackRequest{}))
			return err
		},
		"rollback confirm": func() error {
			_, err := handler.ConfirmFullSetupRollback(t.Context(), connect.NewRequest(&managedv1.ConfirmFullSetupRollbackRequest{ReviewSha256: digest}))
			return err
		},
	} {
		t.Run("unavailable "+name, func(t *testing.T) {
			if err := call(); connect.CodeOf(err) != connect.CodeUnavailable {
				t.Fatalf("error = %v, want unavailable", err)
			}
		})
	}
}

func TestFullSetupDependencyRequiredVersionTransportAndLegacyEmpty(t *testing.T) {
	driver := fixtureDriver()
	driver.readiness = fullsetup.Readiness{
		SchemaVersion: 1, State: "installed",
		Dependencies: []fullsetup.Dependency{
			{Name: "go", RequiredBy: "development", Present: true, RequiredVersion: "1.22.0"},
			{Name: "git", RequiredBy: "development", Present: true},
		},
	}
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return nil }}
	handler := NewConnectHandler(service)

	response, err := handler.VerifyFullSetup(t.Context(), connect.NewRequest(&managedv1.VerifyFullSetupRequest{Target: "local"}))
	if err != nil {
		t.Fatal(err)
	}
	dependencies := response.Msg.GetReadiness().GetDependencies()
	if len(dependencies) != 2 || dependencies[0].GetRequiredVersion() != "1.22.0" || dependencies[1].GetName() != "git" || dependencies[1].GetRequiredVersion() != "" {
		t.Fatalf("dependency versions = %+v", dependencies)
	}
	wire, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(response.Msg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wire), `"required_version":"1.22.0"`) || strings.Count(string(wire), `"required_version"`) != 1 {
		t.Fatalf("wire required_version = %s", wire)
	}

	plan := fixtureDriver().plan
	plan.Dependencies = []fullsetup.Dependency{
		{Name: "go", RequiredBy: "development", Present: true, RequiredVersion: "1.22.0"},
		{Name: "git", RequiredBy: "development", Present: true},
	}
	mapped := dependenciesToProto(plan.Dependencies)
	if len(mapped) != 2 || mapped[0].GetRequiredVersion() != "1.22.0" || mapped[1].GetRequiredVersion() != "" {
		t.Fatalf("plan dependency versions = %+v", mapped)
	}
}

func TestGetFullSetupExposesAuthoritativeRecoveryStatus(t *testing.T) {
	driver := fixtureDriver()
	driver.inspection.Readiness = fullsetup.Readiness{SchemaVersion: 1, State: "partial", Message: "The installation is incomplete."}
	service := &fullsetup.Service{ThisComputer: computer, Driver: driver, Authorize: func(context.Context) error { return nil }}
	handler := NewConnectHandler(service)

	for name, tc := range map[string]struct {
		recovery  fullsetup.RecoveryStatus
		state     managedv1.FullSetupRecoveryState
		pending   bool
		operation string
		rollback  bool
		problem   string
	}{
		"absent": {
			recovery: fullsetup.RecoveryStatus{SchemaVersion: 1, State: fullsetup.RecoveryStateNone},
			state:    managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_NONE,
		},
		"retained": {
			recovery: fullsetup.RecoveryStatus{SchemaVersion: 1, State: fullsetup.RecoveryStateRetained, RollbackAvailable: true},
			state:    managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_RETAINED, rollback: true,
		},
		"pending upgrade after restart": {
			recovery: fullsetup.RecoveryStatus{SchemaVersion: 1, State: fullsetup.RecoveryStatePending, Pending: true, PendingOperation: "full_setup_upgrade", RollbackAvailable: true},
			state:    managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_PENDING, pending: true, operation: "full_setup_upgrade", rollback: true,
		},
		"malformed evidence problem": {
			recovery: fullsetup.RecoveryStatus{SchemaVersion: 1, State: fullsetup.RecoveryStateProblem, Problem: fullsetup.RecoveryProblemTransitionRecordUnreadable},
			state:    managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_PROBLEM, problem: fullsetup.RecoveryProblemTransitionRecordUnreadable,
		},
	} {
		t.Run(name, func(t *testing.T) {
			driver.inspection.Recovery = tc.recovery
			response, err := handler.GetFullSetup(t.Context(), connect.NewRequest(&managedv1.GetFullSetupRequest{Target: "local"}))
			if err != nil {
				t.Fatal(err)
			}
			got := response.Msg.GetRecovery()
			if got == nil || got.GetState() != tc.state || got.GetPending() != tc.pending || got.GetPendingOperation() != tc.operation || got.GetRollbackAvailable() != tc.rollback || got.GetProblem() != tc.problem {
				t.Fatalf("recovery response = %+v", got)
			}
			if response.Msg.GetReadiness().GetState() != "partial" {
				t.Fatalf("existing readiness changed: %+v", response.Msg.GetReadiness())
			}
		})
	}
}
