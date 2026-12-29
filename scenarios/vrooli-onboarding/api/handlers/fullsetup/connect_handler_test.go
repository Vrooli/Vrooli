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
)

type fakeDriver struct {
	sources    []fullsetup.Source
	inspection fullsetup.Inspection
	plan       fullsetup.Plan
	outcome    fullsetup.Outcome
	readiness  fullsetup.Readiness
	err        error
	reviewed   *fullsetup.Request
	confirms   []fullsetup.ConfirmRequest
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

func computer() *libraryv1.Computer { return &libraryv1.Computer{Id: "studio", Target: "local"} }

func fixtureDriver() *fakeDriver {
	digest := strings.Repeat("a", 64)
	return &fakeDriver{
		sources: []fullsetup.Source{{ID: "signed", Name: "Signed release", Detail: "fixed signed release", ReleaseURL: "https://example.test/releases"}},
		inspection: fullsetup.Inspection{
			Supported: true, Target: fullsetup.Target{OS: "linux", Arch: "amd64"}, Detail: "no full setup yet",
			Readiness: fullsetup.Readiness{SchemaVersion: 1, State: "absent", Message: "Nothing is installed yet."},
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
