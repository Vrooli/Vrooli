// Package upstream is the one System One wire client this resource owns. It
// talks to the local Ollaya daemon (native /api/decide) and to hosted System
// One endpoints (TypeSafe, Eden AI, Cloudflare), and normalizes every answer
// and every failure into the shape ai-gateway's provider adapter reads.
package upstream

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/policy"
)

// ProviderErrorMarker is the stable line protocol the ai-gateway command
// runner parses from stderr. Keep in sync with
// scenarios/ai-gateway/api/internal/providers.ProviderErrorMarker.
const ProviderErrorMarker = "VROOLI_PROVIDER_ERROR "

// Typed failure codes understood by ai-gateway's runner.
const (
	CodeUnconfigured       = "unconfigured"
	CodeUnreachable        = "unreachable"
	CodeRateLimited        = "rate_limited"
	CodeProviderOverloaded = "provider_overloaded"
	CodeProviderFailed     = "provider_failed"
	CodeContextOverflow    = "context_overflow"
	// CodeInsufficientVRAM is the typed refusal for a model whose declared
	// placement cannot be honoured. It is retryable (the gateway falls back to
	// the next candidate) and never means "the host is broken".
	CodeInsufficientVRAM = "insufficient_vram"
	// CodeInsufficientMemory is the same refusal for a model that is served
	// from host memory and does not fit.
	CodeInsufficientMemory = "insufficient_memory"
	// CodeLimitsExceeded is a model refusing a request that is outside its
	// declared bounds (more options than its budget). The next candidate may
	// accept it.
	CodeLimitsExceeded = "limits_exceeded"
)

const defaultLocalURL = "http://127.0.0.1:11435"

// maxResponseBytes bounds an upstream body. Decision answers are small; a
// larger body is a misrouted endpoint, not a decision.
const maxResponseBytes = 4 << 20

// ProviderError is a classified upstream failure.
type ProviderError struct {
	Code       string
	HTTPStatus int
	RetryAfter string
	Message    string
}

func (e *ProviderError) Error() string {
	if e.HTTPStatus != 0 {
		return fmt.Sprintf("%s (HTTP %d): %s", e.Code, e.HTTPStatus, e.Message)
	}
	return e.Code + ": " + e.Message
}

// MarkerLine renders the stderr line that carries the typed failure across the
// subprocess boundary.
func (e *ProviderError) MarkerLine() string {
	raw, _ := json.Marshal(struct {
		Code       string `json:"code"`
		HTTPStatus int    `json:"http_status,omitempty"`
		RetryAfter string `json:"retry_after,omitempty"`
		Message    string `json:"message,omitempty"`
	}{e.Code, e.HTTPStatus, e.RetryAfter, e.Message})
	return ProviderErrorMarker + string(raw)
}

// Request is the caller's System One body: state plus ordered questions. Both
// stay raw so the caller's question order reaches the upstream unchanged.
type Request struct {
	State     json.RawMessage `json:"state"`
	Questions json.RawMessage `json:"questions"`
	// ResidencyKeepAliveSeconds is set only after the CLI validates a live
	// owner lease. It is deliberately absent from public request JSON.
	ResidencyKeepAliveSeconds int `json:"-"`
}

// Result is the normalized answer the gateway adapter decodes.
type Result struct {
	Upstream  string          `json:"upstream"`
	Locality  string          `json:"locality"`
	Model     string          `json:"model"`
	Answers   json.RawMessage `json:"answers"`
	Usage     Usage           `json:"usage"`
	CostUSD   *float64        `json:"cost_usd"`
	LatencyMS int64           `json:"latency_ms"`
	// EvalMS and LoadMS are the daemon's own timings; nil for hosted upstreams,
	// which report none.
	EvalMS *int64 `json:"eval_ms"`
	LoadMS *int64 `json:"load_ms"`
}

type Usage struct {
	InputTokens  *int64 `json:"input_tokens"`
	OutputTokens *int64 `json:"output_tokens"`
}

type Client struct {
	HTTP   *http.Client
	GetEnv func(string) string
	Now    func() time.Time
}

// LocalURL resolves the daemon base URL from the resource's exported
// environment.
func LocalURL(getenv func(string) string) string {
	if raw := strings.TrimSpace(getenv("OLLAYA_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	if port := strings.TrimSpace(getenv("OLLAYA_PORT")); port != "" {
		return "http://127.0.0.1:" + port
	}
	return defaultLocalURL
}

// Decide answers one request on the resolved upstream.
func (c Client) Decide(ctx context.Context, resolution policy.Resolution, request Request) (Result, error) {
	if !resolution.Configured() {
		return Result{}, &ProviderError{Code: CodeUnconfigured, Message: "missing credentials: " + strings.Join(resolution.Missing, ", ")}
	}
	if len(bytes.TrimSpace(request.State)) == 0 || len(bytes.TrimSpace(request.Questions)) == 0 {
		return Result{}, errors.New("decision request requires state and questions")
	}
	model := resolution.Model
	if resolution.Protocol == policy.ProtocolOllaya {
		digest := strings.TrimSpace(resolution.ExpectedArtifactDigest)
		decoded, decodeErr := hex.DecodeString(digest)
		if decodeErr != nil || len(decoded) != 32 {
			return Result{}, &ProviderError{Code: CodeUnconfigured, Message: "local decision requires an exact manifest digest for immutable execution"}
		}
		// Preserve the mutable tag that the policy/runtime inventory checked.
		// Ollaya resolves this canonical tag+digest only while that tag still
		// contains exactly the checked manifest.
		model = InstalledName(model) + "@sha256:" + digest
	}
	body := map[string]any{"model": model, "state": request.State, "questions": request.Questions}
	if request.ResidencyKeepAliveSeconds > 0 {
		body["residency_lease_keep_alive_seconds"] = request.ResidencyKeepAliveSeconds
	}
	endpoint := resolution.Endpoint
	if resolution.Protocol == policy.ProtocolOllaya {
		// The activity edge behind LocalURL stamps the policy's keep_alive on
		// every decision (residency package), so residency has one owner.
		endpoint = LocalURL(c.GetEnv) + "/api/decide"
	}
	started := c.now()
	raw, err := c.post(ctx, endpoint, resolution.Token, body)
	latency := c.now().Sub(started).Milliseconds()
	if err != nil {
		return Result{}, err
	}
	if resolution.Envelope == policy.EnvelopeCloudflare {
		if raw, err = unwrapCloudflare(raw); err != nil {
			return Result{}, err
		}
	}
	var wire struct {
		Model          string          `json:"model"`
		Answers        json.RawMessage `json:"answers"`
		Usage          Usage           `json:"usage"`
		Cost           *float64        `json:"cost"`
		StateTruncated bool            `json:"state_truncated"`
		EvalDuration   *int64          `json:"eval_duration"`
		LoadDuration   *int64          `json:"load_duration"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return Result{}, &ProviderError{Code: CodeProviderFailed, Message: "decode decision response: " + err.Error()}
	}
	// A decision on part of the state is not a decision on the state. The
	// hosted /v1 shape refuses with STATE_TRUNCATED; the native route reports
	// the truncation, and it is refused the same way here.
	if wire.StateTruncated {
		return Result{}, &ProviderError{Code: CodeContextOverflow, Message: "state does not fit " + firstNonEmpty(wire.Model, resolution.Model) + "'s context"}
	}
	if len(bytes.TrimSpace(wire.Answers)) == 0 || bytes.Equal(bytes.TrimSpace(wire.Answers), []byte("null")) {
		return Result{}, &ProviderError{Code: CodeProviderFailed, Message: "decision response carried no answers"}
	}
	return Result{
		Upstream: resolution.Upstream, Locality: resolution.Locality,
		Model: firstNonEmpty(wire.Model, resolution.Model), Answers: wire.Answers, Usage: wire.Usage,
		CostUSD: wire.Cost, LatencyMS: latency,
		EvalMS: nanosToMillis(wire.EvalDuration), LoadMS: nanosToMillis(wire.LoadDuration),
	}, nil
}

// EnsureLoaded warms an exact immutable local model identity without running a
// decision. Ollaya treats an empty generate prompt as a load-only request.
func (c Client) EnsureLoaded(ctx context.Context, model, digest string, keepAlive time.Duration) error {
	decoded, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(digest), "sha256:"))
	if err != nil || len(decoded) != 32 {
		return &ProviderError{Code: CodeUnconfigured, Message: "residency requires an exact model manifest digest"}
	}
	body := map[string]any{
		"model":  InstalledName(model) + "@sha256:" + hex.EncodeToString(decoded),
		"prompt": "", "stream": false,
		"keep_alive": int64(keepAlive.Seconds()),
	}
	_, err = c.post(ctx, LocalURL(c.GetEnv)+"/api/generate", "", body)
	return err
}

// LocalModels lists the daemon's installed models by canonical name and
// manifest digest.
func (c Client) LocalModels(ctx context.Context) (map[string]string, error) {
	raw, err := c.get(ctx, LocalURL(c.GetEnv)+"/api/tags")
	if err != nil {
		return nil, err
	}
	var tags struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &tags); err != nil {
		return nil, &ProviderError{Code: CodeProviderFailed, Message: "decode /api/tags: " + err.Error()}
	}
	out := make(map[string]string, len(tags.Models))
	for _, model := range tags.Models {
		out[model.Name] = model.Digest
	}
	return out, nil
}

// Pull downloads one model by name (optionally name@sha256:<digest>) and waits
// for the daemon to finish.
func (c Client) Pull(ctx context.Context, name string) error {
	_, err := c.post(ctx, LocalURL(c.GetEnv)+"/api/pull", "", map[string]any{"model": name, "stream": false})
	return err
}

// InstalledModel is one tag the daemon lists in /api/tags.
type InstalledModel struct {
	Name       string    `json:"name"`
	Digest     string    `json:"digest"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// Installed lists every installed tag with its size and pull time.
func (c Client) Installed(ctx context.Context) ([]InstalledModel, error) {
	raw, err := c.get(ctx, LocalURL(c.GetEnv)+"/api/tags")
	if err != nil {
		return nil, err
	}
	var tags struct {
		Models []InstalledModel `json:"models"`
	}
	if err := json.Unmarshal(raw, &tags); err != nil {
		return nil, &ProviderError{Code: CodeProviderFailed, Message: "decode /api/tags: " + err.Error()}
	}
	return tags.Models, nil
}

// Delete removes one installed tag. The daemon accepts only DELETE.
func (c Client) Delete(ctx context.Context, name string) error {
	payload, err := json.Marshal(map[string]string{"model": name})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, LocalURL(c.GetEnv)+"/api/delete", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	_, err = c.do(request)
	return err
}

// ResidentModel is one model the daemon currently holds in memory.
type ResidentModel struct {
	Name string `json:"name"`
	// Device is "cpu" or an accelerator such as "cuda:0".
	Device string `json:"device"`
	// SizeVRAM is the bytes the model holds on the accelerator (zero on CPU).
	SizeVRAM int64 `json:"size_vram"`
}

// Residents lists the models the daemon holds in memory and where. An empty
// list is not an error: a lazily loading daemon has nothing resident yet.
func (c Client) Residents(ctx context.Context) ([]ResidentModel, error) {
	raw, err := c.get(ctx, LocalURL(c.GetEnv)+"/api/ps")
	if err != nil {
		return nil, err
	}
	var running struct {
		Models []struct {
			Name     string `json:"name"`
			Model    string `json:"model"`
			Device   string `json:"device"`
			SizeVRAM int64  `json:"size_vram"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &running); err != nil {
		return nil, &ProviderError{Code: CodeProviderFailed, Message: "decode /api/ps: " + err.Error()}
	}
	out := make([]ResidentModel, 0, len(running.Models))
	for _, entry := range running.Models {
		out = append(out, ResidentModel{Name: firstNonEmpty(entry.Name, entry.Model), Device: strings.ToLower(strings.TrimSpace(entry.Device)), SizeVRAM: entry.SizeVRAM})
	}
	return out, nil
}

// Unload releases a resident model's memory (a request with no state and
// keep_alive 0, which never decides).
func (c Client) Unload(ctx context.Context, model string) error {
	_, err := c.post(ctx, LocalURL(c.GetEnv)+"/api/decide", "", map[string]any{"model": model, "keep_alive": 0})
	return err
}

// Version probes the daemon.
func (c Client) Version(ctx context.Context) (string, error) {
	raw, err := c.get(ctx, LocalURL(c.GetEnv)+"/api/version")
	if err != nil {
		return "", err
	}
	var version struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return "", &ProviderError{Code: CodeProviderFailed, Message: "decode /api/version: " + err.Error()}
	}
	return version.Version, nil
}

// InstalledName returns the local name a policy model is listed under; the
// daemon lists an untagged name as name:latest.
func InstalledName(name string) string {
	if strings.Contains(name, ":") {
		return name
	}
	return name + ":latest"
}

func (c Client) post(ctx context.Context, endpoint, token string, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	return c.do(request)
}

func (c Client) get(ctx context.Context, endpoint string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	return c.do(request)
}

func (c Client) do(request *http.Request) ([]byte, error) {
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, classifyTransport(request.URL.Host, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return nil, &ProviderError{Code: CodeProviderOverloaded, Message: "read response: " + err.Error()}
	}
	if response.StatusCode/100 != 2 {
		return nil, classifyStatus(response, raw)
	}
	return raw, nil
}

// classifyStatus maps an upstream HTTP failure to a gateway code. Ollaya's and
// TypeSafe's error bodies carry a machine code; it is preferred over the
// status where they disagree (a 422 STATE_TRUNCATED is a context overflow, a
// 422 TOO_MANY_OPTIONS is this model's refusal).
func classifyStatus(response *http.Response, raw []byte) error {
	var body struct {
		Error any    `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(raw, &body)
	message := strings.TrimSpace(fmt.Sprint(body.Error))
	if body.Error == nil || message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if len(message) > 300 {
		message = message[:300]
	}
	failure := &ProviderError{HTTPStatus: response.StatusCode, RetryAfter: strings.TrimSpace(response.Header.Get("Retry-After")), Message: message}
	switch {
	case body.Code == "STATE_TRUNCATED" || body.Code == "INPUT_TOO_LONG":
		failure.Code = CodeContextOverflow
	case body.Code == "TOO_MANY_OPTIONS":
		failure.Code = CodeLimitsExceeded
	case body.Code == "MODEL_LOAD_FAILED" && loadFailureIsMemory(message):
		failure.Code = CodeInsufficientVRAM
	case body.Code == "MODEL_NOT_FOUND":
		failure.Code = CodeUnconfigured
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		failure.Code = CodeUnconfigured
	case response.StatusCode == http.StatusTooManyRequests:
		failure.Code = CodeRateLimited
	case response.StatusCode == http.StatusServiceUnavailable || response.StatusCode == http.StatusBadGateway || response.StatusCode == http.StatusGatewayTimeout:
		failure.Code = CodeProviderOverloaded
	default:
		failure.Code = CodeProviderFailed
	}
	return failure
}

// loadFailureIsMemory reports whether a daemon load failure says the
// accelerator ran out of memory, which the gateway treats as "this candidate
// does not fit", not as a broken host. The daemon reports it in the words of
// its runtime: onnxruntime's BFC arena ("Failed to allocate memory for
// requested buffer") for its encoders and llama.cpp's "cudaMalloc failed: out
// of memory" for its GGUF models.
func loadFailureIsMemory(message string) bool {
	message = strings.ToLower(message)
	for _, marker := range []string{"insufficient_vram", "out of memory", "failed to allocate", "cudamalloc failed", "vram"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func classifyTransport(host string, err error) error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &ProviderError{Code: CodeProviderOverloaded, Message: host + ": " + err.Error()}
	}
	return &ProviderError{Code: CodeUnreachable, Message: host + ": " + err.Error()}
}

func unwrapCloudflare(raw []byte) ([]byte, error) {
	var envelope struct {
		Result  json.RawMessage `json:"result"`
		Success *bool           `json:"success"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, &ProviderError{Code: CodeProviderFailed, Message: "decode Cloudflare envelope: " + err.Error()}
	}
	if envelope.Success != nil && !*envelope.Success {
		messages := make([]string, 0, len(envelope.Errors))
		for _, failure := range envelope.Errors {
			messages = append(messages, failure.Message)
		}
		return nil, &ProviderError{Code: CodeProviderFailed, Message: "Cloudflare reported failure: " + strings.Join(messages, "; ")}
	}
	if len(envelope.Result) == 0 {
		return nil, &ProviderError{Code: CodeProviderFailed, Message: "Cloudflare envelope carried no result"}
	}
	return envelope.Result, nil
}

func (c Client) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

func nanosToMillis(value *int64) *int64 {
	if value == nil {
		return nil
	}
	millis := *value / int64(time.Millisecond)
	return &millis
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
