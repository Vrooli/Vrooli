package config

import (
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

func TestLoadWithEnvReadsOperatorPayloadWithoutProcessMutation(t *testing.T) {
	cfg := read(environment.MapReader{
		"DEVICE_CONTROL_BROWSER_TIMEOUT_DEFAULT_REQUEST_MS": "7300",
		"DEVICE_CONTROL_BROWSER_ARTIFACT_DEFAULT_PROFILE":   "minimal",
		"DEVICE_CONTROL_BROWSER_EXECUTION_MAX_CONCURRENT":   "7",
	})
	if cfg.Timeouts.DefaultRequest != 7300*time.Millisecond {
		t.Fatalf("injected timeout = %s, want 7.3s", cfg.Timeouts.DefaultRequest)
	}
	if cfg.DefaultArtifactProfile != ProfileMinimal {
		t.Fatalf("injected artifact profile = %q, want %q", cfg.DefaultArtifactProfile, ProfileMinimal)
	}
	if cfg.Execution.MaxConcurrentExecutions != 7 {
		t.Fatalf("injected concurrency cap = %d, want 7", cfg.Execution.MaxConcurrentExecutions)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("injected config should validate: %v", err)
	}
}

func TestExecutionConcurrencyCapMustBePositive(t *testing.T) {
	cfg := read(environment.MapReader{"DEVICE_CONTROL_BROWSER_EXECUTION_MAX_CONCURRENT": "0"})
	if err := cfg.Validate(); err == nil {
		t.Fatal("zero execution concurrency cap unexpectedly validated")
	}
}

func TestExecutionConcurrencyCapUsesConfigOwnedDefault(t *testing.T) {
	cfg := read(environment.MapReader{})
	if cfg.Execution.MaxConcurrentExecutions != DefaultMaxConcurrentExecutions {
		t.Fatalf("default execution concurrency cap = %d, want config default %d", cfg.Execution.MaxConcurrentExecutions, DefaultMaxConcurrentExecutions)
	}
}

func TestBrowserOverridesUseTheOperatorKeys(t *testing.T) {
	cfg := read(environment.MapReader{
		prefix + "DRIVER_EXECUTION_TIMEOUT_MS": " 3900000 ",
		prefix + "SESSION_STRATEGY":            "FRESH",
		prefix + "EXECUTION_MAX_TIMEOUT_MS":    "7200000",
		prefix + "ARTIFACT_DEFAULT_PROFILE":    " none ",
		prefix + "PERF_EXPOSE_ENDPOINT":        "false",
		prefix + "WS_CLIENT_SEND_BUFFER_SIZE":  " ",
		prefix + "EVENTS_PER_ATTEMPT_BUFFER":   "7",
	})
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.Timeouts.DriverExecution != 65*time.Minute || cfg.Execution.MaxTimeout != 2*time.Hour || cfg.Execution.SessionStrategy != "fresh" || cfg.Performance.ExposeEndpoint || cfg.DefaultArtifactProfile != "none" || cfg.WebSocket.ClientSendBufferSize != 256 || cfg.Events.PerAttempt != 7 {
		t.Fatal("browser settings did not reach the execution, evidence and presentation policies")
	}
}

func TestBrowserSettingsRejectInvalidBeforeUse(t *testing.T) {
	for key, raw := range map[string]string{
		"DRIVER_EXECUTION_TIMEOUT_MS":      "9223372036855",
		"WS_CLIENT_READ_LIMIT":             "-1",
		"PERF_ENABLED":                     "mistyped-boolean",
		"RECORDING_DEFAULT_STREAM_FPS":     "61",
		"RECORDING_DEFAULT_STREAM_QUALITY": "101",
		"ARTIFACT_DEFAULT_PROFILE":         "private-name",
		"SESSION_STRATEGY":                 "unknown-token",
		"EVENTS_PER_ATTEMPT_BUFFER":        "0",
		"EXECUTION_MAX_TIMEOUT_MS":         "incorrect",
		"HTTP_MAX_BODY_BYTES":              "800",
		"PERF_BUFFER_SIZE":                 "9223372036854775808",
	} {
		t.Run(key, func(t *testing.T) {
			err := read(environment.MapReader{prefix + key: raw}).Validate()
			if err == nil || !strings.Contains(err.Error(), prefix+key) {
				t.Fatalf("need the failed setting, got %v", err)
			}
			if len(raw) > 6 && strings.Contains(err.Error(), raw) {
				t.Fatal("error included operator value")
			}
		})
	}
	for _, key := range []string{"EXECUTION_MAX_TIMEOUT_MS", "EXECUTION_MAX_EXPLICIT_TIMEOUT_MS"} {
		if read(environment.MapReader{prefix + key: "5000"}).Validate() == nil {
			t.Errorf("%s bypasses the minimum", key)
		}
	}
}

func TestBrowserArchiveNeverFallsBackOnRetiredStorageKeys(t *testing.T) {
	cfg := read(environment.MapReader{
		"BAS_RECORDINGS_ROOT":              "/private-path",
		"BAS_OWNER_RETENTION_ENABLED":      "false",
		"BAS_CAPTURES_RETENTION_MAX_BYTES": "10GiB",
		"BAS_OWNER_RETENTION_MAX_BYTES":    "30GiB",
	})
	err := cfg.Validate()
	if err == nil || strings.Contains(err.Error(), "/private-path") {
		t.Fatal("expected a safe migration message")
	}
	for _, name := range []string{prefix + "RECORDINGS_ROOT", prefix + "OWNER_RETENTION_ENABLED", prefix + "CAPTURES_RETENTION_MAX_BYTES", "BAS_OWNER_RETENTION_MAX_BYTES"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("missing %s in %v", name, err)
		}
	}
}
