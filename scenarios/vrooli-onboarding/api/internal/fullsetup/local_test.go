package fullsetup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

func TestLocalDriverMapsServerConfiguredSourceAndHomeWithoutBrowserPaths(t *testing.T) {
	home := t.TempDir()
	media := t.TempDir()
	driver := &LocalDriver{
		Home: home,
		Release: []Source{
			{ID: "signed", ReleaseURL: "https://github.com/Vrooli/Vrooli/releases/download"},
			{ID: "media", Files: media},
		},
		Anchor: func() []byte { return []byte("compiled-anchor") },
	}
	var got releaseinstall.FullSetupRequest
	driver.ReviewFn = func(_ context.Context, request releaseinstall.FullSetupRequest) (releaseinstall.FullSetupPlan, error) {
		got = request
		profile, _ := setupcontract.Resolve("production")
		return releaseinstall.FullSetupPlan{
			SchemaVersion: 1, Operation: "full_setup", Supported: true,
			Release: releaseinstall.FullSetupRelease{Version: "v1.2.3", Revision: strings.Repeat("a", 40), Publisher: "sha256:" + strings.Repeat("b", 64), ManifestSHA256: strings.Repeat("c", 64)},
			Target:  publicTarget("linux", "amd64"), Account: "person", Profile: profile,
			Location:           releaseinstall.FullSetupLocation{SourceID: "signed", ReleaseURL: "https://github.com/Vrooli/Vrooli/releases/download/v1.2.3", InstallDir: "/home/person/.vrooli/bin", SourceDir: "/home/person/.vrooli/source"},
			Selection:          releaseinstall.FullSetupSelection{Profile: "production", Environment: "production", InstallSource: true, InstallNodeBundle: true, ResourceArtifacts: true, RunSetup: true, BootstrapTools: []string{"git", "go", "node", "pnpm"}},
			Acquisition:        releaseinstall.FullSetupAcquisition{AcquiredBytes: 10, DownloadBytes: 8, LocalBytes: 0, ReuseBytes: 2, TotalBytes: 10},
			Footprint:          releaseinstall.FullSetupFootprint{SourceArchiveBytes: 100, SourceExpandedBytes: 200, InstalledBytes: 300, ReserveBytes: 50, Volumes: []releaseinstall.FullSetupVolume{{ID: "home", Uses: []string{"install"}, FreeBytes: 1000, PeakBytes: 350, ReserveBytes: 50}}, Unknowns: []releaseinstall.FullSetupUnknown{{Item: "toolchain", Why: "not installed yet"}}},
			Dependencies:       []releaseinstall.FullSetupDependency{{Name: "go", RequiredBy: "production", Present: false, Detail: "not found", RequiredVersion: "1.22.0"}},
			ApprovalBoundaries: []releaseinstall.FullSetupApprovalBoundary{{Code: "os-service", Scope: "machine", Detail: "never performed here", Included: false, RequiresSeparateApproval: true}},
			Removal:            releaseinstall.FullSetupRemoval{Owner: "cliinstall ownership ledger and CLI uninstall", SeparateApproval: true, KeepsAppData: true, Detail: "removal stays separate"},
			State:              "fresh", ReviewSHA256: strings.Repeat("d", 64),
		}, nil
	}
	service := &Service{Driver: driver}
	plan, err := service.Review(t.Context(), Request{SourceID: "signed", Version: "v1.2.3", Revision: strings.Repeat("a", 40), Publisher: "sha256:" + strings.Repeat("b", 64), Profile: "production", RunSetup: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Source.ID != "signed" || got.Source.ReleaseURL != "https://github.com/Vrooli/Vrooli/releases/download/v1.2.3" || got.Source.Files != "" {
		t.Fatalf("release request source = %+v", got.Source)
	}
	if got.Home != home || got.InstallDir != "" || got.SourceDir != "" {
		t.Fatalf("release request paths = home %q install %q source %q", got.Home, got.InstallDir, got.SourceDir)
	}
	if got.Profile != "production" || !got.RunSetup || got.NoResources || got.Version != "v1.2.3" {
		t.Fatalf("release request selection = %+v", got)
	}
	if plan.Profile != "production" || !plan.Selection.InstallSource || len(plan.Selection.BootstrapTools) != 4 || plan.Selection.SkipResourceArtifacts {
		t.Fatalf("plan profile/selection = %+v / %+v", plan.Profile, plan.Selection)
	}
	if plan.Target.OS != "linux" || plan.Release.Version != "v1.2.3" || plan.Acquisition.TotalBytes != 10 || len(plan.Footprint.Unknowns) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Dependencies) != 1 || plan.Dependencies[0].Name != "go" || plan.Dependencies[0].RequiredBy != "production" || plan.Dependencies[0].Present || plan.Dependencies[0].RequiredVersion != "1.22.0" {
		t.Fatalf("dependencies = %+v", plan.Dependencies)
	}
	if plan.Removal.Owner == "" || !plan.Removal.SeparateApproval || !plan.Removal.KeepsAppData || len(plan.ApprovalBoundaries) != 1 || plan.ApprovalBoundaries[0].Included {
		t.Fatalf("plan removal/boundaries = %+v / %+v", plan.Removal, plan.ApprovalBoundaries)
	}
	if _, err := service.Review(t.Context(), Request{SourceID: "media", Version: "v1.2.3", Profile: "development"}); err != nil {
		t.Fatal(err)
	}
	if got.Source.ID != "media" || got.Source.Files != media || got.Source.ReleaseURL != "" {
		t.Fatalf("local media source = %+v", got.Source)
	}
}

func TestConfirmPassesDigestAndKeepsPartialOutcomeForRetry(t *testing.T) {
	home := t.TempDir()
	digest := strings.Repeat("e", 64)
	driver := &LocalDriver{
		Home:    home,
		Release: []Source{{ID: "signed", ReleaseURL: "https://example.test/releases/"}},
		Anchor:  func() []byte { return []byte("compiled-anchor") },
	}
	profile, _ := setupcontract.Resolve("development")
	calls := 0
	driver.ConfirmFn = func(_ context.Context, request releaseinstall.FullSetupRequest, review string) (releaseinstall.FullSetupOutcome, error) {
		calls++
		if request.Source.ReleaseURL != "https://example.test/releases/v1.2.3" || request.Home != home || review != digest {
			t.Fatalf("confirm request = %+v digest %q", request, review)
		}
		outcome := releaseinstall.FullSetupOutcome{
			Plan: releaseinstall.FullSetupPlan{
				SchemaVersion: 1, Operation: "full_setup", Supported: true,
				Release: releaseinstall.FullSetupRelease{Version: "v1.2.3", Revision: strings.Repeat("a", 40), ManifestSHA256: strings.Repeat("c", 64)},
				Account: "person", Profile: profile, State: "fresh", ReviewSHA256: digest,
			},
			Result:      releaseinstall.Result{InstallDir: "/home/person/.vrooli/bin", BinaryPath: "/home/person/.vrooli/bin/vrooli", SourceRoot: "/home/person/.vrooli/source", ReceiptPath: "/home/person/.vrooli/release.json"},
			ReceiptPath: "/home/person/.vrooli/release.json", SetupRan: true,
		}
		if calls == 1 {
			outcome.SetupExitCode = 7
			outcome.Verification = releaseinstall.FullSetupReadiness{SchemaVersion: 1, State: "installed", FullHost: false, Ready: false, MissingDependencies: []string{"go"}, Message: "required tools are still missing: go"}
			outcome.Message = "The full setup did not complete. Retry the same reviewed plan to recover installed files."
			return outcome, errors.New("vrooli setup exited 7")
		}
		outcome.Verification = releaseinstall.FullSetupReadiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true}
		outcome.Complete = true
		outcome.Message = "Installed the reviewed full local Vrooli host with the recorded profile."
		return outcome, nil
	}
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return nil }}
	first, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "development"}, ReviewSHA256: digest})
	if err != nil {
		t.Fatalf("partial confirm returned error: %v", err)
	}
	if first.Complete || first.Verification.Ready || first.SetupExitCode != 7 || len(first.Verification.MissingDependencies) != 1 || first.Message == "" {
		t.Fatalf("partial outcome = %+v", first)
	}
	second, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.3", Profile: "development"}, ReviewSHA256: digest})
	if err != nil || !second.Complete || !second.Verification.FullHost || calls != 2 {
		t.Fatalf("retry outcome = %+v, err %v, calls %d", second, err, calls)
	}
	if second.Result.Release.Version != "v1.2.3" || second.Result.BinaryPath == "" || second.ReceiptPath == "" {
		t.Fatalf("retry result = %+v", second.Result)
	}
}

func TestVerifyMapsRemovalCompatibilityChecksAndDependencies(t *testing.T) {
	home := t.TempDir()
	driver := &LocalDriver{
		Home: home, Release: []Source{{ID: "signed", ReleaseURL: "https://example.test/releases"}},
		Anchor: func() []byte { return []byte("compiled-anchor") },
	}
	driver.VerifyFn = func(_ context.Context, gotHome string) (releaseinstall.FullSetupReadiness, error) {
		if gotHome != home {
			t.Fatalf("verify home = %q", gotHome)
		}
		return releaseinstall.FullSetupReadiness{
			SchemaVersion: 1, State: "installed", FullHost: false, Ready: false, Account: "person",
			Version: "v1.2.3", Revision: strings.Repeat("a", 40), Profile: "development",
			InstallDir: "/home/person/.vrooli/bin", BinaryPath: "/home/person/.vrooli/bin/vrooli", SourceRoot: "/home/person/.vrooli/source", ReceiptPath: "/home/person/.vrooli/release.json",
			Checks:              []releaseinstall.FullSetupCheck{{ID: "source", Label: "Source tree", Required: true, OK: true, Detail: "go.mod and pointer match"}},
			Dependencies:        []releaseinstall.FullSetupDependency{{Name: "go", RequiredBy: "development", Present: false, RequiredVersion: "1.22.0"}, {Name: "git", RequiredBy: "development", Present: true}},
			MissingDependencies: []string{"go"},
			ApprovalBoundaries:  []releaseinstall.FullSetupApprovalBoundary{{Code: "reboot", Scope: "machine", Detail: "never performed", RequiresSeparateApproval: true}},
			Removal:             releaseinstall.FullSetupRemovalReadiness{Owner: "cliinstall ownership ledger and CLI uninstall", Compatible: false, MissingOwnership: []string{"/home/person/.vrooli/source"}, Detail: "ownership incomplete"},
			Message:             "Installed files are intact; required tools are missing: go",
		}, nil
	}
	inspection, err := driver.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	readiness, err := driver.Verify(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !inspection.Supported || inspection.Readiness.State != "installed" || readiness.State != "installed" || readiness.FullHost || readiness.Ready {
		t.Fatalf("inspection = %+v readiness = %+v", inspection, readiness)
	}
	if len(readiness.MissingDependencies) != 1 || readiness.MissingDependencies[0] != "go" || readiness.Removal.Compatible || len(readiness.Removal.MissingOwnership) != 1 || readiness.Removal.Owner == "" {
		t.Fatalf("readiness dependencies/removal = %+v / %+v", readiness.MissingDependencies, readiness.Removal)
	}
	if len(readiness.Dependencies) != 2 || readiness.Dependencies[0].RequiredVersion != "1.22.0" || readiness.Dependencies[1].Name != "git" || readiness.Dependencies[1].RequiredVersion != "" {
		t.Fatalf("readiness dependency versions = %+v", readiness.Dependencies)
	}
	if len(readiness.Checks) != 1 || !readiness.Checks[0].OK || len(readiness.ApprovalBoundaries) != 1 || readiness.ApprovalBoundaries[0].Included {
		t.Fatalf("readiness checks/boundaries = %+v / %+v", readiness.Checks, readiness.ApprovalBoundaries)
	}
}

func publicTarget(os, arch string) publicbundle.Target {
	return publicbundle.Target{OS: os, Arch: arch}
}

func TestLocalDriverMapsUpgradeAndRollbackBindings(t *testing.T) {
	home := t.TempDir()
	profile, _ := setupcontract.Resolve("development")
	upgradeDigest := strings.Repeat("7", 64)
	rollbackDigest := strings.Repeat("8", 64)
	driver := &LocalDriver{
		Home: home, Release: []Source{{ID: "signed", ReleaseURL: "https://example.test/releases"}},
		Anchor: func() []byte { return []byte("compiled-anchor") },
	}
	from := releaseinstall.FullSetupRelease{Version: "v1.2.3", Revision: strings.Repeat("a", 40), Channel: "release", ManifestSHA256: strings.Repeat("c", 64)}
	to := releaseinstall.FullSetupRelease{Version: "v1.2.4", Revision: strings.Repeat("b", 40), Channel: "release", ManifestSHA256: strings.Repeat("d", 64)}
	driver.ReviewUpgradeFn = func(_ context.Context, request releaseinstall.FullSetupRequest) (releaseinstall.FullSetupTransitionPlan, error) {
		if request.Source.ReleaseURL != "https://example.test/releases/v1.2.4" || request.Home != home || request.Profile != "development" || request.Version != "v1.2.4" {
			t.Fatalf("upgrade review request = %+v", request)
		}
		return releaseinstall.FullSetupTransitionPlan{
			SchemaVersion: 1, Operation: "full_setup_upgrade", Supported: true, State: "fresh",
			From: from, Release: to, Target: publicTarget("linux", "amd64"), Account: "person", Profile: profile,
			Location:           releaseinstall.FullSetupLocation{SourceID: "signed", ReleaseURL: "https://example.test/releases/v1.2.4", InstallDir: "/home/person/.vrooli/bin", SourceDir: "/home/person/.vrooli/source"},
			Selection:          releaseinstall.FullSetupSelection{Profile: "development", Environment: "development", InstallSource: true, InstallNodeBundle: true, ResourceArtifacts: true, RunSetup: true, BootstrapTools: []string{"git", "go", "node", "pnpm"}},
			CurrentGeneration:  releaseinstall.FullSetupGenerationRef{ManifestSHA256: from.ManifestSHA256, Version: "v1.2.3", Profile: "development", SourceTreeDigest: strings.Repeat("1", 64), Bytes: 100},
			RetainedGeneration: releaseinstall.FullSetupGenerationRef{ManifestSHA256: to.ManifestSHA256, Version: "v1.2.4", Profile: "development", SourceTreeDigest: strings.Repeat("2", 64), Bytes: 200},
			Blockers:           []releaseinstall.FullSetupBlocker{{Code: "active-service", Detail: "stop the service first", Owner: "managedhost", Recoverable: true}},
			ReviewSHA256:       upgradeDigest,
		}, nil
	}
	var upgradeConfirmCalls int
	driver.ConfirmUpgradeFn = func(_ context.Context, request releaseinstall.FullSetupRequest, digest string) (releaseinstall.FullSetupTransitionOutcome, error) {
		upgradeConfirmCalls++
		if digest != upgradeDigest || request.Source.ReleaseURL != "https://example.test/releases/v1.2.4" || request.Home != home {
			t.Fatalf("upgrade confirm request = %+v digest %q", request, digest)
		}
		outcome := releaseinstall.FullSetupTransitionOutcome{
			Plan: releaseinstall.FullSetupTransitionPlan{
				SchemaVersion: 1, Operation: "full_setup_upgrade", Supported: true, Profile: profile,
				From: from, Release: to, Account: "person", ReviewSHA256: upgradeDigest,
				CurrentGeneration:  releaseinstall.FullSetupGenerationRef{ManifestSHA256: from.ManifestSHA256, Version: "v1.2.3"},
				RetainedGeneration: releaseinstall.FullSetupGenerationRef{ManifestSHA256: to.ManifestSHA256, Version: "v1.2.4"},
			},
			Result:      releaseinstall.Result{InstallDir: "/home/person/.vrooli/bin", BinaryPath: "/home/person/.vrooli/bin/vrooli", SourceRoot: "/home/person/.vrooli/source", ReceiptPath: "/home/person/.vrooli/release.json"},
			ReceiptPath: "/home/person/.vrooli/release.json",
		}
		if upgradeConfirmCalls == 1 {
			outcome.Verification = releaseinstall.FullSetupReadiness{SchemaVersion: 1, State: "installed", FullHost: false, Ready: false, MissingDependencies: []string{"go"}, Message: "required tools are still missing: go"}
			outcome.Message = "The upgraded full setup did not verify ready. Review rollback to the retained verified generation."
			return outcome, errors.New("upgraded full setup not ready")
		}
		outcome.Verification = releaseinstall.FullSetupReadiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true}
		outcome.Complete = true
		outcome.Message = "Upgraded the verified full local Vrooli host to the reviewed signed release and retained its previous known-good generation."
		return outcome, nil
	}
	service := &Service{Driver: driver, Authorize: func(context.Context) error { return nil }}
	upgrade, err := service.ReviewUpgrade(t.Context(), Request{SourceID: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true})
	if err != nil {
		t.Fatal(err)
	}
	if upgrade.Operation != "full_setup_upgrade" || upgrade.From.Version != "v1.2.3" || upgrade.Release.Version != "v1.2.4" || upgrade.Profile != "development" || !upgrade.Selection.InstallSource || len(upgrade.Selection.BootstrapTools) != 4 {
		t.Fatalf("upgrade plan mapping = %+v", upgrade)
	}
	if upgrade.CurrentGeneration.Version != "v1.2.3" || upgrade.RetainedGeneration.Version != "v1.2.4" || upgrade.CurrentGeneration.SourceTreeDigest == "" || len(upgrade.Blockers) != 1 || upgrade.Blockers[0].Code != "active-service" {
		t.Fatalf("upgrade generations/blockers = %+v / %+v", upgrade.CurrentGeneration, upgrade.Blockers)
	}
	partial, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true}, ReviewSHA256: upgradeDigest})
	if err != nil || partial.Complete || partial.Verification.Ready || len(partial.Verification.MissingDependencies) != 1 || partial.Message == "" {
		t.Fatalf("partial upgrade = %+v, %v", partial, err)
	}
	complete, err := service.ConfirmUpgrade(t.Context(), ConfirmRequest{Request: Request{SourceID: "signed", Version: "v1.2.4", Profile: "development", RunSetup: true}, ReviewSHA256: upgradeDigest})
	if err != nil || !complete.Complete || !complete.Verification.FullHost || complete.Result.Release.Version != "v1.2.4" || upgradeConfirmCalls != 2 {
		t.Fatalf("complete upgrade = %+v, %v, calls %d", complete, err, upgradeConfirmCalls)
	}

	var rollbackReviewCalls, rollbackConfirmCalls int
	driver.ReviewRollbackFn = func(_ context.Context, gotHome string) (releaseinstall.FullSetupTransitionPlan, error) {
		rollbackReviewCalls++
		if gotHome != home {
			t.Fatalf("rollback review home = %q", gotHome)
		}
		return releaseinstall.FullSetupTransitionPlan{
			SchemaVersion: 1, Operation: "full_setup_rollback", Supported: true, State: "fresh",
			From: to, Release: from, Target: publicTarget("linux", "amd64"), Account: "person", Profile: profile,
			CurrentGeneration:  releaseinstall.FullSetupGenerationRef{ManifestSHA256: to.ManifestSHA256, Version: "v1.2.4"},
			RetainedGeneration: releaseinstall.FullSetupGenerationRef{ManifestSHA256: from.ManifestSHA256, Version: "v1.2.3"},
			ReviewSHA256:       rollbackDigest,
		}, nil
	}
	driver.ConfirmRollbackFn = func(_ context.Context, gotHome, digest string) (releaseinstall.FullSetupTransitionOutcome, error) {
		rollbackConfirmCalls++
		if gotHome != home || digest != rollbackDigest {
			t.Fatalf("rollback confirm home=%q digest=%q", gotHome, digest)
		}
		return releaseinstall.FullSetupTransitionOutcome{
			Plan: releaseinstall.FullSetupTransitionPlan{
				SchemaVersion: 1, Operation: "full_setup_rollback", Supported: true, Profile: profile,
				From: to, Release: from, Account: "person", ReviewSHA256: rollbackDigest,
				CurrentGeneration:  releaseinstall.FullSetupGenerationRef{ManifestSHA256: to.ManifestSHA256, Version: "v1.2.4"},
				RetainedGeneration: releaseinstall.FullSetupGenerationRef{ManifestSHA256: from.ManifestSHA256, Version: "v1.2.3"},
			},
			Result:       releaseinstall.Result{InstallDir: "/home/person/.vrooli/bin", BinaryPath: "/home/person/.vrooli/bin/vrooli", SourceRoot: "/home/person/.vrooli/source", ReceiptPath: "/home/person/.vrooli/release.json"},
			ReceiptPath:  "/home/person/.vrooli/release.json",
			Verification: releaseinstall.FullSetupReadiness{SchemaVersion: 1, State: "ready", FullHost: true, Ready: true},
			Complete:     true,
			Message:      "Restored the retained verified full local Vrooli host from the reviewed signed generation.",
		}, nil
	}
	rollback, err := service.ReviewRollback(t.Context())
	if err != nil || rollback.Operation != "full_setup_rollback" || rollback.Release.Version != "v1.2.3" || rollback.ReviewSHA256 != rollbackDigest || rollbackReviewCalls != 1 {
		t.Fatalf("rollback review = %+v, %v", rollback, err)
	}
	restored, err := service.ConfirmRollback(t.Context(), TransitionConfirmRequest{ReviewSHA256: rollbackDigest})
	if err != nil || !restored.Complete || !restored.Verification.FullHost || restored.Result.Release.Version != "v1.2.3" || rollbackConfirmCalls != 1 {
		t.Fatalf("rollback confirm = %+v, %v", restored, err)
	}
}

func TestLocalDriverInspectIncludesRecoveryStatusWithoutChangingReadiness(t *testing.T) {
	home := t.TempDir()
	driver := &LocalDriver{
		Home: home, Release: []Source{{ID: "signed", ReleaseURL: "https://example.test/releases"}},
		Anchor: func() []byte { return []byte("compiled-anchor") },
	}
	driver.VerifyFn = func(context.Context, string) (releaseinstall.FullSetupReadiness, error) {
		return releaseinstall.FullSetupReadiness{SchemaVersion: 1, State: "partial", Message: "The installation is incomplete."}, nil
	}
	inspection, err := driver.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if inspection.Readiness.State != "partial" || inspection.Readiness.Message == "" {
		t.Fatalf("readiness = %+v", inspection.Readiness)
	}
	if inspection.Recovery.State != RecoveryStateNone || inspection.Recovery.Pending || inspection.Recovery.RollbackAvailable || inspection.Recovery.Problem != "" {
		t.Fatalf("absent recovery = %+v", inspection.Recovery)
	}
}
