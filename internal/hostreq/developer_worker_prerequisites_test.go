package hostreq

import (
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func readyWindowsReleaseWorkerFacts() WindowsReleaseWorkerFacts {
	return WindowsReleaseWorkerFacts{
		Platform:           "windows",
		Architecture:       "amd64",
		BuildNumber:        WindowsSandboxMinimumBuild,
		NativeX64:          true,
		NativeX64Known:     true,
		FeatureState:       WindowsSandboxFeatureEnabled,
		PendingRebootKnown: true,
		PendingReboot:      false,
		SandboxCLI: WorkerSandboxCLIObservation{
			State:   WorkerSandboxCLIVerified,
			Path:    `C:\Windows\System32\wsb.exe`,
			Trusted: true,
		},
	}
}

func TestWindowsReleaseWorkerPlanReadyIsDeveloperOnlyAndNonMutating(t *testing.T) {
	plan := EvaluateWindowsReleaseWorkerPlan(readyWindowsReleaseWorkerFacts())
	if !plan.Overall.Ready || plan.Overall.Status != "ready" {
		t.Fatalf("overall = %+v", plan.Overall)
	}
	if !plan.DeveloperOnly || plan.Mutates {
		t.Fatalf("plan flags developer_only=%v mutates=%v", plan.DeveloperOnly, plan.Mutates)
	}
	if plan.SchemaVersion != WindowsReleaseWorkerPrerequisiteSchema {
		t.Fatalf("schema = %q", plan.SchemaVersion)
	}
	if !slices.Contains(plan.NotRequiredFor, "ordinary Cepheus installation") || !slices.Contains(plan.NotRequiredFor, "already qualified consumer desktop app installation") {
		t.Fatalf("not_required_for = %v", plan.NotRequiredFor)
	}
	if plan.Host.FirmwareFacts != "not_inferred" || len(plan.Host.UninspectedFirmwareFacts) == 0 {
		t.Fatalf("firmware facts = %+v", plan.Host)
	}
	if plan.Feature.Verdict != WindowsSandboxVerdictInstalled || !plan.Feature.Installed || !plan.Feature.Available || !plan.Feature.Known {
		t.Fatalf("feature = %+v", plan.Feature)
	}
	if plan.Size.Known || plan.Size.Bytes != nil || strings.TrimSpace(plan.Size.Reason) == "" {
		t.Fatalf("size must be honestly unknown: %+v", plan.Size)
	}
	if !plan.Verification.Ready || plan.Verification.RerunAfterReboot || !strings.Contains(plan.Verification.Command, "worker-preflight") {
		t.Fatalf("verification = %+v", plan.Verification)
	}
	if len(plan.Actions) != 0 {
		t.Fatalf("ready plan actions = %+v", plan.Actions)
	}
	if plan.Integration.TypedWindowsSetupBroker {
		t.Fatalf("unexpected typed Windows broker: %+v", plan.Integration)
	}
}

func TestWindowsReleaseWorkerPlanDistinguishesMissingFeatureFromUnknown(t *testing.T) {
	missingFacts := readyWindowsReleaseWorkerFacts()
	missingFacts.FeatureState = WindowsSandboxFeatureDisabled
	missing := EvaluateWindowsReleaseWorkerPlan(missingFacts)
	if missing.Feature.Verdict != WindowsSandboxVerdictMissing || !missing.Feature.Known || missing.Feature.Installed || !missing.Feature.Available {
		t.Fatalf("missing feature = %+v", missing.Feature)
	}
	if missing.Overall.Ready || missing.Overall.Status != "action_required" {
		t.Fatalf("missing overall = %+v", missing.Overall)
	}
	if len(missing.Actions) != 1 {
		t.Fatalf("missing actions = %+v", missing.Actions)
	}
	action := missing.Actions[0]
	if action.ID != "enable_windows_sandbox" || !action.RequiresElevation || action.Executed || !action.Idempotent || !action.RestartRequired {
		t.Fatalf("enable action = %+v", action)
	}
	if !strings.Contains(action.ScopedElevation, WindowsSandboxOptionalFeature) || !strings.Contains(action.Preview, "unknown (not estimated)") {
		t.Fatalf("action scope/preview = %+v", action)
	}
	if !strings.Contains(action.ReviewGuidance, "No typed Windows setup broker") {
		t.Fatalf("action review = %+v", action)
	}

	unknownFacts := readyWindowsReleaseWorkerFacts()
	unknownFacts.FeatureState = WindowsSandboxFeatureUnknown
	unknownFacts.FeatureReason = "DISM query refused"
	unknown := EvaluateWindowsReleaseWorkerPlan(unknownFacts)
	if unknown.Feature.Verdict != WindowsSandboxVerdictUnknown || unknown.Feature.Known || unknown.Feature.Installed || unknown.Feature.Available {
		t.Fatalf("unknown feature = %+v", unknown.Feature)
	}
	if unknown.Overall.Ready || unknown.Overall.Status != "unknown" {
		t.Fatalf("unknown overall = %+v", unknown.Overall)
	}
	if len(unknown.Actions) != 1 || unknown.Actions[0].ID != "resolve_windows_sandbox_state" || unknown.Actions[0].RequiresElevation {
		t.Fatalf("unknown actions = %+v", unknown.Actions)
	}
	if len(unknown.Overall.Blockers) == 0 || unknown.Overall.Blockers[0].BlockingReason != hostreqkit.BlockingProbeFailed {
		t.Fatalf("unknown blockers = %+v", unknown.Overall.Blockers)
	}
}

func TestWindowsReleaseWorkerPlanPayloadRemovedIsBlockedNotFetched(t *testing.T) {
	facts := readyWindowsReleaseWorkerFacts()
	facts.FeatureState = WindowsSandboxFeaturePayloadRemoved
	plan := EvaluateWindowsReleaseWorkerPlan(facts)
	if plan.Feature.Available || plan.Feature.Verdict != WindowsSandboxVerdictMissing || !plan.Feature.Known {
		t.Fatalf("feature = %+v", plan.Feature)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Disposition != "blocked" || !strings.Contains(plan.Actions[0].ReviewGuidance, "Do not fetch") {
		t.Fatalf("actions = %+v", plan.Actions)
	}
}

func TestWindowsReleaseWorkerPlanPendingRebootResumesAndVerifiesAfterReboot(t *testing.T) {
	facts := readyWindowsReleaseWorkerFacts()
	facts.FeatureState = WindowsSandboxFeatureEnablePending
	plan := EvaluateWindowsReleaseWorkerPlan(facts)
	if plan.Overall.Ready || plan.Overall.Status != "pending_reboot" || !plan.Overall.ResumeAfterReboot {
		t.Fatalf("pending overall = %+v", plan.Overall)
	}
	if plan.Feature.Verdict != WindowsSandboxVerdictPendingReboot || plan.Feature.Installed || !plan.Feature.Available {
		t.Fatalf("pending feature = %+v", plan.Feature)
	}
	if !plan.Verification.RerunAfterReboot || plan.Verification.Ready {
		t.Fatalf("verification = %+v", plan.Verification)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].ID != "resume_after_reboot" || plan.Actions[0].RequiresElevation || plan.Actions[0].Executed {
		t.Fatalf("pending actions = %+v", plan.Actions)
	}
	if len(plan.Overall.Blockers) == 0 || plan.Overall.Blockers[0].BlockingReason != hostreqkit.BlockingNeedsReboot {
		t.Fatalf("pending blockers = %+v", plan.Overall.Blockers)
	}

	postReboot := EvaluateWindowsReleaseWorkerPlan(readyWindowsReleaseWorkerFacts())
	if !postReboot.Overall.Ready || postReboot.Overall.ResumeAfterReboot || postReboot.Verification.RerunAfterReboot {
		t.Fatalf("post reboot plan = %+v", postReboot.Overall)
	}
}

func TestWindowsReleaseWorkerPlanSystemPendingRebootBlocksReady(t *testing.T) {
	facts := readyWindowsReleaseWorkerFacts()
	facts.PendingReboot = true
	facts.PendingRebootSources = []string{"session manager pending file rename operations", "component based servicing reboot pending key"}
	plan := EvaluateWindowsReleaseWorkerPlan(facts)
	if plan.Overall.Ready || plan.Overall.Status != "pending_reboot" {
		t.Fatalf("overall = %+v", plan.Overall)
	}
	if !slices.Equal(plan.PendingReboot.Sources, []string{"component based servicing reboot pending key", "session manager pending file rename operations"}) {
		t.Fatalf("sources = %v", plan.PendingReboot.Sources)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].ID != "resume_after_reboot" {
		t.Fatalf("actions = %+v", plan.Actions)
	}
}

func TestWindowsReleaseWorkerPlanUnknownPendingRebootBlocksReady(t *testing.T) {
	facts := readyWindowsReleaseWorkerFacts()
	facts.PendingRebootKnown = false
	facts.PendingRebootReason = "could not inspect session manager pending file rename operations"
	plan := EvaluateWindowsReleaseWorkerPlan(facts)
	if plan.Overall.Ready || plan.Overall.Status != "unknown" {
		t.Fatalf("overall = %+v", plan.Overall)
	}
	var ids []string
	for _, action := range plan.Actions {
		ids = append(ids, action.ID)
	}
	if !slices.Contains(ids, "resolve_pending_reboot_state") {
		t.Fatalf("actions = %+v", plan.Actions)
	}
}

func TestWindowsReleaseWorkerPlanHostSuitability(t *testing.T) {
	cases := []struct {
		name     string
		edit     func(*WindowsReleaseWorkerFacts)
		status   string
		suitable bool
		known    bool
	}{
		{name: "linux", edit: func(f *WindowsReleaseWorkerFacts) { f.Platform = "linux"; f.Architecture = "amd64" }, status: "unsupported", suitable: false, known: true},
		{name: "old build", edit: func(f *WindowsReleaseWorkerFacts) { f.BuildNumber = 22631 }, status: "unsupported", suitable: false, known: true},
		{name: "build unknown", edit: func(f *WindowsReleaseWorkerFacts) { f.BuildNumber = 0 }, status: "unknown", suitable: false, known: false},
		{name: "native unknown", edit: func(f *WindowsReleaseWorkerFacts) { f.NativeX64Known = false }, status: "unknown", suitable: false, known: false},
		{name: "wow64", edit: func(f *WindowsReleaseWorkerFacts) { f.NativeX64 = false }, status: "unsupported", suitable: false, known: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			facts := readyWindowsReleaseWorkerFacts()
			tc.edit(&facts)
			plan := EvaluateWindowsReleaseWorkerPlan(facts)
			if plan.Host.Suitable != tc.suitable || plan.Host.Known != tc.known || plan.Overall.Status != tc.status {
				t.Fatalf("host=%+v overall=%+v", plan.Host, plan.Overall)
			}
			if len(plan.Actions) == 0 || plan.Actions[0].Executed {
				t.Fatalf("actions = %+v", plan.Actions)
			}
		})
	}
}

func TestWindowsReleaseWorkerPlanSandboxCLIStates(t *testing.T) {
	cases := []struct {
		name        string
		state       WorkerSandboxCLIState
		trusted     bool
		disposition string
	}{
		{name: "not selected", state: WorkerSandboxCLINotSelected, disposition: "review_required"},
		{name: "missing", state: WorkerSandboxCLIMissing, disposition: "review_required"},
		{name: "untrusted", state: WorkerSandboxCLIUntrusted, disposition: "blocked"},
		{name: "unsupported", state: WorkerSandboxCLIUnsupported, disposition: "blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			facts := readyWindowsReleaseWorkerFacts()
			facts.SandboxCLI = WorkerSandboxCLIObservation{State: tc.state, Path: `C:\Windows\System32\wsb.exe`, Reason: "fixture reason"}
			plan := EvaluateWindowsReleaseWorkerPlan(facts)
			if plan.SandboxCLI.Trusted != tc.trusted || plan.Overall.Ready || plan.Overall.Status != "action_required" {
				t.Fatalf("cli=%+v overall=%+v", plan.SandboxCLI, plan.Overall)
			}
			var action *WorkerPrerequisiteAction
			for index := range plan.Actions {
				if plan.Actions[index].ID == "select_trusted_windows_sandbox_cli" {
					action = &plan.Actions[index]
				}
			}
			if action == nil || action.Disposition != tc.disposition || action.RequiresElevation || action.Executed {
				t.Fatalf("actions = %+v", plan.Actions)
			}
		})
	}
}

func TestWindowsReleaseWorkerPlanKnownSizeIsReportedWithoutInference(t *testing.T) {
	bytes := int64(1234)
	facts := readyWindowsReleaseWorkerFacts()
	facts.SizeKnown = true
	facts.SizeBytes = &bytes
	plan := EvaluateWindowsReleaseWorkerPlan(facts)
	if !plan.Size.Known || plan.Size.Bytes == nil || *plan.Size.Bytes != bytes {
		t.Fatalf("size = %+v", plan.Size)
	}
	facts.SizeBytes = nil
	unknown := EvaluateWindowsReleaseWorkerPlan(facts)
	if unknown.Size.Known || unknown.Size.Bytes != nil || unknown.Size.Reason == "" {
		t.Fatalf("unknown size = %+v", unknown.Size)
	}
}
