package driver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/vrooli/browser-automation-studio/automation/contracts"
	"github.com/vrooli/browser-automation-studio/internal/resilience"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	// DefaultDriverURL is the default playwright-driver URL for local development.
	DefaultDriverURL = "http://127.0.0.1:39400"

	// DefaultRecordingTimeout is the timeout for recording operations (shorter, user-interactive).
	DefaultRecordingTimeout = 30 * time.Second

	// DefaultExecutionTimeout is the timeout for execution operations (longer, for slow playwright ops).
	DefaultExecutionTimeout = 5 * time.Minute

	// DriverExecutionTimeoutEnv allows operators to raise the HTTP deadline when
	// a single driver operation itself is expected to run longer than five minutes.
	DriverExecutionTimeoutEnv = "BAS_DRIVER_EXECUTION_TIMEOUT_MS"

	// PlaywrightDriverEnv is the environment variable for the driver URL.
	PlaywrightDriverEnv = "PLAYWRIGHT_DRIVER_URL"
	// PlaywrightDriverAdminSecretEnv authorizes only the loopback recovery
	// endpoint. It is never sent with normal lease-protected operations.
	PlaywrightDriverAdminSecretEnv = "PLAYWRIGHT_DRIVER_ADMIN_SECRET"
	SessionExecutionHeader         = "X-BAS-Execution-ID"
	SessionLeaseHeader             = "X-BAS-Session-Lease-ID"
	maxSessionAdmissionRetryDelay  = 500 * time.Millisecond
)

// HTTPDoer is an interface for making HTTP requests.
// This abstraction enables testing the client without a real HTTP server.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Compile-time interface enforcement
var _ HTTPDoer = (*http.Client)(nil)

// ClientInterface defines the subset of Client methods used by handlers.
// This interface enables testing with mock implementations while allowing
// handlers to call driver methods directly without service-layer indirection.
type ClientInterface interface {
	// Recording operations
	GetRecordingStatus(ctx context.Context, sessionID, executionID, leaseID string) (*RecordingStatusResponse, error)
	GetRecordedActions(ctx context.Context, sessionID, executionID, leaseID string) (*GetActionsResponse, error)

	// Navigation operations
	GetNavigationState(ctx context.Context, sessionID, executionID, leaseID, expectedPageID string) (*NavigationStateResponse, error)
	GetNavigationStack(ctx context.Context, sessionID, executionID, leaseID, expectedPageID string) (*NavigationStackResponse, error)

	// Viewport and stream operations
	UpdateViewport(ctx context.Context, sessionID, executionID, leaseID string, req *UpdateViewportRequest) (*UpdateViewportResponse, error)
	UpdateStreamSettings(ctx context.Context, sessionID, executionID, leaseID string, req *UpdateStreamSettingsRequest) (*UpdateStreamSettingsResponse, error)

	// Selector and replay operations
	ValidateSelector(ctx context.Context, sessionID, executionID, leaseID string, req *ValidateSelectorRequest) (*ValidateSelectorResponse, error)
	ReplayPreview(ctx context.Context, sessionID, executionID, leaseID string, req *ReplayPreviewRequest) (*ReplayPreviewResponse, error)

	// Screenshot and frame operations
	CaptureScreenshot(ctx context.Context, sessionID, executionID, leaseID string, req *CaptureScreenshotRequest) (*CaptureScreenshotResponse, error)
	GetFrame(ctx context.Context, sessionID, executionID, leaseID, queryParams string) (*GetFrameResponse, error)
}

// ForwardInputResponse identifies the sequence the driver actually applied.
// CoalescedCount reports pending pointer moves replaced by this applied move.
type ForwardInputResponse struct {
	Status          string `json:"status"`
	AppliedSequence uint64 `json:"applied_sequence"`
	CoalescedCount  int    `json:"coalesced_count"`
	InputID         string `json:"input_id,omitempty"`
}

// Compile-time interface enforcement for ClientInterface
var _ ClientInterface = (*Client)(nil)

// Client provides unified HTTP communication with the playwright-driver.
// It supports both recording mode and execution mode operations.
type Client struct {
	baseURL     string
	httpClient  HTTPDoer
	log         *logrus.Logger
	breaker     *resilience.Breaker
	adminSecret string
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithTimeout sets a custom HTTP timeout.
func WithTimeout(timeout time.Duration) ClientOption {
	return func(c *Client) {
		c.httpClient = &http.Client{Timeout: timeout}
	}
}

// WithHTTPClient sets a custom HTTP client (for testing).
func WithHTTPClient(client HTTPDoer) ClientOption {
	return func(c *Client) {
		c.httpClient = client
	}
}

// WithLogger sets a custom logger.
func WithLogger(log *logrus.Logger) ClientOption {
	return func(c *Client) {
		c.log = log
	}
}

// WithCircuitBreaker sets a custom circuit breaker.
func WithCircuitBreaker(breaker *resilience.Breaker) ClientOption {
	return func(c *Client) {
		c.breaker = breaker
	}
}

// WithAdminSecret configures the loopback-only secret used exclusively by
// terminal-session reconciliation. Normal lease-protected operations never
// send this value.
func WithAdminSecret(secret string) ClientOption {
	return func(c *Client) {
		c.adminSecret = strings.TrimSpace(secret)
	}
}

// WithoutCircuitBreaker disables the circuit breaker.
func WithoutCircuitBreaker() ClientOption {
	return func(c *Client) {
		c.breaker = nil
	}
}

// NewClient creates a unified playwright driver client.
// By default, it uses the execution timeout (5 minutes) for operations
// and includes a circuit breaker for resilience.
// Use WithTimeout(DefaultRecordingTimeout) for recording-oriented usage.
// Use WithoutCircuitBreaker() to disable the circuit breaker.
func NewClient(opts ...ClientOption) (*Client, error) {
	driverURL := resolveDriverURL(true)
	if strings.TrimSpace(driverURL) == "" {
		return nil, fmt.Errorf("PLAYWRIGHT_DRIVER_URL is required")
	}

	log := logrus.StandardLogger()
	cfg := resilience.ConfigFromEnv("PLAYWRIGHT", "playwright-driver")
	cfg.Logger = log

	c := &Client{
		baseURL:     strings.TrimRight(driverURL, "/"),
		httpClient:  &http.Client{Timeout: configuredExecutionTimeout()},
		log:         log,
		breaker:     resilience.NewBreaker(cfg),
		adminSecret: strings.TrimSpace(os.Getenv(PlaywrightDriverAdminSecretEnv)),
	}

	for _, opt := range opts {
		opt(c)
	}

	// Update breaker logger if client logger was changed
	if c.breaker != nil && c.log != log {
		cfg.Logger = c.log
		c.breaker = resilience.NewBreaker(cfg)
	}

	return c, nil
}

// NewClientWithURL creates a client with a specific driver URL (for testing).
// By default includes a circuit breaker; use WithoutCircuitBreaker() to disable.
func NewClientWithURL(driverURL string, opts ...ClientOption) (*Client, error) {
	if strings.TrimSpace(driverURL) == "" {
		return nil, fmt.Errorf("driver URL is required")
	}

	log := logrus.StandardLogger()
	cfg := resilience.ConfigFromEnv("PLAYWRIGHT", "playwright-driver")
	cfg.Logger = log

	c := &Client{
		baseURL:     strings.TrimRight(driverURL, "/"),
		httpClient:  &http.Client{Timeout: configuredExecutionTimeout()},
		log:         log,
		breaker:     resilience.NewBreaker(cfg),
		adminSecret: strings.TrimSpace(os.Getenv(PlaywrightDriverAdminSecretEnv)),
	}

	for _, opt := range opts {
		opt(c)
	}

	// Update breaker logger if client logger was changed
	if c.breaker != nil && c.log != log {
		cfg.Logger = c.log
		c.breaker = resilience.NewBreaker(cfg)
	}

	return c, nil
}

func configuredExecutionTimeout() time.Duration {
	if raw := strings.TrimSpace(os.Getenv(DriverExecutionTimeoutEnv)); raw != "" {
		if milliseconds, err := strconv.ParseInt(raw, 10, 64); err == nil && milliseconds > 0 {
			return time.Duration(milliseconds) * time.Millisecond
		}
	}
	return DefaultExecutionTimeout
}

// NewRecordingClient creates a client optimized for recording operations (shorter timeout).
func NewRecordingClient(opts ...ClientOption) (*Client, error) {
	allOpts := append([]ClientOption{WithTimeout(DefaultRecordingTimeout)}, opts...)
	return NewClient(allOpts...)
}

// GetDriverURL returns the configured driver URL (for logging/debugging).
func (c *Client) GetDriverURL() string {
	return c.baseURL
}

// CircuitBreakerState returns the current state of the circuit breaker.
// Returns "disabled" if no circuit breaker is configured.
func (c *Client) CircuitBreakerState() string {
	if c.breaker == nil {
		return "disabled"
	}
	return string(c.breaker.State())
}

// IsCircuitOpen returns true if the circuit breaker is open (failing fast).
func (c *Client) IsCircuitOpen() bool {
	if c.breaker == nil {
		return false
	}
	return c.breaker.IsOpen()
}

// resolveDriverURL resolves the driver URL from environment or default.
func resolveDriverURL(allowDefault bool) string {
	raw := strings.TrimSpace(os.Getenv(PlaywrightDriverEnv))
	if raw != "" {
		return raw
	}
	if allowDefault {
		return DefaultDriverURL
	}
	return ""
}

// Health checks if the driver is reachable.
func (c *Client) Health(ctx context.Context) error {
	return c.checkHealth(ctx, nil)
}

// HealthForRelease also requires the supervised driver to report browser
// readiness and the identity of this retained start operation.
func (c *Client) HealthForRelease(ctx context.Context, releaseID, startOperationID string) error {
	return c.checkHealth(ctx, func(body io.Reader) error {
		var status struct {
			Ready            bool   `json:"ready"`
			ReleaseID        string `json:"runtime_release_id"`
			StartOperationID string `json:"start_operation_id"`
		}
		if err := json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&status); err != nil {
			return fmt.Errorf("decode Playwright driver readiness: %w", err)
		}
		if status.ReleaseID != releaseID || status.StartOperationID != startOperationID {
			return fmt.Errorf("Playwright driver health does not match this retained start")
		}
		if !status.Ready {
			return fmt.Errorf("retained Playwright driver is not ready")
		}
		return nil
	})
}

func (c *Client) checkHealth(ctx context.Context, validate func(io.Reader) error) error {
	if c == nil || c.httpClient == nil {
		return &Error{
			Op:      "health",
			Message: "client not configured",
			Hint:    "ensure NewClient() was called successfully",
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", http.NoBody)
	if err != nil {
		return &Error{
			Op:      "health",
			URL:     c.baseURL,
			Message: "failed to create health check request",
			Cause:   err,
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return &Error{
			Op:      "health",
			URL:     c.baseURL,
			Message: "playwright driver is not responding",
			Cause:   err,
			Hint:    "ensure playwright-driver is running (check 'make start' or lifecycle status)",
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return &Error{
			Op:      "health",
			URL:     c.baseURL,
			Status:  resp.StatusCode,
			Message: fmt.Sprintf("unhealthy status: %s", strings.TrimSpace(string(body))),
			Hint:    "check playwright-driver logs for errors",
		}
	}
	if validate != nil {
		if err := validate(resp.Body); err != nil {
			return err
		}
	}
	if c.breaker != nil && c.breaker.IsOpen() {
		c.breaker.Reset()
	}

	return nil
}

// CreateSession creates a new browser session.
// Used by both recording mode (with FrameStreaming) and execution mode (with RequiredCapabilities).
func (c *Client) CreateSession(ctx context.Context, req *CreateSessionRequest) (*CreateSessionResponse, error) {
	if c.log != nil {
		c.log.WithFields(logrus.Fields{
			"execution_id":    req.ExecutionID,
			"viewport_width":  req.Options.Viewport.Width,
			"viewport_height": req.Options.Viewport.Height,
		}).Debug("Creating playwright session")
	}

	var resp CreateSessionResponse
	if err := waitForSessionAdmission(ctx, 30*time.Second, 250*time.Millisecond, func() error {
		return c.post(ctx, "/session/start", req, &resp)
	}); err != nil {
		return nil, err
	}

	if strings.TrimSpace(resp.SessionID) == "" {
		return nil, &Error{
			Op:      "create_session",
			URL:     c.baseURL,
			Message: "driver returned empty session_id",
			Hint:    "driver may be overloaded or encountered an internal error",
		}
	}

	return &resp, nil
}

// waitForSessionAdmission retries only an explicit capacity rejection, which
// guarantees that no browser was allocated. Transport errors and ambiguous
// responses must never redispatch session creation. The caller can cancel the
// bounded wait; existing sessions are never evicted to admit a new execution.
func waitForSessionAdmission(ctx context.Context, budget, delay time.Duration, attempt func() error) error {
	deadline := time.Now().Add(budget)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := attempt()
		var driverErr *Error
		if !errors.As(err, &driverErr) || driverErr.Status != http.StatusTooManyRequests || !driverErr.IsSessionLimitError() {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return err
		}
		timer := time.NewTimer(min(delay, remaining))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if !time.Now().Before(deadline) {
			return err
		}
		delay = nextSessionAdmissionDelay(delay)
	}
}

func nextSessionAdmissionDelay(delay time.Duration) time.Duration {
	return min(delay*2, maxSessionAdmissionRetryDelay)
}

// CreateSessionForDrill executes the normal admission path with a scoped
// test token. Only BAS's controlled drill orchestrator uses this method.
func (c *Client) CreateSessionForDrill(ctx context.Context, req *CreateSessionRequest, token string) (*CreateSessionResponse, error) {
	var resp CreateSessionResponse
	if err := c.postWithHeaders(ctx, "/session/start", req, &resp, http.Header{"X-Playwright-Drill-Token": []string{token}}); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CloseSessionWithLease closes only the session currently leased by executionID.
func (c *Client) CloseSessionWithLease(ctx context.Context, sessionID, executionID, leaseID string) (*CloseSessionResponse, error) {
	var resp CloseSessionResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/close", url.PathEscape(sessionID)), &CloseSessionRequest{ExecutionID: executionID, LeaseID: leaseID}, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return &resp, errors.New("driver did not acknowledge session close")
	}
	return &resp, nil
}

// ListObservedSessions returns recovery metadata without mutating session
// activity. The endpoint is deliberately separate from normal session use so
// reconciliation cannot keep an idle session alive.
func (c *Client) ListObservedSessions(ctx context.Context) ([]ObservedSession, error) {
	secret := c.adminSecret
	if secret == "" {
		return nil, fmt.Errorf("%s is required for administrative session recovery", PlaywrightDriverAdminSecretEnv)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/observability/sessions", nil)
	if err != nil {
		return nil, fmt.Errorf("create observed session request: %w", err)
	}
	request.Header.Set("X-Playwright-Admin-Secret", secret)
	var resp ObservedSessionsResponse
	if err := c.doRequest(request, &resp, "GET /observability/sessions"); err != nil {
		return nil, err
	}
	return resp.Sessions, nil
}

// ForceCloseSession is an authenticated, loopback-only recovery operation.
// Normal callers must use CloseSessionWithLease. A missing secret fails closed
// rather than silently weakening the driver's lease ownership model.
func (c *Client) ForceCloseSession(ctx context.Context, sessionID, expectedOwnerExecutionID, expectedLeaseID string) error {
	secret := c.adminSecret
	if secret == "" {
		return fmt.Errorf("%s is required for administrative session recovery", PlaywrightDriverAdminSecretEnv)
	}
	body, err := json.Marshal(map[string]string{
		"expected_owner_execution_id": expectedOwnerExecutionID,
		"expected_lease_id":           expectedLeaseID,
	})
	if err != nil {
		return fmt.Errorf("encode force-close ownership: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+fmt.Sprintf("/session/%s/force-close", url.PathEscape(sessionID)), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create force-close request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Playwright-Admin-Secret", secret)
	return c.doRequest(req, &CloseSessionResponse{}, "POST /session/:id/force-close")
}

// SetAdministrativeSecret configures recovery for a sidecar managed by this
// API process. It is called during startup before the client serves requests.
func (c *Client) SetAdministrativeSecret(secret string) {
	c.adminSecret = strings.TrimSpace(secret)
}

// ReleaseSessionLease releases only the session currently leased by executionID
// while retaining the browser resource for an explicitly later reuse.
func (c *Client) ReleaseSessionLease(ctx context.Context, sessionID, executionID, leaseID string) error {
	var resp ReleaseSessionResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/release", url.PathEscape(sessionID)), &ReleaseSessionRequest{ExecutionID: executionID, LeaseID: leaseID}, &resp); err != nil {
		return err
	}
	if !resp.Success {
		return errors.New("driver did not acknowledge session lease release")
	}
	return nil
}

// DownloadArtifact streams an artifact file from the driver.
func (c *Client) DownloadArtifact(ctx context.Context, path string) (*ArtifactDownload, error) {
	if c == nil || c.httpClient == nil {
		return nil, &Error{
			Op:      "download_artifact",
			Message: "client not configured",
			Hint:    "ensure NewClient() was called successfully",
		}
	}

	endpoint := fmt.Sprintf("%s/artifacts?path=%s", c.baseURL, url.QueryEscape(path))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, &Error{
			Op:      "download_artifact",
			URL:     endpoint,
			Message: "failed to create artifact download request",
			Cause:   err,
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &Error{
			Op:      "download_artifact",
			URL:     endpoint,
			Message: "failed to reach driver for artifact download",
			Cause:   err,
		}
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		return nil, &Error{
			Op:      "download_artifact",
			URL:     endpoint,
			Status:  resp.StatusCode,
			Message: strings.TrimSpace(string(body)),
		}
	}

	size := resp.ContentLength
	if size < 0 {
		size = 0
	}
	return &ArtifactDownload{
		Reader:      resp.Body,
		ContentType: resp.Header.Get("Content-Type"),
		Size:        size,
	}, nil
}

// ResetSession resets a session to clean state (for execution reuse).
func (c *Client) ResetSession(ctx context.Context, sessionID, executionID, leaseID string) error {
	var response struct {
		Success bool `json:"success"`
	}
	if err := c.post(ctx, fmt.Sprintf("/session/%s/reset", url.PathEscape(sessionID)), map[string]string{
		"execution_id": executionID, "lease_id": leaseID,
	}, &response); err != nil {
		return err
	}
	if !response.Success {
		return errors.New("driver did not acknowledge session reset")
	}
	return nil
}

// StartRecording starts recording user actions in a session.
func (c *Client) StartRecording(ctx context.Context, sessionID, executionID, leaseID string, req *StartRecordingRequest) (*StartRecordingResponse, error) {
	if req == nil || strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("recording start requires options, execution ID and lease ID")
	}
	envelope := struct {
		StartRecordingRequest
		ExecutionID string `json:"execution_id"`
		LeaseID     string `json:"lease_id"`
	}{*req, executionID, leaseID}
	var resp StartRecordingResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/start", url.PathEscape(sessionID)), envelope, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// StopRecording stops recording user actions.
func (c *Client) StopRecording(ctx context.Context, sessionID, executionID, leaseID string) (*StopRecordingResponse, error) {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("recording stop requires execution ID and lease ID")
	}
	var resp StopRecordingResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/stop", url.PathEscape(sessionID)), map[string]string{
		"execution_id": executionID, "lease_id": leaseID,
	}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetRecordingStatus gets the current recording status.
func (c *Client) GetRecordingStatus(ctx context.Context, sessionID, executionID, leaseID string) (*RecordingStatusResponse, error) {
	var resp RecordingStatusResponse
	if err := c.getWithSessionOwner(ctx, fmt.Sprintf("/session/%s/record/status", url.PathEscape(sessionID)), executionID, leaseID, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetRecordedActions retrieves all recorded actions for a session.
func (c *Client) GetRecordedActions(ctx context.Context, sessionID, executionID, leaseID string) (*GetActionsResponse, error) {
	path := fmt.Sprintf("/session/%s/record/actions", url.PathEscape(sessionID))
	var raw struct {
		SessionID   string            `json:"session_id"`
		IsRecording bool              `json:"is_recording"`
		Actions     []RecordedAction  `json:"actions"`
		Entries     []json.RawMessage `json:"entries"`
	}
	if err := c.getWithSessionOwner(ctx, path, executionID, leaseID, &raw); err != nil {
		return nil, err
	}

	actions := raw.Actions
	if actions == nil {
		actions = []RecordedAction{}
	}
	for i := range actions {
		RedactSensitiveValues(&actions[i])
	}

	var entries []*bastimeline.TimelineEntry
	sanitizedRawEntries := make([]json.RawMessage, 0, len(raw.Entries))
	for _, entryRaw := range raw.Entries {
		if len(entryRaw) == 0 {
			sanitizedRawEntries = append(sanitizedRawEntries, entryRaw)
			continue
		}
		var entry bastimeline.TimelineEntry
		if err := protojson.Unmarshal(entryRaw, &entry); err != nil {
			return nil, fmt.Errorf("parse recorded entry: %w", err)
		}
		if RedactSensitiveTimelineEntry(&entry) {
			sanitized, err := protojson.Marshal(&entry)
			if err != nil {
				return nil, fmt.Errorf("encode redacted recorded entry: %w", err)
			}
			entryRaw = sanitized
		}
		sanitizedRawEntries = append(sanitizedRawEntries, entryRaw)
		entries = append(entries, &entry)
	}

	return &GetActionsResponse{
		SessionID:       raw.SessionID,
		IsRecording:     raw.IsRecording,
		Actions:         actions,
		Entries:         sanitizedRawEntries,
		TimelineEntries: entries,
	}, nil
}

// AcknowledgeRecordedActions removes only the entries already committed by the caller.
func (c *Client) AcknowledgeRecordedActions(ctx context.Context, sessionID, executionID, leaseID string, ids []string) error {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return errors.New("recording acknowledgement requires execution ID and lease ID")
	}
	var receipt struct {
		EntryIDs []string `json:"entry_ids"`
	}
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/actions/ack", url.PathEscape(sessionID)), map[string]interface{}{
		"execution_id": executionID, "lease_id": leaseID, "entry_ids": ids,
	}, &receipt); err != nil {
		return err
	}
	if len(receipt.EntryIDs) != len(ids) {
		return errors.New("driver did not acknowledge the committed recording entries")
	}
	for i, id := range ids {
		if receipt.EntryIDs[i] != id {
			return errors.New("driver acknowledged different recording entries")
		}
	}
	return nil
}

// Navigate navigates under the caller's immutable execution lease.
func (c *Client) Navigate(ctx context.Context, sessionID, executionID, leaseID string, req *NavigateRequest) (*NavigateResponse, error) {
	if req == nil || strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("navigation requires options, execution ID and lease ID")
	}
	envelope := struct {
		NavigateRequest
		ExecutionID string `json:"execution_id"`
		LeaseID     string `json:"lease_id"`
	}{*req, executionID, leaseID}
	var resp NavigateResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/navigate", url.PathEscape(sessionID)), envelope, &resp); err != nil {
		return nil, err
	}
	if strings.TrimSpace(resp.DriverPageID) == "" {
		return nil, errors.New("navigation completed without a browser page identity")
	}
	return &resp, nil
}

// NavigateHistory applies one supported history operation under the caller's lease.
func (c *Client) NavigateHistory(ctx context.Context, sessionID, executionID, leaseID string, operation HistoryNavigation, req *HistoryNavigationRequest) (*HistoryNavigationResponse, error) {
	if req == nil || strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("history navigation requires options, execution ID and lease ID")
	}
	switch operation {
	case HistoryReload, HistoryBack, HistoryForward:
	default:
		return nil, fmt.Errorf("unsupported history navigation %q", operation)
	}
	envelope := struct {
		HistoryNavigationRequest
		ExecutionID string `json:"execution_id"`
		LeaseID     string `json:"lease_id"`
	}{*req, executionID, leaseID}
	var resp HistoryNavigationResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/%s", url.PathEscape(sessionID), operation), envelope, &resp); err != nil {
		return nil, err
	}
	if strings.TrimSpace(resp.DriverPageID) == "" {
		return nil, errors.New("navigation completed without a browser page identity")
	}
	return &resp, nil
}

// readNavigation attributes browser observations to the admitted lease and page.
func (c *Client) readNavigation(ctx context.Context, sessionID, executionID, leaseID, expectedPageID, kind string, urlOnly bool, response any) error {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" || strings.TrimSpace(expectedPageID) == "" {
		return errors.New("navigation read requires execution ID, lease ID and page ID")
	}
	query := url.Values{"execution_id": {executionID}, "lease_id": {leaseID}, "expected_page_id": {expectedPageID}}
	if urlOnly {
		query.Set("url_only", "true")
	}
	return c.get(ctx, fmt.Sprintf("/session/%s/record/navigation-%s?%s", url.PathEscape(sessionID), kind, query.Encode()), response)
}

// GetInputURL checks the live page without asking the renderer for title or history.
func (c *Client) GetInputURL(ctx context.Context, sessionID, executionID, leaseID, expectedPageID string) (string, error) {
	var resp NavigationStateResponse
	err := c.readNavigation(ctx, sessionID, executionID, leaseID, expectedPageID, "state", true, &resp)
	return resp.URL, err
}

// GetNavigationState retrieves the current navigation state (recording mode).
func (c *Client) GetNavigationState(ctx context.Context, sessionID, executionID, leaseID, expectedPageID string) (*NavigationStateResponse, error) {
	var resp NavigationStateResponse
	if err := c.readNavigation(ctx, sessionID, executionID, leaseID, expectedPageID, "state", false, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetNavigationStack retrieves the navigation history stack for back/forward popup.
func (c *Client) GetNavigationStack(ctx context.Context, sessionID, executionID, leaseID, expectedPageID string) (*NavigationStackResponse, error) {
	var resp NavigationStackResponse
	if err := c.readNavigation(ctx, sessionID, executionID, leaseID, expectedPageID, "stack", false, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// UpdateViewport updates the viewport dimensions.
func (c *Client) UpdateViewport(ctx context.Context, sessionID, executionID, leaseID string, req *UpdateViewportRequest) (*UpdateViewportResponse, error) {
	if req == nil || strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" || strings.TrimSpace(req.ExpectedPageID) == "" {
		return nil, errors.New("viewport update requires options, execution ID, lease ID and page ID")
	}
	body := struct {
		UpdateViewportRequest
		ExecutionID string `json:"execution_id"`
		LeaseID     string `json:"lease_id"`
	}{*req, executionID, leaseID}
	var resp UpdateViewportResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/viewport", url.PathEscape(sessionID)), body, &resp); err != nil {
		return nil, err
	}
	if resp.DriverPageID != req.ExpectedPageID || resp.Width <= 0 || resp.Height <= 0 {
		return nil, errors.New("viewport update returned an invalid page or dimensions")
	}
	return &resp, nil
}

// ValidateSelector validates a selector on the current page.
func (c *Client) ValidateSelector(ctx context.Context, sessionID, executionID, leaseID string, req *ValidateSelectorRequest) (*ValidateSelectorResponse, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	owned := *req
	owned.ExecutionID, owned.LeaseID = executionID, leaseID
	var resp ValidateSelectorResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/validate-selector", url.PathEscape(sessionID)), &owned, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ReplayPreview replays recorded actions for testing.
func (c *Client) ReplayPreview(ctx context.Context, sessionID, executionID, leaseID string, req *ReplayPreviewRequest) (*ReplayPreviewResponse, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	owned := *req
	owned.ExecutionID, owned.LeaseID = executionID, leaseID
	var resp ReplayPreviewResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/replay-preview", url.PathEscape(sessionID)), &owned, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// UpdateStreamSettings updates the stream settings for a session.
func (c *Client) UpdateStreamSettings(ctx context.Context, sessionID, executionID, leaseID string, req *UpdateStreamSettingsRequest) (*UpdateStreamSettingsResponse, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	owned := *req
	owned.ExecutionID, owned.LeaseID = executionID, leaseID
	var resp UpdateStreamSettingsResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/stream-settings", url.PathEscape(sessionID)), &owned, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CaptureScreenshot captures a screenshot from the current page.
func (c *Client) CaptureScreenshot(ctx context.Context, sessionID, executionID, leaseID string, req *CaptureScreenshotRequest) (*CaptureScreenshotResponse, error) {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("screenshot capture requires execution ID and lease ID")
	}
	copy := *req
	copy.ExecutionID, copy.LeaseID = executionID, leaseID
	var resp CaptureScreenshotResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/screenshot", url.PathEscape(sessionID)), &copy, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetFrame retrieves the current frame from the session.
func (c *Client) GetFrame(ctx context.Context, sessionID, executionID, leaseID, queryParams string) (*GetFrameResponse, error) {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("frame capture requires execution ID and lease ID")
	}
	path := fmt.Sprintf("/session/%s/record/frame", url.PathEscape(sessionID))
	query := url.Values{"execution_id": {executionID}, "lease_id": {leaseID}}
	if queryParams != "" {
		requested, err := url.ParseQuery(queryParams)
		if err != nil || requested.Has("execution_id") || requested.Has("lease_id") {
			return nil, errors.New("frame query contains invalid or reserved owner fields")
		}
		for key, values := range requested {
			for _, value := range values {
				query.Add(key, value)
			}
		}
	}
	path += "?" + query.Encode()
	var resp GetFrameResponse
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, err
	}
	if resp.SessionID != sessionID || resp.Image == "" || resp.Mime != "image/jpeg" ||
		resp.Width <= 0 || resp.Height <= 0 || resp.CapturedAt == "" || resp.ContentHash == "" {
		return nil, errors.New("driver returned an invalid live frame receipt")
	}
	return &resp, nil
}

// ForwardInput forwards pointer/keyboard/wheel events to the driver.
func (c *Client) ForwardInput(ctx context.Context, sessionID, executionID, leaseID string, body []byte) (*ForwardInputResponse, error) {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("live input requires execution ID and lease ID")
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal(body, &input); err != nil || input == nil {
		return nil, errors.New("live input requires a JSON object")
	}
	// The owned Session supplies authority; caller JSON cannot override it.
	input["execution_id"], _ = json.Marshal(executionID)
	input["lease_id"], _ = json.Marshal(leaseID)
	var receipt ForwardInputResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/input", url.PathEscape(sessionID)), input, &receipt); err != nil {
		return nil, err
	}
	if receipt.Status != "ok" || receipt.AppliedSequence == 0 {
		return nil, errors.New("driver returned an invalid live input receipt")
	}
	return &receipt, nil
}

// SetActivePage switches the active page for frame streaming and input forwarding.
// The driverPageID is the Playwright driver's internal identifier for the page.
func (c *Client) SetActivePage(ctx context.Context, sessionID, executionID, leaseID, driverPageID string) error {
	req := map[string]string{
		"page_id": driverPageID, "execution_id": executionID, "lease_id": leaseID,
	}
	return c.post(ctx, fmt.Sprintf("/session/%s/record/active-page", url.PathEscape(sessionID)), req, nil)
}

// ClosePageResponse identifies the closed browser page and resulting selection.
type ClosePageResponse struct {
	ClosedPageID string `json:"closed_page_id"`
	ActivePageID string `json:"active_page_id"`
}

func (c *Client) ClosePage(ctx context.Context, sessionID, executionID, leaseID, pageID string) (*ClosePageResponse, error) {
	var response ClosePageResponse
	req := map[string]string{"page_id": pageID, "execution_id": executionID, "lease_id": leaseID}
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/close-page", url.PathEscape(sessionID)), req, &response); err != nil {
		return nil, err
	}
	if response.ClosedPageID != pageID || response.ActivePageID == pageID {
		return nil, errors.New("browser close receipt does not match the requested page")
	}
	return &response, nil
}

// CreatePageResponse is the response from creating a new page.
type CreatePageResponse struct {
	DriverPageID string  `json:"driver_page_id"`
	URL          string  `json:"url"`
	Title        string  `json:"title"`
	FaviconURL   *string `json:"favicon_url,omitempty"`
}

// CreatePage creates a new page (tab) in the browser session.
func (c *Client) CreatePage(ctx context.Context, sessionID, executionID, leaseID, pageURL string) (*CreatePageResponse, error) {
	return c.createPage(ctx, sessionID, executionID, leaseID, pageURL, "")
}

// CreatePopupPage creates a page through a specific opener page in the same
// owned session, preserving the browser's opener relationship.
func (c *Client) CreatePopupPage(ctx context.Context, sessionID, executionID, leaseID, pageURL, openerPageID string) (*CreatePageResponse, error) {
	if strings.TrimSpace(openerPageID) == "" {
		return nil, errors.New("popup opener page identity is required")
	}
	return c.createPage(ctx, sessionID, executionID, leaseID, pageURL, openerPageID)
}

func (c *Client) createPage(ctx context.Context, sessionID, executionID, leaseID, pageURL, openerPageID string) (*CreatePageResponse, error) {
	req := map[string]string{"url": pageURL, "execution_id": executionID, "lease_id": leaseID}
	if openerPageID != "" {
		req["opener_driver_page_id"] = openerPageID
	}
	var resp CreatePageResponse
	if err := c.post(ctx, fmt.Sprintf("/session/%s/record/new-page", url.PathEscape(sessionID)), req, &resp); err != nil {
		return nil, err
	}
	if strings.TrimSpace(resp.DriverPageID) == "" {
		return nil, errors.New("created browser page has no identity")
	}
	return &resp, nil
}

// GetStorageState retrieves the browser storage state for session persistence.
func (c *Client) GetStorageState(ctx context.Context, sessionID, executionID, leaseID string) (json.RawMessage, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	var resp struct {
		StorageState json.RawMessage `json:"storage_state"`
	}
	if err := c.getWithSessionOwner(ctx, fmt.Sprintf("/session/%s/storage-state", url.PathEscape(sessionID)), executionID, leaseID, &resp); err != nil {
		return nil, err
	}
	return resp.StorageState, nil
}

// GetServiceWorkers retrieves the service workers for a session.
func (c *Client) GetServiceWorkers(ctx context.Context, sessionID, executionID, leaseID string) (*GetServiceWorkersResponse, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	var resp GetServiceWorkersResponse
	if err := c.getWithSessionOwner(ctx, fmt.Sprintf("/session/%s/service-workers", url.PathEscape(sessionID)), executionID, leaseID, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// UnregisterAllServiceWorkers unregisters all service workers for a session.
func (c *Client) UnregisterAllServiceWorkers(ctx context.Context, sessionID, executionID, leaseID string) (*UnregisterServiceWorkersResponse, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	var resp UnregisterServiceWorkersResponse
	if err := c.deleteWithSessionOwner(ctx, fmt.Sprintf("/session/%s/service-workers", url.PathEscape(sessionID)), executionID, leaseID, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// UnregisterServiceWorker unregisters a specific service worker by scope URL.
func (c *Client) UnregisterServiceWorker(ctx context.Context, sessionID, scopeURL, executionID, leaseID string) (*UnregisterServiceWorkerResponse, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	var resp UnregisterServiceWorkerResponse
	if err := c.deleteWithSessionOwner(ctx, fmt.Sprintf("/session/%s/service-workers/%s", url.PathEscape(sessionID), url.PathEscape(scopeURL)), executionID, leaseID, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// RunInstruction executes a compiled instruction and returns the step outcome.
// This is the primary execution method used by the workflow executor.
func (c *Client) RunInstruction(ctx context.Context, sessionID, executionID, leaseID string, operationSequence uint64, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return contracts.StepOutcome{}, errors.New("execution_id and lease_id are required to run an instruction")
	}
	requestBody, err := buildInstructionPayload(instruction)
	if err != nil {
		return contracts.StepOutcome{}, err
	}
	requestBody["execution_id"] = executionID
	requestBody["lease_id"] = leaseID
	requestBody["operation_sequence"] = operationSequence
	requestBody["invocation_id"] = instruction.InvocationID
	requestBody["attempt"] = instruction.Attempt
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(requestBody); err != nil {
		return contracts.StepOutcome{}, fmt.Errorf("encode run request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/session/%s/run", c.baseURL, url.PathEscape(sessionID))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return contracts.StepOutcome{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Idempotency-Key", fmt.Sprintf("%s:%d", leaseID, operationSequence))
	setWorkspaceControl(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return uncertainInstructionOutcome(instruction, fmt.Errorf("run instruction: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return uncertainInstructionOutcome(instruction, &Error{
			Op: "run instruction", Status: resp.StatusCode, Message: strings.TrimSpace(string(body)),
		})
	}

	outcome, err := decodeStepOutcome(resp.Body)
	if err != nil {
		return uncertainInstructionOutcome(instruction, err)
	}
	return outcome, nil
}

// A lost/invalid response cannot prove whether the browser already acted. The
// executor must not turn transport uncertainty into a fresh declared attempt.
func uncertainInstructionOutcome(instruction contracts.CompiledInstruction, err error) (contracts.StepOutcome, error) {
	kind := contracts.FailureKindInfra
	if errors.Is(err, context.DeadlineExceeded) {
		kind = contracts.FailureKindTimeout
	}
	if errors.Is(err, context.Canceled) {
		kind = contracts.FailureKindCancelled
	}
	return contracts.StepOutcome{
		StepIndex: instruction.Index, NodeID: instruction.NodeID, Attempt: instruction.Attempt,
		Failure: &contracts.StepFailure{Kind: kind, Code: contracts.FailureCodeInstructionOutcomeUncertain, Message: err.Error(), Retryable: false},
	}, err
}

func buildInstructionPayload(instruction contracts.CompiledInstruction) (map[string]any, error) {
	if instruction.Action == nil {
		return nil, fmt.Errorf("instruction %s has no typed action", instruction.NodeID)
	}

	payload := make(map[string]any)
	wire := map[string]any{
		"index":   instruction.Index,
		"node_id": instruction.NodeID,
	}

	if instruction.PreloadHTML != "" {
		wire["preload_html"] = instruction.PreloadHTML
	}
	if len(instruction.Context) > 0 {
		context := make(map[string]any, len(instruction.Context))
		for key, value := range instruction.Context {
			context[key] = contracts.WrapJsonValue(value)
		}
		wire["context"] = context
	}
	if len(instruction.Metadata) > 0 {
		wire["metadata"] = instruction.Metadata
	}

	actionJSON, err := protojson.MarshalOptions{EmitUnpopulated: false, UseEnumNumbers: true}.Marshal(instruction.Action)
	if err != nil {
		return nil, fmt.Errorf("encode action: %w", err)
	}
	var action map[string]any
	if err := json.Unmarshal(actionJSON, &action); err != nil {
		return nil, fmt.Errorf("decode action: %w", err)
	}
	wire["action"] = action

	// This payload is assembled field by field, so anything added to
	// CompiledInstruction and not copied here is silently dropped rather than
	// failing to compile. Telemetry is opt-in: omitted when unset so the driver
	// keeps its own defaults.
	if instruction.Telemetry != nil {
		telemetryJSON, err := protojson.MarshalOptions{EmitUnpopulated: false, UseEnumNumbers: true}.Marshal(instruction.Telemetry)
		if err != nil {
			return nil, fmt.Errorf("encode telemetry directive: %w", err)
		}
		var telemetry map[string]any
		if err := json.Unmarshal(telemetryJSON, &telemetry); err != nil {
			return nil, fmt.Errorf("decode telemetry directive: %w", err)
		}
		wire["telemetry"] = telemetry
	}

	payload["instruction"] = wire
	return payload, nil
}

// decodeStepOutcome converts the driver response into a StepOutcome,
// decoding inline base64 screenshot/DOM payloads.
func decodeStepOutcome(r io.Reader) (contracts.StepOutcome, error) {
	var resp StepOutcomeResponse
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return contracts.StepOutcome{}, fmt.Errorf("decode driver outcome: %w", err)
	}

	out := resp.StepOutcome
	out.SchemaVersion = contracts.StepOutcomeSchemaVersion
	out.PayloadVersion = contracts.PayloadVersion
	if len(resp.ConditionWire) > 0 && string(resp.ConditionWire) != "null" {
		var condition basbase.ConditionOutcome
		if err := protojson.Unmarshal(resp.ConditionWire, &condition); err != nil {
			return contracts.StepOutcome{}, fmt.Errorf("decode condition outcome: %w", err)
		}
		out.Condition = contracts.ProtoToConditionOutcome(&condition)
	}

	if resp.ScreenshotBase64 != "" {
		data, err := base64.StdEncoding.DecodeString(resp.ScreenshotBase64)
		if err != nil {
			return contracts.StepOutcome{}, fmt.Errorf("decode screenshot: %w", err)
		}
		out.Screenshot = &contracts.Screenshot{
			Data:        data,
			MediaType:   resp.ScreenshotMediaType,
			CaptureTime: time.Now().UTC(),
			Width:       resp.ScreenshotWidth,
			Height:      resp.ScreenshotHeight,
		}
	}

	if resp.DOMHTML != "" {
		out.DOMSnapshot = &contracts.DOMSnapshot{
			HTML:        resp.DOMHTML,
			Preview:     resp.DOMPreview,
			CollectedAt: time.Now().UTC(),
		}
	}

	if resp.VideoPath != "" || resp.TracePath != "" {
		if out.Notes == nil {
			out.Notes = map[string]string{}
		}
		if resp.VideoPath != "" {
			out.Notes["video_path"] = resp.VideoPath
		}
		if resp.TracePath != "" {
			out.Notes["trace_path"] = resp.TracePath
		}
	}

	// Copy element snapshot if provided by driver (enables execution debugging)
	if resp.ElementSnapshot != nil {
		out.ElementSnapshot = resp.ElementSnapshot
	}

	// Convert wire format console logs to contracts format.
	// The driver sends camelCase "consoleLogs" but contracts.StepOutcome expects snake_case "console_logs".
	if len(resp.ConsoleLogsWire) > 0 {
		out.ConsoleLogs = make([]contracts.ConsoleLogEntry, len(resp.ConsoleLogsWire))
		for i, wire := range resp.ConsoleLogsWire {
			ts, _ := time.Parse(time.RFC3339Nano, wire.Timestamp)
			out.ConsoleLogs[i] = contracts.ConsoleLogEntry{
				Type:      wire.Type,
				Text:      wire.Text,
				Timestamp: ts,
				Stack:     wire.Stack,
				Location:  wire.Location,
			}
		}
	}

	// Convert wire format network events to contracts format.
	// The driver sends camelCase "networkEvents" but contracts.StepOutcome expects snake_case "network".
	if len(resp.NetworkEventsWire) > 0 {
		out.Network = make([]contracts.NetworkEvent, len(resp.NetworkEventsWire))
		for i, wire := range resp.NetworkEventsWire {
			ts, _ := time.Parse(time.RFC3339Nano, wire.Timestamp)
			out.Network[i] = contracts.NetworkEvent{
				Type:                wire.Type,
				URL:                 wire.URL,
				Method:              wire.Method,
				ResourceType:        wire.ResourceType,
				Status:              wire.Status,
				OK:                  wire.OK,
				Failure:             wire.Failure,
				Timestamp:           ts,
				RequestHeaders:      wire.RequestHeaders,
				ResponseHeaders:     wire.ResponseHeaders,
				RequestBodyPreview:  wire.RequestBodyPreview,
				ResponseBodyPreview: wire.ResponseBodyPreview,
				Truncated:           wire.Truncated,
			}
		}
	}

	// Extract assertion outcome from ExtractedData if present.
	// The playwright-driver returns assertion results in extracted_data.assertion,
	// but the executor expects it in the top-level Assertion field.
	if out.Assertion == nil && out.ExtractedData != nil {
		logrus.WithFields(logrus.Fields{
			"extracted_data": out.ExtractedData,
			"step_type":      out.StepType,
		}).Debug("Checking ExtractedData for assertion")
		if assertionRaw, ok := out.ExtractedData["assertion"]; ok {
			out.Assertion = contracts.ToAssertionOutcome(assertionRaw)
			logrus.WithFields(logrus.Fields{
				"assertion_raw": assertionRaw,
				"assertion":     out.Assertion,
			}).Debug("Extracted assertion from ExtractedData")
		}
	}

	return out, nil
}

// ResolveMaxConcurrentSessions returns the configured max concurrent sessions.
// Falls back to driver default (10) when no override is provided.
func ResolveMaxConcurrentSessions() int {
	const (
		driverDefaultMaxSessions = 10
		maxSessionsCeiling       = 100
		minSessionsFloor         = 1
	)

	envVal := strings.TrimSpace(os.Getenv("MAX_SESSIONS"))
	if envVal != "" {
		if parsed, err := strconv.Atoi(envVal); err == nil && parsed >= minSessionsFloor && parsed <= maxSessionsCeiling {
			return parsed
		}
	}

	return driverDefaultMaxSessions
}

// HTTP helper methods

func validateSessionOwner(executionID, leaseID string) error {
	if strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return errors.New("session route requires execution ID and lease ID")
	}
	return nil
}

func setSessionOwnerHeaders(headers http.Header, executionID, leaseID string) {
	headers.Set(SessionExecutionHeader, executionID)
	headers.Set(SessionLeaseHeader, leaseID)
}

func (c *Client) getWithSessionOwner(ctx context.Context, path, executionID, leaseID string, response interface{}) error {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	setSessionOwnerHeaders(req.Header, executionID, leaseID)
	setWorkspaceControl(req)
	return c.doRequest(req, response, "GET "+path)
}

func (c *Client) deleteWithSessionOwner(ctx context.Context, path, executionID, leaseID string, response interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	setSessionOwnerHeaders(req.Header, executionID, leaseID)
	return c.doRequest(req, response, "DELETE "+path)
}

func (c *Client) get(ctx context.Context, path string, response interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	return c.doRequest(req, response, "GET "+path)
}

func (c *Client) post(ctx context.Context, path string, body interface{}, response interface{}) error {
	return c.postWithHeaders(ctx, path, body, response, nil)
}

func (c *Client) postWithHeaders(ctx context.Context, path string, body interface{}, response interface{}, headers http.Header) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(jsonBody))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	setWorkspaceControl(req)
	return c.doRequest(req, response, "POST "+path)
}

func (c *Client) postNoBody(ctx context.Context, path string, response interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	return c.doRequest(req, response, "POST "+path)
}

func (c *Client) delete(ctx context.Context, path string, response interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	return c.doRequest(req, response, "DELETE "+path)
}

func (c *Client) doRequest(req *http.Request, response interface{}, operation string) error {
	// If circuit breaker is configured, wrap the request
	if c.breaker != nil {
		_, err := c.breaker.Execute(func() (any, error) {
			return nil, c.doRequestInternal(req, response, operation)
		})
		if err != nil {
			// Check if this is a circuit breaker open error
			if errors.Is(err, resilience.ErrCircuitOpen) {
				return &Error{
					Op:      operation,
					URL:     c.baseURL,
					Message: "circuit breaker open - playwright driver appears unavailable",
					Cause:   err,
					Hint:    "the driver has failed multiple times recently; it will be retried automatically after a cooldown period",
				}
			}
			return err
		}
		return nil
	}

	return c.doRequestInternal(req, response, operation)
}

func (c *Client) doRequestInternal(req *http.Request, response interface{}, operation string) error {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return &Error{
			Op:      operation,
			URL:     c.baseURL,
			Message: "driver unavailable",
			Cause:   err,
			Hint:    "verify playwright-driver is running and PLAYWRIGHT_DRIVER_URL is correct",
		}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		bodyStr := strings.TrimSpace(string(body))
		hint := hintForDriverFailure(bodyStr)
		return &Error{
			Op:      operation,
			URL:     c.baseURL,
			Status:  resp.StatusCode,
			Message: bodyStr,
			Hint:    hint,
		}
	}

	if response != nil && len(body) > 0 {
		if err := json.Unmarshal(body, response); err != nil {
			return fmt.Errorf("parse response: %w", err)
		}
	}

	return nil
}

// SessionRouteRequest is the broker's escape hatch for driver session endpoints
// whose response is intentionally proxied without interpreting its schema.
// Callers must still enter through automation/session's owned Session.
func (c *Client) SessionRouteRequest(ctx context.Context, sessionID, executionID, leaseID, method, suffix string, body []byte, headers http.Header) (*http.Response, error) {
	allowed := map[string]bool{
		http.MethodGet + " /record/debug":          true,
		http.MethodPost + " /ai-navigate":          true,
		http.MethodPost + " /ai-navigate/abort":    true,
		http.MethodPost + " /ai-navigate/resume":   true,
		http.MethodPost + " /extensions/install":   true,
		http.MethodPost + " /extensions/load":      true,
		http.MethodPost + " /extensions/reload":    true,
		http.MethodPost + " /extensions/unload":    true,
		http.MethodPost + " /extensions/validate":  true,
		http.MethodGet + " /extensions/inventory":  true,
		http.MethodPost + " /extensions/inventory": true,
		http.MethodPost + " /audio/restart":        true,
		http.MethodPost + " /audio/stop":           true,
		http.MethodPost + " /audio/diagnostics":    true,
	}
	if strings.TrimSpace(sessionID) == "" || validateSessionOwner(executionID, leaseID) != nil || !allowed[method+" "+suffix] {
		return nil, errors.New("invalid session route")
	}
	endpoint := c.baseURL + "/session/" + url.PathEscape(sessionID) + suffix
	var requestBody io.Reader
	if body != nil {
		requestBody = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, requestBody)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	setSessionOwnerHeaders(req.Header, executionID, leaseID)
	// Authorization is forwarded only to the AI start endpoint. Callers cannot
	// smuggle arbitrary headers into other driver routes through this broker.
	if method == http.MethodPost && suffix == "/ai-navigate" && headers != nil {
		if values := headers.Values("Authorization"); len(values) == 1 && strings.HasPrefix(values[0], "Bearer ") && strings.TrimSpace(strings.TrimPrefix(values[0], "Bearer ")) != "" {
			req.Header.Set("Authorization", values[0])
		}
	}
	var response *http.Response
	operation := method + " /session/:id" + suffix
	call := func() error {
		resp, doErr := c.httpClient.Do(req)
		if doErr != nil {
			return &Error{Op: operation, URL: c.baseURL, Message: "driver unavailable", Cause: doErr, Hint: "verify playwright-driver is running and PLAYWRIGHT_DRIVER_URL is correct"}
		}
		response = resp
		if resp.StatusCode >= 400 {
			if method == http.MethodGet && suffix == "/record/debug" {
				return nil // The debug API is a transparent proxy and preserves upstream status/body.
			}
			payload, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return &Error{Op: operation, URL: c.baseURL, Status: resp.StatusCode, Message: strings.TrimSpace(string(payload)), Hint: hintForDriverFailure(string(payload))}
		}
		return nil
	}
	if c.breaker != nil {
		_, err = c.breaker.Execute(func() (any, error) { return nil, call() })
	} else {
		err = call()
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}

func hintForDriverFailure(message string) string {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "maximum concurrent sessions"):
		return "too many concurrent sessions - wait for other executions to complete or increase session limit"
	case strings.Contains(lower, "unsupported instruction"):
		return "instruction not supported - verify the playwright-driver build matches the API contract"
	case strings.Contains(lower, "browser") && strings.Contains(lower, "launch"):
		return "browser failed to launch - check chromium installation and system resources"
	case strings.Contains(lower, "selector") && (strings.Contains(lower, "not found") || strings.Contains(lower, "timeout")):
		return "selector failed - verify @selector keys match ui/src/constants/selectors.ts and add waits for UI transitions"
	case strings.Contains(lower, "timeout"):
		return "driver timed out - increase timeouts or ensure the UI is stable before asserting"
	default:
		return "check playwright-driver logs for details"
	}
}
