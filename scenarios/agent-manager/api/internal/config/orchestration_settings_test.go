package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// =============================================================================
// DEFAULTS
// =============================================================================

func TestDefaultOrchestrationSettings_IsValid(t *testing.T) {
	s := DefaultOrchestrationSettings()
	if err := s.Validate(); err != nil {
		t.Fatalf("default settings should be valid: %v", err)
	}
	// docs/reference/configuration.md documents these defaults; a fresh or
	// reset install must not refuse the 12-hour goal-mode profiles it sizes.
	if s.RunExecution.RunTimeoutMinutes != 720 || s.RunExecution.MaxChildDepth != 3 {
		t.Fatalf("default runExecution = %+v, want the documented runTimeoutMinutes 720 and maxChildDepth 3", s.RunExecution)
	}
	if s.UsagePace.BaseMaxConcurrentRuns != s.RunExecution.MaxConcurrentRuns {
		t.Fatalf("default pace baseline = %d, want configured admission ceiling %d", s.UsagePace.BaseMaxConcurrentRuns, s.RunExecution.MaxConcurrentRuns)
	}
}

func TestPaceSettingsValidateTierAndBaseline(t *testing.T) {
	settings := DefaultOrchestrationSettings()
	settings.UsagePace.SelectedTier = "use_by_wednesday"
	settings.UsagePace.TargetRunOutAt = time.Date(2026, 11, 18, 23, 59, 59, 0, time.UTC).Format(time.RFC3339)
	if err := settings.Validate(); err != nil {
		t.Fatalf("valid pace settings rejected: %v", err)
	}
	settings.UsagePace.SelectedTier = "tomorrowish"
	if err := settings.Validate(); err == nil {
		t.Fatal("unsupported pace tier accepted")
	}
	settings = DefaultOrchestrationSettings()
	settings.UsagePace.BaseMaxConcurrentRuns = 0
	if err := settings.Validate(); err == nil {
		t.Fatal("zero pace baseline accepted")
	}
}

func TestOperationApprovalsPersistAndLegacySettingsDefaultOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestration.json")
	legacy, err := json.Marshal(DefaultOrchestrationSettings())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(legacy, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "operationApprovals")
	legacy, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := store.Get()
	if !reflect.DeepEqual(settings.OperationApprovals, OperationApprovalSettings{}) {
		t.Fatal("legacy settings must default operation approvals to off")
	}
	settings.OperationApprovals.RunCreation = true
	settings.OperationApprovals.RunManagement = true
	if err := store.Update(settings); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reloaded.Get().OperationApprovals, settings.OperationApprovals) {
		t.Fatal("operation approval settings were not persisted")
	}
}

func TestTemporaryOperationApprovalBypassPersistsExpiresClearsAndReturnsCopies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestration.json")
	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := store.Get()
	settings.OperationApprovals.RunCreation = true
	if err := store.Update(settings); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	updated, err := store.SetTemporaryOperationApprovalBypass("run.create", now, 90*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got := updated.OperationApprovals.TemporaryBypassUntil["run.create"]; !got.Equal(now.Add(90 * time.Minute)) {
		t.Fatalf("expiry=%s, want %s", got, now.Add(90*time.Minute))
	}
	if required, known := updated.OperationApprovals.RequiresApprovalAt("run.create", now.Add(time.Minute)); !known || required {
		t.Fatalf("active bypass: required=%v known=%v", required, known)
	}
	if required, known := updated.OperationApprovals.RequiresApprovalAt("run.create", now.Add(90*time.Minute)); !known || !required {
		t.Fatalf("expired bypass: required=%v known=%v", required, known)
	}

	returned := store.Get()
	returned.OperationApprovals.TemporaryBypassUntil["run.create"] = now.Add(48 * time.Hour)
	if got := store.Get().OperationApprovals.TemporaryBypassUntil["run.create"]; !got.Equal(now.Add(90 * time.Minute)) {
		t.Fatalf("caller mutated persisted in-memory expiry: %s", got)
	}
	reloaded, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get().OperationApprovals.TemporaryBypassUntil["run.create"]; !got.Equal(now.Add(90 * time.Minute)) {
		t.Fatalf("reloaded expiry=%s, want %s", got, now.Add(90*time.Minute))
	}

	cleared, err := reloaded.SetTemporaryOperationApprovalBypass("run.create", now, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.OperationApprovals.TemporaryBypassUntil) != 0 {
		t.Fatalf("temporary bypass not cleared: %+v", cleared.OperationApprovals.TemporaryBypassUntil)
	}
}

func TestTemporaryOperationApprovalBypassRejectsUnsupportedOrUnboundedChanges(t *testing.T) {
	settings := DefaultOrchestrationSettings().OperationApprovals
	for _, tc := range []struct {
		operation string
		duration  time.Duration
	}{
		{"unknown.operation", time.Hour},
		{"run.create", -time.Minute},
		{"run.create", MaxTemporaryOperationApprovalBypass + time.Minute},
	} {
		if err := settings.SetTemporaryBypass(tc.operation, time.Now(), tc.duration); err == nil {
			t.Errorf("accepted operation=%q duration=%s", tc.operation, tc.duration)
		}
	}
}

// A settings file written before a field existed loads that field's default,
// not a zero that may disable it or fail validation.
func TestSettingsFileWithoutMaxChildDepthLoadsTheDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestration.json")
	legacy := []byte(`{"runExecution":{"runTimeoutMinutes":720,"maxConcurrentRuns":10,"maxTurns":1000},"safetyIsolation":{"requireSandbox":true,"requireApproval":true,"networkAccess":"localhost"},"healthDetection":{"heartbeatIntervalSeconds":60,"staleThresholdSeconds":1000,"maxRecoveryAgeSeconds":1100,"reconcilerIntervalSeconds":30},"processTermination":{"gracePeriodSeconds":5,"killProcessGroup":true,"killOrphans":true,"orphanGracePeriodSeconds":600,"terminationMaxRetries":3}}`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := store.Get().RunExecution
	if got.MaxChildDepth != DefaultMaxChildDepth || got.RunTimeoutMinutes != 720 {
		t.Fatalf("legacy settings loaded runExecution %+v, want maxChildDepth %d and the saved timeout", got, DefaultMaxChildDepth)
	}
}

func TestLegacySettingsUseSavedConcurrencyAsPaceBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestration.json")
	legacy := []byte(`{"runExecution":{"runTimeoutMinutes":720,"maxConcurrentRuns":4,"maxTurns":1000,"maxChildDepth":3},"safetyIsolation":{"requireSandbox":true,"requireApproval":true,"networkAccess":"localhost"},"healthDetection":{"heartbeatIntervalSeconds":60,"staleThresholdSeconds":1000,"maxRecoveryAgeSeconds":1100,"reconcilerIntervalSeconds":30},"processTermination":{"gracePeriodSeconds":5,"killProcessGroup":true,"killOrphans":true,"orphanGracePeriodSeconds":600,"terminationMaxRetries":3}}`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get().UsagePace.BaseMaxConcurrentRuns; got != 4 {
		t.Fatalf("legacy pace baseline = %d, want the saved concurrency 4", got)
	}
}

// =============================================================================
// RUN EXECUTION VALIDATION
// =============================================================================

func TestOrchestrationSettings_Validate_RunExecution(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*OrchestrationSettings)
		wantErr bool
	}{
		{"runTimeoutMinutes at min", func(s *OrchestrationSettings) { s.RunExecution.RunTimeoutMinutes = 1 }, false},
		{"runTimeoutMinutes at max", func(s *OrchestrationSettings) { s.RunExecution.RunTimeoutMinutes = 9999 }, false},
		{"runTimeoutMinutes below min", func(s *OrchestrationSettings) { s.RunExecution.RunTimeoutMinutes = 0 }, true},
		{"runTimeoutMinutes above max", func(s *OrchestrationSettings) { s.RunExecution.RunTimeoutMinutes = 10000 }, true},
		{"maxConcurrentRuns at min", func(s *OrchestrationSettings) { s.RunExecution.MaxConcurrentRuns = 1 }, false},
		{"maxConcurrentRuns at max", func(s *OrchestrationSettings) { s.RunExecution.MaxConcurrentRuns = 9999 }, false},
		{"maxConcurrentRuns below min", func(s *OrchestrationSettings) { s.RunExecution.MaxConcurrentRuns = 0 }, true},
		{"maxConcurrentRuns above max", func(s *OrchestrationSettings) { s.RunExecution.MaxConcurrentRuns = 10000 }, true},
		{"maxTurns at min", func(s *OrchestrationSettings) { s.RunExecution.MaxTurns = 1 }, false},
		{"maxTurns at max", func(s *OrchestrationSettings) { s.RunExecution.MaxTurns = 9999 }, false},
		{"maxTurns below min", func(s *OrchestrationSettings) { s.RunExecution.MaxTurns = 0 }, true},
		{"maxTurns above max", func(s *OrchestrationSettings) { s.RunExecution.MaxTurns = 10000 }, true},
		{"maxChildDepth zero disables children", func(s *OrchestrationSettings) { s.RunExecution.MaxChildDepth = 0 }, false},
		{"maxChildDepth at max", func(s *OrchestrationSettings) { s.RunExecution.MaxChildDepth = 10 }, false},
		{"maxChildDepth negative", func(s *OrchestrationSettings) { s.RunExecution.MaxChildDepth = -1 }, true},
		{"maxChildDepth above max", func(s *OrchestrationSettings) { s.RunExecution.MaxChildDepth = 11 }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultOrchestrationSettings()
			tt.mutate(&s)
			err := s.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// =============================================================================
// SAFETY ISOLATION VALIDATION
// =============================================================================

func TestOrchestrationSettings_Validate_SafetyIsolation(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*OrchestrationSettings)
		wantErr bool
	}{
		{"networkAccess none", func(s *OrchestrationSettings) { s.SafetyIsolation.NetworkAccess = "none" }, false},
		{"networkAccess localhost", func(s *OrchestrationSettings) { s.SafetyIsolation.NetworkAccess = "localhost" }, false},
		{"networkAccess full", func(s *OrchestrationSettings) { s.SafetyIsolation.NetworkAccess = "full" }, false},
		{"networkAccess invalid", func(s *OrchestrationSettings) { s.SafetyIsolation.NetworkAccess = "partial" }, true},
		{"networkAccess empty", func(s *OrchestrationSettings) { s.SafetyIsolation.NetworkAccess = "" }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultOrchestrationSettings()
			tt.mutate(&s)
			err := s.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// =============================================================================
// HEALTH DETECTION VALIDATION
// =============================================================================

func TestOrchestrationSettings_Validate_HealthDetection(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*OrchestrationSettings)
		wantErr bool
	}{
		{"heartbeatIntervalSeconds at min", func(s *OrchestrationSettings) { s.HealthDetection.HeartbeatIntervalSeconds = 1 }, false},
		{"heartbeatIntervalSeconds at max", func(s *OrchestrationSettings) {
			s.HealthDetection.HeartbeatIntervalSeconds = 9999
			s.HealthDetection.StaleThresholdSeconds = 9999 // will fail cross-field, so bump
		}, true}, // cross-field violation
		{"heartbeatIntervalSeconds below min", func(s *OrchestrationSettings) { s.HealthDetection.HeartbeatIntervalSeconds = 0 }, true},
		{"staleThresholdSeconds at min", func(s *OrchestrationSettings) { s.HealthDetection.StaleThresholdSeconds = 10 }, true}, // < heartbeat default of 15 cross-field
		{"staleThresholdSeconds at min valid", func(s *OrchestrationSettings) {
			s.HealthDetection.HeartbeatIntervalSeconds = 1
			s.HealthDetection.StaleThresholdSeconds = 10
			s.HealthDetection.MaxRecoveryAgeSeconds = 30
			s.ProcessTermination.GracePeriodSeconds = 1
			s.ProcessTermination.TerminationMaxRetries = 1
		}, false},
		{"staleThresholdSeconds below min", func(s *OrchestrationSettings) { s.HealthDetection.StaleThresholdSeconds = 9 }, true},
		{"maxRecoveryAgeSeconds at min", func(s *OrchestrationSettings) {
			s.HealthDetection.HeartbeatIntervalSeconds = 1
			s.HealthDetection.StaleThresholdSeconds = 10
			s.HealthDetection.MaxRecoveryAgeSeconds = 30
			s.ProcessTermination.GracePeriodSeconds = 1
			s.ProcessTermination.TerminationMaxRetries = 1
		}, false},
		{"maxRecoveryAgeSeconds below min", func(s *OrchestrationSettings) { s.HealthDetection.MaxRecoveryAgeSeconds = 29 }, true},
		{"reconcilerIntervalSeconds at min", func(s *OrchestrationSettings) { s.HealthDetection.ReconcilerIntervalSeconds = 5 }, false},
		{"reconcilerIntervalSeconds below min", func(s *OrchestrationSettings) { s.HealthDetection.ReconcilerIntervalSeconds = 4 }, true},
		{"reconcilerIntervalSeconds above max", func(s *OrchestrationSettings) { s.HealthDetection.ReconcilerIntervalSeconds = 10000 }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultOrchestrationSettings()
			tt.mutate(&s)
			err := s.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// =============================================================================
// PROCESS TERMINATION VALIDATION
// =============================================================================

func TestOrchestrationSettings_Validate_ProcessTermination(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*OrchestrationSettings)
		wantErr bool
	}{
		{"gracePeriodSeconds at min", func(s *OrchestrationSettings) { s.ProcessTermination.GracePeriodSeconds = 1 }, false},
		{"gracePeriodSeconds at max", func(s *OrchestrationSettings) {
			s.ProcessTermination.GracePeriodSeconds = 9999
		}, true}, // cross-field: 9999 * 3 >= 300
		{"gracePeriodSeconds below min", func(s *OrchestrationSettings) { s.ProcessTermination.GracePeriodSeconds = 0 }, true},
		{"orphanGracePeriodSeconds at min", func(s *OrchestrationSettings) { s.ProcessTermination.OrphanGracePeriodSeconds = 30 }, false},
		{"orphanGracePeriodSeconds below min", func(s *OrchestrationSettings) { s.ProcessTermination.OrphanGracePeriodSeconds = 29 }, true},
		{"orphanGracePeriodSeconds above max", func(s *OrchestrationSettings) { s.ProcessTermination.OrphanGracePeriodSeconds = 10000 }, true},
		{"terminationMaxRetries at min", func(s *OrchestrationSettings) { s.ProcessTermination.TerminationMaxRetries = 1 }, false},
		{"terminationMaxRetries at max", func(s *OrchestrationSettings) { s.ProcessTermination.TerminationMaxRetries = 99 }, false},
		{"termination retries exceed stale threshold", func(s *OrchestrationSettings) {
			s.HealthDetection.StaleThresholdSeconds = 300
			s.ProcessTermination.TerminationMaxRetries = 99
		}, true}, // cross-field: 5 * 99 >= explicit 300-second stale threshold
		{"terminationMaxRetries below min", func(s *OrchestrationSettings) { s.ProcessTermination.TerminationMaxRetries = 0 }, true},
		{"terminationMaxRetries above max", func(s *OrchestrationSettings) { s.ProcessTermination.TerminationMaxRetries = 100 }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultOrchestrationSettings()
			tt.mutate(&s)
			err := s.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// =============================================================================
// CROSS-FIELD VALIDATION
// =============================================================================

func TestOrchestrationSettings_Validate_CrossField(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(*OrchestrationSettings)
		wantErr  bool
		errField string
	}{
		{
			name: "heartbeatInterval equals staleThreshold fails",
			mutate: func(s *OrchestrationSettings) {
				s.HealthDetection.HeartbeatIntervalSeconds = 300
				s.HealthDetection.StaleThresholdSeconds = 300
			},
			wantErr:  true,
			errField: "heartbeatIntervalSeconds",
		},
		{
			name: "heartbeatInterval greater than staleThreshold fails",
			mutate: func(s *OrchestrationSettings) {
				s.HealthDetection.HeartbeatIntervalSeconds = 500
				s.HealthDetection.StaleThresholdSeconds = 300
			},
			wantErr:  true,
			errField: "heartbeatIntervalSeconds",
		},
		{
			name: "staleThreshold equals maxRecoveryAge fails",
			mutate: func(s *OrchestrationSettings) {
				s.HealthDetection.StaleThresholdSeconds = 600
				s.HealthDetection.MaxRecoveryAgeSeconds = 600
			},
			wantErr:  true,
			errField: "staleThresholdSeconds",
		},
		{
			name: "staleThreshold greater than maxRecoveryAge fails",
			mutate: func(s *OrchestrationSettings) {
				s.HealthDetection.StaleThresholdSeconds = 700
				s.HealthDetection.MaxRecoveryAgeSeconds = 600
			},
			wantErr:  true,
			errField: "staleThresholdSeconds",
		},
		{
			name: "gracePeriod * retries equals staleThreshold fails",
			mutate: func(s *OrchestrationSettings) {
				s.ProcessTermination.GracePeriodSeconds = 100
				s.ProcessTermination.TerminationMaxRetries = 3
				s.HealthDetection.StaleThresholdSeconds = 300
			},
			wantErr:  true,
			errField: "gracePeriodSeconds",
		},
		{
			name: "gracePeriod * retries exceeds staleThreshold fails",
			mutate: func(s *OrchestrationSettings) {
				s.ProcessTermination.GracePeriodSeconds = 100
				s.ProcessTermination.TerminationMaxRetries = 5
				s.HealthDetection.StaleThresholdSeconds = 300
			},
			wantErr:  true,
			errField: "gracePeriodSeconds",
		},
		{
			name: "gracePeriod * retries under staleThreshold passes",
			mutate: func(s *OrchestrationSettings) {
				s.ProcessTermination.GracePeriodSeconds = 10
				s.ProcessTermination.TerminationMaxRetries = 5
				s.HealthDetection.StaleThresholdSeconds = 300
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultOrchestrationSettings()
			tt.mutate(&s)
			err := s.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && tt.errField != "" {
				cfgErr, ok := err.(*Error)
				if !ok {
					t.Fatalf("expected *Error, got %T", err)
				}
				if cfgErr.Setting == "" {
					t.Fatal("expected non-empty Setting on ConfigError")
				}
				// The setting should end with the expected field name.
				wantSuffix := "." + tt.errField
				if len(cfgErr.Setting) < len(wantSuffix) || cfgErr.Setting[len(cfgErr.Setting)-len(wantSuffix):] != wantSuffix {
					t.Errorf("expected Setting to end with %q, got %q", wantSuffix, cfgErr.Setting)
				}
			}
		})
	}
}

// =============================================================================
// STORE: ROUND-TRIP
// =============================================================================

func TestOrchestrationSettingsStore_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orchestration.json")

	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatalf("NewOrchestrationSettingsStore: %v", err)
	}

	// Modify and update.
	updated := DefaultOrchestrationSettings()
	updated.RunExecution.RunTimeoutMinutes = 60
	updated.RunExecution.MaxTurns = 200

	if err := store.Update(updated); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got := store.Get()
	if got.RunExecution.RunTimeoutMinutes != 60 {
		t.Errorf("RunTimeoutMinutes = %d, want 60", got.RunExecution.RunTimeoutMinutes)
	}
	if got.RunExecution.MaxTurns != 200 {
		t.Errorf("MaxTurns = %d, want 200", got.RunExecution.MaxTurns)
	}

	// Re-open store from same file and verify persistence.
	store2, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatalf("NewOrchestrationSettingsStore (reopen): %v", err)
	}
	got2 := store2.Get()
	if got2.RunExecution.RunTimeoutMinutes != 60 {
		t.Errorf("Reopened RunTimeoutMinutes = %d, want 60", got2.RunExecution.RunTimeoutMinutes)
	}
	if got2.RunExecution.MaxTurns != 200 {
		t.Errorf("Reopened MaxTurns = %d, want 200", got2.RunExecution.MaxTurns)
	}
}

func TestOrchestrationSettingsStore_AtomicWriteDoesNotFollowStaleTempSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orchestration.json")
	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatalf("NewOrchestrationSettingsStore: %v", err)
	}

	sentinel := filepath.Join(dir, "unrelated.txt")
	const sentinelContents = "preserve unrelated file"
	if err := os.WriteFile(sentinel, []byte(sentinelContents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sentinel, path+".tmp"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	updated := DefaultOrchestrationSettings()
	updated.RunExecution.RunTimeoutMinutes = 73
	if err := store.Update(updated); err != nil {
		t.Fatalf("Update with stale temp symlink: %v", err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != sentinelContents {
		t.Fatalf("unrelated symlink target = %q, err=%v; want %q", got, err, sentinelContents)
	}
	if target, err := os.Readlink(path + ".tmp"); err != nil || target != sentinel {
		t.Fatalf("stale temp symlink target = %q, err=%v; want %q", target, err, sentinel)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("settings path became a symlink")
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Fatalf("settings file permissions = %04o, want 0644", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted OrchestrationSettings
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.RunExecution.RunTimeoutMinutes != 73 || store.Get().RunExecution.RunTimeoutMinutes != 73 {
		t.Fatalf("disk/memory run timeout = %d/%d, want 73", persisted.RunExecution.RunTimeoutMinutes, store.Get().RunExecution.RunTimeoutMinutes)
	}
	reopened, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatalf("reopen updated settings: %v", err)
	}
	if reopened.Get().RunExecution.RunTimeoutMinutes != 73 {
		t.Fatalf("reopened run timeout = %d, want 73", reopened.Get().RunExecution.RunTimeoutMinutes)
	}
	leftovers, err := filepath.Glob(path + ".tmp-*")
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary files left after update = %v, err=%v", leftovers, err)
	}
}

// =============================================================================
// STORE: MISSING FILE
// =============================================================================

func TestOrchestrationSettingsStore_MissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "subdir", "orchestration.json")

	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatalf("NewOrchestrationSettingsStore: %v", err)
	}

	// Should have created the file with defaults.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file to exist at %s: %v", path, err)
	}

	got := store.Get()
	defaults := DefaultOrchestrationSettings()
	if !reflect.DeepEqual(got, defaults) {
		t.Errorf("expected defaults, got %+v", got)
	}

	// Verify file content parses back to defaults.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var fromDisk OrchestrationSettings
	if err := json.Unmarshal(data, &fromDisk); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(fromDisk, defaults) {
		t.Errorf("on-disk settings differ from defaults: %+v", fromDisk)
	}
}

// =============================================================================
// STORE: RESET
// =============================================================================

func TestOrchestrationSettingsStore_Reset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orchestration.json")

	store, err := NewOrchestrationSettingsStore(path)
	if err != nil {
		t.Fatalf("NewOrchestrationSettingsStore: %v", err)
	}

	// Modify settings.
	modified := DefaultOrchestrationSettings()
	modified.RunExecution.RunTimeoutMinutes = 120
	modified.SafetyIsolation.NetworkAccess = "full"
	if err := store.Update(modified); err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Verify modification took effect.
	got := store.Get()
	if got.RunExecution.RunTimeoutMinutes != 120 {
		t.Fatalf("expected 120, got %d", got.RunExecution.RunTimeoutMinutes)
	}

	// Reset and verify defaults restored.
	if err := store.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	defaults := DefaultOrchestrationSettings()
	got = store.Get()
	if !reflect.DeepEqual(got, defaults) {
		t.Errorf("after reset, expected defaults, got %+v", got)
	}

	// Verify disk was also updated.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var fromDisk OrchestrationSettings
	if err := json.Unmarshal(data, &fromDisk); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(fromDisk, defaults) {
		t.Errorf("on-disk settings differ from defaults after reset: %+v", fromDisk)
	}
}

func TestUsageDefaultsForLegacyGoalSettings(t *testing.T) {
	for _, g := range []GoalLoopLevers{DefaultLevers().GoalLoop, DefaultOrchestrationSettings().GoalLoop, (GoalLoopLevers{}).WithUsageDefaults()} {
		if g.CompactPercent != 35 || g.LowUsagePercent != 20 {
			t.Fatal(g)
		}
	}
	g := GoalLoopLevers{CompactPercent: 60, LowUsagePercent: 8}.WithUsageDefaults()
	if g.MaxConsecutiveUnknown != 0 || g.CompactPercent != 60 || g.LowUsagePercent != 8 {
		t.Fatal(g)
	}
}
