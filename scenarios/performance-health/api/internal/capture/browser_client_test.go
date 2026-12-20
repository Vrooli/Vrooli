package capture

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"performance-health/internal/readiness"
	"strings"
	"testing"

	"connectrpc.com/connect"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	captureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
)

func perfArtifact(kind, path string) *capturev1.CaptureArtifact {
	return &capturev1.CaptureArtifact{
		Type:      capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE,
		Path:      path,
		Reference: "bas-capture://123e4567-e89b-12d3-a456-426614174000/" + kind,
		Metadata:  map[string]string{"artifact": kind, "view_url": "/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/performance-abc.json"},
	}
}

// [REQ:PH-CAPTURE-001] A response carrying a trace with ⚛ marks resolves to
// Artifacts with HasComponentMarks=true (Tier 1 detected from the trace).
func TestArtifactsFromResponseDetectsComponentMarks(t *testing.T) {
	root := t.TempDir()
	c := &ConnectClient{ArtifactStore: FileArtifactStore{Root: root},
		ReadTrace: func(got string) ([]byte, error) {
			if !strings.Contains(got, "/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/") {
				t.Fatalf("unexpected owner URL %q", got)
			}
			return []byte(`{"name":"⚛ List (mount)"}`), nil
		},
	}
	art, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{
			perfArtifact("cdp-trace", "/runs/perf.json"),
			perfArtifact("web-vitals", "/runs/perf.web-vitals.json"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(art.TraceArtifact) != filepath.Join(root, "performance-health", "captures", "123e4567-e89b-12d3-a456-426614174000") || filepath.Base(art.TraceArtifact) != "performance.json" || filepath.Base(art.WebVitalsArtifact) != "performance.web-vitals.json" {
		t.Fatalf("PH retained artifact paths not mapped: %#v", art)
	}
	if art.TraceReference != "bas-capture://123e4567-e89b-12d3-a456-426614174000/cdp-trace" || art.WebVitalsReference != "bas-capture://123e4567-e89b-12d3-a456-426614174000/web-vitals" {
		t.Fatalf("opaque Device Control artifact identity was not preserved: %#v", art)
	}
	if _, err := os.Stat(art.TraceArtifact); err != nil {
		t.Fatalf("trace not retained: %v", err)
	}
	if !art.HasComponentMarks {
		t.Fatal("expected ⚛ marks detected (Tier 1)")
	}
}

func TestArtifactsFromResponseRequiresOwnerURLAndNeverUsesServerPath(t *testing.T) {
	artifact := perfArtifact("cdp-trace", "/bas/private/performance.json")
	artifact.Metadata["view_url"] = ""
	client := &ConnectClient{ArtifactStore: FileArtifactStore{Root: t.TempDir()}}
	art, err := client.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{Artifacts: []*capturev1.CaptureArtifact{artifact}})
	if err == nil {
		t.Fatal("missing artifact-owner URL must be an error")
	}
	if art.TraceArtifact != "" {
		t.Fatalf("Device Control local path escaped without owner URL: %#v", art)
	}
}

func TestComponentMarksDecodeJSONWithoutCountingSchedulerTracks(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"traceEvents":[{"name":"\u269b App (mount)"}]}`, true},
		{`[{"name":"\u269b App (update)"}]`, true},
		{`{"traceEvents":[{"name":"TimeStamp","args":{"data":{"trackGroup":"Scheduler \u269b"}}}]}`, false},
		{`broken JSON with ⚛ App`, false},
	} {
		if got := traceHasComponentMarks([]byte(tc.raw)); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// [REQ:PH-CAPTURE-002] A trace without ⚛ marks resolves to HasComponentMarks=false
// (Tier 0); capture never fails for lack of instrumentation.
func TestArtifactsFromResponseTier0Trace(t *testing.T) {
	c := &ConnectClient{ArtifactStore: FileArtifactStore{Root: t.TempDir()}, ReadTrace: func(string) ([]byte, error) { return []byte(`{"name":"FunctionCall"}`), nil }}
	art, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{perfArtifact("cdp-trace", "/runs/perf.json")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if art.TraceArtifact == "" || art.HasComponentMarks {
		t.Fatalf("expected Tier-0 trace, got %#v", art)
	}
}

func TestArtifactsFromResponseRetainsExactlyBoundProcessTree(t *testing.T) {
	root := t.TempDir()
	leaseDigest := strings.Repeat("a", 64)
	processTree := `{"contract":"bas.browser-process-tree.v1","capture_id":"123e4567-e89b-12d3-a456-426614174000","session_id":"session-1","lease_id_sha256":"` + leaseDigest + `","status":"unknown","reason":"short interval"}`
	reads := 0
	c := &ConnectClient{
		ArtifactStore: FileArtifactStore{Root: root},
		ReadTrace: func(rawURL string) ([]byte, error) {
			reads++
			if reads == 2 {
				return []byte(processTree), nil
			}
			return []byte(`{"traceEvents":[]}`), nil
		},
	}
	art, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{
			perfArtifact("cdp-trace", "/runs/perf.json"),
			perfArtifact("process-tree", "/runs/process-tree.json"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(art.ProcessTreeArtifact) != "performance.process-tree.json" ||
		art.ProcessTreeReference != "bas-capture://123e4567-e89b-12d3-a456-426614174000/process-tree" ||
		art.ProcessTreeSessionID != "session-1" || art.ProcessTreeLeaseSHA256 != leaseDigest {
		t.Fatalf("process-tree artifact binding was not retained: %#v", art)
	}
	if _, err := os.Stat(art.ProcessTreeArtifact); err != nil {
		t.Fatalf("process-tree artifact was not persisted: %v", err)
	}
}

func TestArtifactsFromResponsePersistsMeasuredMonotonicWindow(t *testing.T) {
	root := t.TempDir()
	leaseDigest := strings.Repeat("b", 64)
	processTree := `{"contract":"bas.browser-process-tree.v1","capture_id":"123e4567-e89b-12d3-a456-426614174000","session_id":"session-window","lease_id_sha256":"` + leaseDigest + `","status":"measured","interval_ms":700,"window_start_monotonic_ms":1000,"window_end_monotonic_ms":1700}`
	reads := 0
	c := &ConnectClient{
		ArtifactStore: FileArtifactStore{Root: root},
		ReadTrace: func(string) ([]byte, error) {
			reads++
			if reads == 2 {
				return []byte(processTree), nil
			}
			return []byte(`{"traceEvents":[]}`), nil
		},
	}
	art, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{perfArtifact("cdp-trace", "/runs/perf.json"), perfArtifact("process-tree", "/runs/process-tree.json")},
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(art.ProcessTreeArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != processTree || art.ProcessTreeSessionID != "session-window" || art.ProcessTreeLeaseSHA256 != leaseDigest {
		t.Fatalf("measured process-tree artifact lost its exact binding: result=%#v contents=%s", art, stored)
	}
}

func TestArtifactsFromResponseRetainsV2UnknownClockAndLifetimeQualification(t *testing.T) {
	root := t.TempDir()
	leaseDigest := strings.Repeat("c", 64)
	processTree := `{"contract":"bas.browser-process-tree.v2","capture_id":"123e4567-e89b-12d3-a456-426614174000","session_id":"session-v2","lease_id_sha256":"` + leaseDigest + `","status":"unknown","platform":"linux","cpu_clock_ticks_per_second":null,"cpu_clock_source":"unavailable-from-current-owner","process_lifetime_accounting":"sampled-snapshot-only","process_lifetime_coverage_complete":false,"process_lifetime_sample_interval_ms":100,"cpu_time_ms":null,"cpu_percent_avg":null,"peak_rss_bytes":null,"reason":"clock and lifetime proof unavailable"}`
	reads := 0
	c := &ConnectClient{ArtifactStore: FileArtifactStore{Root: root}, ReadTrace: func(string) ([]byte, error) {
		reads++
		if reads == 2 {
			return []byte(processTree), nil
		}
		return []byte(`{"traceEvents":[]}`), nil
	}}
	art, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{perfArtifact("cdp-trace", "/runs/perf.json"), perfArtifact("process-tree", "/runs/process-tree.json")},
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(art.ProcessTreeArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != processTree || art.ProcessTreeSessionID != "session-v2" || art.ProcessTreeLeaseSHA256 != leaseDigest {
		t.Fatalf("v2 qualification artifact lost exact binding or bytes: result=%#v contents=%s", art, stored)
	}
}

func TestArtifactsFromResponseRejectsV2CallerUpgrade(t *testing.T) {
	reads := 0
	processTree := `{"contract":"bas.browser-process-tree.v2","capture_id":"123e4567-e89b-12d3-a456-426614174000","session_id":"session-v2","lease_id_sha256":"` + strings.Repeat("d", 64) + `","status":"measured","platform":"linux","cpu_clock_ticks_per_second":100,"cpu_clock_source":"sysconf","process_lifetime_accounting":"cgroup-v2-session","process_lifetime_coverage_complete":true,"process_lifetime_sample_interval_ms":100,"cpu_time_ms":42,"cpu_percent_avg":6,"peak_rss_bytes":4096}`
	c := &ConnectClient{ArtifactStore: FileArtifactStore{Root: t.TempDir()}, ReadTrace: func(string) ([]byte, error) {
		reads++
		if reads == 2 {
			return []byte(processTree), nil
		}
		return []byte(`{"traceEvents":[]}`), nil
	}}
	_, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{perfArtifact("cdp-trace", "/runs/perf.json"), perfArtifact("process-tree", "/runs/process-tree.json")},
	})
	if err == nil || !strings.Contains(err.Error(), "v2 must preserve unknown metrics") {
		t.Fatalf("caller-supplied v2 metric upgrade should be rejected: %v", err)
	}
}

func TestArtifactsFromResponseRejectsCrossCaptureProcessTree(t *testing.T) {
	reads := 0
	c := &ConnectClient{ArtifactStore: FileArtifactStore{Root: t.TempDir()}, ReadTrace: func(rawURL string) ([]byte, error) {
		reads++
		if reads == 2 {
			return []byte(`{"contract":"bas.browser-process-tree.v1","capture_id":"another-capture","session_id":"session-1","lease_id_sha256":"` + strings.Repeat("a", 64) + `","status":"unknown"}`), nil
		}
		return []byte(`{"traceEvents":[]}`), nil
	}}
	_, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{perfArtifact("cdp-trace", "/runs/perf.json"), perfArtifact("process-tree", "/runs/process-tree.json")},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid capture/session/lease binding") {
		t.Fatalf("cross-capture process-tree evidence should fail closed: %v", err)
	}
}

func TestArtifactsFromResponseRejectsMismatchedMeasuredCaptureWindow(t *testing.T) {
	reads := 0
	c := &ConnectClient{ArtifactStore: FileArtifactStore{Root: t.TempDir()}, ReadTrace: func(rawURL string) ([]byte, error) {
		reads++
		if reads == 2 {
			return []byte(`{"contract":"bas.browser-process-tree.v1","capture_id":"123e4567-e89b-12d3-a456-426614174000","session_id":"session-1","lease_id_sha256":"` + strings.Repeat("a", 64) + `","status":"measured","interval_ms":700,"window_start_monotonic_ms":1000,"window_end_monotonic_ms":1800}`), nil
		}
		return []byte(`{"traceEvents":[]}`), nil
	}}
	_, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{perfArtifact("cdp-trace", "/runs/perf.json"), perfArtifact("process-tree", "/runs/process-tree.json")},
	})
	if err == nil || !strings.Contains(err.Error(), "monotonic capture window") {
		t.Fatalf("mismatched measured process-tree window should fail closed: %v", err)
	}
}

// [REQ:PH-CAPTURE-003] An unavailable perf artifact (no browser) resolves to
// empty Artifacts → the orchestrator skips cleanly.
func TestArtifactsFromResponseUnavailable(t *testing.T) {
	c := &ConnectClient{}
	unavailable := &capturev1.CaptureArtifact{
		Type:     capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE,
		Path:     "/runs/performance.json",
		Metadata: map[string]string{"unavailable": "true", "reason": "no browser"},
	}
	art, err := c.artifactsFromResponse(context.Background(), "http://bas.test", &capturev1.CaptureResponse{
		Artifacts: []*capturev1.CaptureArtifact{unavailable},
	})
	if err != nil {
		t.Fatal(err)
	}
	if art.TraceArtifact != "" {
		t.Fatalf("unavailable artifact should not be treated as a trace: %#v", art)
	}
	if !art.Unavailable {
		t.Fatalf("expected Unavailable=true to be propagated, got %#v", art)
	}
	if art.UnavailableReason != "no browser" {
		t.Fatalf("expected the Device Control reason to be propagated verbatim, got %q", art.UnavailableReason)
	}
}

// [REQ:PH-CAPTURE-003] CapturePerf requires a URL.
func TestCapturePerfRequiresURL(t *testing.T) {
	c := &ConnectClient{}
	if _, err := c.CapturePerf(context.Background(), "", ""); err == nil {
		t.Fatal("expected error for empty url")
	}
}

func TestArtifactOwnerURLRejectsWrongExecutionAndNonOwnerURL(t *testing.T) {
	ref := "bas-capture://123e4567-e89b-12d3-a456-426614174000/cdp-trace"
	for _, raw := range []string{
		"/api/v1/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/performance.json",
		"/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/%2e%2e%2fforeign.json",
		"/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/a\\b",
		"/api/v1/browser/artifacts/artifacts/223e4567-e89b-12d3-a456-426614174000/performance.json",
		"https://attacker.invalid/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/performance.json",
		"/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/../../foreign.json",
		"/api/v1/browser/artifacts/artifacts/123e4567-e89b-12d3-a456-426614174000/performance.json?other=1",
	} {
		if _, _, err := artifactOwnerURL("http://bas.test", ref, "cdp-trace", raw); err == nil {
			t.Errorf("accepted unsafe owner URL %q", raw)
		}
	}
}

func TestReadOwnerArtifactUsesCallerCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := (&ConnectClient{HTTPClient: server.Client()}).readOwnerArtifact(ctx, server.URL)
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("expected caller cancellation to abort artifact GET")
	}
}

// [REQ:PH-CAPTURE-005] A reachable Device Control that rejects malformed interaction JSON
// is a failed capture request, not an unavailable capture mechanism.
func TestCapturePerfPreservesBrowserInvalidArgument(t *testing.T) {
	_, handler := captureconnect.NewCaptureServiceHandler(captureHandlerFunc(func(
		context.Context,
		*connect.Request[capturev1.CaptureRequest],
	) (*connect.Response[capturev1.CaptureResponse], error) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("interaction_flow_json is not a valid WorkflowDefinitionV2"))
	}))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	c := &ConnectClient{
		Resolve:    func(context.Context) (string, error) { return server.URL, nil },
		HTTPClient: server.Client(),
	}
	_, err := c.CapturePerf(context.Background(), "http://example.test", `{"edges":[{"from":"a","to":"b"}]}`)
	var reqErr BrowserRequestError
	if !errors.As(err, &reqErr) {
		t.Fatalf("expected BrowserRequestError, got %T: %v", err, err)
	}
	if reqErr.Code != connect.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", reqErr.Code)
	}
	if errors.Is(err, ErrCaptureUnavailable) {
		t.Fatalf("Device Control request errors must not be classified unavailable: %v", err)
	}
}

type captureHandlerFunc func(context.Context, *connect.Request[capturev1.CaptureRequest]) (*connect.Response[capturev1.CaptureResponse], error)

func (f captureHandlerFunc) Capture(ctx context.Context, req *connect.Request[capturev1.CaptureRequest]) (*connect.Response[capturev1.CaptureResponse], error) {
	return f(ctx, req)
}

func (f captureHandlerFunc) GetCaptureByRequestToken(context.Context, *connect.Request[capturev1.GetCaptureByRequestTokenRequest]) (*connect.Response[capturev1.GetCaptureByRequestTokenResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused test method"))
}

// A reachable capture operation failure must retain its code and explanation;
// it must not claim the browser or Device Control service was unreachable.
func TestCapturePerfPreservesOperationFailureThroughAudit(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeInternal, connect.CodeDeadlineExceeded,
		connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeCanceled,
		connect.CodeUnknown, connect.CodeUnavailable} {
		t.Run(code.String(), func(t *testing.T) {
			const detail = "instruction click-plan: target element is not visible"
			_, handler := captureconnect.NewCaptureServiceHandler(captureHandlerFunc(func(context.Context, *connect.Request[capturev1.CaptureRequest]) (*connect.Response[capturev1.CaptureResponse], error) {
				return nil, connect.NewError(code, errors.New(detail))
			}))
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := &ConnectClient{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client()}
			build := &fakeBuild{uiURL: "http://example.test"}
			result, err := NewService(client, build).WithCaptureRetry(1, 0).Orchestrate(context.Background(), "demo", "", readiness.Tier1)
			if err != nil {
				t.Fatal(err)
			}
			want := OutcomeFailed
			if code == connect.CodeUnavailable {
				want = OutcomeUnavailable
			}
			if result.Outcome != want {
				t.Errorf("outcome=%v, want %v for %s", result.Outcome, want, code)
			}
			if !strings.Contains(result.Reason, detail) || !strings.Contains(result.Reason, code.String()) {
				t.Errorf("capture cause lost: %q", result.Reason)
			}
			if strings.Contains(result.Reason, "unreachable") || strings.Contains(result.Reason, "no browser") {
				t.Errorf("unproved mechanism claim: %q", result.Reason)
			}
			if build.restoreCalls != 1 {
				t.Errorf("default restore calls=%d, want1", build.restoreCalls)
			}
		})
	}
}

func TestCapturePerfPreservesDiscoveryFailureThroughAudit(t *testing.T) {
	const detail = "scenario discovery registry is unavailable"
	client := &ConnectClient{Resolve: func(context.Context) (string, error) { return "", errors.New(detail) }}
	result, err := NewService(client, &fakeBuild{uiURL: "http://example.test"}).WithCaptureRetry(1, 0).Orchestrate(context.Background(), "demo", "", readiness.Tier0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != OutcomeUnavailable || !strings.Contains(result.Reason, detail) {
		t.Fatalf("discovery cause lost: %#v", result)
	}
}

func TestReadOwnerArtifactRejectsRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			t.Error("redirect was followed")
			return
		}
		http.Redirect(w, r, "/outside", http.StatusFound)
	}))
	t.Cleanup(server.Close)
	client := &ConnectClient{HTTPClient: server.Client()}
	if _, err := client.readOwnerArtifact(context.Background(), server.URL); err == nil {
		t.Fatal("expected owner redirect to fail")
	}
}

func TestArtifactsFromResponseRejectsAmbiguousMeasurements(t *testing.T) {
	client := &ConnectClient{ReadTrace: func(string) ([]byte, error) { t.Fatal("ambiguous capture reached the network"); return nil, nil }}
	artifact := perfArtifact("cdp-trace", "")
	if _, err := client.artifactsFromResponse(context.Background(), "http://device.test", &capturev1.CaptureResponse{Artifacts: []*capturev1.CaptureArtifact{artifact, artifact}}); err == nil {
		t.Fatal("expected duplicate trace rejection")
	}
}
