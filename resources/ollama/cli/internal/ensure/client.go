package ensure

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
)

// Client is a thin Ollama HTTP client scoped to the `ensure` verb.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient resolves the Ollama base URL from (in order): OLLAMA_BASE_URL,
// OLLAMA_HOST + OLLAMA_PORT, then the 11434 default. Callers that need a
// custom client (tests) can construct the struct directly.
func NewClient() *Client {
	return &Client{
		BaseURL: resolveBaseURL(),
		HTTP:    &http.Client{Timeout: 0}, // streaming; timeout via ctx
	}
}

// NewLoopbackClient resolves the effective endpoint once and returns a client
// that cannot use a proxy or follow a redirect away from that endpoint.
// Callers must use this constructor for operations that promise local-only
// transport. URL values are intentionally omitted from errors because they may
// contain operator-supplied connection details.
func NewLoopbackClient() (*Client, error) {
	client := NewClient()
	return newLoopbackClient(client.BaseURL, net.DefaultResolver.LookupIP)
}

// NewManagedDaemonLoopbackClient returns a direct client for Ollama's
// owner-managed private listener. Only the exact loopback HTTP endpoint is
// accepted; callers cannot use this constructor to point owner work at another
// port, host, scheme, or URL path.
func NewManagedDaemonLoopbackClient(rawEndpoint string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(rawEndpoint))
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() != "21434" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("managed Ollama endpoint must be exactly http://127.0.0.1:21434")
	}
	endpoint, err := validateLoopbackBaseURL(rawEndpoint)
	if err != nil {
		return nil, err
	}
	validatedURL, err := url.Parse(endpoint)
	if err != nil || validatedURL.Scheme != "http" || validatedURL.Hostname() != "127.0.0.1" || validatedURL.Port() != "21434" {
		return nil, fmt.Errorf("managed Ollama endpoint must be exactly http://127.0.0.1:21434")
	}
	return newLoopbackClient(endpoint, net.DefaultResolver.LookupIP)
}

type loopbackIPLookup func(context.Context, string, string) ([]net.IP, error)

func newLoopbackClient(raw string, lookup loopbackIPLookup) (*Client, error) {
	endpoint, err := validateLoopbackBaseURLWithLookup(raw, lookup)
	if err != nil {
		return nil, err
	}
	return &Client{BaseURL: endpoint, HTTP: &http.Client{
		Timeout:       0,
		Transport:     &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func validateLoopbackBaseURL(raw string) (string, error) {
	return validateLoopbackBaseURLWithLookup(raw, net.DefaultResolver.LookupIP)
}

func validateLoopbackBaseURLWithLookup(raw string, lookup loopbackIPLookup) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("local-only endpoint must be a credential-free HTTP(S) root URL")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if ip == nil {
		if !strings.EqualFold(host, "localhost") || lookup == nil {
			return "", fmt.Errorf("local-only endpoint must use a literal loopback IP or localhost")
		}
		ips, lookupErr := lookup(context.Background(), "ip", host)
		if lookupErr != nil || len(ips) == 0 {
			return "", fmt.Errorf("local-only localhost endpoint did not resolve to loopback addresses")
		}
		for _, resolved := range ips {
			if resolved == nil || !resolved.IsLoopback() {
				return "", fmt.Errorf("local-only localhost endpoint did not resolve exclusively to loopback addresses")
			}
			if ip == nil || (ip.To4() == nil && resolved.To4() != nil) {
				ip = resolved
			}
		}
		if u.Port() == "" {
			if ip.To4() == nil {
				u.Host = "[" + ip.String() + "]"
			} else {
				u.Host = ip.String()
			}
		} else {
			u.Host = net.JoinHostPort(ip.String(), u.Port())
		}
	} else if !ip.IsLoopback() {
		return "", fmt.Errorf("local-only endpoint must use a loopback IP")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func resolveBaseURL() string {
	if raw := strings.TrimSpace(os.Getenv("OLLAMA_BASE_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	host := strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
	port := strings.TrimSpace(os.Getenv("OLLAMA_PORT"))
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "11434"
	}
	// OLLAMA_HOST may itself be "host:port" (upstream convention). Respect it.
	if strings.Contains(host, ":") {
		return "http://" + host
	}
	return "http://" + host + ":" + port
}

type tagsResponse struct {
	Models []ModelInfo `json:"models"`
}

// ModelInfo is the authoritative model identity reported by Ollama's
// /api/tags endpoint. Size is the logical model size from the service API;
// callers must not infer identity or size by walking Ollama's shared blobs.
type ModelInfo struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest,omitempty"`
}

// ListModels returns the installed model references (e.g. "qwen3:4b"),
// sorted for deterministic output. It is the SSOT primitive behind
// `resource-ollama models list` — the single /api/tags reader callers depend
// on instead of opening their own HTTP path.
func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	tags, err := c.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(tags))
	for name := range tags {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ListModelInventory returns the complete model identity and size inventory
// from the live daemon, sorted by model name for stable machine-readable
// output.
func (c *Client) ListModelInventory(ctx context.Context) ([]ModelInfo, error) {
	modelMap, err := c.listModelInfo(ctx)
	if err != nil {
		return nil, err
	}
	out := append([]ModelInfo(nil), modelMap...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ShowResponse captures the subset of POST /api/show the probe SSOT needs:
// the model's live capability set, its prompt template (to detect stub
// templates), and family/parameter metadata for reporting.
type ShowResponse struct {
	Template     string           `json:"template"`
	Capabilities []string         `json:"capabilities"`
	Parameters   string           `json:"parameters"`
	Details      ShowModelDetails `json:"details"`
	ModelInfo    map[string]any   `json:"model_info,omitempty"`
}

// ShowModelDetails is the nested details block of /api/show.
type ShowModelDetails struct {
	Family            string   `json:"family"`
	Families          []string `json:"families,omitempty"`
	Format            string   `json:"format,omitempty"`
	ParameterSize     string   `json:"parameter_size,omitempty"`
	QuantizationLevel string   `json:"quantization_level,omitempty"`
}

// ShowModel calls POST /api/show and returns the live model metadata. This is
// the only /api/show reader in the tree — every capability/template check
// flows through it (probe SSOT).
func (c *Client) ShowModel(ctx context.Context, model string) (ShowResponse, error) {
	body, err := json.Marshal(map[string]any{"name": model})
	if err != nil {
		return ShowResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/show", bytes.NewReader(body))
	if err != nil {
		return ShowResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return ShowResponse{}, fmt.Errorf("show %s: %w", model, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return ShowResponse{}, fmt.Errorf("show %s: HTTP %d: %s", model, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed ShowResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return ShowResponse{}, fmt.Errorf("decode show response: %w", err)
	}
	return parsed, nil
}

// ListTags returns the set of installed model references (e.g. "qwen3:4b").
func (c *Client) ListTags(ctx context.Context) (map[string]bool, error) {
	models, err := c.listModelInfo(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(models))
	for _, model := range models {
		if model.Name != "" {
			out[model.Name] = true
		}
	}
	return out, nil
}

func (c *Client) listModelInfo(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("list tags: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed tagsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode tags: %w", err)
	}
	return parsed.Models, nil
}

type RunningModel struct {
	Name          string `json:"name"`
	Model         string `json:"model,omitempty"`
	Size          int64  `json:"size,omitempty"`
	SizeVRAM      int64  `json:"size_vram,omitempty"`
	SizeVRAMKnown bool   `json:"-"`
	Processor     string `json:"processor,omitempty"`
	Until         string `json:"until,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	Digest        string `json:"digest,omitempty"`
	DetailsFamily string `json:"details_family,omitempty"`
}

type ProcessorState string

const (
	ProcessorGPU     ProcessorState = "gpu"
	ProcessorCPU     ProcessorState = "cpu"
	ProcessorUnknown ProcessorState = "unknown"
)

// ProcessorReport is derived from Ollama's live /api/ps response. It is the
// resource-local execution truth; host GPU inventory is reported separately.
type ProcessorReport struct {
	Models      []RunningModel `json:"models"`
	Processor   ProcessorState `json:"processor"`
	HasCPUModel bool           `json:"has_cpu_model"`
	HasGPUModel bool           `json:"has_gpu_model"`
}

func SummarizeProcessors(models []RunningModel) ProcessorReport {
	report := ProcessorReport{Models: append([]RunningModel(nil), models...), Processor: ProcessorUnknown}
	for _, model := range models {
		processor := strings.ToLower(strings.TrimSpace(model.Processor))
		switch {
		case strings.Contains(processor, "gpu"):
			report.HasGPUModel = true
		case strings.Contains(processor, "cpu"):
			report.HasCPUModel = true
		case model.SizeVRAM > 0:
			// Ollama versions in the wild do not consistently populate the
			// processor field in /api/ps. A non-zero size_vram is the service's
			// authoritative residency signal and must not be downgraded to
			// unknown merely because the optional label is absent.
			report.HasGPUModel = true
		case model.Size > 0:
			// A loaded model with no VRAM allocation is CPU-resident. Keep an
			// entirely empty/ambiguous row unknown so health can fail closed.
			report.HasCPUModel = true
		}
	}
	switch {
	case report.HasCPUModel && report.HasGPUModel:
		report.Processor = ProcessorState("mixed")
	case report.HasGPUModel:
		report.Processor = ProcessorGPU
	case report.HasCPUModel:
		report.Processor = ProcessorCPU
	}
	return report
}

type psResponse struct {
	Models []struct {
		Name      string `json:"name"`
		Model     string `json:"model"`
		Size      int64  `json:"size"`
		SizeVRAM  *int64 `json:"size_vram"`
		Processor string `json:"processor"`
		Until     string `json:"until"`
		ExpiresAt string `json:"expires_at"`
		Digest    string `json:"digest"`
		Details   struct {
			Family string `json:"family"`
		} `json:"details"`
	} `json:"models"`
}

// ListRunning returns models currently loaded by Ollama according to /api/ps.
func (c *Client) ListRunning(ctx context.Context) ([]RunningModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/ps", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list running models: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("list running models: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed psResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode running models: %w", err)
	}
	out := make([]RunningModel, 0, len(parsed.Models))
	var aggregateVRAM int64
	for _, m := range parsed.Models {
		var sizeVRAM int64
		if m.SizeVRAM != nil {
			sizeVRAM = *m.SizeVRAM
		}
		if sizeVRAM < 0 {
			return nil, fmt.Errorf("decode running models: model %q reports negative size_vram %d", m.Name, sizeVRAM)
		}
		if sizeVRAM > int64(^uint64(0)>>1)-aggregateVRAM {
			return nil, fmt.Errorf("decode running models: aggregate size_vram overflows int64")
		}
		aggregateVRAM += sizeVRAM
		name := m.Name
		if name == "" {
			name = m.Model
		}
		out = append(out, RunningModel{
			Name:          name,
			Model:         m.Model,
			Size:          m.Size,
			SizeVRAM:      sizeVRAM,
			SizeVRAMKnown: m.SizeVRAM != nil,
			Processor:     m.Processor,
			Until:         m.Until,
			ExpiresAt:     m.ExpiresAt,
			Digest:        m.Digest,
			DetailsFamily: m.Details.Family,
		})
	}
	return out, nil
}

// PullProgress is emitted for each status line Ollama streams during a pull.
type PullProgress struct {
	Status    string `json:"status"`
	Digest    string `json:"digest,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Completed int64  `json:"completed,omitempty"`
	Error     string `json:"error,omitempty"`
}

// pullPinned asks Ollama to use the admitted ephemeral loopback registry. Ollama's
// insecure flag is required because the registry endpoint is HTTP on loopback;
// its blob redirects remain HTTPS and are restricted by the pin server.
func (c *Client) pullPinned(ctx context.Context, modelRef string, onProgress func(PullProgress) error) error {
	return c.pull(ctx, modelRef, true, onProgress)
}

func (c *Client) pull(ctx context.Context, modelRef string, insecure bool, onProgress func(PullProgress) error) error {
	body, err := json.Marshal(map[string]any{
		"name":     modelRef,
		"stream":   true,
		"insecure": insecure,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/pull", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("pull %s: %w", modelRef, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("pull %s: HTTP %d: %s", modelRef, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var last PullProgress
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var prog PullProgress
		if err := json.Unmarshal(line, &prog); err != nil {
			return fmt.Errorf("pull %s: decode progress: %w", modelRef, err)
		}
		if onProgress != nil {
			if err := onProgress(prog); err != nil {
				return fmt.Errorf("pull %s: progress admission failed: %w", modelRef, err)
			}
		}
		if prog.Error != "" {
			return fmt.Errorf("pull %s: %s", modelRef, prog.Error)
		}
		last = prog
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("pull %s: read stream: %w", modelRef, err)
	}
	if !strings.EqualFold(last.Status, "success") {
		return fmt.Errorf("pull %s: ended without success status (last=%q)", modelRef, last.Status)
	}
	return nil
}

// DeleteModel removes only the temporary alias after the requested manifest is
// published. Ollama serves /api/delete only on DELETE (POST returns 405).
func (c *Client) DeleteModel(ctx context.Context, name string) error {
	return c.modelMutation(ctx, http.MethodDelete, "/api/delete", map[string]string{"name": name})
}

func (c *Client) modelMutation(ctx context.Context, method, path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("ollama %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("ollama %s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// EmbedResponse is Ollama's /api/embed response: one L2-normalized vector per
// input plus runtime timings.
type EmbedResponse struct {
	Embeddings         [][]float64 `json:"embeddings,omitempty"`
	Model              string      `json:"model,omitempty"`
	TotalDuration      int64       `json:"total_duration,omitempty"`
	LoadDuration       int64       `json:"load_duration,omitempty"`
	PromptEvalCount    int         `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64       `json:"prompt_eval_duration,omitempty"`
}

// BatchEmbedRequest mirrors Ollama's /api/embed request surface. Options
// carries only runtime-profile variant options.
type BatchEmbedRequest struct {
	Model      string         `json:"model"`
	Input      []string       `json:"input"`
	Truncate   bool           `json:"truncate"`
	Dimensions int            `json:"dimensions,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
}

// EmbedBatch calls /api/embed for one or more texts and preserves the runtime
// timing fields needed by owner-side admission and performance receipts. It is
// the only embedding path; the legacy single-input /api/embeddings endpoint
// neither truncates nor normalizes and is not used.
func (c *Client) EmbedBatch(ctx context.Context, model string, inputs []string, options map[string]any) (EmbedResponse, error) {
	return c.EmbedBatchDimensions(ctx, model, inputs, options, 0)
}

func (c *Client) EmbedBatchDimensions(ctx context.Context, model string, inputs []string, options map[string]any, dimensions int) (EmbedResponse, error) {
	return c.embedBatch(ctx, model, inputs, options, dimensions, true)
}

// EmbedBatchRejectOverflow asks the runtime to refuse over-limit inputs.
func (c *Client) EmbedBatchRejectOverflow(ctx context.Context, model string, inputs []string, options map[string]any, dimensions int) (EmbedResponse, error) {
	return c.embedBatch(ctx, model, inputs, options, dimensions, false)
}

func (c *Client) embedBatch(ctx context.Context, model string, inputs []string, options map[string]any, dimensions int, truncate bool) (EmbedResponse, error) {
	if dimensions < 0 {
		return EmbedResponse{}, fmt.Errorf("embedding dimensions cannot be negative")
	}
	if len(inputs) == 0 {
		return EmbedResponse{}, fmt.Errorf("embed batch requires at least one input")
	}
	body, err := json.Marshal(BatchEmbedRequest{Model: model, Input: inputs, Truncate: truncate, Options: options, Dimensions: dimensions})
	if err != nil {
		return EmbedResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return EmbedResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return EmbedResponse{}, fmt.Errorf("embed batch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return EmbedResponse{}, fmt.Errorf("embed batch: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed EmbedResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return EmbedResponse{}, fmt.Errorf("decode embed batch response: %w", err)
	}
	if len(parsed.Embeddings) != len(inputs) {
		return EmbedResponse{}, fmt.Errorf("embed batch: response vector count %d differs from input count %d", len(parsed.Embeddings), len(inputs))
	}
	for i, vector := range parsed.Embeddings {
		if dimensions > 0 && len(vector) != dimensions {
			return EmbedResponse{}, fmt.Errorf("embed batch: response vector %d has %d dimensions, want %d", i, len(vector), dimensions)
		}
		if len(vector) == 0 {
			return EmbedResponse{}, fmt.Errorf("embed batch: response vector %d is empty", i)
		}
	}
	return parsed, nil
}

// Unload asks Ollama to evict a loaded model from VRAM immediately by issuing a
// generate with keep_alive=0 (the Ollama-sanctioned way to release a model's
// GPU memory now). This is the actuation behind the capacity broker's ollama
// degrade rung — freeing VRAM for a higher-priority interactive workload.
func (c *Client) Unload(ctx context.Context, model string) error {
	requestBody := struct {
		Model     string `json:"model"`
		KeepAlive int    `json:"keep_alive"`
		Stream    bool   `json:"stream"`
	}{Model: model, KeepAlive: 0, Stream: false}
	body, err := json.Marshal(requestBody)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("unload %s: %w", model, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("unload %s: HTTP %d: %s", model, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// GenerateRequest mirrors the relevant subset of POST /api/generate. Stream is
// always false at this layer — callers wanting NDJSON should add a separate
// streaming entrypoint when needed.
type GenerateRequest struct {
	Model  string   `json:"model"`
	Prompt string   `json:"prompt"`
	Images []string `json:"images,omitempty"`
	Think  *bool    `json:"think,omitempty"`
	// Format accepts Ollama's "json" shorthand or a JSON Schema object.
	Format      json.RawMessage `json:"format,omitempty"`
	NumPredict  *int            `json:"num_predict,omitempty"`
	Temperature *float64        `json:"temperature,omitempty"`
	TopP        *float64        `json:"top_p,omitempty"`
	KeepAlive   *int            `json:"keep_alive,omitempty"`
	// RuntimeOptions carries only runtimeprofile.GatewayOptions output; callers
	// never choose runner load options themselves.
	RuntimeOptions map[string]any `json:"-"`
}

// GenerateResponse captures the buffered (stream=false) shape.
type GenerateResponse struct {
	Response string `json:"response"`
	// Optional pointers preserve reported false/empty values without turning
	// missing completion metadata into a known result. Model is a provider name
	// echo, not an attestation of the loaded weights or digest.
	Done               *bool   `json:"done,omitempty"`
	DoneReason         *string `json:"done_reason,omitempty"`
	Model              *string `json:"model,omitempty"`
	TotalDuration      int64   `json:"total_duration,omitempty"`
	LoadDuration       int64   `json:"load_duration,omitempty"`
	PromptEvalCount    int     `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64   `json:"prompt_eval_duration,omitempty"`
	EvalCount          int     `json:"eval_count,omitempty"`
	EvalDuration       int64   `json:"eval_duration,omitempty"`
}

// Generate calls /api/generate with stream=false and returns the full response.
func (c *Client) Generate(ctx context.Context, in GenerateRequest) (GenerateResponse, error) {
	options := map[string]any{}
	if in.NumPredict != nil {
		options["num_predict"] = *in.NumPredict
	}
	if in.Temperature != nil {
		options["temperature"] = *in.Temperature
	}
	if in.TopP != nil {
		options["top_p"] = *in.TopP
	}
	for key, value := range in.RuntimeOptions {
		options[key] = value
	}
	requestBody := struct {
		Model   string          `json:"model"`
		Prompt  string          `json:"prompt"`
		Images  []string        `json:"images,omitempty"`
		Stream  bool            `json:"stream"`
		Think   *bool           `json:"think,omitempty"`
		Format  json.RawMessage `json:"format,omitempty"`
		Options map[string]any  `json:"options,omitempty"`
	}{
		Model:   in.Model,
		Prompt:  in.Prompt,
		Images:  in.Images,
		Stream:  false,
		Think:   in.Think,
		Format:  in.Format,
		Options: options,
	}
	if len(options) == 0 {
		requestBody.Options = nil
	}
	body, err := json.Marshal(requestBody)
	if err != nil {
		return GenerateResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return GenerateResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return GenerateResponse{}, fmt.Errorf("generate: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return GenerateResponse{}, fmt.Errorf("generate: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed GenerateResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return GenerateResponse{}, fmt.Errorf("decode generate response: %w", err)
	}
	return parsed, nil
}

// ChatMessage is one Ollama /api/chat message.
type ChatMessage struct {
	Role      string         `json:"role"`
	Content   string         `json:"content"`
	Images    []string       `json:"images,omitempty"`
	ToolName  string         `json:"tool_name,omitempty"`
	ToolCalls []ChatToolCall `json:"tool_calls,omitempty"`
}

// ChatTool is one tool advertised to the model on a /api/chat request. Only
// the "function" tool type is used. Parameters is a raw JSON Schema object.
type ChatTool struct {
	Type     string           `json:"type"`
	Function ChatToolFunction `json:"function"`
}

// ChatToolFunction describes a callable function offered to the model.
type ChatToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// ChatToolCall is one structured tool call the model emitted in its response.
// Its presence (vs. a tool call narrated as message text) is exactly what the
// tool-calling smoke asserts.
type ChatToolCall struct {
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments,omitempty"`
	} `json:"function"`
}

// ChatRequest mirrors the relevant subset of POST /api/chat. Stream is always
// false at this layer.
type ChatRequest struct {
	Model       string
	Messages    []ChatMessage
	NumPredict  *int
	Temperature *float64
	TopP        *float64
	Think       *bool
	Tools       []ChatTool
	// RuntimeOptions carries only runtimeprofile.GatewayOptions output.
	RuntimeOptions map[string]any
}

// ChatResponse captures the buffered (stream=false) chat response shape,
// including any structured tool_calls the model emitted.
type ChatResponse struct {
	Message struct {
		Content   string         `json:"content"`
		ToolCalls []ChatToolCall `json:"tool_calls,omitempty"`
	} `json:"message"`
	DoneReason         string `json:"done_reason,omitempty"`
	TotalDuration      int64  `json:"total_duration,omitempty"`
	LoadDuration       int64  `json:"load_duration,omitempty"`
	PromptEvalCount    int    `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64  `json:"prompt_eval_duration,omitempty"`
	EvalCount          int    `json:"eval_count,omitempty"`
	EvalDuration       int64  `json:"eval_duration,omitempty"`
}

// Chat calls /api/chat with stream=false and returns the full response.
func (c *Client) Chat(ctx context.Context, in ChatRequest) (ChatResponse, error) {
	options := map[string]any{}
	if in.NumPredict != nil {
		options["num_predict"] = *in.NumPredict
	}
	if in.Temperature != nil {
		options["temperature"] = *in.Temperature
	}
	if in.TopP != nil {
		options["top_p"] = *in.TopP
	}
	for key, value := range in.RuntimeOptions {
		options[key] = value
	}
	requestBody := struct {
		Model    string         `json:"model"`
		Messages []ChatMessage  `json:"messages"`
		Stream   bool           `json:"stream"`
		Think    *bool          `json:"think,omitempty"`
		Tools    []ChatTool     `json:"tools,omitempty"`
		Options  map[string]any `json:"options,omitempty"`
	}{
		Model:    in.Model,
		Messages: in.Messages,
		Stream:   false,
		Think:    in.Think,
		Tools:    in.Tools,
		Options:  options,
	}
	if len(options) == 0 {
		requestBody.Options = nil
	}
	body, err := json.Marshal(requestBody)
	if err != nil {
		return ChatResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("chat: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return ChatResponse{}, fmt.Errorf("chat: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return ChatResponse{}, fmt.Errorf("decode chat response: %w", err)
	}
	return parsed, nil
}
