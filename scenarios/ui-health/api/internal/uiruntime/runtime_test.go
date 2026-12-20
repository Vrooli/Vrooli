package uiruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"ui-health/internal/evidence"
	"ui-health/internal/services/manifestvalidation"

	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonpb "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestRankUXFindingsCreatesOneRunWideOrderWithoutInventingOtherFindings(t *testing.T) {
	first := manifestvalidation.Finding{Code: "vision_ux_touch_target", Evidence: []*commonpb.AssessmentEvidence{{Kind: "ui_health_result.v1", Payload: []byte(`{"rank":1,"confidence":0.7,"viewport":"phone"}`)}}}
	second := manifestvalidation.Finding{Code: "vision_ux_navigation_crowding", Evidence: []*commonpb.AssessmentEvidence{{Kind: "ui_health_result.v1", Payload: []byte(`{"rank":1,"confidence":0.9,"viewport":"desktop"}`)}}}
	static := manifestvalidation.Finding{Code: "runtime_network_failure"}
	got := rankUXFindings([]manifestvalidation.Finding{first, static, second})
	if len(got) != 3 || got[1].Code != "runtime_network_failure" {
		t.Fatalf("non-UX findings must remain in the result without entering the UX rank: %+v", got)
	}
	for index, want := range []int{1, 2} {
		var payload map[string]any
		if err := json.Unmarshal(got[(1-index)*2].Evidence[0].Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload["rank"] != float64(want) {
			t.Fatalf("run-wide rank = %v, want %d", payload["rank"], want)
		}
	}
}

func TestRankUXFindingsRemovesLocalRankWhenConfidenceIsMissing(t *testing.T) {
	finding := manifestvalidation.Finding{Code: "vision_ux_spacing_layout", Evidence: []*commonpb.AssessmentEvidence{{
		Kind: "ui_health_result.v1", Payload: []byte(`{"rank":1,"route":"/","viewport":"phone"}`),
	}}}
	got := rankUXFindings([]manifestvalidation.Finding{finding})
	var payload map[string]any
	if err := json.Unmarshal(got[0].Evidence[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := payload["rank"]; ok {
		t.Fatalf("per-viewport rank without cross-viewport confidence must not leak as a global rank: %v", payload)
	}
}

// fakeBrowser is a browserRunner double returning a canned result or an unavailability error.
type fakeBrowser struct {
	mu        sync.Mutex
	res       *runResult
	err       error
	defs      []map[string]any
	run       func(context.Context, map[string]any) (*runResult, error)
	active    int
	maxActive int
}

func (f *fakeBrowser) Run(ctx context.Context, def map[string]any) (*runResult, error) {
	f.mu.Lock()
	f.defs = append(f.defs, def)
	f.active++
	if f.active > f.maxActive {
		f.maxActive = f.active
	}
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if f.run != nil {
		return f.run(ctx, def)
	}
	return f.res, f.err
}

func newRunner(uiURL string, uiErr error, browser browserRunner) *Runner {
	return &Runner{
		browser:   browser,
		resolveUI: func(context.Context, string) (string, error) { return uiURL, uiErr },
	}
}

func newRunnerWithTimeout(uiURL string, uiErr error, browser browserRunner, timeout time.Duration) *Runner {
	r := newRunner(uiURL, uiErr, browser)
	r.runtimeTimeout = timeout
	return r
}

func codes(finds []manifestvalidation.Finding) []string {
	out := make([]string, 0, len(finds))
	for _, f := range finds {
		out = append(out, f.Code)
	}
	return out
}

func findingForCode(finds []manifestvalidation.Finding, code string) (manifestvalidation.Finding, bool) {
	for _, finding := range finds {
		if finding.Code == code {
			return finding, true
		}
	}
	return manifestvalidation.Finding{}, false
}

func TestCheckSkipsWhenUIUnavailable(t *testing.T) {
	r := newRunner("", errors.New("port not allocated"), &fakeBrowser{})
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	if len(finds) != 1 || finds[0].Code != "runtime_skipped_ui_unavailable" {
		t.Fatalf("want single runtime_skipped_ui_unavailable, got %v", codes(finds))
	}
	if finds[0].Severity != manifestvalidation.SeverityInfo {
		t.Fatalf("skip must be informational, got %s", finds[0].Severity)
	}
}

func TestCheckSkipsWhenBrowserUnavailable(t *testing.T) {
	r := newRunner("http://localhost:5173", nil, &fakeBrowser{err: errBrowserUnavailable})
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	if len(finds) != 1 || finds[0].Code != "runtime_skipped_bas_unavailable" {
		t.Fatalf("want single runtime_skipped_bas_unavailable, got %v", codes(finds))
	}
	if finds[0].Severity != manifestvalidation.SeverityInfo {
		t.Fatalf("Browser outage finding should report missing runtime evidence, got %s", finds[0].Severity)
	}
}

func TestBrowserDiscoveryFailureStartsProviderAndSurfacesLifecycleFailure(t *testing.T) {
	starts := 0
	browser := &connectRunner{
		resolveBrowser: func(context.Context) (string, error) {
			return "", errors.New("Device Control not discovered")
		},
		startBrowser: func(context.Context) error {
			starts++
			return errors.New("scenario start failed")
		},
	}
	_, err := browser.Run(context.Background(), map[string]any{})
	var unavailable *runtimeUnavailableError
	if !errors.As(err, &unavailable) || unavailable.stage != runtimeUnavailableStart {
		t.Fatalf("runtime error = %v, want Device Control start stage", err)
	}
	if starts != 1 {
		t.Fatalf("Device Control start attempts = %d, want one", starts)
	}

	findings := appendRuntimeSkip(nil, "http://target", err)
	if len(findings) != 1 || findings[0].Code != "runtime_bas_start_failed" || findings[0].Severity != manifestvalidation.SeverityError {
		t.Fatalf("Device Control lifecycle failure findings = %+v", findings)
	}
}

func TestBrowserStartSuccessIsRediscoveredOnceForCapture(t *testing.T) {
	var mu sync.Mutex
	ready := false
	resolveCalls := 0
	startCalls := 0
	browser := &connectRunner{
		resolveBrowser: func(context.Context) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			resolveCalls++
			if !ready {
				return "", errors.New("Device Control not discovered")
			}
			return "http://bas.test", nil
		},
		startBrowser: func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			startCalls++
			ready = true
			return nil
		},
	}
	baseURL, err := browser.resolveBrowserForCapture(withBrowserStartAttempt(context.Background()), "attempt")
	if err != nil || baseURL != "http://bas.test" {
		t.Fatalf("post-start Device Control discovery = %q, %v", baseURL, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if resolveCalls != 3 || startCalls != 1 {
		t.Fatalf("resolve calls=%d start calls=%d, want 3 and 1", resolveCalls, startCalls)
	}
}

func TestConcurrentBrowserDiscoveryFailureStartsProviderOnlyOnce(t *testing.T) {
	var mu sync.Mutex
	startCalls := 0
	browser := &connectRunner{
		resolveBrowser: func(context.Context) (string, error) {
			return "", errors.New("Device Control not discovered")
		},
		startBrowser: func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			startCalls++
			return errors.New("scenario start failed")
		},
	}
	ctx := withBrowserStartAttempt(context.Background())
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := browser.resolveBrowserForCapture(ctx, "attempt")
			results <- err
		}()
	}
	for range 2 {
		err := <-results
		var unavailable *runtimeUnavailableError
		if !errors.As(err, &unavailable) || unavailable.stage != runtimeUnavailableStart {
			t.Fatalf("concurrent start error = %v, want Device Control start stage", err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if startCalls != 1 {
		t.Fatalf("concurrent Device Control start attempts = %d, want 1", startCalls)
	}
}

func TestCheckPublishesTypedSanitizedBrowserFailureEvidence(t *testing.T) {
	cause := connect.NewError(connect.CodePermissionDenied, errors.New("https://private.example/path?token=do-not-export"))
	failure := newRuntimeUnavailable(runtimeUnavailableExecute, testExecutionID, "", cause)
	r := newRunner("http://localhost:5173", nil, &fakeBrowser{err: failure})
	findings := r.Check(context.Background(), Input{Scenario: "demo"})
	if len(findings) != 1 || findings[0].Code != "runtime_skipped_bas_unavailable" {
		t.Fatalf("findings = %+v", findings)
	}
	finding := findings[0]
	if finding.Severity != manifestvalidation.SeverityInfo || len(finding.Evidence) != 1 {
		t.Fatalf("typed unavailable evidence = %+v", finding)
	}
	evidence := finding.Evidence[0]
	if evidence.Kind != "ui_health_runtime_unavailable.v1" || !strings.Contains(evidence.Summary, "execute_adhoc_workflow") {
		t.Fatalf("evidence envelope = %+v", evidence)
	}
	var diagnostic runtimeUnavailableDiagnostic
	if err := json.Unmarshal(evidence.Payload, &diagnostic); err != nil {
		t.Fatal(err)
	}
	if diagnostic.SchemaVersion != 1 || diagnostic.Stage != runtimeUnavailableExecute || diagnostic.CorrelationID != testExecutionID || diagnostic.ConnectCode != "permission_denied" {
		t.Fatalf("diagnostic = %+v", diagnostic)
	}
	serialized := string(evidence.Payload) + finding.Message + finding.Suggestion
	for _, secret := range []string{"private.example", "token=", "do-not-export"} {
		if strings.Contains(serialized, secret) {
			t.Fatalf("runtime diagnostic leaked %q: %s", secret, serialized)
		}
	}
}

func TestCheckReportsNotEvaluatedForRealUnreachableBrowser(t *testing.T) {
	browser := &connectRunner{
		resolveBrowser: func(context.Context) (string, error) { return "http://127.0.0.1:1", nil },
		httpClient:     &http.Client{Timeout: 100 * time.Millisecond},
	}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	if len(finds) != 1 || finds[0].Code != "runtime_skipped_bas_unavailable" {
		t.Fatalf("real unreachable Device Control must produce one not-evaluated runtime finding, got %v", codes(finds))
	}
	if finds[0].Severity != manifestvalidation.SeverityInfo {
		t.Fatalf("Device Control availability must not fabricate a product defect, got %s", finds[0].Severity)
	}
}

func TestCheckHandshakePasses(t *testing.T) {
	browser := &fakeBrowser{run: func(_ context.Context, def map[string]any) (*runResult, error) {
		width, height := viewportFromDef(def)
		return completeRuntimeResult(t, width, height), nil
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	if len(finds) != 2 || finds[0].Code != "runtime_render_ok" || finds[1].Code != "runtime_render_ok" {
		t.Fatalf("want runtime_render_ok, got %v", codes(finds))
	}
	if finds[0].Severity != manifestvalidation.SeverityInfo {
		t.Fatalf("pass must be informational, got %s", finds[0].Severity)
	}
	if len(browser.defs) != 2 {
		t.Fatalf("expected desktop and mobile workflow runs, got %d", len(browser.defs))
	}
	if !hasViewportDef(browser.defs, 360, 800) {
		t.Fatalf("mobile viewport definition not found in %#v", browser.defs)
	}
}

func TestCheckCollectsEveryDeclaredReadinessRoute(t *testing.T) {
	browser := &fakeBrowser{run: func(_ context.Context, def map[string]any) (*runResult, error) {
		width, height := viewportFromDef(def)
		return completeRuntimeResult(t, width, height), nil
	}}
	r := newRunner("http://localhost:5173/base", nil, browser)
	var profile readinessProfile
	if err := json.Unmarshal([]byte(`{"pages":[{"routes":["/dashboard","/settings"],"regions":[]}]}`), &profile); err != nil {
		t.Fatal(err)
	}
	r.readinessProfile = func(context.Context, string) (*readinessProfile, error) { return &profile, nil }
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	if len(finds) != 4 {
		t.Fatalf("expected two viewport results for each declared route, got %v", codes(finds))
	}
	if len(browser.defs) != 4 || !hasNavigationURL(browser.defs, "http://localhost:5173/dashboard") || !hasNavigationURL(browser.defs, "http://localhost:5173/settings") {
		t.Fatalf("route workflows = %#v", browser.defs)
	}
}

func TestCheckRetainsScreenshotEvidenceForPagesWithoutPatternAlerts(t *testing.T) {
	browser := &fakeBrowser{run: func(_ context.Context, def map[string]any) (*runResult, error) {
		width, height := viewportFromDef(def)
		res := completeRuntimeResult(t, width, height)
		res.screenshotRef = "http://bas.local/screenshots/page.png"
		res.layoutJSON = `{"patternCensus":{"button:36|4|12|400|gray|black":1}}`
		return res, nil
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	var profile readinessProfile
	if err := json.Unmarshal([]byte(`{"pages":[{"routes":["/dashboard","/settings"],"regions":[]}]}`), &profile); err != nil {
		t.Fatal(err)
	}
	r.readinessProfile = func(context.Context, string) (*readinessProfile, error) { return &profile, nil }

	findings := r.Check(context.Background(), Input{Scenario: "demo"})
	captures := make([]manifestvalidation.Finding, 0, 4)
	for _, finding := range findings {
		if finding.Code == "runtime_page_capture" {
			captures = append(captures, finding)
		}
	}
	if len(captures) != 4 {
		t.Fatalf("want a screenshot evidence record for each route and viewport, got %d: %v", len(captures), codes(findings))
	}
	for _, capture := range captures {
		if capture.Severity != manifestvalidation.SeverityInfo {
			t.Fatalf("page screenshot evidence must be informational, got %s", capture.Severity)
		}
		if capture.Location != "http://bas.local/screenshots/page.png" {
			t.Fatalf("page screenshot location = %q", capture.Location)
		}
		if !strings.Contains(capture.Message, "viewport") || capture.Suggestion == "" {
			t.Fatalf("page screenshot evidence must identify its scope and caveat, got %+v", capture)
		}
	}
}

func TestCheckKeepsUnverifiedTokenMismatchAsInformationalCandidate(t *testing.T) {
	const layout = `{"patternCensus":{"button:44px|4px|13.3333px|400|rgba(0, 0, 0, 0)|rgb(0, 93, 140)":1},"censusTokens":["44px","4px","400","#005d8c"],"patternPropertySelectors":{"button:44px|4px|13.3333px|400|rgba(0, 0, 0, 0)|rgb(0, 93, 140)":{"font-size":["button"]}}}`
	browser := &fakeBrowser{run: func(_ context.Context, def map[string]any) (*runResult, error) {
		width, height := viewportFromDef(def)
		res := completeRuntimeResult(t, width, height)
		res.layoutJSON = layout
		return res, nil
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	var profile readinessProfile
	if err := json.Unmarshal([]byte(`{"pages":[{"routes":["/a","/b"],"regions":[]}]}`), &profile); err != nil {
		t.Fatal(err)
	}
	r.readinessProfile = func(context.Context, string) (*readinessProfile, error) { return &profile, nil }

	findings := r.Check(context.Background(), Input{Scenario: "demo"})
	candidate, ok := findingForCode(findings, "scenario_token_candidate")
	if !ok {
		t.Fatalf("token-list mismatch should remain visible as a candidate, got %v", codes(findings))
	}
	if candidate.Severity != manifestvalidation.SeverityInfo {
		t.Fatalf("unverified token mismatch severity = %s, want info", candidate.Severity)
	}
	if !strings.Contains(candidate.Message, "winning declaration not verified") || !strings.Contains(candidate.Message, "13.3333px") {
		t.Fatalf("candidate should report its measurement and provenance limit, got %q", candidate.Message)
	}
}

func TestRuntimeURLForRoutePreservesStateSetupQuery(t *testing.T) {
	if got := runtimeURLForRoute("http://localhost:5173/base", "/assets/Button?tab=preview"); got != "http://localhost:5173/assets/Button?tab=preview" {
		t.Fatalf("runtime URL = %q", got)
	}
}

func TestRuntimeURLForRouteDoesNotDoubleEscapeEncodedPathSegments(t *testing.T) {
	if got := runtimeURLForRoute("http://localhost:5173/base", "/assets/react-component-library%3AButton?tab=preview"); got != "http://localhost:5173/assets/react-component-library%3AButton?tab=preview" {
		t.Fatalf("runtime URL = %q", got)
	}
}

func TestCheckRunsViewportProfilesConcurrently(t *testing.T) {
	browser := &fakeBrowser{run: func(ctx context.Context, def map[string]any) (*runResult, error) {
		select {
		case <-time.After(50 * time.Millisecond):
			width, height := viewportFromDef(def)
			return completeRuntimeResult(t, width, height), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	if got := codes(finds); len(got) != 2 || got[0] != "runtime_render_ok" || got[1] != "runtime_render_ok" {
		t.Fatalf("want stable desktop/mobile ok findings, got %v", got)
	}
	if browser.maxActive != 2 {
		t.Fatalf("viewport profiles did not overlap, max active runs = %d", browser.maxActive)
	}
}

func TestCheckDoesNotClaimRuntimeRenderOKWithoutArtifactEvidence(t *testing.T) {
	browser := &fakeBrowser{res: &runResult{loaded: true, handshakeSignaled: true, screenshotRef: "captured"}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	got := codes(finds)
	if len(got) < 2 || got[0] != "runtime_evidence_incomplete" || got[1] != "runtime_render_ok" {
		t.Fatalf("incomplete evidence must be explicit before the handshake result, got %v", got)
	}
	if !strings.Contains(finds[0].Message, "downloadable screenshot") || !strings.Contains(finds[0].Message, "DOM snapshot") {
		t.Fatalf("incomplete evidence finding must name missing artifact channels, got %q", finds[0].Message)
	}
}

func TestCheckRuntimeDeadlineSkipsAndKeepsPartialResults(t *testing.T) {
	var once sync.Once
	browser := &fakeBrowser{run: func(ctx context.Context, def map[string]any) (*runResult, error) {
		var fast bool
		once.Do(func() { fast = true })
		if fast {
			width, height := viewportFromDef(def)
			return completeRuntimeResult(t, width, height), nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	r := newRunnerWithTimeout("http://localhost:5173", nil, browser, 20*time.Millisecond)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	got := codes(finds)
	if len(got) != 2 || got[0] != "runtime_render_ok" || got[1] != "runtime_skipped_bas_unavailable" {
		t.Fatalf("want partial ok plus runtime skip, got %v", got)
	}
	if finds[1].Severity != manifestvalidation.SeverityInfo {
		t.Fatalf("deadline skip must be informational, got %s", finds[1].Severity)
	}
}

func TestCheckUsesVisualHealthForBlankScreenshot(t *testing.T) {
	pixels := solidPNG(t, 80, 60, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	browser := &fakeBrowser{res: &runResult{
		executionID:       "78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1",
		viewportWidth:     80,
		viewportHeight:    60,
		loaded:            true,
		handshakeSignaled: true,
		screenshotRef:     "/api/v1/storage/runtime.png?private-token",
		screenshotPNG:     pixels,
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	broken, found := findingForCode(finds, "runtime_render_broken")
	if !found {
		t.Fatalf("want runtime_render_broken, got %v", codes(finds))
	}
	if _, found := findingForCode(finds, "runtime_evidence_incomplete"); !found {
		t.Fatalf("missing screenshot/DOM/layout evidence must be explicit, got %v", codes(finds))
	}
	if broken.Severity != manifestvalidation.SeverityError {
		t.Fatalf("blank screenshot must be an error, got %s", broken.Severity)
	}
	ev := broken.Evidence
	if len(ev) != 1 || ev[0].GetKind() != "ui_health_runtime_capture.v1" ||
		ev[0].GetLocator() != "bas-execution:78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1" {
		t.Fatalf("render failure has no typed capture evidence: %+v", ev)
	}
	var proof runtimeCaptureEvidence
	if err := json.Unmarshal(ev[0].GetPayload(), &proof); err != nil {
		t.Fatal(err)
	}
	if proof.Profile != "desktop" || proof.RequestedWidth != defaultViewportWidth || proof.RequestedHeight != defaultViewportHeight ||
		proof.ObservedWidth != 80 || proof.ObservedHeight != 60 || proof.ScreenshotSHA256 != fmt.Sprintf("%x", sha256.Sum256(pixels)) {
		t.Fatalf("wrong runtime capture identity: %+v", proof)
	}
	if strings.Contains(ev[0].String(), "private-token") {
		t.Fatalf("capture identity exposed private URL data: %+v", ev[0])
	}

}

func TestCheckSurfacesVisualHealthDOMFindings(t *testing.T) {
	browser := &fakeBrowser{res: &runResult{
		loaded:            true,
		handshakeSignaled: true,
		domHTML:           "<main><script>boot()</script><style>.x{}</style><div> </div></main>",
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	got := codes(finds)
	if _, found := findingForCode(finds, "runtime_render_broken"); !found {
		t.Fatalf("want runtime summary, got %v", got)
	}
	visual, found := findingForCode(finds, "visual_dom_blank")
	if !found {
		t.Fatalf("want runtime summary plus visual_dom_blank detail, got %v", got)
	}
	if visual.Suggestion == "" {
		t.Fatal("visual detail finding must carry analyzer remediation")
	}
}

func TestCheckSurfacesVisualHealthLayoutFindings(t *testing.T) {
	browser := &fakeBrowser{res: &runResult{
		loaded:            true,
		handshakeSignaled: true,
		viewportWidth:     360,
		viewportHeight:    640,
		layoutJSON:        `{"document":{"scrollWidth":460,"scrollHeight":640},"elements":[]}`,
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	got := codes(finds)
	if _, found := findingForCode(finds, "runtime_render_broken"); found {
		t.Fatalf("layout defect must not be summarized as a blank render, got %v", got)
	}
	if _, found := findingForCode(finds, "visual_viewport_overflow"); !found {
		t.Fatalf("want runtime summary plus visual_viewport_overflow detail, got %v", got)
	}
}

func TestReadTimelineExtractsVisualArtifacts(t *testing.T) {
	node := nodeArtifacts
	tl := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{
		{
			NodeId: &node,
			Context: &basbase.EventContext{ExtractedData: map[string]*commonpb.JsonValue{
				"visual_artifacts": objectValue(map[string]*commonpb.JsonValue{
					"domHtml": stringValue("<main>Ready</main>"),
					"viewport": objectValue(map[string]*commonpb.JsonValue{
						"width":  intValue(390),
						"height": intValue(844),
					}),
					"layout": objectValue(map[string]*commonpb.JsonValue{
						"document": objectValue(map[string]*commonpb.JsonValue{
							"scrollWidth":  intValue(460),
							"scrollHeight": intValue(844),
						}),
					}),
					"network": listValue([]*commonpb.JsonValue{
						objectValue(map[string]*commonpb.JsonValue{
							"url":          stringValue("https://example.test/logo.png"),
							"method":       stringValue("GET"),
							"resourceType": stringValue("image"),
							"status":       intValue(404),
						}),
					}),
				}),
			}},
		},
	}}
	res := readTimeline(tl)
	if res.domHTML != "<main>Ready</main>" {
		t.Fatalf("domHTML = %q", res.domHTML)
	}
	if res.viewportWidth != 390 || res.viewportHeight != 844 {
		t.Fatalf("viewport = %dx%d, want 390x844", res.viewportWidth, res.viewportHeight)
	}
	if res.layoutJSON == "" {
		t.Fatal("layoutJSON was not extracted")
	}
	if len(res.network) != 1 || res.network[0].Status == nil || *res.network[0].Status != 404 {
		t.Fatalf("network = %+v, want one 404 image entry", res.network)
	}
}

func TestReadTimelinePreservesSessionLossBeforeHandshakeTimeout(t *testing.T) {
	failedNode, handshake := "navigate", nodeHandshake
	timeline := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{
		{NodeId: &failedNode, Context: &basbase.EventContext{Error: stringPtr("session not found: browser was closed")}},
		{NodeId: &handshake, Context: &basbase.EventContext{Error: stringPtr("handshake timed out")}},
	}}
	result := readTimeline(timeline)
	if result.loaded {
		t.Fatal("session loss must be classified as a runtime load failure")
	}
	if result.loadError != "session not found: browser was closed" {
		t.Fatalf("loadError = %q, want first causal session loss", result.loadError)
	}
}

func stringPtr(value string) *string { return &value }

func TestNetworkEntriesIgnoreResourceTimingWithoutFailureStatus(t *testing.T) {
	entries := networkEntriesFromAny([]any{map[string]any{
		"url":    "https://example.test/app.js",
		"status": float64(0),
	}})
	if len(entries) != 0 {
		t.Fatalf("status-less ResourceTiming entries must not become network failures: %+v", entries)
	}
}

func TestReadTimelineExtractsVisualArtifactsFromEvaluateResult(t *testing.T) {
	node := nodeArtifacts
	tl := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{
		{
			NodeId: &node,
			Context: &basbase.EventContext{ExtractedData: map[string]*commonpb.JsonValue{
				"result": visualArtifactsValue(),
			}},
		},
	}}
	res := readTimeline(tl)
	if res.domHTML != "<main>Ready</main>" || res.layoutJSON == "" || res.viewportWidth != 390 || res.viewportHeight != 844 {
		t.Fatalf("evaluate result artifacts were not extracted: %+v", res)
	}
}

func TestReadTimelineExtractsVisualArtifactsFromAggregatePreview(t *testing.T) {
	node := nodeArtifacts
	tl := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{
		{
			NodeId: &node,
			Aggregates: &bastimeline.TimelineEntryAggregates{ExtractedDataPreview: objectValue(map[string]*commonpb.JsonValue{
				"result": visualArtifactsValue(),
			})},
		},
	}}
	res := readTimeline(tl)
	if res.domHTML != "<main>Ready</main>" || res.layoutJSON == "" || res.viewportWidth != 390 || res.viewportHeight != 844 {
		t.Fatalf("aggregate preview artifacts were not extracted: %+v", res)
	}
}

func TestReadTimelinePairsPostTabFocusWithInitialVisualArtifacts(t *testing.T) {
	visualNode, focusNode := nodeArtifacts, nodeFocusCapture
	tl := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{
		{
			NodeId: &visualNode,
			Context: &basbase.EventContext{ExtractedData: map[string]*commonpb.JsonValue{
				"visual_artifacts": objectValue(map[string]*commonpb.JsonValue{
					"layout": objectValue(map[string]*commonpb.JsonValue{
						"viewport": objectValue(map[string]*commonpb.JsonValue{"width": intValue(390), "height": intValue(844)}),
						"elements": listValue([]*commonpb.JsonValue{objectValue(map[string]*commonpb.JsonValue{
							"nodeKey":      stringValue("html > body > a:nth-of-type(1)"),
							"nodeIdentity": stringValue("doc-1:1"),
							"tag":          stringValue("a"),
							"rect": objectValue(map[string]*commonpb.JsonValue{
								"x": intValue(8), "y": intValue(-56), "width": intValue(117), "height": intValue(32),
							}),
						})}),
					}),
				}),
			}},
		},
		{
			NodeId: &focusNode,
			Context: &basbase.EventContext{ExtractedData: map[string]*commonpb.JsonValue{
				"keyboard_focus_artifacts": objectValue(map[string]*commonpb.JsonValue{
					"keyboardFocus": objectValue(map[string]*commonpb.JsonValue{
						"focused":      {Kind: &commonpb.JsonValue_BoolValue{BoolValue: true}},
						"focusVisible": {Kind: &commonpb.JsonValue_BoolValue{BoolValue: true}},
						"visible":      {Kind: &commonpb.JsonValue_BoolValue{BoolValue: true}},
						"nodeKey":      stringValue("html > body > a:nth-of-type(1)"),
						"nodeIdentity": stringValue("doc-1:1"),
						"rect":         objectValue(map[string]*commonpb.JsonValue{"x": intValue(8), "y": intValue(0), "width": intValue(117), "height": intValue(32)}),
					}),
				}),
			}},
		},
	}}
	result := readTimeline(tl)
	var layout map[string]any
	if err := json.Unmarshal([]byte(result.layoutJSON), &layout); err != nil {
		t.Fatalf("layoutJSON is invalid: %v", err)
	}
	focus, ok := layout["keyboardFocus"].(map[string]any)
	if !ok || focus["nodeKey"] != "html > body > a:nth-of-type(1)" {
		t.Fatalf("post-Tab evidence was not paired into the retained layout: %#v", layout)
	}
}

func TestReadTimelineKeepsOffscreenFindingWhenKeyboardCaptureHasNoTarget(t *testing.T) {
	visualNode, focusNode := nodeArtifacts, nodeFocusCapture
	tl := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{
		{
			NodeId: &visualNode,
			Context: &basbase.EventContext{ExtractedData: map[string]*commonpb.JsonValue{
				"visual_artifacts": objectValue(map[string]*commonpb.JsonValue{
					"layout": objectValue(map[string]*commonpb.JsonValue{
						"viewport": objectValue(map[string]*commonpb.JsonValue{"width": intValue(390), "height": intValue(844)}),
						"elements": listValue([]*commonpb.JsonValue{objectValue(map[string]*commonpb.JsonValue{
							"nodeKey":      stringValue("[data-testid=\"layout-shell-skip\"]"),
							"nodeIdentity": stringValue("doc-1:skip"),
							"selector":     stringValue("a[data-testid=\"layout-shell-skip\"]"),
							"tag":          stringValue("a"),
							"rect":         objectValue(map[string]*commonpb.JsonValue{"x": intValue(8), "y": intValue(-64), "width": intValue(117), "height": intValue(32)}),
						})}),
					}),
				}),
			}},
		},
		{
			NodeId: &focusNode,
			Context: &basbase.EventContext{ExtractedData: map[string]*commonpb.JsonValue{
				"keyboard_focus_artifacts": objectValue(map[string]*commonpb.JsonValue{
					"keyboardFocus": objectValue(map[string]*commonpb.JsonValue{"focused": {Kind: &commonpb.JsonValue_BoolValue{BoolValue: false}}}),
				}),
			}},
		},
	}}
	result := readTimeline(tl)
	finds := applyVisualHealth(&evidence.Evidence{Loaded: true}, result.visualStep("http://scenario/", "mobile"))
	for _, finding := range finds {
		if finding.Code == "visual_offscreen_interactive" {
			return
		}
	}
	t.Fatalf("body/html focus capture must not clear the exact skip-link finding: %+v", finds)
}

func TestRuntimeArtifactConfigBoundsTimelineCollection(t *testing.T) {
	cfg := runtimeArtifactConfig()
	if !cfg.GetCollectConsoleLogs() || !cfg.GetCollectNetworkEvents() || !cfg.GetCollectExtractedData() {
		t.Fatalf("runtime diagnostics needed by findings must remain enabled: %+v", cfg)
	}
	if cfg.GetCollectTelemetry() {
		t.Fatal("runtime group must not request Device Control telemetry")
	}
	if cfg.GetMaxConsoleEntryBytes() != maxRuntimeConsoleEntryBytes {
		t.Fatalf("console entry byte cap = %d, want %d", cfg.GetMaxConsoleEntryBytes(), maxRuntimeConsoleEntryBytes)
	}
	if cfg.GetMaxNetworkPreviewBytes() != maxRuntimeNetworkPreviewBytes {
		t.Fatalf("network preview byte cap = %d, want %d", cfg.GetMaxNetworkPreviewBytes(), maxRuntimeNetworkPreviewBytes)
	}
}

func TestBoundConsoleEntriesKeepsDiagnosticEntries(t *testing.T) {
	var entries []evidence.ConsoleEntry
	for i := 0; i < maxRuntimeConsoleEntries+25; i++ {
		entries = append(entries, evidence.ConsoleEntry{Level: "info", Message: fmt.Sprintf("info-%d", i)})
	}
	entries[3] = evidence.ConsoleEntry{Level: "error", Message: "early failure"}
	got := boundConsoleEntries(entries)
	if len(got) != maxRuntimeConsoleEntries {
		t.Fatalf("bounded console length = %d, want %d", len(got), maxRuntimeConsoleEntries)
	}
	for _, entry := range got {
		if entry.Message == "early failure" {
			return
		}
	}
	t.Fatal("bounded console entries dropped the diagnostic error")
}

func TestBoundNetworkEntriesKeepsMostRecentEntries(t *testing.T) {
	var entries []evidence.NetworkEntry
	for i := 0; i < maxRuntimeNetworkEntries+10; i++ {
		entries = append(entries, evidence.NetworkEntry{URL: fmt.Sprintf("/asset-%d.png", i)})
	}
	got := boundNetworkEntries(entries)
	if len(got) != maxRuntimeNetworkEntries {
		t.Fatalf("bounded network length = %d, want %d", len(got), maxRuntimeNetworkEntries)
	}
	if got[0].URL != "/asset-10.png" {
		t.Fatalf("network cap should keep the most recent entries, first = %q", got[0].URL)
	}
}

func TestCheckHandshakeFails(t *testing.T) {
	browser := &fakeBrowser{res: &runResult{loaded: true, handshakeSignaled: false, handshakeError: "timeout"}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	handshake, found := findingForCode(finds, "runtime_handshake_failed")
	if !found {
		t.Fatalf("want runtime_handshake_failed, got %v", codes(finds))
	}
	if handshake.Severity != manifestvalidation.SeverityError {
		t.Fatalf("handshake failure must be an error, got %s", handshake.Severity)
	}
	if handshake.Suggestion == "" {
		t.Fatal("handshake failure must carry remediation")
	}
}

func TestCheckIdentifiesFailedBrowserExecutionWithoutPrivateDetail(t *testing.T) {
	const execution = "78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1"
	browser := &fakeBrowser{res: &runResult{loaded: true, executionID: execution, executionError: "navigation required: private-token", handshakeSignaled: false}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	finding, found := findingForCode(finds, "runtime_bas_execution_failed")
	if !found || strings.Contains(finding.Message, "private-token") {
		t.Fatalf("Device Control failure should omit private executor output, got %#v", finds)
	}
	if len(finding.Evidence) != 1 || finding.Evidence[0].GetLocator() != "bas-execution:"+execution {
		t.Fatalf("Device Control failure lacks its execution locator: %+v", finding.Evidence)
	}
}

func TestCheckConsoleErrorsSurfaceAsWarningAlongsidePass(t *testing.T) {
	browser := &fakeBrowser{run: func(_ context.Context, definition map[string]any) (*runResult, error) {
		width, height := viewportFromDef(definition)
		res := completeRuntimeResult(t, width, height)
		res.console = []evidence.ConsoleEntry{{Level: "error", Message: "boom"}}
		return res, nil
	}}
	r := newRunner("http://localhost:5173", nil, browser)
	finds := r.Check(context.Background(), Input{Scenario: "demo"})
	got := codes(finds)
	if _, found := findingForCode(finds, "runtime_evidence_incomplete"); found {
		t.Fatalf("complete evidence must not be marked incomplete, got %v", got)
	}
	if len(got) != 4 || got[0] != "runtime_render_ok" || got[1] != "runtime_console_errors" || got[2] != "runtime_render_ok" || got[3] != "runtime_console_errors" {
		t.Fatalf("want [runtime_render_ok runtime_console_errors], got %v", got)
	}
}

func TestCodeForFailurePrecedence(t *testing.T) {
	intp := func(n int) *int { return &n }
	cases := []struct {
		name string
		ev   evidence.Evidence
		want string
	}{
		{"not loaded", evidence.Evidence{Loaded: false}, "runtime_load_failed"},
		{"handshake", evidence.Evidence{Loaded: true, Handshake: evidence.Handshake{Signaled: false}}, "runtime_handshake_failed"},
		{"network", evidence.Evidence{Loaded: true, Handshake: evidence.Handshake{Signaled: true}, Network: []evidence.NetworkEntry{{URL: "x", Status: intp(500)}}}, "runtime_network_failure"},
		{"render", evidence.Evidence{Loaded: true, Handshake: evidence.Handshake{Signaled: true}, RenderBroken: true}, "runtime_render_broken"},
		{"page error", evidence.Evidence{Loaded: true, Handshake: evidence.Handshake{Signaled: true}, PageErrors: []evidence.PageError{{Message: "boom"}}}, "runtime_page_error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := codeForFailure(c.ev); got != c.want {
				t.Fatalf("codeForFailure = %q, want %q", got, c.want)
			}
		})
	}
}

func solidPNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
	return buf.Bytes()
}

func patternedPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x/8+y/8)%2 == 0 {
				img.Set(x, y, color.RGBA{R: 12, G: 34, B: 56, A: 255})
			} else {
				img.Set(x, y, color.RGBA{R: 234, G: 179, B: 8, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode patterned PNG: %v", err)
	}
	return buf.Bytes()
}

func hasViewportDef(defs []map[string]any, width, height int) bool {
	for _, def := range defs {
		settings, ok := def["settings"].(map[string]any)
		if !ok {
			continue
		}
		if settings["viewport_width"] == width && settings["viewport_height"] == height {
			return true
		}
	}
	return false
}

func hasNavigationURL(defs []map[string]any, want string) bool {
	for _, def := range defs {
		nodes, _ := def["nodes"].([]any)
		for _, raw := range nodes {
			node, _ := raw.(map[string]any)
			action, _ := node["action"].(map[string]any)
			navigate, _ := action["navigate"].(map[string]any)
			if navigate["url"] == want {
				return true
			}
		}
	}
	return false
}

func completeRuntimeResult(t *testing.T, width, height int) *runResult {
	t.Helper()
	return &runResult{
		loaded:            true,
		handshakeSignaled: true,
		screenshotPNG:     patternedPNG(t, 80, 60),
		screenshotRef:     "captured",
		domHTML:           "<main>Ready</main>",
		layoutJSON:        `{"document":{"scrollWidth":80,"scrollHeight":60},"elements":[]}`,
		viewportWidth:     int32(width),
		viewportHeight:    int32(height),
	}
}

func viewportFromDef(def map[string]any) (int, int) {
	settings, _ := def["settings"].(map[string]any)
	width, _ := settings["viewport_width"].(int)
	height, _ := settings["viewport_height"].(int)
	return width, height
}

func stringValue(v string) *commonpb.JsonValue {
	return &commonpb.JsonValue{Kind: &commonpb.JsonValue_StringValue{StringValue: v}}
}

func intValue(v int64) *commonpb.JsonValue {
	return &commonpb.JsonValue{Kind: &commonpb.JsonValue_IntValue{IntValue: v}}
}

func objectValue(fields map[string]*commonpb.JsonValue) *commonpb.JsonValue {
	return &commonpb.JsonValue{Kind: &commonpb.JsonValue_ObjectValue{ObjectValue: &commonpb.JsonObject{Fields: fields}}}
}

func listValue(values []*commonpb.JsonValue) *commonpb.JsonValue {
	return &commonpb.JsonValue{Kind: &commonpb.JsonValue_ListValue{ListValue: &commonpb.JsonList{Values: values}}}
}

func visualArtifactsValue() *commonpb.JsonValue {
	return objectValue(map[string]*commonpb.JsonValue{
		"domHtml": stringValue("<main>Ready</main>"),
		"viewport": objectValue(map[string]*commonpb.JsonValue{
			"width":  intValue(390),
			"height": intValue(844),
		}),
		"layout": objectValue(map[string]*commonpb.JsonValue{
			"document": objectValue(map[string]*commonpb.JsonValue{
				"scrollWidth":  intValue(390),
				"scrollHeight": intValue(844),
			}),
		}),
	})
}
