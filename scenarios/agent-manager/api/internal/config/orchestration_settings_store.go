package config

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// OrchestrationSettingsStore provides thread-safe access to orchestration
// settings backed by a JSON file on disk. Falls back to defaults when the
// file does not exist.
type OrchestrationSettingsStore struct {
	path     string
	mu       sync.RWMutex
	settings OrchestrationSettings
}

// NewOrchestrationSettingsStore creates a store at the given path. If the file
// exists it is loaded and validated; if missing, defaults are written to disk.
func NewOrchestrationSettingsStore(path string) (*OrchestrationSettingsStore, error) {
	s := &OrchestrationSettingsStore{path: path}

	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, NewInvalid("orchestrationSettings", "failed to read orchestration settings", err)
		}
		// File missing — seed with defaults.
		s.settings = DefaultOrchestrationSettings()
		if err := s.writeToDisk(s.settings); err != nil {
			return nil, err
		}
		return s, nil
	}

	// Decode over the defaults so a field added after the file was written
	// takes its default instead of a zero value that may not validate.
	settings := DefaultOrchestrationSettings()
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, NewInvalid("orchestrationSettings", "failed to parse orchestration settings", err)
	}
	// Older files have no separate pace baseline. Preserve their configured
	// concurrency as the baseline rather than silently replacing it with the
	// current default (10).
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err == nil {
		var pace map[string]json.RawMessage
		if value, ok := raw["usagePace"]; !ok || json.Unmarshal(value, &pace) != nil {
			settings.UsagePace.BaseMaxConcurrentRuns = settings.RunExecution.MaxConcurrentRuns
		} else if _, hasBaseline := pace["baseMaxConcurrentRuns"]; !hasBaseline {
			settings.UsagePace.BaseMaxConcurrentRuns = settings.RunExecution.MaxConcurrentRuns
		}
	}
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	s.settings = settings
	return s, nil
}

// Get returns a copy of the current settings.
func (s *OrchestrationSettingsStore) Get() OrchestrationSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneOrchestrationSettings(s.settings)
}

// Update validates, persists atomically, and updates the in-memory settings.
func (s *OrchestrationSettingsStore) Update(settings OrchestrationSettings) error {
	settings = cloneOrchestrationSettings(settings)
	if err := settings.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writeToDisk(settings); err != nil {
		return err
	}
	s.settings = cloneOrchestrationSettings(settings)
	return nil
}

// SetTemporaryOperationApprovalBypass atomically updates one operation's
// expiry so it cannot overwrite another settings change made concurrently.
func (s *OrchestrationSettingsStore) SetTemporaryOperationApprovalBypass(operation string, now time.Time, duration time.Duration) (OrchestrationSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings := cloneOrchestrationSettings(s.settings)
	if err := settings.OperationApprovals.SetTemporaryBypass(operation, now, duration); err != nil {
		return OrchestrationSettings{}, err
	}
	if err := settings.Validate(); err != nil {
		return OrchestrationSettings{}, err
	}
	if err := s.writeToDisk(settings); err != nil {
		return OrchestrationSettings{}, err
	}
	s.settings = cloneOrchestrationSettings(settings)
	return cloneOrchestrationSettings(settings), nil
}

// Reset restores default settings to disk and memory.
func (s *OrchestrationSettingsStore) Reset() error {
	defaults := DefaultOrchestrationSettings()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writeToDisk(defaults); err != nil {
		return err
	}
	s.settings = defaults
	return nil
}

// writeToDisk atomically writes settings to s.path via a temp file + rename.
// Caller must hold s.mu (or be in the constructor before the store is shared).
func (s *OrchestrationSettingsStore) writeToDisk(settings OrchestrationSettings) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return NewInvalid("orchestrationSettings", "failed to create directory", err)
	}
	payload, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return NewInvalid("orchestrationSettings", "failed to marshal settings", err)
	}
	payload = append(payload, '\n')
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return NewInvalid("orchestrationSettings", "failed to create temp file", err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return NewInvalid("orchestrationSettings", "failed to set temp file permissions", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return NewInvalid("orchestrationSettings", "failed to write temp file", err)
	}
	if err := tmp.Close(); err != nil {
		return NewInvalid("orchestrationSettings", "failed to close temp file", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return NewInvalid("orchestrationSettings", "failed to rename temp file", err)
	}
	return nil
}

func cloneOrchestrationSettings(settings OrchestrationSettings) OrchestrationSettings {
	settings.GoalLoop.ModelWindows = maps.Clone(settings.GoalLoop.ModelWindows)
	if settings.OperationApprovals.TemporaryBypassUntil != nil {
		copy := make(map[string]time.Time, len(settings.OperationApprovals.TemporaryBypassUntil))
		for operation, until := range settings.OperationApprovals.TemporaryBypassUntil {
			copy[operation] = until
		}
		settings.OperationApprovals.TemporaryBypassUntil = copy
	}
	return settings
}

// ResolveOrchestrationSettingsPath uses an explicit file override or canonical
// scenario source. A missing/invalid root cannot seed defaults under the cwd.
func ResolveOrchestrationSettingsPath() (string, error) {
	if path := strings.TrimSpace(os.Getenv("ORCHESTRATION_SETTINGS_PATH")); path != "" {
		return path, nil
	}
	return ScenarioSourcePath("config", "orchestration.json")
}
