package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/operatorcapability"
)

// SetupResultVersion is the wire contract version written by --result-file.
// Consumers must branch on this value before interpreting the payload.
const SetupResultVersion = "v1"

const (
	SetupStatusSuccess  = "success"
	SetupStatusFailed   = "failed"
	SetupStatusDegraded = "degraded"

	SetupCategorySuccess                    = "success"
	SetupCategoryConfigurationPending       = "configuration_pending"
	SetupCategoryUnsupportedPlatform        = "unsupported_platform"
	SetupCategoryRequiredRequirementBlocked = "required_requirement_blocked"
	SetupCategoryInvalidConfiguration       = "invalid_configuration"
	SetupCategoryPartialState               = "partial_state"
	SetupCategoryTransientFailure           = "transient_failure"
	SetupCategoryDegraded                   = "degraded"
)

// SetupResult is setup's machine-readable terminal contract. Human-oriented
// setup output remains on stdout/stderr; this document is deliberately written
// to a separate caller-provided path so automation never has to parse prose.
type SetupResult struct {
	Version               string            `json:"version"`
	Status                string            `json:"status"`
	Category              string            `json:"category"`
	Stage                 string            `json:"stage"`
	Retryable             bool              `json:"retryable"`
	BlockedRequirements   []string          `json:"blocked_requirements,omitempty"`
	NeedsSudoRequirements []string          `json:"needs_sudo_requirements,omitempty"`
	Remediation           string            `json:"remediation"`
	ConfigurationPending  bool              `json:"configuration_pending,omitempty"`
	DegradedResources     []string          `json:"degraded_resources,omitempty"`
	Onboarding            *OnboardingResult `json:"onboarding,omitempty"`
	// Readiness is setup's own verified verdict. It is additive: a consumer
	// that branches on Version and ignores unknown fields is unaffected, so
	// SetupResultVersion is deliberately unchanged.
	Readiness *SetupReadiness `json:"readiness,omitempty"`
}

type OnboardingResult struct {
	Decision         string `json:"decision"`
	Reason           string `json:"reason"`
	PresentationKind string `json:"presentation_kind"`
	URL              string `json:"url,omitempty"`
	ResumeCommand    string `json:"resume_command,omitempty"`
	Opened           bool   `json:"opened"`
}

func setupTerminalResult(stage SetupPhase, report hostreqkit.Report, runErr error, degraded ...[]string) SetupResult {
	result := SetupResult{Version: SetupResultVersion, Stage: string(stage), NeedsSudoRequirements: needsSudoRequirementNames(report)}
	if runErr == nil {
		result.Status = SetupStatusSuccess
		result.Category = SetupCategorySuccess
		result.Stage = setupStageComplete
		result.Remediation = "Setup completed successfully."
		if len(degraded) > 0 && len(degraded[0]) > 0 {
			result.Status = SetupStatusDegraded
			result.Category = SetupCategoryDegraded
			result.Retryable = true
			result.DegradedResources = append([]string(nil), degraded[0]...)
			result.Remediation = "Setup completed, but optional resources are unavailable. Retry those resources when their host prerequisites are available."
		}
		if pending, err := operatorcapability.Load(); err == nil && len(pending.Requests) > 0 {
			result.ConfigurationPending = true
			if result.Status == SetupStatusSuccess {
				result.Category = SetupCategoryConfigurationPending
				result.Remediation = "Bootstrap completed. Continue in vrooli-onboarding to answer the pending operator inputs."
			} else {
				result.Remediation += " Continue in vrooli-onboarding to answer the pending operator inputs."
			}
		}
		return result
	}

	result.Status = SetupStatusFailed
	if errors.Is(runErr, hostreqkit.ErrUnsupportedPlatform) {
		result.Category = SetupCategoryUnsupportedPlatform
		result.Retryable = false
		result.Remediation = "This host platform is not supported by vrooli setup. Use a supported host or update vrooli when support is available."
		return result
	}

	result.BlockedRequirements = blockedRequirementNames(report)
	if len(result.BlockedRequirements) > 0 {
		result.Category = SetupCategoryRequiredRequirementBlocked
		result.Retryable = true
		result.Remediation = requirementRemediation(report)
		return result
	}

	switch phaseResultCategory(stage) {
	case SetupCategoryInvalidConfiguration:
		result.Category = SetupCategoryInvalidConfiguration
		result.Retryable = false
		result.Remediation = "Correct the project or setup configuration, then run setup again."
	case SetupCategoryPartialState:
		result.Category = SetupCategoryPartialState
		result.Retryable = true
		result.Remediation = "Setup may have completed some steps. Correct the reported condition and re-run; setup is designed to converge."
	default:
		result.Category = SetupCategoryTransientFailure
		result.Retryable = true
		result.Remediation = "Inspect the human diagnostics, correct the reported condition, and re-run setup."
	}
	return result
}

func phaseResultCategory(phase SetupPhase) string {
	switch phase {
	case PhaseProject, PhaseResolution:
		return SetupCategoryInvalidConfiguration
	case PhaseFilesystem, PhaseBootstrap, PhaseRequirements, PhaseGeneratedPackages,
		PhaseCredentials, PhaseCredentialCapabilities, PhasePrivilegeBroker, PhaseGit,
		PhaseResources, PhaseCLI, PhaseFinalize:
		return SetupCategoryPartialState
	default:
		return SetupCategoryTransientFailure
	}
}

func blockedRequirementNames(report hostreqkit.Report) []string {
	blocked := append([]string(nil), report.MissingRequired...)
	slices.Sort(blocked)
	return blocked
}

func needsSudoRequirementNames(report hostreqkit.Report) []string {
	items := appendRequirementItems(nil, report.Tools)
	items = appendRequirementItems(items, report.Safeguards)
	names := make([]string, 0)
	for _, item := range items {
		if item.BlockingReason == hostreqkit.BlockingNeedsSudo && strings.TrimSpace(item.Name) != "" {
			names = append(names, item.Name)
		}
	}
	slices.Sort(names)
	return names
}

func requirementRemediation(report hostreqkit.Report) string {
	for _, item := range append(append([]hostreqkit.ItemStatus(nil), report.Tools...), report.Safeguards...) {
		if !item.Required || item.BlockingReason == hostreqkit.BlockingNone {
			continue
		}
		switch item.BlockingReason {
		case hostreqkit.BlockingNeedsSudo:
			return "A required operation needs privilege. Re-run with an explicit permitted sudo policy or configure passwordless sudo for noninteractive onboarding."
		case hostreqkit.BlockingNeedsReboot:
			return "A required operation needs a reboot. Reboot the host, then re-run setup."
		case hostreqkit.BlockingNeedsEnv:
			return "A required environment value is missing. Configure it, then re-run setup."
		case hostreqkit.BlockingInvalidParameter:
			return "A required safeguard parameter is invalid. Correct operator-state config, then re-run setup."
		case hostreqkit.BlockingManual:
			return "A required dependency needs the documented manual action. Complete it, then re-run setup."
		case hostreqkit.BlockingPrerequisiteMissing:
			return "A required safeguard is waiting on another host requirement. Satisfy the prerequisite named in the diagnostics, then re-run setup."
		}
	}
	if len(report.MissingRequired) > 0 {
		return "A required dependency could not be installed or verified. Inspect the human diagnostics, correct the condition, and re-run setup."
	}
	return "Inspect the human diagnostics, correct the reported condition, and re-run setup."
}

func writeSetupResult(path string, result SetupResult) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, tuning.PermPrivateDir); err != nil {
		return fmt.Errorf("create setup result directory: %w", err)
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("marshal setup result: %w", err)
	}
	if err := config.WriteOwnedFileAtomic(path, append(payload, '\n'), tuning.PermSecret); err != nil {
		return fmt.Errorf("publish setup result: %w", err)
	}
	return nil
}
