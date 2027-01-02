// Package health provides standardized health check endpoints for Vrooli scenarios.
//
// The package implements the Vrooli health response schema with automatic status
// computation, dependency checking, and runtime metrics collection.
//
// Minimal usage (reads SCENARIO_NAME from environment):
//
//	router.HandleFunc("/health", health.Handler())
//
// With database check:
//
//	router.HandleFunc("/health", health.Handler(health.DB(db)))
//
// With multiple dependencies:
//
//	router.HandleFunc("/health", health.Handler(
//	    health.DB(db),
//	    health.HTTP("ollama", "http://localhost:11434/api/tags"),
//	    health.HTTP("redis", "http://localhost:6379"),
//	))
//
// With custom checks:
//
//	router.HandleFunc("/health", health.Handler(
//	    health.Func("storage", func(ctx context.Context) error {
//	        return storage.HealthCheck(ctx)
//	    }),
//	))
//
// With structured error details:
//
//	router.HandleFunc("/health", health.Handler(
//	    health.CheckerFunc(func(ctx context.Context) health.CheckResult {
//	        return health.CheckResult{
//	            Name:      "automation_engine",
//	            Connected: false,
//	            Error:     health.NewErrorDetail("AUTOMATION_ENGINE_ERROR", "automation engine unreachable", "resource", true),
//	        }
//	    }),
//	))
//
// With explicit configuration:
//
//	router.HandleFunc("/health", health.New("my-scenario-api").
//	    Version("1.0.0").
//	    Check(health.DB(db), health.Critical).
//	    Check(health.HTTP("ollama", ollamaURL)).
//	    Handler())
package health

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/vrooli/api-core/scenario"
)

// Status values for health responses.
const (
	StatusHealthy   = "healthy"
	StatusDegraded  = "degraded"
	StatusUnhealthy = "unhealthy"
)

// Criticality determines how a check failure affects overall health status.
type Criticality int

const (
	// Optional means check failure results in degraded status (default).
	Optional Criticality = iota
	// Critical means check failure results in unhealthy status.
	Critical
)

// processStart is captured once when the health package is initialized. Health
// uptime describes service age, so it must not be reset when a handler builder
// is constructed inside a request.
var processStart = time.Now()

// Response is the standardized health check response matching the Vrooli schema.
type Response struct {
	// Status is the overall health: healthy, degraded, or unhealthy.
	Status string `json:"status"`

	// Service identifies this service (e.g., "my-scenario-api").
	Service string `json:"service"`

	// Timestamp is when this check was performed (RFC3339 format).
	Timestamp string `json:"timestamp"`

	// Readiness indicates if the service can accept traffic.
	// True when status is healthy or degraded; false when unhealthy.
	Readiness bool `json:"readiness"`

	// Version is the service version (optional).
	Version string `json:"version,omitempty"`

	// BuildIdentity identifies the authored build currently serving this
	// response. The control plane uses it to reject a healthy HTTP responder
	// that belongs to an older source revision.
	BuildIdentity string `json:"build_identity,omitempty"`
	// ArtifactBuildIdentity is the source fingerprint embedded into the
	// executable at build time. It is independent of lifecycle environment
	// values, which a stale process could otherwise echo as proof of freshness.
	ArtifactBuildIdentity string `json:"artifact_build_identity,omitempty"`

	RuntimeReleaseID          string `json:"runtime_release_id,omitempty"`
	RuntimeReleaseOperationID string `json:"runtime_release_operation_id,omitempty"`
	StartOperationID          string `json:"start_operation_id,omitempty"`

	// UptimeSeconds is the service uptime in seconds (optional).
	UptimeSeconds float64 `json:"uptime_seconds,omitempty"`

	// Dependencies contains the status of downstream dependencies.
	Dependencies map[string]DependencyStatus `json:"dependencies,omitempty"`

	// Metrics contains runtime metrics (goroutines, heap, uptime).
	Metrics map[string]interface{} `json:"metrics,omitempty"`

	// Functional describes whether the service's primary purpose is currently
	// served. It is independent from process and dependency liveness so a
	// healthy HTTP server cannot hide a service-wide refusal of real work.
	Functional *FunctionalStatus `json:"functional,omitempty"`
}

// FunctionalStatus is an optional purpose-level health dimension. A nil value
// preserves the legacy response shape and semantics.
type FunctionalStatus struct {
	Healthy bool   `json:"healthy"`
	Reason  string `json:"reason,omitempty"`
}

// DependencyStatus represents the health of a single dependency.
type DependencyStatus struct {
	// Connected indicates if the dependency is reachable.
	Connected bool `json:"connected"`

	// Latency is the check duration in milliseconds (optional).
	Latency *float64 `json:"latency_ms,omitempty"`

	// Error describes why the check failed (optional).
	// Can be a string or a structured ErrorDetail.
	Error any `json:"error,omitempty"`

	// Database is the connected database name (for database dependencies only).
	Database string `json:"database,omitempty"`
}

// ErrorDetail captures structured error metadata for dependency failures.
type ErrorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Category  string         `json:"category"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details,omitempty"`
}

func (e ErrorDetail) Error() string {
	return e.Message
}

// CheckResult is returned by a Checker after performing its health check.
type CheckResult struct {
	// Name identifies this dependency (e.g., "database", "redis").
	Name string

	// Connected indicates if the check passed.
	Connected bool

	// Latency is how long the check took.
	Latency time.Duration

	// Error is set if the check failed.
	Error error

	// Database is the connected database name (for database checkers only).
	Database string
}

// Checker performs a health check on a dependency.
type Checker interface {
	// Check performs the health check and returns the result.
	Check(ctx context.Context) CheckResult
}

// Builder constructs a health handler with configuration and checks.
type Builder struct {
	service                   string
	version                   string
	buildIdentity             string
	artifactBuildIdentity     string
	runtimeReleaseID          string
	runtimeReleaseOperationID string
	startOperationID          string
	checks                    []checkerEntry
	metrics                   []metricEntry
	functional                func(context.Context) FunctionalStatus
	timeout                   time.Duration
	startTime                 time.Time

	// For testing
	nowFunc func() time.Time
}

type checkerEntry struct {
	checker     Checker
	criticality Criticality
}

type metricEntry struct {
	name  string
	value func(time.Time) any
}

// Handler creates an http.HandlerFunc for the /health endpoint.
// It accepts optional Checker arguments for dependency checks.
// All checks are treated as Optional; use New().Check(c, Critical) for critical checks.
//
// Usage:
//
//	router.HandleFunc("/health", health.Handler())
//	router.HandleFunc("/health", health.Handler(health.DB(db)))
//	router.HandleFunc("/health", health.Handler(health.DB(db), health.HTTP("redis", url)))
func Handler(checks ...Checker) http.HandlerFunc {
	b := New()
	for _, c := range checks {
		b = b.Check(c, Optional)
	}
	return b.Handler()
}

// New creates a new health check builder. Uptime is measured from the process
// start captured by this package, never from handler-construction time.
// If no service name is provided, it's auto-detected from directory structure or SCENARIO_NAME env.
//
// Usage:
//
//	health.New()                    // auto-detect service name
//	health.New("custom-service")    // explicit service name
func New(service ...string) *Builder {
	svc := ""
	if len(service) > 0 {
		svc = service[0]
	}
	return &Builder{
		service:                   svc,
		buildIdentity:             os.Getenv(buildIdentityEnv),
		runtimeReleaseID:          os.Getenv(runtimeReleaseIDEnv),
		runtimeReleaseOperationID: os.Getenv(runtimeReleaseOperationIDEnv),
		startOperationID:          os.Getenv(startOperationIDEnv),
		timeout:                   5 * time.Second,
		startTime:                 processStart,
		nowFunc:                   time.Now,
	}
}

// Version sets the service version string.
func (b *Builder) Version(v string) *Builder {
	b.version = v
	return b
}

// buildIdentityEnv carries the hash of the authored scenario source that the
// lifecycle asked this process to serve. The lifecycle injects it at start and
// compares it against the served value, which is how a process still running
// code older than the working tree is detected. Defaulting it here rather than
// per scenario is deliberate: the value has exactly one source, and a handler
// that silently omits it turns that check into a no-op without saying so.
const buildIdentityEnv = "VROOLI_BUILD_IDENTITY"
const runtimeReleaseIDEnv = "VROOLI_RUNTIME_RELEASE_ID"
const runtimeReleaseOperationIDEnv = "VROOLI_RUNTIME_RELEASE_OPERATION_ID"
const startOperationIDEnv = "VROOLI_START_OPERATION_ID"

// BuildIdentity overrides the source/build identity reported by the health
// handler. It defaults to the lifecycle-injected environment value, so calling
// this is only necessary when a service resolves its identity some other way.
func (b *Builder) BuildIdentity(identity string) *Builder {
	b.buildIdentity = identity
	return b
}

// ArtifactBuildIdentity reports an immutable build-time fingerprint. Unlike
// BuildIdentity, this value is not sourced from the lifecycle environment.
func (b *Builder) ArtifactBuildIdentity(identity string) *Builder {
	b.artifactBuildIdentity = identity
	return b
}

// RuntimeRelease overrides immutable runtime provenance reported by /health.
func (b *Builder) RuntimeRelease(id, selectionOperationID, startOperationID string) *Builder {
	b.runtimeReleaseID = id
	b.runtimeReleaseOperationID = selectionOperationID
	b.startOperationID = startOperationID
	return b
}

// Check adds a health checker with the specified criticality.
// If c is nil, the check is skipped.
//
// Usage:
//
//	Check(health.DB(db), Critical)    // critical - failure = unhealthy
//	Check(health.DB(db), Optional)    // optional - failure = degraded
func (b *Builder) Check(c Checker, criticality Criticality) *Builder {
	if c == nil {
		return b
	}
	b.checks = append(b.checks, checkerEntry{
		checker:     c,
		criticality: criticality,
	})
	return b
}

// Metric adds a deterministic, handler-owned metric to the health response.
// The callback receives the response timestamp so derived freshness signals
// share one clock reading with the health envelope. This is useful for
// providers whose corpus is materialized live rather than by a background
// vector reconciler.
func (b *Builder) Metric(name string, value func(time.Time) any) *Builder {
	if name == "" || value == nil {
		return b
	}
	b.metrics = append(b.metrics, metricEntry{name: name, value: value})
	return b
}

// Functional adds an optional purpose-level health assertion. A false result
// makes the response degraded while retaining readiness for diagnosis. The
// callback is only evaluated when the health endpoint is requested.
func (b *Builder) Functional(check func(context.Context) FunctionalStatus) *Builder {
	b.functional = check
	return b
}

// Timeout sets the maximum duration for all health checks.
// Default is 5 seconds.
func (b *Builder) Timeout(d time.Duration) *Builder {
	b.timeout = d
	return b
}

// Handler returns an http.HandlerFunc that serves health check responses.
func (b *Builder) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), b.timeout)
		defer cancel()

		resp := b.buildResponse(ctx)

		w.Header().Set("Content-Type", "application/json")
		if resp.Status == StatusUnhealthy {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(resp)
	}
}

// buildResponse constructs the health response by running all checks.
func (b *Builder) buildResponse(ctx context.Context) Response {
	now := b.nowFunc()

	resp := Response{
		Status:                    StatusHealthy,
		Service:                   b.resolveService(),
		Timestamp:                 now.UTC().Format(time.RFC3339),
		Readiness:                 true,
		Version:                   b.version,
		BuildIdentity:             b.buildIdentity,
		ArtifactBuildIdentity:     b.artifactBuildIdentity,
		RuntimeReleaseID:          b.runtimeReleaseID,
		RuntimeReleaseOperationID: b.runtimeReleaseOperationID,
		StartOperationID:          b.startOperationID,
		UptimeSeconds:             now.Sub(b.startTime).Seconds(),
		Metrics:                   b.collectMetrics(now),
	}
	for _, metric := range b.metrics {
		resp.Metrics[metric.name] = metric.value(now)
	}

	if len(b.checks) > 0 {
		resp.Dependencies = b.runChecks(ctx, &resp)
	}
	if b.functional != nil {
		functional := b.functional(ctx)
		resp.Functional = &functional
		if !functional.Healthy && resp.Status == StatusHealthy {
			resp.Status = StatusDegraded
		}
	}

	return resp
}

// resolveService returns the service name, falling back to auto-detection.
func (b *Builder) resolveService() string {
	if b.service != "" {
		return b.service
	}
	return scenario.ServiceName()
}

// runChecks executes all registered health checks concurrently.
func (b *Builder) runChecks(ctx context.Context, resp *Response) map[string]DependencyStatus {
	deps := make(map[string]DependencyStatus)
	results := make(chan checkWithMeta, len(b.checks))

	criticalPending := 0
	for _, entry := range b.checks {
		if entry.criticality == Critical {
			criticalPending++
		}
	}
	for _, entry := range b.checks {
		go func(e checkerEntry) {
			result := e.checker.Check(ctx)
			results <- checkWithMeta{result: result, criticality: e.criticality}
		}(entry)
	}

	// Collect results
	hasCriticalFailure := false
	hasAnyFailure := false
	completed := 0
	record := func(meta checkWithMeta) {
		completed++
		if meta.criticality == Critical {
			criticalPending--
		}
		result := meta.result
		status := DependencyStatus{
			Connected: result.Connected,
			Database:  result.Database,
		}

		if result.Latency > 0 {
			latencyMs := float64(result.Latency.Microseconds()) / 1000.0
			status.Latency = &latencyMs
		}

		if result.Error != nil {
			switch err := result.Error.(type) {
			case *ErrorDetail:
				status.Error = err
			case ErrorDetail:
				status.Error = &err
			default:
				status.Error = result.Error.Error()
			}
		}

		// A check fails if it's not connected OR has an error
		if !result.Connected || result.Error != nil {
			hasAnyFailure = true
			if meta.criticality == Critical {
				hasCriticalFailure = true
			}
		}

		deps[result.Name] = status
	}
	finish := func() {
		if hasCriticalFailure {
			resp.Status = StatusUnhealthy
			resp.Readiness = false
		} else if hasAnyFailure {
			resp.Status = StatusDegraded
		}
	}

	for completed < len(b.checks) {
		select {
		case meta := <-results:
			record(meta)
		case <-ctx.Done():
			// Capture checks that completed with the deadline before classifying
			// the remaining work as incomplete.
			for completed < len(b.checks) {
				select {
				case meta := <-results:
					record(meta)
				default:
					if criticalPending > 0 {
						hasCriticalFailure = true
					}
					hasAnyFailure = true
					deps["health_check_deadline"] = DependencyStatus{
						Connected: false,
						Error: ErrorDetail{
							Code: "HEALTH_CHECK_DEADLINE", Message: "one or more checks did not complete before the handler deadline",
							Category: "dependency", Retryable: true,
						},
					}
					completed = len(b.checks)
				}
			}
		}
	}

	finish()

	return deps
}

type checkWithMeta struct {
	result      CheckResult
	criticality Criticality
}

// collectMetrics gathers runtime metrics.
func (b *Builder) collectMetrics(now time.Time) map[string]interface{} {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	return map[string]interface{}{
		"goroutines":     runtime.NumGoroutine(),
		"heap_mb":        float64(mem.HeapAlloc) / 1024 / 1024,
		"uptime_seconds": now.Sub(b.startTime).Seconds(),
	}
}

// =============================================================================
// Built-in Checkers
// =============================================================================

// dbChecker checks database connectivity.
type dbChecker struct {
	db   *sql.DB
	name string
}

// DB creates a database health checker.
// The check performs a ping to verify connectivity.
// If db is nil, the dependency is reported as unhealthy ("not configured").
// Whether this makes the overall service unhealthy depends on the Criticality
// passed to Check().
func DB(db *sql.DB) Checker {
	return &dbChecker{db: db, name: "database"}
}

// DBNamed creates a database health checker with a custom name.
// Useful when checking multiple databases.
func DBNamed(name string, db *sql.DB) Checker {
	return &dbChecker{db: db, name: name}
}

func (c *dbChecker) Check(ctx context.Context) CheckResult {
	if c.db == nil {
		return CheckResult{
			Name:      c.name,
			Connected: false,
			Error:     errNotConfigured,
		}
	}
	start := time.Now()
	err := c.db.PingContext(ctx)
	latency := time.Since(start)

	if err != nil {
		return CheckResult{
			Name:      c.name,
			Connected: false,
			Latency:   latency,
			Error:     err,
		}
	}

	return CheckResult{
		Name:      c.name,
		Connected: true,
		Latency:   latency,
	}
}

var errNotConfigured = &notConfiguredError{}

type notConfiguredError struct{}

func (e *notConfiguredError) Error() string { return "not configured" }

// httpChecker checks HTTP endpoint availability.
type httpChecker struct {
	name   string
	url    string
	client *http.Client
}

// HTTP creates an HTTP endpoint health checker.
// The check performs a GET request and expects a 2xx response.
func HTTP(name, url string) Checker {
	return &httpChecker{
		name:   name,
		url:    url,
		client: &http.Client{Timeout: 3 * time.Second},
	}
}

func (c *httpChecker) Check(ctx context.Context) CheckResult {
	start := time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return CheckResult{
			Name:      c.name,
			Connected: false,
			Latency:   time.Since(start),
			Error:     err,
		}
	}

	resp, err := c.client.Do(req)
	latency := time.Since(start)

	if err != nil {
		return CheckResult{
			Name:      c.name,
			Connected: false,
			Latency:   latency,
			Error:     err,
		}
	}
	defer resp.Body.Close()

	connected := resp.StatusCode >= 200 && resp.StatusCode < 300
	var checkErr error
	if !connected {
		checkErr = &httpError{statusCode: resp.StatusCode}
	}

	return CheckResult{
		Name:      c.name,
		Connected: connected,
		Latency:   latency,
		Error:     checkErr,
	}
}

type httpError struct {
	statusCode int
}

func (e *httpError) Error() string {
	return "unexpected status: " + http.StatusText(e.statusCode)
}
