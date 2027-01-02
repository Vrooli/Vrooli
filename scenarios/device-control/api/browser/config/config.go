// Package config owns the process settings used by the browser runtime.
package config

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

const DefaultMaxConcurrentExecutions = 4

type Config struct {
	Retention              RetentionConfig
	Timeouts               TimeoutsConfig
	Execution              ExecutionConfig
	WebSocket              WebSocketConfig
	Events                 contracts.EventBufferLimits
	Recording              RecordingConfig
	DefaultArtifactProfile string
	HTTP                   HTTPConfig
	Entitlement            EntitlementConfig
	Performance            PerformanceConfig
	invalid                error
}

type TimeoutsConfig struct {
	DefaultRequest, ExtendedRequest        time.Duration
	AIRequest, AIAnalysis, ElementAnalysis time.Duration
	ExecutionCompletion, DriverExecution   time.Duration
	DatabasePing, DatabaseMigration        time.Duration
}

type ExecutionConfig struct {
	SessionStrategy                                    string
	MaxConcurrentExecutions                            int
	BaseTimeout, PerStepTimeout, PerStepSubflowTimeout time.Duration
	MinTimeout, MaxTimeout, ExplicitMaxTimeout         time.Duration
	MaxSubflowDepth                                    int
	CompletionPollInterval, SeedCleanupTimeout         time.Duration
}

type WebSocketConfig struct {
	ClientSendBufferSize int
	ClientReadLimit      int64
}

type RecordingConfig struct {
	DefaultStreamQuality, DefaultStreamFPS int
}

type HTTPConfig struct {
	MaxBodyBytes int64
	CORSMaxAge   int
}

type EntitlementConfig struct {
	ServiceURL     string
	RequestTimeout time.Duration
}

type PerformanceConfig struct {
	Enabled            bool
	LogSummaryInterval int
	ExposeEndpoint     bool
	BufferSize         int
	StreamToWebSocket  bool
}

var cached = sync.OnceValue(func() *Config { return read(environment.OSReader{}) })

// Load returns the process snapshot. Resolve instance addresses on a local copy.
func Load() *Config { return cached() }

func read(reader environment.Reader) *Config {
	v := values{env: reader}
	c := &Config{
		Retention: v.retention(),
		Timeouts: TimeoutsConfig{
			DefaultRequest:      v.ms("TIMEOUT_DEFAULT_REQUEST_MS", 5000),
			ExtendedRequest:     v.ms("TIMEOUT_EXTENDED_REQUEST_MS", 10000),
			AIRequest:           v.ms("TIMEOUT_AI_REQUEST_MS", 45000),
			AIAnalysis:          v.ms("TIMEOUT_AI_ANALYSIS_MS", 60000),
			ElementAnalysis:     v.ms("TIMEOUT_ELEMENT_ANALYSIS_MS", 30000),
			DriverExecution:     v.ms("DRIVER_EXECUTION_TIMEOUT_MS", 300000),
			ExecutionCompletion: v.ms("TIMEOUT_EXECUTION_COMPLETION_MS", 120000),
			DatabasePing:        v.ms("TIMEOUT_DATABASE_PING_MS", 2000),
			DatabaseMigration:   v.ms("TIMEOUT_DATABASE_MIGRATION_MS", 30000),
		},
		Execution: ExecutionConfig{
			SessionStrategy:         strings.ToLower(v.text("SESSION_STRATEGY", "reuse")),
			MaxConcurrentExecutions: v.positive("EXECUTION_MAX_CONCURRENT", DefaultMaxConcurrentExecutions),
			BaseTimeout:             v.ms("EXECUTION_BASE_TIMEOUT_MS", 30000),
			PerStepTimeout:          v.ms("EXECUTION_PER_STEP_TIMEOUT_MS", 10000),
			PerStepSubflowTimeout:   v.ms("EXECUTION_PER_STEP_SUBFLOW_TIMEOUT_MS", 15000),
			MinTimeout:              v.ms("EXECUTION_MIN_TIMEOUT_MS", 90000),
			MaxTimeout:              v.ms("EXECUTION_MAX_TIMEOUT_MS", 270000),
			ExplicitMaxTimeout:      v.ms("EXECUTION_MAX_EXPLICIT_TIMEOUT_MS", 7200000),
			MaxSubflowDepth:         v.positive("EXECUTION_MAX_SUBFLOW_DEPTH", 5),
			CompletionPollInterval:  v.ms("EXECUTION_COMPLETION_POLL_INTERVAL_MS", 250),
			SeedCleanupTimeout:      v.ms("EXECUTION_SEED_CLEANUP_TIMEOUT_MS", 900000),
		},
		WebSocket: WebSocketConfig{
			ClientSendBufferSize: v.positive("WS_CLIENT_SEND_BUFFER_SIZE", 256),
			ClientReadLimit:      v.number("WS_CLIENT_READ_LIMIT", 8192, 1, math.MaxInt64),
		},
		Events: contracts.EventBufferLimits{
			PerExecution: v.positive("EVENTS_PER_EXECUTION_BUFFER", 200),
			PerAttempt:   v.positive("EVENTS_PER_ATTEMPT_BUFFER", 50),
		},
		Recording: RecordingConfig{
			DefaultStreamQuality: int(v.number("RECORDING_DEFAULT_STREAM_QUALITY", 55, 1, 100)),
			DefaultStreamFPS:     int(v.number("RECORDING_DEFAULT_STREAM_FPS", 30, 1, 60)),
		},
		DefaultArtifactProfile: strings.ToLower(v.text("ARTIFACT_DEFAULT_PROFILE", ProfileStandard)),
		HTTP: HTTPConfig{
			MaxBodyBytes: v.number("HTTP_MAX_BODY_BYTES", 1048576, 1024, math.MaxInt64),
			CORSMaxAge:   int(v.number("HTTP_CORS_MAX_AGE", 300, 0, math.MaxInt)),
		},
		Performance: PerformanceConfig{
			Enabled:            v.flag("PERF_ENABLED", true),
			LogSummaryInterval: int(v.number("PERF_LOG_SUMMARY_INTERVAL", 60, 0, math.MaxInt)),
			ExposeEndpoint:     v.flag("PERF_EXPOSE_ENDPOINT", true),
			BufferSize:         v.positive("PERF_BUFFER_SIZE", 100),
			StreamToWebSocket:  v.flag("PERF_STREAM_TO_WEBSOCKET", true),
		},
		Entitlement: EntitlementConfig{
			ServiceURL:     strings.TrimSpace(environment.Value(reader, "DEVICE_CONTROL_ENTITLEMENT_SERVICE_URL")),
			RequestTimeout: time.Duration(v.readNumber("DEVICE_CONTROL_ENTITLEMENT_REQUEST_TIMEOUT_MS", 5000, 1, maxMilliseconds)) * time.Millisecond,
		},
	}
	// Never open a different archive or enable cleanup by silently ignoring
	// an existing operator policy. Admission names the key, never its value.
	for _, suffix := range []string{
		"RECORDINGS_ROOT", "CAPTURES_ROOT", "SESSION_PROFILES_ROOT", "SCREENSHOT_STORAGE",
		"OWNER_RETENTION_ENABLED", "OWNER_RETENTION_MAX_AGE", "OWNER_RETENTION_KEEP_COUNT",
		"OWNER_RETENTION_INTERVAL", "EVIDENCE_RETENTION_BATCH_SIZE",
		"CAPTURES_RETENTION_MAX_AGE", "CAPTURES_RETENTION_MAX_BYTES",
		"RECORDINGS_RETENTION_MAX_AGE", "RECORDINGS_RETENTION_MAX_BYTES",
		"ARTIFACT_DEFAULT_PROFILE", "SESSION_STRATEGY",
	} {
		key := "BAS_" + suffix
		if strings.TrimSpace(environment.Value(reader, key)) != "" {
			v.errors = append(v.errors, fmt.Errorf("rename %s to %s%s before opening browser storage", key, prefix, suffix))
		}
	}
	if strings.TrimSpace(environment.Value(reader, "BAS_OWNER_RETENTION_MAX_BYTES")) != "" {
		v.errors = append(v.errors, errors.New("replace unused BAS_OWNER_RETENTION_MAX_BYTES with per-folder limits for captures and recordings"))
	}
	c.invalid = errors.Join(v.errors...)
	return c
}

func (c *Config) Validate() error {
	if c.invalid != nil {
		return c.invalid
	}
	if c.Execution.MinTimeout > c.Execution.MaxTimeout || c.Execution.MinTimeout > c.Execution.ExplicitMaxTimeout {
		return errors.New("browser execution minimum exceeds the automatic or explicit timeout limit")
	}
	switch c.Execution.SessionStrategy {
	case "fresh", "clean", "reuse":
	default:
		return errors.New(prefix + "SESSION_STRATEGY must be fresh, clean or reuse")
	}
	if _, ok := artifactProfiles[c.DefaultArtifactProfile]; !ok {
		return errors.New("unknown DEVICE_CONTROL_BROWSER_ARTIFACT_DEFAULT_PROFILE")
	}
	return c.Events.Validate()
}

const (
	prefix          = "DEVICE_CONTROL_BROWSER_"
	maxMilliseconds = math.MaxInt64 / int64(time.Millisecond)
)

type values struct {
	env    environment.Reader
	errors []error
}

func (v *values) text(key, fallback string) string {
	if raw := strings.TrimSpace(environment.Value(v.env, prefix+key)); raw != "" {
		return raw
	}
	return fallback
}

func (v *values) flag(key string, fallback bool) bool {
	raw := v.text(key, "")
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		v.errors = append(v.errors, fmt.Errorf("%s%s must be a boolean", prefix, key))
		return fallback
	}
	return value
}

func (v *values) positive(key string, fallback int) int {
	return int(v.number(key, int64(fallback), 1, math.MaxInt))
}

func (v *values) ms(key string, fallback int64) time.Duration {
	return time.Duration(v.number(key, fallback, 1, maxMilliseconds)) * time.Millisecond
}

func (v *values) number(key string, fallback, min, max int64) int64 {
	return v.readNumber(prefix+key, fallback, min, max)
}

func (v *values) readNumber(key string, fallback, min, max int64) int64 {
	raw := strings.TrimSpace(environment.Value(v.env, key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < min || value > max {
		v.errors = append(v.errors, fmt.Errorf("%s requires an integer between %d and %d", key, min, max))
		return fallback
	}
	return value
}
