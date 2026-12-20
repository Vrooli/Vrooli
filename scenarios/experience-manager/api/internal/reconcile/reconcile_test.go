package reconcile

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"experience-manager/internal/spec"
	"experience-manager/internal/testutil"

	testdb "github.com/vrooli/api-core/databasetest"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/servicetoken"
)

func testBASCaptureTokens() *servicetoken.Tokens {
	return servicetoken.New(servicetoken.Config{
		Credential: func(context.Context) (string, error) { return "fixture-credential", nil },
		Expect:     servicetoken.ExpectIdentity(basCapturePrincipal, basCaptureAudience, basCaptureScope),
	}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{
			AccessToken: "bas-capture-test-token", ExpiresAt: time.Now().Add(time.Hour),
			Subject: basCapturePrincipal, Audience: basCaptureAudience, Scopes: []string{basCaptureScope},
		}, nil
	}))
}

func TestBASCaptureFailsClosedWithoutExactServiceIdentity(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	resolve := func(context.Context) (string, error) { return server.URL, nil }
	wrongTokens := servicetoken.New(servicetoken.Config{
		Credential: func(context.Context) (string, error) { return "fixture-credential", nil },
		Expect:     servicetoken.ExpectIdentity(basCapturePrincipal, basCaptureAudience, basCaptureScope),
	}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "wrong-token", ExpiresAt: time.Now().Add(time.Hour),
			Subject: basCapturePrincipal, Audience: basCaptureAudience, Scopes: []string{"device-control:admin"}}, nil
	}))
	for _, capturer := range []BASCapturer{{Resolve: resolve}, {Resolve: resolve, Tokens: wrongTokens}} {
		if _, err := capturer.CaptureAccessibility(context.Background(), CaptureTarget{Scenario: "demo", Route: "/"}); !errors.Is(err, ErrCaptureUnavailable) {
			t.Fatalf("CaptureAccessibility error = %v, want fail-closed capture-unavailable", err)
		}
	}
	if requests != 0 {
		t.Fatalf("BAS received %d requests with absent or mismatched service identity", requests)
	}
}

func TestCaptureResponseSizeLimit(t *testing.T) {
	body, err := readCaptureResponse(strings.NewReader("12345"), 5)
	if err != nil || string(body) != "12345" {
		t.Fatalf("at limit: body=%q err=%v", body, err)
	}
	_, err = readCaptureResponse(strings.NewReader("123456"), 5)
	if !errors.Is(err, ErrCaptureUnavailable) || !strings.Contains(captureFailureReason(err), "size limit") {
		t.Fatalf("over limit: %v", err)
	}
}

func TestBASCaptureRequiresAcknowledgementOfRequestedDelay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"accessibilityJson": `{"contract":"bas-accessibility-snapshot/v1","root":{"role":"WebArea"}}`})
	}))
	defer server.Close()
	capturer := BASCapturer{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client(), Tokens: testBASCaptureTokens()}
	_, err := capturer.CaptureAccessibility(context.Background(), CaptureTarget{Scenario: "demo", Route: "/", SettleMs: 500})
	if !errors.Is(err, ErrCaptureUnavailable) || !strings.Contains(err.Error(), "did not acknowledge") {
		t.Fatalf("old BAS must not claim the delay was applied: %v", err)
	}
}

func TestBASCapturerLiveCaptureContract(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv("EXPERIENCE_BAS_INTEGRATION_URL"))
	if baseURL == "" {
		t.Skip("set EXPERIENCE_BAS_INTEGRATION_URL to exercise the live BAS CaptureService contract")
	}
	capturer := BASCapturer{Resolve: func(context.Context) (string, error) { return baseURL, nil }, Tokens: NewBASCaptureTokens()}
	snapshot, err := capturer.CaptureAccessibility(context.Background(), CaptureTarget{
		Scenario:       "landing-page-business-suite",
		Route:          "/admin/login",
		PageID:         "admin-login",
		StateID:        "default",
		ViewportID:     "desktop",
		ViewportWidth:  1280,
		ViewportHeight: 720,
	})
	if err != nil {
		t.Fatalf("live BAS CaptureAccessibility: %v", err)
	}
	if snapshot.Contract != snapshotContract || len(snapshot.Flatten()) == 0 {
		t.Fatalf("live BAS snapshot = contract %q, nodes %d; want %q and nodes", snapshot.Contract, len(snapshot.Flatten()), snapshotContract)
	}
}

func TestFloorWaiverRemainsVisibleAndBlocksCleanReadiness(t *testing.T) {
	findings := floorWaiverFindings("experience/components/dialog.json", []spec.FloorOptOut{{
		Floor:  "content-not-clipped",
		Reason: "The legacy overlay is being replaced in the next release.",
	}})
	if len(findings) != 1 {
		t.Fatalf("expected one waiver finding, got %+v", findings)
	}
	if findings[0].Code != spec.CodeClaimUnproven || findings[0].Severity != spec.SeverityWarning {
		t.Fatalf("waiver must remain a required warning, got %+v", findings[0])
	}
	if !strings.Contains(findings[0].Message, "legacy overlay") {
		t.Fatalf("waiver reason was not preserved: %+v", findings[0])
	}
}

func TestParseCaptureMillisecondsAcceptsConnectAndLegacyJSON(t *testing.T) {
	for _, tc := range []struct {
		raw  json.RawMessage
		want int64
	}{
		{raw: json.RawMessage(`210`), want: 210},
		{raw: json.RawMessage(`"210"`), want: 210},
		{raw: json.RawMessage(`null`), want: 0},
		{raw: json.RawMessage(`"invalid"`), want: 0},
	} {
		if got := parseCaptureMilliseconds(tc.raw); got != tc.want {
			t.Errorf("parseCaptureMilliseconds(%s) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

type fakeCapturer struct {
	snapshot         Snapshot
	snapshotsByState map[string]Snapshot
	err              error
	targets          *[]CaptureTarget
	mu               *sync.Mutex
}

type passingGeometryEvaluator struct{}

func (passingGeometryEvaluator) EvaluateGeometry(context.Context, string, CaptureTarget, Snapshot) ([]spec.Finding, error) {
	return []spec.Finding{}, nil
}

func (f fakeCapturer) CaptureAccessibility(_ context.Context, target CaptureTarget) (Snapshot, error) {
	if f.targets != nil {
		if f.mu != nil {
			f.mu.Lock()
			defer f.mu.Unlock()
		}
		*f.targets = append(*f.targets, target)
	}
	snapshot := f.snapshot
	if byState, ok := f.snapshotsByState[target.StateID]; ok {
		snapshot = byState
	}
	if snapshot.Contract == snapshotContract && snapshot.Root.Bounds == nil && target.ViewportWidth > 0 && target.ViewportHeight > 0 {
		snapshot.Root.Bounds = &Bounds{Width: float64(target.ViewportWidth), Height: float64(target.ViewportHeight)}
	}
	return snapshot, f.err
}

type concurrentCapturer struct {
	snapshot Snapshot
	mu       sync.Mutex
	inFlight int
	max      int
}

func (c *concurrentCapturer) CaptureAccessibility(_ context.Context, target CaptureTarget) (Snapshot, error) {
	c.mu.Lock()
	c.inFlight++
	if c.inFlight > c.max {
		c.max = c.inFlight
	}
	c.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	c.mu.Lock()
	c.inFlight--
	c.mu.Unlock()
	snapshot := c.snapshot
	snapshot.Root.Bounds = &Bounds{Width: float64(target.ViewportWidth), Height: float64(target.ViewportHeight)}
	return snapshot, nil
}

func TestDraftCalibrationEmitsExpectedMatrixFailuresOnly(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report, err := spec.ParseScenario(filepath.Join(testutil.RepoRoot(t), "scenarios", "business-health"))
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if got := len(findings); got != 8 {
		t.Fatalf("findings = %d, want 8: %+v", got, findings)
	}
	want := map[string]int{
		spec.CodeClaimFailed:   4,
		spec.CodeClaimUnproven: 4,
	}
	for _, finding := range findings {
		want[finding.Code]--
		if finding.Severity == spec.SeverityError {
			t.Fatalf("draft calibration must be advisory, got error: %+v", finding)
		}
	}
	for code, remaining := range want {
		if remaining != 0 {
			t.Fatalf("code %s remaining count = %d", code, remaining)
		}
	}
}

func TestActivePageReconcilesAgainstAccessibilitySnapshot(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Elements = append(page.Elements, spec.Element{ID: "summary", Role: "status"})
	page.Claims = append(page.Claims,
		spec.Claim{ID: "summary-first", Type: "reading-order", Tier: "machine", Elements: []string{"summary", "primary"}, States: []string{"default"}},
	)
	page.Bindings.Elements["summary"] = spec.Binding{TestID: "summary"}
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("expected active page to reconcile green, got %+v", findings)
	}
}

func TestActivePagePersistsPerClaimEvidence(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)
	now := time.Date(2026, 7, 5, 16, 30, 0, 0, time.UTC)

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer:          fakeCapturer{snapshot: passingSnapshot()},
		Repository:        repo,
		Now:               func() time.Time { return now },
		CaptureProfiles:   testProfiles(),
	}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected active page to reconcile green, got %+v", findings)
	}
	rows, err := repo.ListEvidence(context.Background(), EvidenceFilter{Scenario: "demo", PageID: "home", ClaimID: "primary-present"})
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("evidence rows = %d, want 1: %+v", len(rows), rows)
	}
	if rows[0].Verdict != "passed" || rows[0].CaptureRef != "scenario=demo,path=/" || rows[0].AXNodeJSON == "{}" {
		t.Fatalf("unexpected evidence row: %+v", rows[0])
	}
	if rows[0].ViewportID != "desktop" || rows[0].ViewportWidth != 1280 || rows[0].ViewportHeight != 720 {
		t.Fatalf("unexpected evidence viewport: %+v", rows[0])
	}
}

func TestFailedCaptureRecordsUnverifiableCollectionCoverage(t *testing.T) {
	ctx := context.Background()
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Kind = "experience-page"
	report.Spec.Pages["home"] = page
	Check{Capturer: fakeCapturer{err: errors.New("browser unavailable")}, Repository: repo, CaptureProfiles: testProfiles()}.Run(ctx, report)
	rows, err := repo.ListEvidence(ctx, EvidenceFilter{Scenario: "demo", PageID: "home", ClaimID: "rcl-collection-coverage"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Verdict != "unverifiable" {
		t.Fatalf("collection coverage = %+v", rows)
	}
}

func TestActivePagePersistsViewportMatrixEvidence(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)
	now := time.Date(2026, 7, 5, 16, 30, 0, 0, time.UTC)

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer:          fakeCapturer{snapshot: passingSnapshot()},
		Repository:        repo,
		Now:               func() time.Time { return now },
	}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("expected active page to reconcile green, got %+v", findings)
	}
	rows, err := repo.ListEvidence(context.Background(), EvidenceFilter{Scenario: "demo", PageID: "home", ClaimID: "primary-present"})
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("evidence rows = %d, want 3: %+v", len(rows), rows)
	}
	got := map[string]bool{}
	for _, row := range rows {
		got[row.ViewportID] = true
		if row.Verdict != "passed" || row.ViewportWidth == 0 || row.ViewportHeight == 0 {
			t.Fatalf("unexpected matrix row: %+v", row)
		}
	}
	if !got["desktop"] || !got["mobile"] || !got["mobile-landscape"] {
		t.Fatalf("viewport rows = %+v, want desktop, portrait mobile, and landscape mobile", got)
	}
}

func TestActivePagePersistsPerTargetCaptureTimings(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)
	snapshot := passingSnapshot()
	snapshot.Timing = CaptureTiming{TotalMilliseconds: 210, NavigationMilliseconds: 60, ReadinessWaitMilliseconds: 150, Strategy: "declared-surface", Outcome: "ready"}
	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, Repository: repo}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("expected green reconciliation, got %+v", findings)
	}
	timings, err := repo.(CaptureTimingRepository).ListCaptureTimings(context.Background(), CaptureTimingFilter{Scenario: "demo", PageID: "home"})
	if err != nil {
		t.Fatalf("ListCaptureTimings: %v", err)
	}
	if len(timings) != 3 || timings[0].TotalMilliseconds != 210 || timings[0].Strategy != "declared-surface" || timings[0].Outcome != "ready" {
		t.Fatalf("unexpected capture timing history: %+v", timings)
	}
}

func TestActivePageBoundsCaptureConcurrencyToConfiguredWorkers(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	capturer := &concurrentCapturer{snapshot: passingSnapshot()}
	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: capturer, CaptureConcurrency: 2}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("expected green reconciliation, got %+v", findings)
	}
	capturer.mu.Lock()
	max := capturer.max
	capturer.mu.Unlock()
	if max != 2 {
		t.Fatalf("maximum simultaneous captures = %d, want 2", max)
	}
}

func TestActiveComponentBuildsHarnessTargetsAndPersistsEvidence(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeComponentReport("action", spec.Binding{Selector: "button"})
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)
	var targets []CaptureTarget
	now := time.Date(2026, 7, 10, 14, 15, 0, 0, time.UTC)

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer: fakeCapturer{
			snapshot: componentButtonSnapshot(24, 80, 140, 48),
			targets:  &targets,
		},
		Repository:      repo,
		Now:             func() time.Time { return now },
		CaptureProfiles: testProfiles(),
	}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected active component to reconcile green, got %+v", findings)
	}
	if len(targets) != 1 {
		t.Fatalf("targets = %+v, want one component target", targets)
	}
	target := targets[0]
	if target.DocumentKind != "component" || target.Scenario != "react-component-library" || target.PageID != "button" || target.ComponentID != "button" {
		t.Fatalf("target identity = %+v, want RCL component button", target)
	}
	if target.StateID != "primary" || target.ExampleName != "primary" {
		t.Fatalf("target state/example = %+v, want primary example", target)
	}
	if !strings.HasPrefix(target.Route, "/preview/react-component-library:Button/harness.html?") ||
		!strings.Contains(target.Route, "story=primary") ||
		!strings.Contains(target.Route, "version=1.2.0") {
		t.Fatalf("target route = %q, want Button harness with version/example", target.Route)
	}
	rows, err := repo.ListEvidence(context.Background(), EvidenceFilter{Scenario: "react-component-library", PageID: "button", ClaimID: "action-present"})
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("evidence rows = %d, want 1: %+v", len(rows), rows)
	}
	if rows[0].Verdict != "passed" || rows[0].Route != target.Route || rows[0].CaptureRef != "scenario=react-component-library,path="+target.Route {
		t.Fatalf("unexpected component evidence row: %+v", rows[0])
	}
}

func TestComponentHarnessRouteUsesLibraryNamespaceFromExternalStoryRef(t *testing.T) {
	component := spec.ComponentDocument{Component: spec.ComponentIdentity{
		ID:       "dirty-state-guard",
		Title:    "DirtyStateGuard",
		StoryRef: "../../../react-component-library/library/components/DirtyStateGuard/versions/1.0.0/story.json",
	}}

	route := componentHarnessRoute("money-ledger", component, "1.0.0", "prompt-open")
	if !strings.HasPrefix(route, "/preview/react-component-library:DirtyStateGuard/harness.html?") {
		t.Fatalf("route = %q, want external component-library namespace", route)
	}
}

func TestActiveComponentFailuresAreBlocking(t *testing.T) {
	report := activeComponentReport("action", spec.Binding{Selector: "button"})
	component := report.Spec.Components["button"]
	component.Claims = []spec.Claim{{
		ID:        "action-visible",
		Type:      "visible-without-scroll",
		Statement: "The component action remains in the harness viewport.",
		Tier:      "machine",
		Elements:  []string{"action"},
		States:    []string{"primary"},
	}}
	report.Spec.Components["button"] = component

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer:          fakeCapturer{snapshot: componentButtonSnapshot(24, 900, 140, 48)},
		CaptureProfiles:   testProfiles(),
	}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimFailed {
		t.Fatalf("expected one failed component claim, got %+v", findings)
	}
	if findings[0].Severity != spec.SeverityError {
		t.Fatalf("component finding severity = %s, want blocking error", findings[0].Severity)
	}
}

func TestViewportScopedClaimCapturesMatchingProfileOnly(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Claims[0].Viewports = []string{"mobile"}
	page.FloorOptOuts = allFloorOptOuts()
	report.Spec.Pages["home"] = page
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)
	var targets []CaptureTarget

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer:          fakeCapturer{snapshot: passingSnapshot(), targets: &targets},
		Repository:        repo,
		Now:               func() time.Time { return time.Date(2026, 7, 5, 16, 30, 0, 0, time.UTC) },
	}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected viewport-scoped claim to reconcile green, got %+v", findings)
	}
	if len(targets) != 2 || targets[0].ViewportID != "mobile" || targets[1].ViewportID != "mobile-landscape" {
		t.Fatalf("capture targets = %+v, want portrait and landscape mobile targets", targets)
	}
	rows, err := repo.ListEvidence(context.Background(), EvidenceFilter{Scenario: "demo", PageID: "home", ClaimID: "primary-present"})
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("evidence rows = %+v, want portrait and landscape mobile rows", rows)
	}
}

func TestViewportScopedClaimUsesProfileAlias(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Claims[0].Viewports = []string{"wide"}
	page.FloorOptOuts = allFloorOptOuts()
	report.Spec.Pages["home"] = page
	var targets []CaptureTarget

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer:          fakeCapturer{snapshot: passingSnapshot(), targets: &targets},
	}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected aliased viewport-scoped claim to reconcile green, got %+v", findings)
	}
	if len(targets) != 1 || targets[0].ViewportID != "desktop" {
		t.Fatalf("capture targets = %+v, want one desktop target for wide alias", targets)
	}
}

func TestViewportScopedClaimOutsideMatrixIsUnverifiable(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Claims[0].Viewports = []string{"tablet"}
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}}.Run(context.Background(), report)
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimUnverifiable {
		t.Fatalf("expected one unverifiable viewport finding, got %+v", findings)
	}
	if !strings.Contains(findings[0].Message, "tablet") {
		t.Fatalf("message = %q, want missing viewport", findings[0].Message)
	}
}

func TestActivePageFailsUnresolvedBinding(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Elements = append(page.Elements, spec.Element{ID: "missing", Role: "button"})
	page.Claims = append(page.Claims, spec.Claim{
		ID:       "missing-present",
		Type:     "element-present",
		Tier:     "machine",
		Elements: []string{"missing"},
		States:   []string{"default"},
	})
	page.Bindings.Elements["missing"] = spec.Binding{TestID: "not-rendered"}
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if !hasCode(findings, spec.CodeBindingUnresolved) || !hasCode(findings, spec.CodeClaimFailed) {
		t.Fatalf("expected binding and claim failures, got %+v", findings)
	}
}

func TestVisibleWithoutScrollChecksBoundGeometry(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Claims = []spec.Claim{{
		ID:        "primary-above-fold",
		Type:      "visible-without-scroll",
		Statement: "The primary action is visible without scrolling.",
		Tier:      "machine",
		Elements:  []string{"primary"},
		States:    []string{"default"},
		Viewports: []string{"desktop"},
	}}
	page.FloorOptOuts = allFloorOptOuts()
	report.Spec.Pages["home"] = page
	snapshot := passingSnapshot()
	snapshot.Root.Children[1].Bounds = &Bounds{X: 24, Y: 760, Width: 120, Height: 48}

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if !hasCode(findings, spec.CodeClaimFailed) {
		t.Fatalf("expected visible-without-scroll failure, got %+v", findings)
	}

	snapshot.Root.Children[1].Bounds = &Bounds{X: 24, Y: 80, Width: 120, Height: 48}
	findings = Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected visible-without-scroll pass, got %+v", findings)
	}
}

func TestContentNotClippedChecksElementScrollMetrics(t *testing.T) {
	page := spec.PageDocument{
		Page:     spec.PageIdentity{ID: "dialog"},
		Elements: []spec.Element{{ID: "body", Role: "region"}},
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{"body": {TestID: "dialog-body"}}},
	}
	claim := spec.Claim{ID: "body-not-clipped", Type: "content-not-clipped", Tier: "machine", Elements: []string{"body"}}
	node := &AXNode{Role: "region", DOM: DOMNode{TestID: "dialog-body"}, ComputedStyle: map[string]string{
		"clientWidth": "320", "scrollWidth": "620", "clientHeight": "180", "scrollHeight": "360", "overflow": "hidden",
	}}
	result := claimEvaluator("content-not-clipped")(page, claim, CaptureTarget{}, []*AXNode{node})
	if result.Pass || !strings.Contains(result.Failure, "dialog-body") || !strings.Contains(result.Failure, "clipping") {
		t.Fatalf("result = %+v, want named clipping failure", result)
	}

	node.ComputedStyle["overflow"] = "auto"
	result = claimEvaluator("content-not-clipped")(page, claim, CaptureTarget{}, []*AXNode{node})
	if !result.Pass {
		t.Fatalf("result = %+v, want reachable overflow to pass", result)
	}
}

func TestStructuredComponentClaimsEvaluateGeometryAndAppearance(t *testing.T) {
	page := spec.PageDocument{
		Page: spec.PageIdentity{ID: "control", Routes: []string{"/"}},
		Elements: []spec.Element{
			{ID: "icon", Role: "x-icon"},
			{ID: "label", Role: "x-label"},
			{ID: "control", Role: "button"},
			{ID: "peer", Role: "button"},
		},
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{
			"icon": {TestID: "icon"}, "label": {TestID: "label"}, "control": {TestID: "control"}, "peer": {TestID: "peer"},
		}},
	}
	target := CaptureTarget{StateID: "hover", ViewportID: "desktop", ViewportWidth: 1280, ViewportHeight: 720}

	spacing := spec.Claim{ID: "spacing", Type: "spacing", Tier: "machine", Elements: []string{"icon", "label"}, Params: map[string]any{"minSeparation": 4, "axis": "inline"}}
	nodes := []*AXNode{
		{Role: "x-icon", DOM: DOMNode{TestID: "icon"}, Bounds: &Bounds{X: 10, Y: 10, Width: 16, Height: 16}},
		{Role: "x-label", DOM: DOMNode{TestID: "label"}, Bounds: &Bounds{X: 30, Y: 10, Width: 50, Height: 16}},
	}
	if result := claimEvaluator("spacing")(page, spacing, target, nodes); !result.Pass {
		t.Fatalf("spacing should pass: %+v", result)
	}
	nodes[1].Bounds.X = 25
	if result := claimEvaluator("spacing")(page, spacing, target, nodes); result.Pass || !strings.Contains(result.Failure, "below") {
		t.Fatalf("spacing should fail with a named gap: %+v", result)
	} else {
		if result.Measurement == nil || result.Measurement.Observed == nil || result.Measurement.Required == nil || len(result.Measurement.Subjects) != 2 {
			t.Fatalf("spacing measurement = %+v, want numeric values and two subjects", result.Measurement)
		}
		if result.Measurement.Subjects[0].ElementID != "icon" || result.Measurement.Subjects[1].ElementID != "label" || result.Measurement.Subjects[1].Bounds == nil {
			t.Fatalf("spacing subjects = %+v, want both declared elements and bounds", result.Measurement.Subjects)
		}
	}

	contrast := spec.Claim{ID: "contrast", Type: "state-contrast", Tier: "machine", Elements: []string{"control"}, Params: map[string]any{"state": "hover", "background": "#020617", "minContrastRatio": 3}}
	contrastNode := &AXNode{Role: "button", DOM: DOMNode{TestID: "control"}, Appearance: &Appearance{States: map[string]AppearanceState{"hover": {Foreground: "#111827", Background: "#020617"}}}}
	if result := claimEvaluator("state-contrast")(page, contrast, target, []*AXNode{contrastNode}); result.Pass || !strings.Contains(result.Failure, "contrast") {
		t.Fatalf("low hover contrast should fail: %+v", result)
	} else if result.Measurement == nil || result.Measurement.Observed == nil || result.Measurement.Required == nil || len(result.Measurement.Subjects) != 1 {
		t.Fatalf("contrast measurement = %+v, want numeric value and subject", result.Measurement)
	}
	contrastNode.Appearance.States["hover"] = AppearanceState{Foreground: "#ffffff", Background: "#020617"}
	if result := claimEvaluator("state-contrast")(page, contrast, target, []*AXNode{contrastNode}); !result.Pass {
		t.Fatalf("readable hover contrast should pass: %+v", result)
	}

	parity := spec.Claim{ID: "parity", Type: "size-parity", Tier: "machine", Elements: []string{"control", "peer"}, Params: map[string]any{"tolerance": 1}}
	parityNodes := []*AXNode{
		{Role: "button", DOM: DOMNode{TestID: "control"}, Bounds: &Bounds{Width: 40, Height: 40}},
		{Role: "button", DOM: DOMNode{TestID: "peer"}, Bounds: &Bounds{Width: 40, Height: 44}},
	}
	if result := claimEvaluator("size-parity")(page, parity, target, parityNodes); result.Pass {
		t.Fatalf("size parity should fail outside tolerance: %+v", result)
	} else if result.Measurement == nil || result.Measurement.Observed == nil || result.Measurement.Required == nil || len(result.Measurement.Subjects) != 2 {
		t.Fatalf("size parity measurement = %+v, want numeric values and two subjects", result.Measurement)
	}
	parityNodes[1].Bounds.Height = 41
	if result := claimEvaluator("size-parity")(page, parity, target, parityNodes); !result.Pass {
		t.Fatalf("size parity should pass within tolerance: %+v", result)
	}

	presence := spec.Claim{ID: "missing", Type: "element-present", Tier: "machine", Elements: []string{"missing"}}
	evidence, ok := evaluateClaim(page, presence, target, nil)
	if ok || evidence.MeasurementJSON == "" || !strings.Contains(evidence.MeasurementJSON, `"elementId":"missing"`) {
		t.Fatalf("presence failure measurement = %+v, want subjects-only structured evidence", evidence)
	}
}

func TestControlFloorSizeParityUsesDeclaredSizeRung(t *testing.T) {
	claim := spec.Claim{ID: "floor-control-geometry", Type: "size-parity", Tier: "machine", Elements: []string{"control"}, Params: map[string]any{"tolerance": 1}}
	node := &AXNode{
		Role:   "button",
		DOM:    DOMNode{Attributes: map[string]string{"data-rcl-control": "true", "data-control-size": "xs"}},
		Bounds: &Bounds{Width: 32, Height: 32},
	}
	if result := claimEvaluator("size-parity")(spec.PageDocument{}, claim, CaptureTarget{}, []*AXNode{node}); !result.Pass {
		t.Fatalf("declared xs control should match its 32px rung: %+v", result)
	}

	node.Bounds.Width = 30
	if result := claimEvaluator("size-parity")(spec.PageDocument{}, claim, CaptureTarget{}, []*AXNode{node}); result.Pass || !strings.Contains(result.Failure, "expected 32px") {
		t.Fatalf("undersized xs control should fail its 32px rung: %+v", result)
	}
}

func TestInlineControlAlignmentUsesRenderedRCLSlotBounds(t *testing.T) {
	claim := spec.Claim{ID: "alignment", Type: "inline-control-alignment", Tier: "machine"}
	control := &AXNode{Role: "button", DOM: DOMNode{TestID: "save", Attributes: map[string]string{"data-rcl-button-layout": ""}}, Bounds: &Bounds{X: 0, Y: 0, Width: 120, Height: 40}, Children: []AXNode{
		{Role: "img", DOM: DOMNode{TestID: "save-icon", Attributes: map[string]string{"data-control-slot": "icon"}}, Bounds: &Bounds{X: 8, Y: 12, Width: 16, Height: 16}},
		{Role: "text", DOM: DOMNode{TestID: "save-label", Attributes: map[string]string{"data-control-slot": "label"}}, Bounds: &Bounds{X: 32, Y: 10, Width: 56, Height: 20}},
	}}
	if result := claimEvaluator("inline-control-alignment")(spec.PageDocument{}, claim, CaptureTarget{}, []*AXNode{control}); !result.Pass {
		t.Fatalf("aligned rendered slots should pass: %+v", result)
	}
	banner := &AXNode{Role: "region", DOM: DOMNode{TestID: "banner", Attributes: map[string]string{"data-rcl-inline-alignment": ""}}, Bounds: &Bounds{Width: 400, Height: 48}, Children: []AXNode{
		{Role: "img", DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "icon"}}, Bounds: &Bounds{X: 12, Y: 16, Width: 16, Height: 16}},
		{Role: "text", DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "label"}}, Bounds: &Bounds{X: 36, Y: 14, Width: 90, Height: 20}},
	}}
	if result := claimEvaluator("inline-control-alignment")(spec.PageDocument{}, claim, CaptureTarget{}, []*AXNode{banner}); !result.Pass {
		t.Fatalf("aligned noninteractive Banner content should pass: %+v", result)
	}
	control.Children[0].Bounds.Y = 19
	if result := claimEvaluator("inline-control-alignment")(spec.PageDocument{}, claim, CaptureTarget{}, []*AXNode{control}); result.Pass || !strings.Contains(result.Failure, "centers differ") || result.Measurement == nil {
		t.Fatalf("misaligned rendered slots should fail with measured geometry: %+v", result)
	}
}

func TestInlineControlAlignmentSkipsUnmarkedOrIconOnlyControls(t *testing.T) {
	claim := spec.Claim{Type: "inline-control-alignment"}
	unmarked := &AXNode{Role: "button", Bounds: &Bounds{Width: 40, Height: 40}, Children: []AXNode{{DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "icon"}}, Bounds: &Bounds{Width: 16, Height: 16}}, {DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "label"}}, Bounds: &Bounds{Width: 10, Height: 10}}}}
	iconOnly := &AXNode{Role: "button", DOM: DOMNode{Attributes: map[string]string{"data-rcl-button-layout": ""}}, Bounds: &Bounds{Width: 40, Height: 40}, Children: []AXNode{{DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "icon"}}, Bounds: &Bounds{Width: 16, Height: 16}}}}
	if result := claimEvaluator("inline-control-alignment")(spec.PageDocument{}, claim, CaptureTarget{}, []*AXNode{unmarked, iconOnly}); !result.Pass {
		t.Fatalf("unmarked and icon-only controls should not be judged: %+v", result)
	}
}

func TestInlineControlAlignmentMarksLegacyButtonCaptureUnverifiable(t *testing.T) {
	claim := spec.Claim{Type: "inline-control-alignment"}
	target := CaptureTarget{Scenario: "react-component-library", PageID: "button"}
	if result := claimEvaluator("inline-control-alignment")(spec.PageDocument{}, claim, target, []*AXNode{{Role: "button", Name: "Save"}}); result.Unverifiable == "" {
		t.Fatalf("legacy Button capture without layout markers should be unverifiable: %+v", result)
	}
}

func TestComponentFloorAddsInlineControlAlignment(t *testing.T) {
	component := componentWithBaselineClaims(spec.ComponentDocument{Archetype: "primitive"})
	if !componentHasClaimType(component, "inline-control-alignment") {
		t.Fatal("component implicit floor omitted inline-control-alignment")
	}
	optedOut := componentWithBaselineClaims(spec.ComponentDocument{Archetype: "primitive", FloorOptOuts: []spec.FloorOptOut{{Floor: "inline-control-alignment"}}})
	if componentHasClaimType(optedOut, "inline-control-alignment") {
		t.Fatal("explicit floor opt-out was ignored")
	}
}

func TestDifferentialClaimRequiresExpectedChange(t *testing.T) {
	page := spec.PageDocument{
		Page:     spec.PageIdentity{ID: "card", Routes: []string{"/"}},
		Elements: []spec.Element{{ID: "surface", Role: "region"}},
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{"surface": {TestID: "surface"}}},
	}
	claim := spec.Claim{
		ID:       "elevation-changes",
		Type:     "differential",
		Tier:     "machine",
		Subject:  "surface",
		Metric:   "elevation",
		Require:  "contexts-differ",
		Contexts: []spec.DifferentialContext{{ID: "base", Story: "base", Expect: "base"}, {ID: "raised", Story: "raised", Expect: "raised"}},
	}
	snapshots := map[string]Snapshot{
		"base":   {Contract: snapshotContract, Root: AXNode{Children: []AXNode{{Role: "region", DOM: DOMNode{TestID: "surface", Attributes: map[string]string{"data-rcl-elevation": "base"}}}}}},
		"raised": {Contract: snapshotContract, Root: AXNode{Children: []AXNode{{Role: "region", DOM: DOMNode{TestID: "surface", Attributes: map[string]string{"data-rcl-elevation": "raised"}}}}}},
	}
	evidence, ok := evaluateClaim(page, claim, CaptureTarget{}, snapshots["raised"].Flatten(), snapshots)
	if !ok || evidence.Verdict != "passed" {
		t.Fatalf("differential evidence = %+v, want pass", evidence)
	}
	if !strings.Contains(evidence.MeasurementJSON, `"contextId":"base"`) || !strings.Contains(evidence.MeasurementJSON, `"value":"raised"`) {
		t.Fatalf("differential measurement = %s, want both context subjects", evidence.MeasurementJSON)
	}

	snapshots["raised"] = snapshots["base"]
	evidence, ok = evaluateClaim(page, claim, CaptureTarget{}, snapshots["base"].Flatten(), snapshots)
	if ok || evidence.Verdict != "failed" || !strings.Contains(evidence.Message, "expected") {
		t.Fatalf("hard-coded differential evidence = %+v, want expected-value failure", evidence)
	}

	equalClaim := claim
	equalClaim.Contexts = []spec.DifferentialContext{{ID: "base", Story: "base", Expect: "base"}, {ID: "raised", Story: "raised", Expect: "base"}}
	evidence, ok = evaluateClaim(page, equalClaim, CaptureTarget{}, snapshots["base"].Flatten(), snapshots)
	if ok || evidence.Verdict != "failed" || !strings.Contains(evidence.Message, "equal") {
		t.Fatalf("equal differential evidence = %+v, want contexts-differ failure", evidence)
	}
}

func TestFindBoundNodeResolvesAXStaticTextForLabelSlot(t *testing.T) {
	label := &AXNode{Role: "StaticText", Name: "Save", Bounds: &Bounds{X: 52, Y: 28, Width: 31, Height: 19}}
	button := &AXNode{Role: "button", DOM: DOMNode{TestID: "button-action"}, Children: []AXNode{*label}}
	nodes := []*AXNode{button, label}

	got := findBoundNode(nodes, spec.Binding{TestID: "button-label"}, "x-label")
	if got != label && (got == nil || got.Name != "Save") {
		t.Fatalf("label binding did not resolve to the AX text descendant: %+v", got)
	}
}

func TestPreviewWorkspaceScrollNodesDoNotBecomePageOverflowFindings(t *testing.T) {
	if !isPreviewWorkspaceScrollNode(&AXNode{DOM: DOMNode{TestID: "components-editor-story-picker-item"}}) {
		t.Fatal("story picker controls should be treated as intentional preview scrolling")
	}
	if isPreviewWorkspaceScrollNode(&AXNode{DOM: DOMNode{TestID: "unrelated-control"}}) {
		t.Fatal("unrelated controls must remain subject to page overflow floors")
	}
}

func TestOverlayMotionClaimsUseCapturedComputedStyles(t *testing.T) {
	page := spec.PageDocument{
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{"surface": {TestID: "overlay"}}},
		Elements: []spec.Element{{ID: "surface", Role: "dialog"}},
	}
	node := &AXNode{Role: "dialog", DOM: DOMNode{TestID: "overlay"}, ComputedStyle: map[string]string{
		"transition-property": "opacity, transform",
		"transition-duration": "0s, 1ms",
		"animation-duration":  "0s",
	}}
	for _, claimType := range []string{"transition-class-conformance", "no-layout-animation", "motion-duration"} {
		claim := spec.Claim{ID: claimType, Type: claimType, Tier: "machine", Elements: []string{"surface"}}
		result := claimEvaluator(claimType)(page, claim, CaptureTarget{MotionPreference: "reduce"}, []*AXNode{node})
		if !result.Pass {
			t.Fatalf("%s should pass for transform/opacity and reduced duration: %+v", claimType, result)
		}
	}
	node.ComputedStyle["transition-property"] = "opacity, width"
	for _, claimType := range []string{"transition-class-conformance", "no-layout-animation"} {
		result := claimEvaluator(claimType)(page, spec.Claim{Type: claimType, Elements: []string{"surface"}}, CaptureTarget{}, []*AXNode{node})
		if result.Pass || !strings.Contains(result.Failure, "width") {
			t.Fatalf("%s must reject a width transition: %+v", claimType, result)
		}
	}
	node.ComputedStyle["transition-property"] = "opacity"
	node.ComputedStyle["transition-duration"] = "120ms"
	result := evaluateMotionDurationClaim(page, spec.Claim{Elements: []string{"surface"}}, CaptureTarget{MotionPreference: "reduce"}, []*AXNode{node})
	if result.Pass || result.Measurement == nil {
		t.Fatalf("reduced-motion must reject a 120ms transition: %+v", result)
	}
}

func TestResponsiveTransformationRequiresTheViewportPresentation(t *testing.T) {
	page := spec.PageDocument{
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{"surface": {TestID: "overlay"}}},
		Elements: []spec.Element{{ID: "surface", Role: "dialog"}},
	}
	claim := spec.Claim{Elements: []string{"surface"}, Params: map[string]any{
		"mobilePresentation": "bottom-sheet", "desktopPresentation": "dialog",
	}}
	node := &AXNode{Role: "dialog", DOM: DOMNode{TestID: "overlay", Attributes: map[string]string{"data-presentation": "bottom-sheet"}}}
	result := evaluateResponsiveTransformationClaim(page, claim, CaptureTarget{ViewportID: "mobile", ViewportWidth: 390}, []*AXNode{node})
	if !result.Pass {
		t.Fatalf("mobile presentation should pass: %+v", result)
	}
	node.DOM.Attributes["data-presentation"] = "dialog"
	result = evaluateResponsiveTransformationClaim(page, claim, CaptureTarget{ViewportID: "mobile", ViewportWidth: 390}, []*AXNode{node})
	if result.Pass || !strings.Contains(result.Failure, "bottom-sheet") {
		t.Fatalf("wrong mobile presentation must fail: %+v", result)
	}
}

func TestSelectorMatchesAriaLabelBinding(t *testing.T) {
	node := &AXNode{Role: "button", Name: "Dismiss voice input error"}
	if !selectorMatches(node, `[aria-label='Dismiss voice input error']`) {
		t.Fatal("aria-label selector should match the accessibility name")
	}
	if selectorMatches(node, `[aria-label='Retry voice input']`) {
		t.Fatal("aria-label selector should not match a different accessible name")
	}
}

func TestSelectorMatchesStableDOMAttributePresenceAndValue(t *testing.T) {
	node := &AXNode{DOM: DOMNode{Attributes: map[string]string{"data-rcl-pressable": "true", "data-rcl-pending": "false"}}}
	if !selectorMatches(node, "[data-rcl-pressable]") {
		t.Fatal("presence selector should match a captured stable DOM attribute")
	}
	if !selectorMatches(node, `[data-rcl-pending='false']`) {
		t.Fatal("value selector should match a captured stable DOM attribute")
	}
	if selectorMatches(node, "[data-rcl-missing]") {
		t.Fatal("presence selector should reject an absent stable DOM attribute")
	}
}

func TestComponentSourceClaimsDetectRemovedInteractionContracts(t *testing.T) {
	good := `const densityClasses = { comfortable: "gap-2" }; const variants = "bg-app-primary hover:brightness-95"; const sizeClasses = "min-h-10 min-w-10";`
	badSpacing := strings.Replace(good, "gap-2", "gap-0", 1)
	if sourceClaimPasses(spec.Claim{Type: "spacing"}, badSpacing) {
		t.Fatal("spacing source claim passed after positive gap was removed")
	}
	if !sourceClaimPasses(spec.Claim{Type: "spacing"}, good) {
		t.Fatal("spacing source claim rejected a positive gap")
	}
	semanticGap := `const style = { gap: "var(--space-2xs)" };`
	if !sourceClaimPasses(spec.Claim{Type: "spacing"}, semanticGap) {
		t.Fatal("spacing source claim rejected a positive semantic token gap")
	}
	badHover := strings.Replace(good, "hover:brightness-95", "brightness-95", 1)
	if sourceClaimPasses(spec.Claim{Type: "state-contrast"}, badHover) {
		t.Fatal("state-contrast source claim passed after hover treatment was removed")
	}
	if !sourceClaimPasses(spec.Claim{Type: "state-contrast"}, good) {
		t.Fatal("state-contrast source claim rejected a declared hover treatment")
	}
	semanticHover := `const styles = "[data-control]:hover { filter: brightness(1.06); }"; const colors = { background: "var(--color-primary)", color: "var(--color-primary-foreground)" };`
	if !sourceClaimPasses(spec.Claim{Type: "state-contrast"}, semanticHover) {
		t.Fatal("state-contrast source claim rejected semantic CSS hover treatment")
	}
	if !sourceClaimPasses(spec.Claim{Type: "size-parity"}, good) {
		t.Fatal("size-parity source claim rejected the shared size scale")
	}
	semanticSize := `const sizeStyles = {}; const css = "min-height: var(--tap-target-min); min-width: var(--tap-target-min)"; const dismiss = "touch-target";`
	if !sourceClaimPasses(spec.Claim{Type: "size-parity"}, semanticSize) {
		t.Fatal("size-parity source claim rejected semantic token size scale")
	}
}

func TestCatalogComponentSourceClaimsPassForReleasedControls(t *testing.T) {
	report, err := spec.ParseScenario(filepath.Join(testutil.RepoRoot(t), "scenarios", "react-component-library"))
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	for _, id := range []string{"button", "control-base", "voice-input-button"} {
		component := report.Spec.Components[id]
		findings := componentSourceFindings(report, "experience/components/"+id+".json", component)
		for _, finding := range findings {
			if finding.Code == spec.CodeClaimFailed {
				t.Fatalf("released component %q has a failed source claim: %+v", id, finding)
			}
		}
	}
}

func TestAffordancePresentChecksExpectedControls(t *testing.T) {
	report := activeReport("debt-table", spec.Binding{TestID: "debt-table"})
	page := report.Spec.Pages["home"]
	page.Elements = []spec.Element{{ID: "debt-table", Role: "table"}}
	page.Claims = []spec.Claim{{
		ID:        "table-affordances",
		Type:      "affordance-present",
		Statement: "The debt table can be searched, sorted, and filtered.",
		Tier:      "machine",
		Elements:  []string{"debt-table"},
		States:    []string{"default"},
		Params: map[string]any{
			"targetRole":  "table",
			"affordances": []string{"search", "sort", "filter"},
		},
	}}
	page.Bindings.Elements = map[string]spec.Binding{"debt-table": {TestID: "debt-table"}}
	page.FloorOptOuts = allFloorOptOuts()
	report.Spec.Pages["home"] = page

	snapshot := Snapshot{
		Contract:            snapshotContract,
		NavigationDiscovery: &NavigationDiscovery{},
		Root: AXNode{Role: "WebArea", Children: []AXNode{
			{Role: "table", Name: "Debt table", Bounds: &Bounds{X: 0, Y: 100, Width: 500, Height: 300}, DOM: DOMNode{TestID: "debt-table"}},
			{Role: "textbox", Name: "Search debt", Bounds: &Bounds{X: 0, Y: 40, Width: 180, Height: 40}, DOM: DOMNode{TestID: "debt-search"}},
			{Role: "button", Name: "Sort by severity", Bounds: &Bounds{X: 190, Y: 40, Width: 120, Height: 40}, DOM: DOMNode{TestID: "debt-sort"}},
			{Role: "combobox", Name: "Filter status", Bounds: &Bounds{X: 320, Y: 40, Width: 140, Height: 40}, DOM: DOMNode{TestID: "debt-filter"}},
		}},
	}
	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected affordance-present claim to pass, got %+v", findings)
	}

	localizedSnapshot := Snapshot{
		Contract:            snapshotContract,
		NavigationDiscovery: &NavigationDiscovery{},
		Root: AXNode{Role: "WebArea", Bounds: &Bounds{Width: 1280, Height: 720}, Children: []AXNode{
			{Role: "table", Name: "دين التجربة", Bounds: &Bounds{X: 0, Y: 100, Width: 500, Height: 300}, DOM: DOMNode{TestID: "debt-table"}, Children: []AXNode{
				{Role: "columnheader", Name: "فرز حسب السيناريو", DOM: DOMNode{Attributes: map[string]string{"aria-sort": "ascending"}}, Children: []AXNode{{Role: "button", Name: "فرز حسب السيناريو"}}},
			}},
			{Role: "searchbox", Name: "دين التجربة", Bounds: &Bounds{X: 0, Y: 40, Width: 180, Height: 40}},
			{Role: "group", Name: "تصفية الحالة", DOM: DOMNode{Attributes: map[string]string{"aria-label": "تصفية الحالة"}}, Children: []AXNode{
				{Role: "button", Name: "كل الحالات", DOM: DOMNode{Attributes: map[string]string{"aria-pressed": "true"}}},
				{Role: "button", Name: "نتائج", DOM: DOMNode{Attributes: map[string]string{"aria-pressed": "false"}}},
			}},
		}},
	}
	findings = Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: localizedSnapshot}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected localized semantic affordances to pass, got %+v", findings)
	}

	snapshot.Root.Children = snapshot.Root.Children[:1]
	findings = Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if !hasCode(findings, spec.CodeAffordanceMissing) {
		t.Fatalf("expected missing affordance finding, got %+v", findings)
	}
}

func TestAccessibleNameClaimReconcilesDeclaredIntent(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Elements = []spec.Element{{ID: "primary", Role: "button", Name: "Create report"}}
	page.Claims = []spec.Claim{{ID: "primary-name", Type: "accessible-name", Statement: "The primary action has the declared accessible name.", Tier: "machine", Elements: []string{"primary"}, States: []string{"default"}}}
	page.FloorOptOuts = allFloorOptOuts()
	report.Spec.Pages["home"] = page
	snapshot := passingSnapshot()
	snapshot.Root.Children[1].Name = "Create report"
	findings := (Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}).Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 0 {
		t.Fatalf("expected accessible name claim to pass, got %+v", findings)
	}
	snapshot.Root.Children[1].Name = "Unnamed action"
	findings = (Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}).Run(context.Background(), report)
	if !hasCode(findings, spec.CodeClaimFailed) {
		t.Fatalf("expected accessible name claim failure, got %+v", findings)
	}
}

func TestGenericCapabilityProbeEvaluatorsDiscriminate(t *testing.T) {
	page := spec.PageDocument{
		Page:     spec.PageIdentity{ID: "probe", Routes: []string{"/"}},
		Elements: []spec.Element{{ID: "app", Role: "region"}, {ID: "surface", Role: "dialog"}, {ID: "specimen", Role: "button"}},
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{
			"app": {TestID: "app"}, "surface": {TestID: "surface"}, "specimen": {TestID: "specimen"},
		}},
	}
	tokenClaim := spec.Claim{Type: "token-resolution", Elements: []string{"specimen"}, Params: map[string]any{"properties": []any{"--surface"}}}
	specimen := &AXNode{Role: "button", DOM: DOMNode{TestID: "specimen"}, ComputedStyle: map[string]string{"--surface": "rgb(1, 2, 3)"}}
	if result := claimEvaluator("token-resolution")(page, tokenClaim, CaptureTarget{}, []*AXNode{specimen}); !result.Pass {
		t.Fatalf("resolved token should pass: %+v", result)
	}
	specimen.ComputedStyle["--surface"] = ""
	if result := claimEvaluator("token-resolution")(page, tokenClaim, CaptureTarget{}, []*AXNode{specimen}); result.Pass || !strings.Contains(result.Failure, "did not resolve") {
		t.Fatalf("empty token should fail: %+v", result)
	}

	portalClaim := spec.Claim{Type: "portal-boundary", Elements: []string{"app", "surface"}}
	root := Snapshot{Root: AXNode{Children: []AXNode{{Role: "region", DOM: DOMNode{TestID: "app"}}, {Role: "dialog", DOM: DOMNode{TestID: "surface"}}}}}
	if result := claimEvaluator("portal-boundary")(page, portalClaim, CaptureTarget{}, root.Flatten()); !result.Pass {
		t.Fatalf("sibling portal surface should pass: %+v", result)
	}
	root = Snapshot{Root: AXNode{Children: []AXNode{{Role: "region", DOM: DOMNode{TestID: "app"}, Children: []AXNode{{Role: "dialog", DOM: DOMNode{TestID: "surface"}}}}}}}
	if result := claimEvaluator("portal-boundary")(page, portalClaim, CaptureTarget{}, root.Flatten()); result.Pass {
		t.Fatalf("nested portal surface should fail: %+v", result)
	}

	darkClaim := spec.Claim{Type: "dark-parity", Subject: "specimen", Metric: "background-color", Require: "contexts-differ", Contexts: []spec.DifferentialContext{{ID: "light"}, {ID: "dark"}}}
	snapshots := map[string]Snapshot{
		"light": {Root: AXNode{Children: []AXNode{{Role: "button", DOM: DOMNode{TestID: "specimen"}, ComputedStyle: map[string]string{"background-color": "white"}}}}},
		"dark":  {Root: AXNode{Children: []AXNode{{Role: "button", DOM: DOMNode{TestID: "specimen"}, ComputedStyle: map[string]string{"background-color": "black"}}}}},
	}
	if evidence, ok := evaluateClaim(page, darkClaim, CaptureTarget{}, snapshots["dark"].Flatten(), snapshots); !ok || evidence.Verdict != "passed" {
		t.Fatalf("distinct dark context should pass: %+v", evidence)
	}
	snapshots["dark"] = snapshots["light"]
	if evidence, ok := evaluateClaim(page, darkClaim, CaptureTarget{}, snapshots["dark"].Flatten(), snapshots); ok || evidence.Verdict != "failed" {
		t.Fatalf("identical dark context should fail: %+v", evidence)
	}

	if claimEvaluator("focus-containment") == nil {
		t.Fatal("focus-containment must be backed by the focus scope evaluator")
	}
}

func TestPageGeometryIsNotEvaluatedByExperienceContract(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	snapshot := passingSnapshot()
	snapshot.Root.Bounds = &Bounds{Width: 430, Height: 700}
	snapshot.Root.Children = append(snapshot.Root.Children, AXNode{
		Role:   "navigation",
		Name:   "Primary navigation",
		Bounds: &Bounds{X: 0, Y: 812, Width: 390, Height: 64},
		DOM:    DOMNode{Tag: "nav"},
		Children: []AXNode{{
			Role:   "button",
			Name:   "日本\n語",
			Bounds: &Bounds{X: 24, Y: 820, Width: 40, Height: 64},
			DOM:    DOMNode{TestID: "layout-bottom-nav-link-language"},
		}},
	})

	evaluator := &fixedGeometryEvaluator{findings: []spec.Finding{
		{Code: "visual_viewport_overflow", Severity: spec.SeverityError},
		{Code: "visual_surface_does_not_fill_viewport", Severity: spec.SeverityError},
		{Code: "visual_chrome_outside_viewport", Severity: spec.SeverityError},
		{Code: "visual_unsafe_edge_tap_zone", Severity: spec.SeverityError},
		{Code: "visual_multiline_chrome_label", Severity: spec.SeverityWarning},
		{Code: "visual_touch_target_too_small", Severity: spec.SeverityError},
	}}
	findings := Check{
		GeometryEvaluator: evaluator,
		Capturer:          fakeCapturer{snapshot: snapshot},
		CaptureProfiles:   []CaptureProfile{{ID: "mobile", Width: 390, Height: 844}},
	}.Run(context.Background(), report)
	if evaluator.calls != 0 {
		t.Fatalf("page geometry evaluator calls = %d, want 0", evaluator.calls)
	}
	for _, code := range []string{
		"visual_viewport_overflow",
		"visual_surface_does_not_fill_viewport",
		"visual_chrome_outside_viewport",
		"visual_unsafe_edge_tap_zone",
		"visual_multiline_chrome_label",
		"visual_touch_target_too_small",
	} {
		if hasCode(findings, code) {
			t.Fatalf("EXM duplicated canonical experience geometry %s: %+v", code, findings)
		}
	}
}

func TestArchetypeFloorSetIsAppliedToComponentsOnly(t *testing.T) {
	component := componentWithBaselineClaims(spec.ComponentDocument{Archetype: "primitive"})
	if !componentHasClaimType(component, "tap-target-size") {
		t.Fatalf("primitive component did not receive its floor set: %+v", component.Claims)
	}
	if componentHasClaimType(component, "viewport-fill") {
		t.Fatalf("primitive component received a page-only floor: %+v", component.Claims)
	}
}

func TestPageSafeAreaGeometryIsDelegatedToExperience(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	snapshot := passingSnapshot()
	snapshot.Root.Children = append(snapshot.Root.Children, AXNode{
		Role:   "navigation",
		Name:   "Mobile navigation",
		Bounds: &Bounds{X: 0, Y: 780, Width: 390, Height: 64},
		DOM:    DOMNode{Tag: "nav", TestID: "mobile-nav"},
		Children: []AXNode{{
			Role:   "button",
			Name:   "Changes",
			Bounds: &Bounds{X: 0, Y: 800, Width: 78, Height: 44},
			DOM:    DOMNode{TestID: "mobile-nav-changes"},
		}},
	})

	evaluator := &fixedGeometryEvaluator{findings: []spec.Finding{{Code: "visual_unsafe_edge_tap_zone", Severity: spec.SeverityError, Message: "mobile chrome enters unsafe area"}}}
	findings := Check{
		GeometryEvaluator: evaluator,
		Capturer:          fakeCapturer{snapshot: snapshot},
		CaptureProfiles:   []CaptureProfile{{ID: "mobile", Width: 390, Height: 844}},
	}.Run(context.Background(), report)
	if evaluator.calls != 0 || hasCode(findings, "visual_unsafe_edge_tap_zone") {
		t.Fatalf("EXM evaluated page safe-area geometry (calls=%d, findings=%+v)", evaluator.calls, findings)
	}
}

func TestPageGeometryOptOutRemainsAuthoredWithoutEXMEvaluation(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.FloorOptOuts = []spec.FloorOptOut{{
		Floor:  "viewport-fill",
		Reason: "This fixture intentionally models a short viewport surface.",
	}}
	report.Spec.Pages["home"] = page
	snapshot := passingSnapshot()
	snapshot.Root.Bounds = &Bounds{Width: 430, Height: 600}

	evaluator := &fixedGeometryEvaluator{findings: []spec.Finding{
		{Code: "visual_surface_does_not_fill_viewport", Severity: spec.SeverityError},
		{Code: "visual_viewport_overflow", Severity: spec.SeverityError},
	}}
	findings := Check{
		GeometryEvaluator: evaluator,
		Capturer:          fakeCapturer{snapshot: snapshot},
		CaptureProfiles:   []CaptureProfile{{ID: "mobile", Width: 390, Height: 844}},
	}.Run(context.Background(), report)
	if evaluator.calls != 0 || hasCode(findings, "visual_surface_does_not_fill_viewport") || hasCode(findings, "visual_viewport_overflow") {
		t.Fatalf("EXM evaluated page geometry instead of delegating opt-out to experience: calls=%d findings=%+v", evaluator.calls, findings)
	}
	if !hasCode(findings, spec.CodeClaimUnproven) {
		t.Fatalf("authored waiver evidence was lost: %+v", findings)
	}
}

func TestNonDefaultStateClaimReportsSingleCaptureLimitation(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Claims = []spec.Claim{{
		ID:       "stale-distinct",
		Type:     "state-distinct",
		Tier:     "machine",
		Elements: []string{"primary"},
		States:   []string{"default", "stale"},
	}}
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want 1: %+v", len(findings), findings)
	}
	if findings[0].Code != spec.CodeClaimUnverifiable || findings[0].Severity != spec.SeverityWarning {
		t.Fatalf("finding = %+v, want claim_unverifiable warning", findings[0])
	}
	if !strings.Contains(findings[0].Message, "was not captured for distinct-state comparison") {
		t.Fatalf("message = %q", findings[0].Message)
	}
}

func TestNonDefaultStateSetupCapturesStateRoute(t *testing.T) { // [REQ:EXPERIEN-P0-003]
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Kind = "experience-page"
	page.States = []spec.State{
		{ID: "default"},
		{ID: "empty", Setup: spec.Setup{
			Route:    "/scenario/demo",
			Query:    map[string]string{"state": "empty"},
			Hash:     "details",
			SettleMs: 1200,
		}},
	}
	page.Claims = []spec.Claim{{
		ID:       "empty-guides",
		Type:     "state-covered",
		Tier:     "machine",
		Elements: []string{"primary"},
		States:   []string{"empty"},
	}}
	report.Spec.Pages["home"] = page
	var targets []CaptureTarget
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)

	findings := Check{
		GeometryEvaluator: passingGeometryEvaluator{},
		Capturer:          fakeCapturer{snapshot: passingSnapshot(), targets: &targets},
		Repository:        repo,
		Now: func() time.Time {
			return time.Date(2026, 7, 5, 16, 30, 0, 0, time.UTC)
		},
		CaptureProfiles: testProfiles(),
	}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("expected captured state to reconcile green, got %+v", findings)
	}
	var target CaptureTarget
	for _, candidate := range targets {
		if candidate.StateID == "empty" {
			target = candidate
			break
		}
	}
	if target.StateID != "empty" || target.Route != "/scenario/demo?state=empty#details" || target.SettleMs != 1200 {
		t.Fatalf("target = %+v, want empty state setup route", target)
	}
	rows, err := repo.ListEvidence(context.Background(), EvidenceFilter{Scenario: "demo", PageID: "home", ClaimID: "empty-guides"})
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if len(rows) != 1 || rows[0].StateID != "empty" || rows[0].Verdict != "passed" {
		t.Fatalf("evidence rows = %+v, want passed empty-state evidence", rows)
	}
}

func TestDelayAloneCannotProveDistinctState(t *testing.T) {
	page := spec.PageDocument{States: []spec.State{{ID: "late", Setup: spec.Setup{SettleMs: 1200}}}, Claims: []spec.Claim{{ID: "late-visible", Tier: "machine", States: []string{"default", "late"}}}}
	if got := capturableStateIDs(page); len(got) != 1 || got[0] != "default" {
		t.Fatalf("an unapplied delay must not make a state capturable: %v", got)
	}
	findings := unverifiableStateSetupFindings("page", page)
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimUnverifiable {
		t.Fatalf("missing state setup limitation: %+v", findings)
	}
}

func TestStateDistinctComparesCapturedStateFingerprints(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.States = []spec.State{
		{ID: "default"},
		{ID: "stale", Setup: spec.Setup{Query: map[string]string{"state": "stale"}}},
	}
	page.Claims = []spec.Claim{{
		ID:       "stale-distinct",
		Type:     "state-distinct",
		Tier:     "machine",
		Elements: []string{"primary"},
		States:   []string{"default", "stale"},
	}}
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if !hasCode(findings, spec.CodeClaimFailed) {
		t.Fatalf("expected identical state fingerprints to fail distinct claim, got %+v", findings)
	}

	stale := passingSnapshot()
	stale.Root.Children[1].Name = "Stale primary action"
	findings = Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{
		snapshot:         passingSnapshot(),
		snapshotsByState: map[string]Snapshot{"stale": stale},
	}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("expected distinct state fingerprints to pass, got %+v", findings)
	}
}

func TestNonDefaultStateWithoutSetupReportsLimitation(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Claims = []spec.Claim{{
		ID:       "empty-covered",
		Type:     "state-covered",
		Tier:     "machine",
		Elements: []string{"primary"},
		States:   []string{"empty"},
	}}
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimUnverifiable {
		t.Fatalf("expected one missing setup limitation, got %+v", findings)
	}
	if !strings.Contains(findings[0].Message, "without deterministic setup") {
		t.Fatalf("message = %q", findings[0].Message)
	}
}

func TestActivePageWithNoJoinedBindingsBlocks(t *testing.T) {
	report := activeReport("missing", spec.Binding{TestID: "not-rendered"})
	db := testdb.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	repo := NewSQLiteRepository(db)
	snapshot := passingSnapshot()
	snapshot.ScreenshotRef = "data:image/png;base64,private-capture"
	findings := Check{Repository: repo, GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: snapshot}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 1 || findings[0].Code != spec.CodeBindingsUnjoined || findings[0].Severity != spec.SeverityError {
		t.Fatalf("expected zero-binding blocking finding, got %+v", findings)
	}
	if !strings.Contains(findings[0].Message, `state "default"`) || !strings.Contains(findings[0].Message, "zero of 1 declared bindings") {
		t.Fatalf("zero-binding message = %q", findings[0].Message)
	}
	rows, err := repo.ListEvidence(context.Background(), EvidenceFilter{Scenario: "demo", PageID: "home", ClaimID: "missing-present"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("stored fixture evidence: %d rows, %v", len(rows), err)
	}
	if !strings.Contains(findings[0].Message, rows[0].ID) ||
		!strings.Contains(findings[0].Message, rows[0].ViewportID) ||
		strings.Contains(findings[0].Message, snapshot.ScreenshotRef) {
		t.Fatalf("expected target identity without private screenshot data: %s", findings[0].Message)
	}
	exact, err := repo.ListEvidence(context.Background(), EvidenceFilter{ID: rows[0].ID, Scenario: "demo", PageID: "home"})
	if err != nil || len(exact) != 1 || exact[0].ID != rows[0].ID {
		t.Fatalf("exact row lookup: %+v, %v", exact, err)
	}
	unrelated, err := repo.ListEvidence(context.Background(), EvidenceFilter{ID: rows[0].ID, Scenario: "other", PageID: "home"})
	if err != nil || len(unrelated) != 0 {
		t.Fatalf("exact ID must remain scoped: %d rows, %v", len(unrelated), err)
	}

}

func TestElementAbsentClaimDoesNotRequireAJoinedBinding(t *testing.T) {
	report := activeReport("missing", spec.Binding{TestID: "not-rendered"})
	page := report.Spec.Pages["home"]
	page.Claims[0].Type = "element-absent"
	report.Spec.Pages["home"] = page

	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if len(findings) != 0 {
		t.Fatalf("absence-only claim should pass when the bound element is absent, got %+v", findings)
	}
}

func TestActiveComponentWithNoJoinedBindingsBlocks(t *testing.T) {
	report := activeComponentReport("action", spec.Binding{TestID: "not-rendered"})
	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{snapshot: passingSnapshot()}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	findings = withoutFloorWarnings(findings)
	if len(findings) != 1 || findings[0].Code != spec.CodeBindingsUnjoined || findings[0].Severity != spec.SeverityError {
		t.Fatalf("expected component zero-binding blocking finding, got %+v", findings)
	}
	if !strings.Contains(findings[0].Message, `component "button"`) || !strings.Contains(findings[0].Message, "zero of 2 declared bindings") {
		t.Fatalf("component zero-binding message = %q", findings[0].Message)
	}
}

func TestCaptureUnavailableIsSkippedInfo(t *testing.T) {
	report := activeReport("primary", spec.Binding{TestID: "primary-action"})
	findings := Check{GeometryEvaluator: passingGeometryEvaluator{}, Capturer: fakeCapturer{err: ErrCaptureUnavailable}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if len(findings) != 1 || findings[0].Code != spec.CodeCaptureUnavailable || findings[0].Severity != spec.SeverityInfo {
		t.Fatalf("expected capture unavailable info finding, got %+v", findings)
	}
}

func TestBASCapturerPreservesScenarioTargetForDeclaredReadiness(t *testing.T) {
	const screenshotBytes = "remote-owner-screenshot"
	artifactGETs := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/browser_automation_studio.v1.capture.CaptureService/Capture", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer bas-capture-test-token" {
			t.Fatalf("Capture Authorization = %q, want BAS service bearer", got)
		}
		var req struct {
			URL                  string `json:"url"`
			InlineAccessibility  bool   `json:"inlineAccessibility"`
			InlineComputedStyle  bool   `json:"inlineComputedStyle"`
			InteractionState     string `json:"interactionState"`
			Direction            string `json:"direction"`
			PostReadinessDelayMs int    `json:"postReadinessDelayMs"`
			BrowserProfile       struct {
				Fingerprint struct {
					Locale      string `json:"locale"`
					ColorScheme string `json:"colorScheme"`
				} `json:"fingerprint"`
				MotionPreference string `json:"motionPreference"`
				InteractionState string `json:"interactionState"`
			} `json:"browserProfile"`
			Dimensions struct {
				Width  int `json:"width"`
				Height int `json:"height"`
			} `json:"dimensions"`
			InteractionFlowJSON string `json:"interaction_flow_json"`
			WaitFor             struct {
				TimeoutMs int `json:"timeout_ms"`
			} `json:"wait_for"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("Decode request: %v", err)
		}
		if got := req.URL; got != "scenario=web-console,path=/" {
			t.Fatalf("captured url = %q, want scenario target", got)
		}
		if !req.InlineAccessibility {
			t.Fatal("inlineAccessibility = false, want true")
		}
		if !req.InlineComputedStyle {
			t.Fatal("inlineComputedStyle = false, want true")
		}
		if req.InteractionState != "hover" || req.Direction != "rtl" || req.BrowserProfile.InteractionState != "hover" || req.BrowserProfile.MotionPreference != "reduce" || req.BrowserProfile.Fingerprint.Locale != "ar" || req.BrowserProfile.Fingerprint.ColorScheme != "dark" {
			t.Fatalf("capture axes were not transmitted: %+v", req)
		}
		if req.Dimensions.Width != 390 || req.Dimensions.Height != 844 {
			t.Fatalf("dimensions = %dx%d, want 390x844", req.Dimensions.Width, req.Dimensions.Height)
		}
		if req.PostReadinessDelayMs != 1200 {
			t.Fatalf("post-readiness delay = %d, want 1200", req.PostReadinessDelayMs)
		}
		if got := req.WaitFor.TimeoutMs; got != 0 {
			t.Fatalf("waitFor.timeoutMs = %d, want no explicit wait", got)
		}
		if req.InteractionFlowJSON != "" {
			t.Fatalf("interactionFlowJson = %q, want semantic readiness", req.InteractionFlowJSON)
		}
		captured := passingSnapshot()
		captured.CollectionLayouts = &[]CollectionLayoutObservation{{TrailingForms: 1}}
		snapshot, err := json.Marshal(captured)
		if err != nil {
			t.Fatalf("Marshal snapshot: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			// Connect's JSON codec emits lowerCamelCase response fields. Keep this
			// regression contract aligned with Device Control's live
			// CaptureService rather than only exercising the legacy snake_case form.
			"accessibilityJson": string(snapshot),
			"readiness": map[string]any{
				"durationMs":              210,
				"navigationDurationMs":    60,
				"readinessWaitDurationMs": 150,
				"selectedStrategy":        "declared-surface",
				"outcome":                 "ready",
				"postReadinessDelayMs":    1200,
			},
			"artifacts": []map[string]any{{
				"type":       "CAPTURE_TYPE_SCREENSHOT",
				"path":       "/a/path/that/does/not/exist/on-this-host/capture.png",
				"reference":  "bas-capture://capture-execution-1/screenshot",
				"size_bytes": len(screenshotBytes),
				"metadata": map[string]string{
					"filename":     "capture.png",
					"view_url":     "/api/v1/browser/artifacts/artifacts/capture-execution-1/capture-screenshot.png",
					"content_type": "image/png",
				},
			}},
		})
	})
	mux.HandleFunc("/api/v1/browser/artifacts/artifacts/capture-execution-1/capture-screenshot.png", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Fatalf("artifact fetch unexpectedly carried Authorization: %q", got)
		}
		artifactGETs++
		w.Header().Set("Content-Type", "image/png")
		_, _ = io.WriteString(w, screenshotBytes)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	capturer := BASCapturer{
		Resolve: func(context.Context) (string, error) {
			return server.URL, nil
		},
		HTTPClient: server.Client(),
		Tokens:     testBASCaptureTokens(),
	}
	snapshot, err := capturer.CaptureAccessibility(context.Background(), CaptureTarget{
		Scenario:         "web-console",
		Route:            "/",
		PageID:           "workspace",
		ViewportID:       "mobile",
		ViewportWidth:    390,
		ViewportHeight:   844,
		SettleMs:         1200,
		ColorScheme:      "dark",
		Locale:           "ar",
		Direction:        "rtl",
		MotionPreference: "reduce",
		InteractionState: "hover",
	})
	if err != nil {
		t.Fatalf("CaptureAccessibility: %v", err)
	}
	if want := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(screenshotBytes)); snapshot.ScreenshotRef != want {
		t.Fatalf("ScreenshotRef = %q, want artifact-owner bytes encoded as %q", snapshot.ScreenshotRef, want)
	}
	if artifactGETs != 1 {
		t.Fatalf("BAS artifact owner GETs = %d, want one", artifactGETs)
	}
	if snapshot.Timing.TotalMilliseconds != 210 || snapshot.Timing.ReadinessWaitMilliseconds != 150 || snapshot.Timing.Strategy != "declared-surface" {
		t.Fatalf("Timing = %+v, want BAS readiness diagnostics", snapshot.Timing)
	}
	if snapshot.CollectionLayouts == nil || len(*snapshot.CollectionLayouts) != 1 || (*snapshot.CollectionLayouts)[0].TrailingForms != 1 {
		t.Fatalf("collection layout observations lost in BAS response: %+v", snapshot.CollectionLayouts)
	}
}

func TestBASCapturerRetriesRateLimit(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request["url"] == "" {
			t.Errorf("retry lost capture request: %v", err)
		}
		if attempts < 3 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		snapshot, _ := json.Marshal(passingSnapshot())
		_ = json.NewEncoder(w).Encode(map[string]any{"accessibilityJson": string(snapshot)})
	}))
	defer server.Close()
	var waits []time.Duration
	capturer := BASCapturer{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client(), Tokens: testBASCaptureTokens(),
		RetryWait: func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }}
	_, err := capturer.CaptureAccessibility(context.Background(), CaptureTarget{Scenario: "demo", Route: "/"})
	if err != nil || attempts != 3 || len(waits) != 2 || waits[0] != 2*time.Second {
		t.Fatalf("capture err=%v attempts=%d waits=%v", err, attempts, waits)
	}

	capturer.RetryWait = func(context.Context, time.Duration) error { return context.Canceled }
	attempts = 0
	_, err = capturer.CaptureAccessibility(context.Background(), CaptureTarget{Scenario: "demo", Route: "/"})
	if err == nil || attempts != 1 {
		t.Fatalf("cancelled retry err=%v attempts=%d", err, attempts)
	}
}

func TestBASCapturerStopsRetryingPersistentRateLimit(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	capturer := BASCapturer{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client(), Tokens: testBASCaptureTokens(), RetryWait: func(context.Context, time.Duration) error { return nil }}
	_, err := capturer.CaptureAccessibility(context.Background(), CaptureTarget{Scenario: "demo", Route: "/"})
	if err == nil || !strings.Contains(err.Error(), "HTTP 429") || attempts != 15 {
		t.Fatalf("capture err=%v attempts=%d", err, attempts)
	}
}

func TestBASArtifactFetchHonorsCallerCancellation(t *testing.T) {
	requestStarted := make(chan struct{})
	requestCanceled := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/browser_automation_studio.v1.capture.CaptureService/Capture", func(w http.ResponseWriter, r *http.Request) {
		snapshotJSON, err := json.Marshal(passingSnapshot())
		if err != nil {
			t.Fatalf("marshal snapshot: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"accessibilityJson": string(snapshotJSON),
			"artifacts": []map[string]any{{
				"type":       "CAPTURE_TYPE_SCREENSHOT",
				"reference":  "bas-capture://execution-1/screenshot",
				"size_bytes": 4,
				"metadata":   map[string]string{"view_url": "/api/v1/browser/artifacts/artifacts/execution-1/screenshot.png", "content_type": "image/png"},
			}},
		})
	})
	mux.HandleFunc("/api/v1/browser/artifacts/artifacts/execution-1/screenshot.png", func(w http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		<-r.Context().Done()
		close(requestCanceled)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := (BASCapturer{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client(), Tokens: testBASCaptureTokens()}).CaptureAccessibility(ctx, CaptureTarget{Scenario: "demo", Route: "/"})
		result <- err
	}()
	<-requestStarted
	cancel()
	if got := <-result; !errors.Is(got, context.Canceled) {
		t.Fatalf("CaptureAccessibility error = %v, want caller cancellation", got)
	}
	select {
	case <-requestCanceled:
	case <-time.After(time.Second):
		t.Fatal("BAS artifact owner did not observe caller cancellation")
	}
}

func testProfiles() []CaptureProfile {
	return []CaptureProfile{{ID: "desktop", Width: 1280, Height: 720}}
}

func activeReport(elementID string, binding spec.Binding) spec.Report {
	return spec.Report{
		Scenario: "demo",
		Spec: &spec.ScenarioSpec{
			Index: spec.IndexDocument{Pages: []spec.DocumentRef{{ID: "home", Status: "active"}}},
			Pages: map[string]spec.PageDocument{"home": {
				Page:     spec.PageIdentity{ID: "home", Routes: []string{"/"}},
				Elements: []spec.Element{{ID: elementID, Role: "button"}},
				Claims: []spec.Claim{{
					ID:       elementID + "-present",
					Type:     "element-present",
					Tier:     "machine",
					Elements: []string{elementID},
					States:   []string{"default"},
				}},
				Bindings: spec.Bindings{Elements: map[string]spec.Binding{elementID: binding}},
			}},
		},
	}
}

func activeComponentReport(elementID string, binding spec.Binding) spec.Report {
	return spec.Report{
		Scenario: "react-component-library",
		Spec: &spec.ScenarioSpec{
			Index: spec.IndexDocument{Components: []spec.DocumentRef{{ID: "button", Status: "active"}}},
			Components: map[string]spec.ComponentDocument{"button": {
				Component: spec.ComponentIdentity{
					ID:          "button",
					Title:       "Button",
					Purpose:     "Provide a reusable action primitive.",
					ExamplesRef: "../../library/components/Button/versions/1.2.0/examples.json",
				},
				States: []spec.ComponentState{{ID: "primary", Example: "primary"}},
				Elements: []spec.Element{{
					ID:   elementID,
					Role: "button",
				}},
				Claims: []spec.Claim{{
					ID:       elementID + "-present",
					Type:     "element-present",
					Tier:     "machine",
					Elements: []string{elementID},
					States:   []string{"primary"},
				}},
				Bindings: spec.Bindings{Elements: map[string]spec.Binding{elementID: binding}},
				FloorOptOuts: []spec.FloorOptOut{{
					Floor:  "no-document-horizontal-overflow",
					Reason: "This fixture isolates authored component claim behavior.",
				}, {
					Floor:  "tap-target-size",
					Reason: "This fixture isolates authored component claim behavior.",
				}},
			}},
		},
	}
}

func passingSnapshot() Snapshot {
	return Snapshot{
		Contract:            snapshotContract,
		CollectionLayouts:   &[]CollectionLayoutObservation{},
		NavigationDiscovery: &NavigationDiscovery{},
		Root: AXNode{Role: "WebArea", Children: []AXNode{
			{Role: "status", Bounds: &Bounds{X: 0, Y: 24, Width: 320, Height: 24}, DOM: DOMNode{TestID: "summary"}},
			{Role: "button", States: []string{"focusable"}, Bounds: &Bounds{X: 24, Y: 80, Width: 120, Height: 48}, DOM: DOMNode{TestID: "primary-action"}},
		}},
	}
}

func componentButtonSnapshot(x, y, width, height float64) Snapshot {
	return Snapshot{
		Contract: snapshotContract,
		Root: AXNode{Role: "WebArea", Bounds: &Bounds{Width: 1280, Height: 720}, Children: []AXNode{{
			Role:   "button",
			Name:   "Save changes",
			States: []string{"focusable"},
			Bounds: &Bounds{X: x, Y: y, Width: width, Height: height},
			DOM:    DOMNode{Tag: "button", Attributes: map[string]string{"data-rcl-button-layout": ""}},
			Children: []AXNode{
				{Role: "img", Bounds: &Bounds{X: x + 8, Y: y + (height-16)/2, Width: 16, Height: 16}, DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "icon"}}},
				{Role: "text", Name: "Save changes", Bounds: &Bounds{X: x + 32, Y: y + (height-20)/2, Width: 88, Height: 20}, DOM: DOMNode{Attributes: map[string]string{"data-control-slot": "label"}}},
			},
			ComputedStyle: map[string]string{
				"clientWidth":  fmt.Sprintf("%g", width),
				"scrollWidth":  fmt.Sprintf("%g", width),
				"clientHeight": fmt.Sprintf("%g", height),
				"scrollHeight": fmt.Sprintf("%g", height),
				"overflow":     "visible",
			},
		}}},
	}
}

func withoutFloorWarnings(findings []spec.Finding) []spec.Finding {
	filtered := make([]spec.Finding, 0, len(findings))
	for _, finding := range findings {
		if finding.Code == spec.CodeClaimUnproven && strings.HasPrefix(finding.Message, "floor ") {
			continue
		}
		filtered = append(filtered, finding)
	}
	return filtered
}

func hasCode(findings []spec.Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func allFloorOptOuts() []spec.FloorOptOut {
	return []spec.FloorOptOut{
		{Floor: "no-document-horizontal-overflow", Reason: "This fixture isolates authored viewport-scoped claim behavior."},
		{Floor: "viewport-fill", Reason: "This fixture isolates authored viewport-scoped claim behavior."},
		{Floor: "chrome-pinned", Reason: "This fixture isolates authored viewport-scoped claim behavior."},
		{Floor: "safe-area-tap-targets", Reason: "This fixture isolates authored viewport-scoped claim behavior."},
		{Floor: "single-line-chrome", Reason: "This fixture isolates authored viewport-scoped claim behavior."},
		{Floor: "tap-target-size", Reason: "This fixture isolates authored viewport-scoped claim behavior."},
	}
}

func TestChromeColorAgreementEvaluatorComparesComputedBackgrounds(t *testing.T) {
	page := spec.PageDocument{
		Elements: []spec.Element{{ID: "status", Role: "region"}, {ID: "header", Role: "banner"}},
		Bindings: spec.Bindings{Elements: map[string]spec.Binding{
			"status": {TestID: "status-fill"}, "header": {TestID: "mobile-header"},
		}},
	}
	claim := spec.Claim{Type: "chrome-color-agreement", Elements: []string{"status"}, Params: map[string]any{"reference": "header"}}
	nodes := []*AXNode{
		{Role: "region", DOM: DOMNode{TestID: "status-fill"}, ComputedStyle: map[string]string{"background-color": "rgb(15, 23, 42)"}},
		{Role: "banner", DOM: DOMNode{TestID: "mobile-header"}, ComputedStyle: map[string]string{"background-color": "#0f172a"}},
	}
	if result := evaluateChromeColorAgreementClaim(page, claim, CaptureTarget{}, nodes); !result.Pass {
		t.Fatalf("equal chrome colors = %+v, want pass", result)
	}
	nodes[1].ComputedStyle["background-color"] = "rgb(2, 6, 23)"
	if result := evaluateChromeColorAgreementClaim(page, claim, CaptureTarget{}, nodes); result.Pass || result.Measurement == nil {
		t.Fatalf("different chrome colors = %+v, want measured failure", result)
	}

	tests := []struct {
		name       string
		mutate     func(spec.PageDocument, spec.Claim, []*AXNode) (spec.PageDocument, spec.Claim, []*AXNode)
		wantReason string
	}{
		{name: "missing binding", mutate: func(p spec.PageDocument, c spec.Claim, n []*AXNode) (spec.PageDocument, spec.Claim, []*AXNode) {
			delete(p.Bindings.Elements, "status")
			return p, c, n
		}, wantReason: "both bound elements"},
		{name: "empty style", mutate: func(p spec.PageDocument, c spec.Claim, n []*AXNode) (spec.PageDocument, spec.Claim, []*AXNode) {
			n[0].ComputedStyle["background-color"] = ""
			return p, c, n
		}, wantReason: "opaque, parseable"},
		{name: "transparent style", mutate: func(p spec.PageDocument, c spec.Claim, n []*AXNode) (spec.PageDocument, spec.Claim, []*AXNode) {
			n[0].ComputedStyle["background-color"] = "rgba(15, 23, 42, 0)"
			return p, c, n
		}, wantReason: "opaque, parseable"},
		{name: "rgba equals rgb", mutate: func(p spec.PageDocument, c spec.Claim, n []*AXNode) (spec.PageDocument, spec.Claim, []*AXNode) {
			n[1].ComputedStyle["background-color"] = "rgba(15, 23, 42, 1)"
			return p, c, n
		}, wantReason: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := page
			p.Bindings.Elements = map[string]spec.Binding{
				"status": {TestID: "status-fill"}, "header": {TestID: "mobile-header"},
			}
			n := []*AXNode{
				{Role: "region", DOM: DOMNode{TestID: "status-fill"}, ComputedStyle: map[string]string{"background-color": "rgb(15, 23, 42)"}},
				{Role: "banner", DOM: DOMNode{TestID: "mobile-header"}, ComputedStyle: map[string]string{"background-color": "#0f172a"}},
			}
			mutatedPage, mutatedClaim, mutatedNodes := test.mutate(p, claim, n)
			result := evaluateChromeColorAgreementClaim(mutatedPage, mutatedClaim, CaptureTarget{}, mutatedNodes)
			if test.wantReason == "" {
				if !result.Pass {
					t.Fatalf("result = %+v, want pass", result)
				}
				return
			}
			if result.Unverifiable == "" || !strings.Contains(result.Unverifiable, test.wantReason) {
				t.Fatalf("result = %+v, want unverifiable reason containing %q", result, test.wantReason)
			}
		})
	}
}
