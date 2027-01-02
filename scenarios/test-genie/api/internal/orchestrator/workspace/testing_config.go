package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"test-genie/internal/orchestrator/phasekeys"
)

var timeoutPattern = regexp.MustCompile(`^([0-9]+)([smh]?)$`)

type Config struct {
	Phases       map[string]PhaseSettings
	Presets      map[string][]string
	Requirements SyncRequirementSettings
	Sections     map[string]bool
	Unit         UnitSettings
}

// UnitSettings carries Test Genie-owned execution controls for the delegated
// unit phase. Unit Health continues to own test discovery and execution.
type UnitSettings struct {
	Admission *UnitAdmission
}

// UnitAdmission is an argv-only command that must pass before Test Genie
// delegates a selected unit phase to Unit Health.
type UnitAdmission struct {
	Command        []string
	TimeoutSeconds int
}

type PhaseSettings struct {
	Enabled                    *bool
	Timeout                    time.Duration
	BrowserUnavailableEndpoint string
}

// SyncRequirementSettings captures the requirements synchronization policy
// used by the Go runner.
type SyncRequirementSettings struct {
	Enforce *bool
	Sync    *bool
}

type rawTestingConfig struct {
	Phases       map[string]rawPhaseSettings `json:"phases"`
	Presets      map[string][]string         `json:"presets"`
	Requirements rawSyncRequirementSettings  `json:"requirements"`
	Unit         rawUnitSettings             `json:"unit"`
}

type rawUnitSettings struct {
	Admission *rawUnitAdmission `json:"admission"`
}

type rawUnitAdmission struct {
	Command        []string `json:"command"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

type rawPhaseSettings struct {
	Enabled                    *bool  `json:"enabled"`
	Timeout                    string `json:"timeout"`
	BrowserUnavailableEndpoint string `json:"bas_unavailable_endpoint"`
}

type rawSyncRequirementSettings struct {
	Enforce *bool `json:"enforce"`
	Sync    *bool `json:"sync"`
}

func LoadTestingConfig(scenarioDir string) (*Config, error) {
	configPath := filepath.Join(scenarioDir, ".vrooli", "testing.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read %s: %w", configPath, err)
	}

	var raw rawTestingConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", configPath, err)
	}

	var sections map[string]json.RawMessage
	if err := json.Unmarshal(data, &sections); err != nil {
		return nil, fmt.Errorf("failed to parse %s top-level sections: %w", configPath, err)
	}
	cfg := &Config{
		Phases:       map[string]PhaseSettings{},
		Presets:      map[string][]string{},
		Requirements: SyncRequirementSettings{},
		Sections:     map[string]bool{},
	}
	for section := range sections {
		if normalized := strings.ToLower(strings.TrimSpace(section)); normalized != "" {
			cfg.Sections[normalized] = true
		}
	}

	for name, phase := range raw.Phases {
		normalized := phasekeys.NormalizeKey(name)
		if normalized == "" {
			continue
		}
		browserUnavailableEndpoint := strings.TrimSpace(phase.BrowserUnavailableEndpoint)
		if browserUnavailableEndpoint != "" {
			if normalized != "experience" {
				return nil, fmt.Errorf("bas_unavailable_endpoint is only supported for the experience phase")
			}
			if browserUnavailableEndpoint != "http://127.0.0.1:1" {
				return nil, fmt.Errorf("experience.bas_unavailable_endpoint must be exactly http://127.0.0.1:1")
			}
		}
		timeout, err := parsePhaseTimeout(phase.Timeout)
		if err != nil {
			return nil, fmt.Errorf("invalid timeout for phase '%s': %w", name, err)
		}
		cfg.Phases[normalized] = PhaseSettings{
			Enabled:                    phase.Enabled,
			Timeout:                    timeout,
			BrowserUnavailableEndpoint: browserUnavailableEndpoint,
		}
	}

	for preset, phases := range raw.Presets {
		normalized := phasekeys.NormalizeKey(preset)
		if normalized == "" {
			continue
		}
		filtered := normalizePhaseList(phases)
		if len(filtered) == 0 {
			continue
		}
		cfg.Presets[normalized] = filtered
	}

	cfg.Requirements = SyncRequirementSettings{
		Enforce: raw.Requirements.Enforce,
		Sync:    raw.Requirements.Sync,
	}
	if raw.Unit.Admission != nil {
		admission, err := parseUnitAdmission(*raw.Unit.Admission)
		if err != nil {
			return nil, err
		}
		cfg.Unit.Admission = admission
	}

	if len(cfg.Sections) == 0 {
		return nil, nil
	}
	return cfg, nil
}

func parseUnitAdmission(raw rawUnitAdmission) (*UnitAdmission, error) {
	if len(raw.Command) == 0 || len(raw.Command) > 32 {
		return nil, fmt.Errorf("unit.admission.command must contain between 1 and 32 argv entries")
	}
	command := make([]string, len(raw.Command))
	for index, arg := range raw.Command {
		trimmed := strings.TrimSpace(arg)
		if trimmed == "" || len(trimmed) > 4096 {
			return nil, fmt.Errorf("unit.admission.command[%d] must be non-empty and at most 4096 bytes", index)
		}
		command[index] = trimmed
	}
	if raw.TimeoutSeconds < 1 || raw.TimeoutSeconds > 120 {
		return nil, fmt.Errorf("unit.admission.timeout_seconds must be between 1 and 120")
	}
	return &UnitAdmission{Command: command, TimeoutSeconds: raw.TimeoutSeconds}, nil
}

func normalizePhaseList(phases []string) []string {
	var filtered []string
	for _, phase := range phases {
		normalized := phasekeys.NormalizeKey(phase)
		if normalized != "" {
			filtered = append(filtered, normalized)
		}
	}
	return filtered
}

func parsePhaseTimeout(raw string) (time.Duration, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, nil
	}
	matches := timeoutPattern.FindStringSubmatch(value)
	if len(matches) != 3 {
		return 0, fmt.Errorf("unsupported timeout value '%s'", raw)
	}
	number, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, fmt.Errorf("invalid timeout number '%s': %w", matches[1], err)
	}
	unit := matches[2]
	switch unit {
	case "", "s":
		return time.Duration(number) * time.Second, nil
	case "m":
		return time.Duration(number) * time.Minute, nil
	case "h":
		return time.Duration(number) * time.Hour, nil
	default:
		return 0, fmt.Errorf("unsupported timeout unit '%s'", unit)
	}
}
