package reconcile

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
)

type BASCapturer struct {
	Resolve    func(ctx context.Context) (string, error)
	HTTPClient *http.Client
	Tokens     *servicetoken.Tokens
	// RetryWait is a test seam; production waits with the caller's context.
	RetryWait func(context.Context, time.Duration) error
}

// Accessibility JSON can include a large tree and style evidence, but should
// never let a malformed or runaway capture exhaust the validator process.
const maxCaptureResponseBytes int64 = 32 << 20

func readCaptureResponse(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read BAS CaptureService response: %v", ErrCaptureUnavailable, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: BAS CaptureService response exceeds %d bytes", ErrCaptureUnavailable, limit)
	}
	return data, nil
}

// CaptureAccessibility implements Capturer.
func (c BASCapturer) CaptureAccessibility(ctx context.Context, target CaptureTarget) (Snapshot, error) {
	baseURL, err := c.resolve(ctx)
	if err != nil || strings.TrimSpace(baseURL) == "" {
		if err != nil {
			return Snapshot{}, fmt.Errorf("%w: resolve BAS endpoint: %v", ErrCaptureUnavailable, err)
		}
		return Snapshot{}, fmt.Errorf("%w: BAS endpoint is empty", ErrCaptureUnavailable)
	}
	// Preserve the scenario identity instead of pre-resolving localhost. BAS
	// uses this shorthand to obtain the Experience Manager-owned readiness
	// profile and wait for a terminal ExperienceSurface state.
	targetURL := "scenario=" + target.Scenario + ",path=" + firstRoute([]string{target.Route})

	type dimensionsPayload struct {
		Width  int `json:"width,omitempty"`
		Height int `json:"height,omitempty"`
	}
	type fingerprintPayload struct {
		Locale      string `json:"locale,omitempty"`
		ColorScheme string `json:"colorScheme,omitempty"`
	}
	type browserProfilePayload struct {
		Fingerprint      *fingerprintPayload `json:"fingerprint,omitempty"`
		MotionPreference string              `json:"motionPreference,omitempty"`
		InteractionState string              `json:"interactionState,omitempty"`
	}
	type captureRequestPayload struct {
		URL string `json:"url"`
		// CaptureService is a Connect endpoint, whose canonical JSON field name
		// is lowerCamelCase. The response has always accepted both shapes, but a
		// snake_case request silently loses this optional capture flag.
		InlineAccessibility  bool                   `json:"inlineAccessibility"`
		Label                string                 `json:"label"`
		Dimensions           dimensionsPayload      `json:"dimensions,omitempty"`
		InlineComputedStyle  bool                   `json:"inlineComputedStyle,omitempty"`
		BrowserProfile       *browserProfilePayload `json:"browserProfile,omitempty"`
		InteractionState     string                 `json:"interactionState,omitempty"`
		Direction            string                 `json:"direction,omitempty"`
		PostReadinessDelayMs int                    `json:"postReadinessDelayMs,omitempty"`
	}
	payload := captureRequestPayload{
		URL:                 targetURL,
		InlineAccessibility: true,
		InlineComputedStyle: true,
		Label:               "experience-manager structure reconciliation",
	}
	// Geometry floors compare node bounds against the viewport, so a running
	// CSS transition makes them nondeterministic: an element captured mid-slide
	// reports an off-viewport x and fails a page that is fine once settled.
	// Reconciliation therefore measures with motion reduced unless the target
	// deliberately declares a preference, which still wins.
	motionPreference := target.MotionPreference
	if motionPreference == "" {
		motionPreference = "reduce"
	}
	payload.BrowserProfile = &browserProfilePayload{
		Fingerprint:      &fingerprintPayload{Locale: target.Locale, ColorScheme: target.ColorScheme},
		MotionPreference: motionPreference,
		InteractionState: target.InteractionState,
	}
	payload.InteractionState = target.InteractionState
	payload.Direction = target.Direction
	payload.PostReadinessDelayMs = target.SettleMs
	if target.ViewportWidth > 0 && target.ViewportHeight > 0 {
		payload.Dimensions = dimensionsPayload{Width: target.ViewportWidth, Height: target.ViewportHeight}
	}
	// The explicit post-readiness delay does not replace semantic readiness.

	encoded, err := json.Marshal(payload)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: encode BAS capture request: %v", ErrCaptureUnavailable, err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(baseURL, "/")+"/browser_automation_studio.v1.capture.CaptureService/Capture",
		strings.NewReader(string(encoded)),
	)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: create BAS capture request: %v", ErrCaptureUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Tokens == nil {
		return Snapshot{}, fmt.Errorf("%w: BAS capture service identity is unavailable", ErrCaptureUnavailable)
	}
	resp, err := c.captureWithRetry(ctx, req)
	if err != nil {
		return Snapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Snapshot{}, fmt.Errorf("%w: BAS CaptureService returned HTTP %d", ErrCaptureUnavailable, resp.StatusCode)
	}
	body, err := readCaptureResponse(resp.Body, maxCaptureResponseBytes)
	if err != nil {
		return Snapshot{}, err
	}
	var decoded struct {
		AccessibilityJSON      string `json:"accessibility_json"`
		AccessibilityJSONCamel string `json:"accessibilityJson"`
		Artifacts              []struct {
			Type      any               `json:"type"`
			Reference string            `json:"reference"`
			SizeBytes int64             `json:"size_bytes"`
			Metadata  map[string]string `json:"metadata"`
		} `json:"artifacts"`
		Readiness struct {
			DurationMS                   json.RawMessage `json:"duration_ms"`
			DurationMSCamel              json.RawMessage `json:"durationMs"`
			NavigationDurationMS         json.RawMessage `json:"navigation_duration_ms"`
			NavigationDurationMSCamel    json.RawMessage `json:"navigationDurationMs"`
			ReadinessWaitDurationMS      json.RawMessage `json:"readiness_wait_duration_ms"`
			ReadinessWaitDurationMSCamel json.RawMessage `json:"readinessWaitDurationMs"`
			SelectedStrategy             string          `json:"selected_strategy"`
			SelectedStrategyCamel        string          `json:"selectedStrategy"`
			Outcome                      string          `json:"outcome"`
			PostReadinessDelayMs         int             `json:"postReadinessDelayMs"`
			PostReadinessDelayMsLegacy   int             `json:"post_readiness_delay_ms"`
		} `json:"readiness"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return Snapshot{}, fmt.Errorf("%w: decode BAS CaptureService response: %v", ErrCaptureUnavailable, err)
	}
	if target.SettleMs > 0 && decoded.Readiness.PostReadinessDelayMs != target.SettleMs && decoded.Readiness.PostReadinessDelayMsLegacy != target.SettleMs {
		return Snapshot{}, fmt.Errorf("%w: BAS did not acknowledge the requested post-readiness delay", ErrCaptureUnavailable)
	}
	if strings.TrimSpace(decoded.AccessibilityJSON) == "" {
		decoded.AccessibilityJSON = decoded.AccessibilityJSONCamel
	}
	if strings.TrimSpace(decoded.AccessibilityJSON) == "" {
		return Snapshot{}, fmt.Errorf("%w: BAS response omitted inline accessibility data", ErrCaptureUnavailable)
	}
	var snapshot Snapshot
	if err := json.Unmarshal([]byte(decoded.AccessibilityJSON), &snapshot); err != nil {
		return Snapshot{}, fmt.Errorf("%w: decode accessibility snapshot: %v", ErrCaptureUnavailable, err)
	}
	if snapshot.Contract != snapshotContract {
		return Snapshot{}, fmt.Errorf("%w: unsupported accessibility snapshot contract %q", ErrCaptureUnavailable, snapshot.Contract)
	}
	snapshot.ScreenshotRef = screenshotRefFromArtifacts(ctx, baseURL, decoded.Artifacts, c.httpClient())
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	snapshot.Timing = CaptureTiming{
		TotalMilliseconds:         firstNonZero(parseCaptureMilliseconds(decoded.Readiness.DurationMS), parseCaptureMilliseconds(decoded.Readiness.DurationMSCamel)),
		NavigationMilliseconds:    firstNonZero(parseCaptureMilliseconds(decoded.Readiness.NavigationDurationMS), parseCaptureMilliseconds(decoded.Readiness.NavigationDurationMSCamel)),
		ReadinessWaitMilliseconds: firstNonZero(parseCaptureMilliseconds(decoded.Readiness.ReadinessWaitDurationMS), parseCaptureMilliseconds(decoded.Readiness.ReadinessWaitDurationMSCamel)),
		Strategy:                  firstNonEmpty(decoded.Readiness.SelectedStrategy, decoded.Readiness.SelectedStrategyCamel),
		Outcome:                   decoded.Readiness.Outcome,
	}
	return snapshot, nil
}

// A scenario matrix can legitimately exceed BAS's bounded capture rate. A
// 429 is safe to retry because admission rejects it before starting a capture.
func (c BASCapturer) captureWithRetry(ctx context.Context, request *http.Request) (*http.Response, error) {
	for attempt := 0; attempt < 15; attempt++ {
		token, err := c.Tokens.Token(ctx)
		if err != nil || strings.TrimSpace(token) == "" {
			return nil, fmt.Errorf("%w: BAS capture service identity is unavailable", ErrCaptureUnavailable)
		}
		current := request.Clone(ctx)
		current.Header.Set("Authorization", "Bearer "+token)
		if request.GetBody != nil {
			current.Body, err = request.GetBody()
			if err != nil {
				return nil, fmt.Errorf("%w: recreate BAS capture request", ErrCaptureUnavailable)
			}
		}
		response, err := c.captureHTTPClient().Do(current)
		if err != nil {
			return nil, fmt.Errorf("%w: call BAS CaptureService: %v", ErrCaptureUnavailable, err)
		}
		if response.StatusCode != http.StatusTooManyRequests || attempt == 14 {
			return response, nil
		}
		delay := captureRetryDelay(response.Header.Get("Retry-After"))
		response.Body.Close()
		if c.RetryWait != nil {
			if err := c.RetryWait(ctx, delay); err != nil {
				return nil, fmt.Errorf("%w: BAS capture retry interrupted: %w", ErrCaptureUnavailable, err)
			}
		} else {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				return nil, fmt.Errorf("%w: BAS capture retry interrupted: %w", ErrCaptureUnavailable, ctx.Err())
			case <-timer.C:
			}
		}
	}
	return nil, fmt.Errorf("%w: BAS capture retries exhausted", ErrCaptureUnavailable)
}

func captureRetryDelay(value string) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds > 0 {
		return time.Duration(min(seconds, 60)) * time.Second
	}
	if retryAt, err := http.ParseTime(value); err == nil {
		delay := time.Until(retryAt)
		if delay > 0 {
			return min(delay, 60*time.Second)
		}
	}
	return 5 * time.Second
}

// parseCaptureMilliseconds accepts standard JSON numbers and the quoted int64
// representation emitted by protobuf's canonical JSON mapping.
func parseCaptureMilliseconds(raw json.RawMessage) int64 {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var number int64
	if err := json.Unmarshal(raw, &number); err == nil {
		return number
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return 0
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0
	}
	return number
}

func firstNonZero(values ...int64) int64 {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func screenshotRefFromArtifacts(ctx context.Context, baseURL string, artifacts []struct {
	Type      any               `json:"type"`
	Reference string            `json:"reference"`
	SizeBytes int64             `json:"size_bytes"`
	Metadata  map[string]string `json:"metadata"`
}, client *http.Client,
) string {
	for _, artifact := range artifacts {
		if !isScreenshotArtifactType(artifact.Type) {
			continue
		}
		if artifact.SizeBytes <= 0 || strings.TrimSpace(artifact.Metadata["unavailable"]) != "" || strings.TrimSpace(artifact.Metadata["reason"]) != "" {
			continue
		}
		if ref := dataURLFromArtifact(ctx, baseURL, artifact, client); ref != "" {
			return ref
		}
	}
	return ""
}

func isScreenshotArtifactType(raw any) bool {
	switch value := raw.(type) {
	case string:
		normalized := strings.ToLower(strings.TrimSpace(value))
		return normalized == "capture_type_screenshot" || normalized == "screenshot" || normalized == "1"
	case float64:
		return value == 1
	default:
		return false
	}
}

// dataURLFromArtifact fetches screenshot bytes through BAS's artifact owner.
// CaptureArtifact.path is a BAS-local filesystem path and must never be opened
// by this cross-scenario consumer.
func dataURLFromArtifact(ctx context.Context, baseURL string, artifact struct {
	Type      any               `json:"type"`
	Reference string            `json:"reference"`
	SizeBytes int64             `json:"size_bytes"`
	Metadata  map[string]string `json:"metadata"`
}, client *http.Client,
) string {
	if strings.TrimSpace(artifact.Reference) == "" || artifact.SizeBytes <= 0 || client == nil {
		return ""
	}
	identity, err := url.Parse(artifact.Reference)
	if err != nil || identity.Scheme != "bas-capture" || identity.Host == "" || identity.Path != "/screenshot" || identity.RawQuery != "" || identity.Fragment != "" {
		return ""
	}
	viewPath := strings.TrimSpace(artifact.Metadata["view_url"])
	parsed, err := url.Parse(viewPath)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/api/v1/browser/artifacts/") || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.EscapedPath() != parsed.Path {
		return ""
	}
	pathParts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(pathParts) < 6 || pathParts[3] != "artifacts" || pathParts[4] != identity.Host {
		return ""
	}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment == "." || segment == ".." {
			return ""
		}
	}
	requestURL := strings.TrimRight(baseURL, "/") + parsed.EscapedPath()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	// Screenshot evidence is small relative to the inline AX cap; bound this
	// additional transfer so a corrupt or misconfigured artifact cannot exhaust
	// the reconciliation worker.
	const maxScreenshotBytes = 16 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxScreenshotBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxScreenshotBytes || int64(len(data)) != artifact.SizeBytes {
		return ""
	}
	contentType, _, err := mime.ParseMediaType(artifact.Metadata["content_type"])
	if err != nil || !strings.HasPrefix(contentType, "image/") {
		contentType, _, err = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	}
	if err != nil || !strings.HasPrefix(contentType, "image/") {
		return ""
	}
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (c BASCapturer) resolve(ctx context.Context) (string, error) {
	if c.Resolve != nil {
		return c.Resolve(ctx)
	}
	return discovery.ResolveScenarioURLDefault(ctx, basScenarioID)
}

func (c BASCapturer) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	// Full-fidelity capture evaluates the declared viewport/state matrix and
	// may drive several isolated browser sessions. Keep the default long
	// enough for that matrix to finish; callers can still inject a tighter
	// client for bounded operations and tests.
	return &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// captureHTTPClient prevents a redirected Capture call from carrying the
// service bearer to a second BAS route or another host. Artifact reads use the
// unauthenticated base client separately.
func (c BASCapturer) captureHTTPClient() *http.Client {
	client := *c.httpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}
