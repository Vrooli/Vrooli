package hostreq

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

const (
	// WindowsReleaseWorkerPrerequisiteSchema identifies the developer-only
	// prerequisite contract for the native Windows desktop release worker.
	// Ordinary installations and already-qualified consumer apps do not consume
	// this contract.
	WindowsReleaseWorkerPrerequisiteSchema = "windows-release-worker-prerequisites/v1"

	// WindowsSandboxOptionalFeature is the Windows optional feature that
	// provides Windows Sandbox. The owner is setup/hostreq; this plan never
	// activates it.
	WindowsSandboxOptionalFeature = "Containers-DisposableClientVM"

	// WindowsSandboxMinimumBuild is Windows 11 24H2, the first release whose
	// Sandbox CLI is used by the native release worker.
	WindowsSandboxMinimumBuild = 26100
)

// WindowsSandboxFeatureState is the read-only optional-feature observation.
type WindowsSandboxFeatureState string

const (
	WindowsSandboxFeatureEnabled        WindowsSandboxFeatureState = "enabled"
	WindowsSandboxFeatureDisabled       WindowsSandboxFeatureState = "disabled"
	WindowsSandboxFeatureEnablePending  WindowsSandboxFeatureState = "enable_pending"
	WindowsSandboxFeatureDisablePending WindowsSandboxFeatureState = "disable_pending"
	WindowsSandboxFeaturePayloadRemoved WindowsSandboxFeatureState = "disabled_payload_removed"
	WindowsSandboxFeatureUnknown        WindowsSandboxFeatureState = "unknown"
	WindowsSandboxFeatureUnsupported    WindowsSandboxFeatureState = "unsupported"
)

// WindowsSandboxFeatureVerdict is the queryable missing/unknown distinction.
type WindowsSandboxFeatureVerdict string

const (
	WindowsSandboxVerdictInstalled     WindowsSandboxFeatureVerdict = "installed"
	WindowsSandboxVerdictMissing       WindowsSandboxFeatureVerdict = "missing"
	WindowsSandboxVerdictPendingReboot WindowsSandboxFeatureVerdict = "pending_reboot"
	WindowsSandboxVerdictUnknown       WindowsSandboxFeatureVerdict = "unknown"
	WindowsSandboxVerdictUnsupported   WindowsSandboxFeatureVerdict = "unsupported"
)

// WindowsSandboxFeatureObservation is derived only from a typed host probe.
type WindowsSandboxFeatureObservation struct {
	Name      string                       `json:"name"`
	State     WindowsSandboxFeatureState   `json:"state"`
	Verdict   WindowsSandboxFeatureVerdict `json:"verdict"`
	Installed bool                         `json:"installed"`
	Available bool                         `json:"available"`
	Known     bool                         `json:"known"`
	Reason    string                       `json:"reason,omitempty"`
}

// WorkerPendingRebootObservation reports only inspected registry evidence.
type WorkerPendingRebootObservation struct {
	Known   bool     `json:"known"`
	Pending bool     `json:"pending"`
	Sources []string `json:"sources,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// WorkerSandboxCLIState is the WSB executable trust state.
type WorkerSandboxCLIState string

const (
	WorkerSandboxCLIVerified    WorkerSandboxCLIState = "verified"
	WorkerSandboxCLINotSelected WorkerSandboxCLIState = "not_selected"
	WorkerSandboxCLIMissing     WorkerSandboxCLIState = "missing"
	WorkerSandboxCLIUntrusted   WorkerSandboxCLIState = "untrusted"
	WorkerSandboxCLIUnsupported WorkerSandboxCLIState = "unsupported"
)

// WorkerSandboxCLIObservation is produced by the same path and publisher
// validation used by the worker before it starts a session.
type WorkerSandboxCLIObservation struct {
	State   WorkerSandboxCLIState `json:"state"`
	Path    string                `json:"path,omitempty"`
	Trusted bool                  `json:"trusted"`
	Reason  string                `json:"reason,omitempty"`
}

// WorkerHostSuitability is the native worker host gate. Virtualization
// firmware, Hyper-V enablement, and other unsupported firmware facts are
// deliberately not inferred.
type WorkerHostSuitability struct {
	Platform                 string   `json:"platform"`
	Architecture             string   `json:"architecture"`
	BuildNumber              uint32   `json:"build_number,omitempty"`
	MinimumBuild             uint32   `json:"minimum_build"`
	NativeX64                bool     `json:"native_x64"`
	NativeX64Known           bool     `json:"native_x64_known"`
	Suitable                 bool     `json:"suitable"`
	Known                    bool     `json:"known"`
	Reasons                  []string `json:"reasons,omitempty"`
	FirmwareFacts            string   `json:"firmware_facts"`
	UninspectedFirmwareFacts []string `json:"uninspected_firmware_facts,omitempty"`
}

// WorkerSizeObservation never guesses an optional-feature payload size.
type WorkerSizeObservation struct {
	Known  bool   `json:"known"`
	Bytes  *int64 `json:"bytes,omitempty"`
	Reason string `json:"reason"`
}

// WindowsReleaseWorkerFacts is the raw read-only input to the pure plan
// evaluator. Probes own collection; this package owns the contract.
type WindowsReleaseWorkerFacts struct {
	Platform             string
	Architecture         string
	BuildNumber          uint32
	NativeX64            bool
	NativeX64Known       bool
	FeatureState         WindowsSandboxFeatureState
	FeatureReason        string
	PendingRebootKnown   bool
	PendingReboot        bool
	PendingRebootSources []string
	PendingRebootReason  string
	SandboxCLI           WorkerSandboxCLIObservation
	SizeKnown            bool
	SizeBytes            *int64
	SizeReason           string
	BrokerSupported      bool
	BrokerReason         string
}

// WorkerPrerequisiteBlocker names one unchecked readiness condition.
type WorkerPrerequisiteBlocker struct {
	Name           string                    `json:"name"`
	Reason         string                    `json:"reason"`
	BlockingReason hostreqkit.BlockingReason `json:"blocking_reason,omitempty"`
}

// WorkerPrerequisiteAction is review/action guidance only. Preflight executes
// none of these actions and never introduces an elevation path.
type WorkerPrerequisiteAction struct {
	ID                string `json:"id"`
	Disposition       string `json:"disposition"`
	Summary           string `json:"summary"`
	Preview           string `json:"preview,omitempty"`
	RequiresElevation bool   `json:"requires_elevation"`
	ScopedElevation   string `json:"scoped_elevation,omitempty"`
	RestartRequired   bool   `json:"restart_required"`
	Idempotent        bool   `json:"idempotent"`
	Executed          bool   `json:"executed"`
	ReviewGuidance    string `json:"review_guidance,omitempty"`
	Verify            string `json:"verify,omitempty"`
}

// WindowsReleaseWorkerIntegration names the owner boundary for a future typed
// mutation path. The preflight never crosses it.
type WindowsReleaseWorkerIntegration struct {
	RequirementOwner        string `json:"requirement_owner"`
	WorkerOwner             string `json:"worker_owner"`
	MutationOwner           string `json:"mutation_owner"`
	TypedWindowsSetupBroker bool   `json:"typed_windows_setup_broker"`
	BrokerReason            string `json:"broker_reason"`
	IntegrationPoint        string `json:"integration_point"`
}

// WindowsReleaseWorkerVerification describes the rerunnable ready check.
type WindowsReleaseWorkerVerification struct {
	Ready                  bool     `json:"ready"`
	Command                string   `json:"command"`
	RerunAfterReboot       bool     `json:"rerun_after_reboot"`
	PostRebootVerification string   `json:"post_reboot_verification"`
	ReadyCriteria          []string `json:"ready_criteria"`
}

// WindowsReleaseWorkerOverall is the queryable verdict.
type WindowsReleaseWorkerOverall struct {
	Ready             bool                        `json:"ready"`
	Status            string                      `json:"status"`
	Blockers          []WorkerPrerequisiteBlocker `json:"blockers,omitempty"`
	ResumeAfterReboot bool                        `json:"resume_after_reboot"`
}

// WindowsReleaseWorkerPlan is the reusable developer-only prerequisite plan.
type WindowsReleaseWorkerPlan struct {
	SchemaVersion  string                           `json:"schema_version"`
	Plan           string                           `json:"plan"`
	DeveloperOnly  bool                             `json:"developer_only"`
	AppliesTo      []string                         `json:"applies_to"`
	NotRequiredFor []string                         `json:"not_required_for"`
	Mutates        bool                             `json:"mutates"`
	Host           WorkerHostSuitability            `json:"host"`
	Feature        WindowsSandboxFeatureObservation `json:"feature"`
	PendingReboot  WorkerPendingRebootObservation   `json:"pending_reboot"`
	SandboxCLI     WorkerSandboxCLIObservation      `json:"sandbox_cli"`
	Size           WorkerSizeObservation            `json:"size"`
	Overall        WindowsReleaseWorkerOverall      `json:"overall"`
	Actions        []WorkerPrerequisiteAction       `json:"actions"`
	Integration    WindowsReleaseWorkerIntegration  `json:"integration"`
	Verification   WindowsReleaseWorkerVerification `json:"verification"`
}

// EvaluateWindowsReleaseWorkerPlan computes the prerequisite verdict from
// read-only observations. It has no filesystem, process, or network effects.
func EvaluateWindowsReleaseWorkerPlan(facts WindowsReleaseWorkerFacts) WindowsReleaseWorkerPlan {
	plan := WindowsReleaseWorkerPlan{
		SchemaVersion:  WindowsReleaseWorkerPrerequisiteSchema,
		Plan:           "windows-native-app-release-qualification-worker-prerequisites",
		DeveloperOnly:  true,
		AppliesTo:      []string{"windows-native-app-release-qualification-worker"},
		NotRequiredFor: []string{"ordinary Cepheus installation", "already qualified consumer desktop app installation"},
		Mutates:        false,
	}
	plan.Host = evaluateWorkerHost(facts)
	plan.Feature = evaluateWindowsSandboxFeature(facts.FeatureState, facts.FeatureReason)
	plan.PendingReboot = WorkerPendingRebootObservation{
		Known:   facts.PendingRebootKnown,
		Pending: facts.PendingRebootKnown && facts.PendingReboot,
		Sources: sortedCopy(facts.PendingRebootSources),
		Reason:  strings.TrimSpace(facts.PendingRebootReason),
	}
	plan.SandboxCLI = normalizeWorkerSandboxCLI(facts.SandboxCLI)
	plan.Size = evaluateWorkerSize(facts)

	blockers := workerBlockers(plan)
	status := workerOverallStatus(plan, blockers)
	plan.Overall = WindowsReleaseWorkerOverall{
		Ready:             len(blockers) == 0,
		Status:            status,
		Blockers:          blockers,
		ResumeAfterReboot: status == "pending_reboot",
	}
	plan.Actions = workerActions(plan, status)
	plan.Integration = WindowsReleaseWorkerIntegration{
		RequirementOwner:        "internal/hostreq (typed plan and verdict)",
		WorkerOwner:             "internal/apppackage (Windows probe and WSB trust) + cmd/vrooli-app-check",
		MutationOwner:           "internal/hostreqkit + internal/setup (future developer-scoped handler and Apply)",
		TypedWindowsSetupBroker: facts.BrokerSupported,
		BrokerReason:            strings.TrimSpace(facts.BrokerReason),
		IntegrationPoint:        "Add a developer-scoped Windows Sandbox handler under internal/hostreqkit and select it only for the release-worker scope. Route its single Apply through an official typed Windows setup broker. internal/privilegebroker is Linux/systemd only today, so preflight never elevates and this plan exposes review guidance instead of a custom elevation path.",
	}
	plan.Verification = WindowsReleaseWorkerVerification{
		Ready:                  plan.Overall.Ready,
		Command:                "vrooli-app-check worker-preflight --windows-sandbox <absolute path to signed Microsoft wsb.exe>",
		RerunAfterReboot:       plan.Overall.ResumeAfterReboot,
		PostRebootVerification: "Restart only when the operator approves it, then rerun the same preflight. It is ready only when the feature is enabled, no pending reboot remains, the host is suitable, and the selected wsb.exe is verified.",
		ReadyCriteria: []string{
			"native x64 Windows 11 24H2 (build 26100) or later",
			"Windows Sandbox optional feature Containers-DisposableClientVM is enabled",
			"no pending reboot is observed",
			"wsb.exe passes the worker path and Microsoft publisher verification",
		},
	}
	return plan
}

func evaluateWorkerHost(facts WindowsReleaseWorkerFacts) WorkerHostSuitability {
	host := WorkerHostSuitability{
		Platform:       strings.ToLower(strings.TrimSpace(facts.Platform)),
		Architecture:   strings.ToLower(strings.TrimSpace(facts.Architecture)),
		BuildNumber:    facts.BuildNumber,
		MinimumBuild:   WindowsSandboxMinimumBuild,
		NativeX64:      facts.NativeX64,
		NativeX64Known: facts.NativeX64Known,
		FirmwareFacts:  "not_inferred",
		UninspectedFirmwareFacts: []string{
			"virtualization firmware support is not inferred",
			"Hyper-V enablement is not inferred; the Sandbox launcher remains authoritative",
		},
	}
	if host.Platform != string(hostreqspec.PlatformWindows) {
		host.Known = true
		host.Reasons = append(host.Reasons, fmt.Sprintf("requires native Windows 11 24H2 or later; current platform is %q", host.Platform))
		return host
	}
	if host.BuildNumber == 0 {
		host.Reasons = append(host.Reasons, "Windows build number could not be observed")
		return host
	}
	if host.BuildNumber < WindowsSandboxMinimumBuild {
		host.Known = true
		host.Reasons = append(host.Reasons, fmt.Sprintf("requires Windows 11 24H2 (build %d) or later; host build is %d", WindowsSandboxMinimumBuild, host.BuildNumber))
		return host
	}
	if !host.NativeX64Known {
		host.Reasons = append(host.Reasons, "native x64 process architecture could not be observed")
		return host
	}
	host.Known = true
	if !host.NativeX64 {
		host.Reasons = append(host.Reasons, "requires a native x64 Windows process (not WOW64 or another architecture)")
		return host
	}
	host.Suitable = true
	return host
}

func evaluateWindowsSandboxFeature(state WindowsSandboxFeatureState, reason string) WindowsSandboxFeatureObservation {
	observation := WindowsSandboxFeatureObservation{
		Name:   WindowsSandboxOptionalFeature,
		State:  state,
		Reason: strings.TrimSpace(reason),
	}
	switch state {
	case WindowsSandboxFeatureEnabled:
		observation.Verdict = WindowsSandboxVerdictInstalled
		observation.Installed = true
		observation.Available = true
		observation.Known = true
	case WindowsSandboxFeatureDisabled:
		observation.Verdict = WindowsSandboxVerdictMissing
		observation.Available = true
		observation.Known = true
	case WindowsSandboxFeaturePayloadRemoved:
		observation.Verdict = WindowsSandboxVerdictMissing
		observation.Available = false
		observation.Known = true
	case WindowsSandboxFeatureEnablePending:
		observation.Verdict = WindowsSandboxVerdictPendingReboot
		observation.Available = true
		observation.Known = true
	case WindowsSandboxFeatureDisablePending:
		observation.Verdict = WindowsSandboxVerdictPendingReboot
		observation.Installed = true
		observation.Available = true
		observation.Known = true
	case WindowsSandboxFeatureUnsupported:
		observation.Verdict = WindowsSandboxVerdictUnsupported
		observation.State = WindowsSandboxFeatureUnsupported
	default:
		observation.State = WindowsSandboxFeatureUnknown
		observation.Verdict = WindowsSandboxVerdictUnknown
	}
	return observation
}

func normalizeWorkerSandboxCLI(input WorkerSandboxCLIObservation) WorkerSandboxCLIObservation {
	out := WorkerSandboxCLIObservation{State: input.State, Path: strings.TrimSpace(input.Path), Trusted: false, Reason: strings.TrimSpace(input.Reason)}
	switch input.State {
	case WorkerSandboxCLIVerified:
		out.Trusted = true
	case WorkerSandboxCLINotSelected, WorkerSandboxCLIMissing, WorkerSandboxCLIUntrusted, WorkerSandboxCLIUnsupported:
	default:
		out.State = WorkerSandboxCLINotSelected
		if out.Reason == "" {
			out.Reason = "no Windows Sandbox executable was selected"
		}
	}
	return out
}

func evaluateWorkerSize(facts WindowsReleaseWorkerFacts) WorkerSizeObservation {
	if facts.SizeKnown && facts.SizeBytes != nil && *facts.SizeBytes >= 0 {
		size := *facts.SizeBytes
		return WorkerSizeObservation{Known: true, Bytes: &size, Reason: "reported by a typed host measurement"}
	}
	reason := strings.TrimSpace(facts.SizeReason)
	if reason == "" {
		reason = "Windows optional-feature payload size is not reported by this read-only preflight; no download or disk-space estimate is assumed"
	}
	return WorkerSizeObservation{Known: false, Reason: reason}
}

func workerBlockers(plan WindowsReleaseWorkerPlan) []WorkerPrerequisiteBlocker {
	var blockers []WorkerPrerequisiteBlocker
	add := func(name, reason string, kind hostreqkit.BlockingReason) {
		blockers = append(blockers, WorkerPrerequisiteBlocker{Name: name, Reason: reason, BlockingReason: kind})
	}
	if !plan.Host.Known {
		add("host_suitability", strings.Join(plan.Host.Reasons, "; "), hostreqkit.BlockingProbeFailed)
	} else if !plan.Host.Suitable {
		add("host_suitability", strings.Join(plan.Host.Reasons, "; "), hostreqkit.BlockingPrerequisiteMissing)
	}
	switch plan.Feature.Verdict {
	case WindowsSandboxVerdictInstalled:
	case WindowsSandboxVerdictMissing:
		reason := "Windows Sandbox optional feature is missing or disabled"
		if !plan.Feature.Available {
			reason = "Windows Sandbox optional feature payload is not present locally"
		}
		if plan.Feature.Reason != "" {
			reason += ": " + plan.Feature.Reason
		}
		add("windows_sandbox_feature", reason, hostreqkit.BlockingManual)
	case WindowsSandboxVerdictPendingReboot:
		add("windows_sandbox_feature", "Windows Sandbox feature change is waiting for a restart", hostreqkit.BlockingNeedsReboot)
	case WindowsSandboxVerdictUnsupported:
		add("windows_sandbox_feature", defaultReason(plan.Feature.Reason, "Windows Sandbox is unavailable on this platform"), hostreqkit.BlockingManual)
	default:
		add("windows_sandbox_feature", defaultReason(plan.Feature.Reason, "Windows Sandbox feature state is unknown; do not treat it as missing"), hostreqkit.BlockingProbeFailed)
	}
	switch {
	case !plan.PendingReboot.Known:
		add("pending_reboot", defaultReason(plan.PendingReboot.Reason, "pending reboot state is unknown"), hostreqkit.BlockingProbeFailed)
	case plan.PendingReboot.Pending:
		add("pending_reboot", "restart is required before the worker can be verified", hostreqkit.BlockingNeedsReboot)
	}
	if !plan.SandboxCLI.Trusted {
		reason := defaultReason(plan.SandboxCLI.Reason, "selected Windows Sandbox executable is not verified")
		add("windows_sandbox_cli", reason, hostreqkit.BlockingManual)
	}
	return blockers
}

func workerOverallStatus(plan WindowsReleaseWorkerPlan, blockers []WorkerPrerequisiteBlocker) string {
	pending := plan.PendingReboot.Known && plan.PendingReboot.Pending ||
		plan.Feature.Verdict == WindowsSandboxVerdictPendingReboot
	unsupported := plan.Host.Known && !plan.Host.Suitable ||
		plan.Feature.Verdict == WindowsSandboxVerdictUnsupported
	if len(blockers) == 0 {
		return "ready"
	}
	if unsupported {
		return "unsupported"
	}
	if pending {
		return "pending_reboot"
	}
	for _, blocker := range blockers {
		if blocker.BlockingReason == hostreqkit.BlockingProbeFailed {
			return "unknown"
		}
	}
	return "action_required"
}

func workerActions(plan WindowsReleaseWorkerPlan, status string) []WorkerPrerequisiteAction {
	if status == "ready" {
		return nil
	}
	actions := make([]WorkerPrerequisiteAction, 0, 4)
	if status == "unsupported" || !plan.Host.Known {
		actions = append(actions, WorkerPrerequisiteAction{
			ID:                "review_host_suitability",
			Disposition:       "blocked",
			Summary:           "This host does not meet the native Windows 11 24H2+ x64 release-worker host gate.",
			RequiresElevation: false,
			RestartRequired:   false,
			Idempotent:        true,
			Executed:          false,
			ReviewGuidance:    "Use a native Windows 11 24H2 or later x64 review worker. Firmware and virtualization capability are not inferred by this preflight.",
		})
		return actions
	}
	switch plan.Feature.Verdict {
	case WindowsSandboxVerdictMissing:
		action := WorkerPrerequisiteAction{
			ID:                "enable_windows_sandbox",
			Disposition:       "review_required",
			Summary:           "Review enabling the Windows Sandbox optional feature Containers-DisposableClientVM.",
			Preview:           "One scoped elevated operation enables only Containers-DisposableClientVM. A restart is required before verification. Payload size is " + workerSizePreview(plan.Size) + ".",
			RequiresElevation: true,
			ScopedElevation:   "one elevated host operation scoped only to optional feature Containers-DisposableClientVM",
			RestartRequired:   true,
			Idempotent:        true,
			Executed:          false,
			ReviewGuidance:    "No typed Windows setup broker is available, so Vrooli does not execute this change and preflight never elevates. After human review, use Microsoft's Windows Sandbox install guidance for Containers-DisposableClientVM with no automatic restart, then approve the restart and rerun preflight. The feature enable operation is idempotent if the feature is already enabled.",
			Verify:            "rerun vrooli-app-check worker-preflight after the approved restart",
		}
		if !plan.Feature.Available {
			action.Disposition = "blocked"
			action.Summary = "The Windows Sandbox feature payload is not present locally; review an official source for Containers-DisposableClientVM before enabling it."
			action.ReviewGuidance = "Do not fetch a payload or guess a download size from this preflight. Resolve official Windows source media or servicing with the operator, then review enabling Containers-DisposableClientVM and rerun preflight."
		}
		actions = append(actions, action)
	case WindowsSandboxVerdictUnknown:
		actions = append(actions, WorkerPrerequisiteAction{
			ID:                "resolve_windows_sandbox_state",
			Disposition:       "review_required",
			Summary:           "Windows Sandbox feature state is unknown; it is not reported as missing.",
			RequiresElevation: false,
			RestartRequired:   false,
			Idempotent:        true,
			Executed:          false,
			ReviewGuidance:    "The read-only optional-feature query did not return a recognized state. Inspect Windows optional features through the official setup guidance from an appropriate terminal; do not enable blindly and do not treat this result as missing.",
			Verify:            "rerun vrooli-app-check worker-preflight",
		})
	}
	if plan.Overall.ResumeAfterReboot {
		actions = append(actions, WorkerPrerequisiteAction{
			ID:                "resume_after_reboot",
			Disposition:       "operator_action",
			Summary:           "Restart the worker when approved, then rerun the same preflight to verify readiness.",
			Preview:           "No additional elevation is requested for verification. The preflight remains read-only and rerunnable.",
			RequiresElevation: false,
			RestartRequired:   false,
			Idempotent:        true,
			Executed:          false,
			ReviewGuidance:    "Do not repeat the feature enable operation while a restart is pending. Preflight never restarts the OS.",
			Verify:            "rerun vrooli-app-check worker-preflight",
		})
	}
	if !plan.PendingReboot.Known && plan.PendingReboot.Reason != "" {
		actions = append(actions, WorkerPrerequisiteAction{
			ID:                "resolve_pending_reboot_state",
			Disposition:       "review_required",
			Summary:           "Pending reboot state could not be inspected; readiness stays unproven.",
			RequiresElevation: false,
			RestartRequired:   false,
			Idempotent:        true,
			Executed:          false,
			ReviewGuidance:    "Inspect the standard Windows pending-reboot signals without changing the host, then rerun preflight.",
			Verify:            "rerun vrooli-app-check worker-preflight",
		})
	}
	if !plan.SandboxCLI.Trusted {
		action := WorkerPrerequisiteAction{
			ID:                "select_trusted_windows_sandbox_cli",
			Disposition:       "review_required",
			Summary:           "Select the signed Microsoft wsb.exe supplied by the installed Windows Sandbox component.",
			RequiresElevation: false,
			RestartRequired:   false,
			Idempotent:        true,
			Executed:          false,
			ReviewGuidance:    "Pass --windows-sandbox with an absolute wsb.exe in a Windows system installation directory. Preflight reuses the worker path and Microsoft publisher checks; no arbitrary launcher is accepted.",
			Verify:            "rerun vrooli-app-check worker-preflight --windows-sandbox <absolute path to signed Microsoft wsb.exe>",
		}
		switch plan.SandboxCLI.State {
		case WorkerSandboxCLINotSelected:
			action.Summary = "No Windows Sandbox executable was selected."
		case WorkerSandboxCLIMissing:
			action.Summary = "The selected Windows Sandbox executable does not exist."
		case WorkerSandboxCLIUntrusted:
			action.Disposition = "blocked"
			action.Summary = "The selected Windows Sandbox executable did not pass the worker path or Microsoft publisher check."
		case WorkerSandboxCLIUnsupported:
			action.Disposition = "blocked"
			action.Summary = "The Windows Sandbox executable path can only be verified on a native Windows worker."
		}
		actions = append(actions, action)
	}
	return actions
}

func workerSizePreview(size WorkerSizeObservation) string {
	if size.Known && size.Bytes != nil {
		return fmt.Sprintf("reported as %d bytes", *size.Bytes)
	}
	return "unknown (not estimated)"
}

func defaultReason(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func sortedCopy(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
