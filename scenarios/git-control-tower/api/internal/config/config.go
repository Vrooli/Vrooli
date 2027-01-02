// Package config loads operator-tunable policy from
// `<scenarioDir>/.vrooli/config.json` under the top-level `policy` key.
//
// Today this is a legacy agent-attribution policy (allow|warn|confirm|deny)
// for diagnostics and compatibility on mutating Connect-RPC methods. It is
// not authentication: the server requires a verified principal and exact
// server-issued mutation intent independently.
//
// Distinct from service.json (lifecycle/dependencies) — see
// docs/concepts/ARCHITECTURE.md "Policy Gate" for the full rationale.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AgentAccess is the policy applied to mutating commands when the caller
// is classified as an agent.
type AgentAccess string

const (
	// AgentAccessAllow means agents may run mutating commands without
	// friction. Off by default for safety.
	AgentAccessAllow AgentAccess = "allow"
	// AgentAccessWarn runs the command but prints the agent-deny message
	// first. Useful while migrating consumers.
	AgentAccessWarn AgentAccess = "warn"
	// AgentAccessConfirm requires the legacy override signal for the old
	// attribution matrix. It never bypasses the verified operator boundary.
	// Default policy.
	AgentAccessConfirm AgentAccess = "confirm"
	// AgentAccessDeny refuses with the agent-deny message; no override
	// flag bypasses.
	AgentAccessDeny AgentAccess = "deny"
)

// CallerDetection chooses between the strict and broad detectors in
// packages/cli-core/cliutil/agent_context.go.
type CallerDetection string

const (
	// CallerDetectionStrict matches only Vrooli-spawned agent contexts
	// (IsAgentControlledContext).
	CallerDetectionStrict CallerDetection = "strict"
	// CallerDetectionBroad matches Vrooli-spawned AND known external
	// agent runtimes (IsLikelyAgentContext). Default.
	CallerDetectionBroad CallerDetection = "broad"
)

// PolicyConfig governs the agent-access gate.
type PolicyConfig struct {
	// AgentAccess is the gate applied to mutating commands. Default
	// confirm.
	AgentAccess AgentAccess `json:"agentAccess,omitempty"`

	// AgentOverrideFlag is the CLI flag that satisfies the `confirm`
	// policy. Default --i-was-explicitly-authorized.
	AgentOverrideFlag string `json:"agentOverrideFlag,omitempty"`

	// CallerDetection chooses which cliutil detector to use. Default
	// broad.
	CallerDetection CallerDetection `json:"callerDetection,omitempty"`

	// AgentDenyMessageTemplate is rendered when an agent caller is
	// refused by the gate. Supports {command} (full command identifier,
	// e.g. "WorktreeService.CreateWorktree" or "repo commit") and
	// {policy} placeholders. Empty falls back to the hardcoded default.
	AgentDenyMessageTemplate string `json:"agentDenyMessageTemplate,omitempty"`
}

// Config is the loader's top-level shape.
type Config struct {
	Policy                 PolicyConfig `json:"policy"`
	ReleaseAreaConcurrency int          `json:"releaseAreaConcurrency"`
}

// DefaultConfig returns the locked defaults: confirm policy, broad
// detection, standard override flag, empty message template (the
// runtime uses its hardcoded strong default).
func DefaultConfig() Config {
	return Config{
		ReleaseAreaConcurrency: 2,
		Policy: PolicyConfig{
			AgentAccess:              AgentAccessConfirm,
			AgentOverrideFlag:        "--i-was-explicitly-authorized",
			CallerDetection:          CallerDetectionBroad,
			AgentDenyMessageTemplate: "",
		},
	}
}

// Load reads `<scenarioDir>/.vrooli/config.json`, merges its `policy` key
// onto DefaultConfig(), and returns the result. Missing file or missing
// `policy` key resolves to DefaultConfig() (greenfield). Only malformed
// JSON returns a non-nil error.
func Load(scenarioDir string) (Config, error) {
	defaults := DefaultConfig()
	if scenarioDir == "" {
		return defaults, nil
	}
	path := filepath.Join(scenarioDir, ".vrooli", "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return defaults, nil
		}
		return defaults, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) == 0 {
		return defaults, nil
	}
	var raw struct {
		Policy                 *PolicyConfig `json:"policy,omitempty"`
		ReleaseAreaConcurrency *int          `json:"releaseAreaConcurrency,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return defaults, fmt.Errorf("parse %s: %w", path, err)
	}
	merged := defaults
	if n := raw.ReleaseAreaConcurrency; n != nil {
		if *n < 1 || *n > 6 {
			return defaults, fmt.Errorf("validate %s: releaseAreaConcurrency must be between 1 and 6", path)
		}
		merged.ReleaseAreaConcurrency = *n
	}
	if raw.Policy == nil {
		return merged, nil
	}
	if v := strings.TrimSpace(string(raw.Policy.AgentAccess)); v != "" {
		merged.Policy.AgentAccess = AgentAccess(v)
	}
	if v := strings.TrimSpace(raw.Policy.AgentOverrideFlag); v != "" {
		merged.Policy.AgentOverrideFlag = v
	}
	if v := strings.TrimSpace(string(raw.Policy.CallerDetection)); v != "" {
		merged.Policy.CallerDetection = CallerDetection(v)
	}
	if v := raw.Policy.AgentDenyMessageTemplate; v != "" {
		merged.Policy.AgentDenyMessageTemplate = v
	}
	if err := merged.Policy.Validate(); err != nil {
		return defaults, fmt.Errorf("validate %s: %w", path, err)
	}
	return merged, nil
}

// Validate enforces the enum constraints on PolicyConfig. Unknown values
// abort startup so an operator typo doesn't silently relax the gate.
func (p PolicyConfig) Validate() error {
	switch p.AgentAccess {
	case AgentAccessAllow, AgentAccessWarn, AgentAccessConfirm, AgentAccessDeny:
	default:
		return fmt.Errorf("policy.agentAccess: unknown value %q (allow|warn|confirm|deny)", p.AgentAccess)
	}
	switch p.CallerDetection {
	case CallerDetectionStrict, CallerDetectionBroad:
	default:
		return fmt.Errorf("policy.callerDetection: unknown value %q (strict|broad)", p.CallerDetection)
	}
	if p.AgentOverrideFlag == "" {
		return errors.New("policy.agentOverrideFlag: must not be empty")
	}
	return nil
}
