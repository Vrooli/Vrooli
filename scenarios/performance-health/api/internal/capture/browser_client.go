package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/localhttp"

	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	captureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
)

const deviceControlScenarioID = "device-control"

// componentMark is the prefix Device Control's perf trace carries for React component
// commits (Tier 1). Its presence in the trace means ⚛ marks rode along.
const componentMark = "⚛"

// ConnectClient is the production BrowserClient: it calls Device Control’s
// CaptureService with CAPTURE_TYPE_PERFORMANCE to produce a CDP trace +
// web-vitals (Tier 0), then inspects the returned trace for ⚛ component marks
// (Tier 1). Performance Health determines the tier.
//
// An unavailable artifact retains Device Control's reason for the orchestrator to classify.
// Operation errors retain their native cause; only service/discovery
// unavailability is classified as an unavailable capture mechanism.
type ConnectClient struct {
	// Resolve and HTTPClient may select an isolated fixture. Production
	// uses the authenticated local owner socket.
	Resolve func(ctx context.Context) (string, error)

	// HTTPClient is the Connect transport; nil uses a default client.
	HTTPClient *http.Client

	// ReadTrace reads an artifact-owner URL for ⚛ detection; nil performs an
	// HTTP GET using the capture caller's context.
	ReadTrace func(path string) ([]byte, error)
	// ArtifactStore retains owner-downloaded files for the existing analyzer,
	// API, and CLI path contract. Production wiring uses SCENARIO_DATA_DIR.
	ArtifactStore ArtifactStore
}

// ArtifactStore writes durable Device Control bytes into Performance Health's own
// retained artifact space and returns a local path for existing consumers.
type ArtifactStore interface {
	Store(context.Context, string, string, []byte) (string, error)
}

// FileArtifactStore stores capture files below the scenario's declared data
// root, partitioned by exact Device Control execution identity.
type FileArtifactStore struct{ Root string }

// NewConnectClient wires retained artifact staging to the standard scenario
// data directory supplied by the lifecycle manager.
func NewConnectClient() *ConnectClient {
	return &ConnectClient{ArtifactStore: FileArtifactStore{Root: strings.TrimSpace(os.Getenv("SCENARIO_DATA_DIR"))}}
}

func (s FileArtifactStore) Store(ctx context.Context, executionID, name string, raw []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.TrimSpace(s.Root) == "" {
		return "", errors.New("scenario data root is required")
	}
	if executionID == "" || filepath.Base(name) != name {
		return "", errors.New("invalid artifact identity or name")
	}
	dir := filepath.Join(s.Root, "performance-health", "captures", executionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

var _ BrowserClient = (*ConnectClient)(nil)

// BrowserRequestError retains a capture operation failure returned by Device Control.
// An operation failure does not establish a missing capture mechanism.
type BrowserRequestError struct {
	Code connect.Code
	Err  error
}

func (e BrowserRequestError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("device-control capture operation failed: %s", e.Code)
	}
	return fmt.Sprintf("device-control capture operation failed: %s: %v", e.Code, e.Err)
}

func (e BrowserRequestError) Unwrap() error {
	return e.Err
}

// CapturePerf drives a Device Control perf capture for url. interactionFlowJSON is a raw
// bas/flows-shape JSON body (a WorkflowDefinitionV2 protojson) that Device Control splices
// after the navigate, inside the perf-trace window; empty uses Device Control's default
// navigate+settle interaction.
func (c *ConnectClient) CapturePerf(ctx context.Context, url, interactionFlowJSON string) (Artifacts, error) {
	if strings.TrimSpace(url) == "" {
		return Artifacts{}, errors.New("capture: url is required")
	}

	baseURL, err := c.resolve(ctx)
	if err != nil {
		// Discovery could not locate the capture service. Retain that cause;
		// this alone does not establish that the browser is absent.
		return Artifacts{}, fmt.Errorf("%w: resolve device-control: %w", ErrCaptureUnavailable, err)
	}

	client := captureconnect.NewCaptureServiceClient(c.httpClient(), baseURL)
	resp, err := client.Capture(ctx, connect.NewRequest(&capturev1.CaptureRequest{
		Url:                 url,
		Captures:            []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE},
		Label:               "performance-health audit",
		InteractionFlowJson: interactionFlowJSON,
	}))
	if err != nil {
		code := connect.CodeOf(err)
		if code == connect.CodeUnavailable {
			return Artifacts{}, fmt.Errorf("%w: %w", ErrCaptureUnavailable, err)
		}
		return Artifacts{}, BrowserRequestError{Code: code, Err: err}
	}
	if resp == nil || resp.Msg == nil {
		return Artifacts{}, errors.New("device-control returned an empty capture response")
	}

	return c.artifactsFromResponse(ctx, baseURL, resp.Msg)
}

// artifactsFromResponse resolves only owner-published artifact URLs. The
// Device Control local Path is deliberately ignored: it is meaningful only on the Device Control
// host. Downloaded bytes are copied into PH-owned files because analysis and
// CLI consumers use the established filesystem artifact contract.
func (c *ConnectClient) artifactsFromResponse(ctx context.Context, baseURL string, msg *capturev1.CaptureResponse) (Artifacts, error) {
	var art Artifacts
	type ownedArtifact struct {
		kind string
		url  string
		ref  string
		size int64
	}
	var trace, vitals ownedArtifact
	var processTree ownedArtifact
	for _, a := range msg.GetArtifacts() {
		if a.GetType() != capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE {
			continue
		}
		if a.GetMetadata()["unavailable"] == "true" {
			// Device Control was reached but could not produce a trace this run. Capture
			// the reason verbatim (no browser vs a transient capture failure)
			// so the orchestrator reports honestly instead of guessing.
			art.Unavailable = true
			if r := a.GetMetadata()["reason"]; r != "" {
				art.UnavailableReason = r
			}
			continue
		}
		kind := a.GetMetadata()["artifact"]
		var measurement *ownedArtifact
		switch kind {
		case "cdp-trace":
			measurement = &trace
		case "web-vitals":
			measurement = &vitals
		case "process-tree":
			measurement = &processTree
		default:
			continue
		}
		if measurement.kind != "" {
			return Artifacts{}, fmt.Errorf("ambiguous performance capture contains duplicate %s artifacts", kind)
		}
		*measurement = ownedArtifact{kind: kind, url: a.GetMetadata()["view_url"], ref: a.GetReference(), size: a.GetSizeBytes()}
	}
	if trace.kind == "" {
		return art, nil
	}
	traceURL, executionID, err := artifactOwnerURL(baseURL, trace.ref, trace.kind, trace.url)
	if err != nil {
		return art, fmt.Errorf("resolve Device Control trace artifact URL: %w", err)
	}
	read := c.ReadTrace
	if read == nil {
		read = func(rawURL string) ([]byte, error) { return c.readOwnerArtifact(ctx, rawURL) }
	}
	traceBytes, err := read(traceURL)
	if err != nil {
		return art, fmt.Errorf("read Device Control trace artifact: %w", err)
	}
	if trace.size > 0 && int64(len(traceBytes)) != trace.size {
		return art, fmt.Errorf("Device Control trace size mismatch: declared %d, read %d", trace.size, len(traceBytes))
	}
	art.HasComponentMarks = traceHasComponentMarks(traceBytes)
	if c.ArtifactStore == nil {
		return Artifacts{}, errors.New("Performance Health artifact store is not configured")
	}
	tracePath, err := c.ArtifactStore.Store(ctx, executionID, "performance.json", traceBytes)
	if err != nil {
		return Artifacts{}, fmt.Errorf("persist PH trace artifact: %w", err)
	}
	art.TraceArtifact = tracePath
	art.TraceReference = trace.ref
	if vitals.kind != "" {
		vitalsURL, vitalsID, err := artifactOwnerURL(baseURL, vitals.ref, vitals.kind, vitals.url)
		if err != nil || vitalsID != executionID {
			if err == nil {
				err = errors.New("web-vitals execution identity differs from trace")
			}
			return Artifacts{}, fmt.Errorf("resolve Device Control web-vitals artifact URL: %w", err)
		}
		vitalsBytes, err := read(vitalsURL)
		if err != nil {
			return Artifacts{}, fmt.Errorf("read Device Control web-vitals artifact: %w", err)
		}
		if vitals.size > 0 && int64(len(vitalsBytes)) != vitals.size {
			return Artifacts{}, fmt.Errorf("Device Control web-vitals size mismatch: declared %d, read %d", vitals.size, len(vitalsBytes))
		}
		vitalsPath, err := c.ArtifactStore.Store(ctx, executionID, "performance.web-vitals.json", vitalsBytes)
		if err != nil {
			return Artifacts{}, fmt.Errorf("persist PH web-vitals artifact: %w", err)
		}
		art.WebVitalsArtifact = vitalsPath
		art.WebVitalsReference = vitals.ref
	}
	if processTree.kind != "" {
		processTreeURL, processTreeID, err := artifactOwnerURL(baseURL, processTree.ref, processTree.kind, processTree.url)
		if err != nil || processTreeID != executionID {
			if err == nil {
				err = errors.New("process-tree execution identity differs from trace")
			}
			return Artifacts{}, fmt.Errorf("resolve Device Control process-tree artifact URL: %w", err)
		}
		processTreeBytes, err := read(processTreeURL)
		if err != nil {
			return Artifacts{}, fmt.Errorf("read Device Control process-tree artifact: %w", err)
		}
		if processTree.size > 0 && int64(len(processTreeBytes)) != processTree.size {
			return Artifacts{}, fmt.Errorf("Device Control process-tree artifact size mismatch: declared %d, read %d", processTree.size, len(processTreeBytes))
		}
		var binding struct {
			Contract                    string   `json:"contract"`
			CaptureID                   string   `json:"capture_id"`
			SessionID                   string   `json:"session_id"`
			LeaseIDSHA256               string   `json:"lease_id_sha256"`
			Status                      string   `json:"status"`
			Platform                    string   `json:"platform"`
			CPUClockTicksPerSecond      *float64 `json:"cpu_clock_ticks_per_second"`
			CPUClockSource              string   `json:"cpu_clock_source"`
			ProcessLifetimeAccounting   string   `json:"process_lifetime_accounting"`
			ProcessLifetimeCoverageFull bool     `json:"process_lifetime_coverage_complete"`
			ProcessLifetimeSampleMS     int      `json:"process_lifetime_sample_interval_ms"`
			CPUTimeMS                   *float64 `json:"cpu_time_ms"`
			CPUPercent                  *float64 `json:"cpu_percent_avg"`
			PeakRSSBytes                *int64   `json:"peak_rss_bytes"`
			IntervalMS                  float64  `json:"interval_ms"`
			WindowStartMS               float64  `json:"window_start_monotonic_ms"`
			WindowEndMS                 float64  `json:"window_end_monotonic_ms"`
		}
		if err := json.Unmarshal(processTreeBytes, &binding); err != nil ||
			(binding.Contract != "bas.browser-process-tree.v1" && binding.Contract != "bas.browser-process-tree.v2") || binding.CaptureID != executionID ||
			strings.TrimSpace(binding.SessionID) == "" || !validSHA256(binding.LeaseIDSHA256) {
			return Artifacts{}, errors.New("Device Control process-tree artifact has an invalid capture/session/lease binding")
		}
		if binding.Contract == "bas.browser-process-tree.v2" &&
			(binding.Status != "unknown" || strings.TrimSpace(binding.Platform) == "" ||
				binding.CPUClockTicksPerSecond != nil || binding.CPUClockSource != "unavailable-from-current-owner" ||
				binding.ProcessLifetimeAccounting != "sampled-snapshot-only" || binding.ProcessLifetimeCoverageFull ||
				binding.ProcessLifetimeSampleMS != 100 || binding.CPUTimeMS != nil || binding.CPUPercent != nil || binding.PeakRSSBytes != nil) {
			return Artifacts{}, errors.New("Device Control process-tree v2 must preserve unknown metrics and explicit incomplete clock/lifetime provenance")
		}
		if binding.Status == "measured" && (!finitePositive(binding.IntervalMS) ||
			!finiteNonnegative(binding.WindowStartMS) || !finitePositive(binding.WindowEndMS) ||
			binding.WindowEndMS <= binding.WindowStartMS ||
			math.Abs((binding.WindowEndMS-binding.WindowStartMS)-binding.IntervalMS) > 1) {
			return Artifacts{}, errors.New("Device Control process-tree artifact has an invalid monotonic capture window")
		}
		processTreePath, err := c.ArtifactStore.Store(ctx, executionID, "performance.process-tree.json", processTreeBytes)
		if err != nil {
			return Artifacts{}, fmt.Errorf("persist PH process-tree artifact: %w", err)
		}
		art.ProcessTreeArtifact = processTreePath
		art.ProcessTreeReference = processTree.ref
		art.ProcessTreeSessionID = binding.SessionID
		art.ProcessTreeLeaseSHA256 = binding.LeaseIDSHA256
	}
	return art, nil
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func finiteNonnegative(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

// traceHasComponentMarks reports whether the trace contains React ⚛ component
// marks (Tier 1). On any read failure it returns false — capture never fails for
// lack of instrumentation; the result simply downgrades to Tier 0.
func traceHasComponentMarks(raw []byte) bool {
	// CDP commonly escapes the atom as \u269b. Inspect decoded event names,
	// not raw bytes or React scheduler track labels inside event arguments.
	type event struct {
		Name string `json:"name"`
	}
	var trace struct {
		Name   string  `json:"name"`
		Events []event `json:"traceEvents"`
	}
	var events []event
	if json.Unmarshal(raw, &trace) == nil {
		events = append(trace.Events, event{Name: trace.Name})
	} else if json.Unmarshal(raw, &events) != nil {
		return false
	}
	for _, entry := range events {
		if strings.HasPrefix(strings.TrimSpace(entry.Name), componentMark+" ") {
			return true
		}
	}
	return false
}

func (c *ConnectClient) readOwnerArtifact(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	client := *c.httpClient()
	// An owner URL cannot delegate an authenticated artifact fetch.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artifact owner returned HTTP %d", resp.StatusCode)
	}
	const maxArtifactBytes = 64 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxArtifactBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxArtifactBytes {
		return nil, fmt.Errorf("artifact exceeds %d-byte limit", maxArtifactBytes)
	}
	return raw, nil
}

var artifactFilename = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func artifactOwnerURL(baseURL, reference, kind, rawURL string) (string, string, error) {
	ref, err := url.Parse(reference)
	if err != nil || !isExecutionID(ref.Host) || reference != "bas-capture://"+ref.Host+"/"+kind {
		return "", "", errors.New("missing or invalid browser capture artifact reference")
	}
	// The route and storage object prefix are separate. The object itself
	// starts with artifacts/<execution UUID>/ and has a single leaf name.
	object, ok := strings.CutPrefix(rawURL, "/api/v1/browser/artifacts/artifacts/")
	run, filename, found := strings.Cut(object, "/")
	if !ok || !found || !artifactFilename.MatchString(filename) {
		return "", "", errors.New("invalid browser capture artifact URL")
	}
	if run != ref.Host {
		return "", "", errors.New("browser artifact URL execution identity does not match its reference")
	}
	base, err := discovery.ParseHTTPOrigin(baseURL)
	if err != nil {
		return "", "", fmt.Errorf("Device Control service origin: %w", err)
	}
	base.Path = rawURL
	return base.String(), run, nil
}

func isExecutionID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func (c *ConnectClient) resolve(ctx context.Context) (string, error) {
	if c.Resolve != nil {
		return c.Resolve(ctx)
	}
	return localhttp.BaseURL, nil
}

func (c *ConnectClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Transport: localhttp.NewScenarioTransport(deviceControlScenarioID, false), Timeout: 120 * time.Second}
}
