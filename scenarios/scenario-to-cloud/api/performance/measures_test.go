package performance

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	measures "github.com/vrooli/measures-go"
	"github.com/vrooli/measures-go/manifestscan"

	"scenario-to-cloud/deploymentmetrics"
	"scenario-to-cloud/domain"
)

// repoRoot locates the repository root from this package's directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

// TestManifestMeasures_AssembleFullTier proves the declared measures are
// well-formed against the committed proto descriptor: the manifest params name
// real request fields and every param is canonical or constrained (full tier).
func TestManifestMeasures_AssembleFullTier(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "scenarios", "scenario-to-cloud", "cli", "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	parsed, err := manifestscan.Parse(raw)
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	reader := manifestscan.NewDescriptorSchemaReader(repoRoot(t))
	found := map[string]bool{}
	for _, cm := range parsed.Commands {
		decl, err := cm.Assemble(reader)
		if err != nil {
			t.Fatalf("assemble measure %s: %v", cm.MeasureName(), err)
		}
		if tier := manifestscan.GradeTier(decl); tier != manifestscan.TierFull {
			t.Fatalf("measure %s graded tier %s, want full", decl.Name, tier)
		}
		if decl.Effect != measures.EffectRead || !decl.RunEligible {
			t.Fatalf("measure %s is not a run-eligible read", decl.Name)
		}
		found[decl.Name] = true
	}
	for _, want := range []string{DurationMeasure, DowntimeMeasure, SummaryMeasure} {
		if !found[want] {
			t.Fatalf("manifest does not declare measure %s", want)
		}
	}
}

// TestDeclarations_MatchManifest keeps the runtime serve declarations in sync
// with the manifest SSOT (name, domain, result shape, params).
func TestDeclarations_MatchManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "scenarios", "scenario-to-cloud", "cli", "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	parsed, err := manifestscan.Parse(raw)
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	byName := map[string]measures.MeasureDeclaration{}
	for _, cm := range parsed.Commands {
		decl, err := cm.Assemble(manifestscan.NewDescriptorSchemaReader(repoRoot(t)))
		if err != nil {
			t.Fatalf("assemble: %v", err)
		}
		byName[decl.Name] = decl
	}
	for _, decl := range Declarations() {
		fromManifest, ok := byName[decl.Name]
		if !ok {
			t.Fatalf("manifest is missing measure %s", decl.Name)
		}
		if decl.Domain != fromManifest.Domain {
			t.Fatalf("%s domain drift: serve=%s manifest=%s", decl.Name, decl.Domain, fromManifest.Domain)
		}
		if decl.Result != fromManifest.Result {
			t.Fatalf("%s result drift: serve=%+v manifest=%+v", decl.Name, decl.Result, fromManifest.Result)
		}
		if len(decl.Params) != len(fromManifest.Params) {
			t.Fatalf("%s param count drift", decl.Name)
		}
		for name, p := range fromManifest.Params {
			got, ok := decl.Params[name]
			if !ok {
				t.Fatalf("%s missing param %s", decl.Name, name)
			}
			if got.Type != p.Type || got.Default != p.Default || got.ValuesSource != p.ValuesSource {
				t.Fatalf("%s param %s drift: serve=%+v manifest=%+v", decl.Name, name, got, p)
			}
		}
	}
}

// fakeSource is a RowSource fixture.
type fakeSource struct {
	rows []domain.OperationRunRow
	err  error
}

func (f fakeSource) ListTerminalOperationRuns(context.Context, time.Time, time.Time) ([]domain.OperationRunRow, error) {
	return f.rows, f.err
}

func runRow(t *testing.T, durationSeconds int64, downtimeSeconds *int64) domain.OperationRunRow {
	t.Helper()
	start := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	terminal := start.Add(time.Duration(durationSeconds) * time.Second)
	receipts := []domain.StepReceipt{}
	if downtimeSeconds != nil {
		stopAt := start.Add(time.Second)
		startAt := stopAt.Add(time.Duration(*downtimeSeconds) * time.Second)
		receipts = append(receipts,
			domain.StepReceipt{Step: deploymentmetrics.StepWorkloadStop, Outcome: domain.StepSucceeded, Source: "worker", CompletedAt: stopAt.Format(time.RFC3339Nano)},
			domain.StepReceipt{Step: deploymentmetrics.StepWorkloadStart, Outcome: domain.StepSucceeded, Source: "worker", CompletedAt: startAt.Format(time.RFC3339Nano)},
		)
	}
	op := &domain.CloudOperation{
		ID: "op-1", DeploymentID: "dep-1", State: domain.OperationSucceeded,
		CreatedAt: start, UpdatedAt: terminal, TerminalAt: &terminal,
	}
	if len(receipts) > 0 {
		raw, _ := json.Marshal(receipts)
		op.StepReceipts = raw
	}
	return domain.OperationRunRow{Operation: op, ScenarioID: "vrooli-com", Environment: "production"}
}

// TestRegistry_AnswersMeasures exercises the served measures end-to-end: the
// average/min/max/count for duration and downtime, and the honest unknown state.
func TestRegistry_AnswersMeasures(t *testing.T) {
	dt := int64(30)
	src := fakeSource{rows: []domain.OperationRunRow{
		runRow(t, 600, &dt), // 10m duration, 30s downtime
		runRow(t, 300, nil), // 5m duration, unknown downtime
	}}
	now := func() time.Time { return time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC) }
	reg, err := NewRegistry(src, now)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}

	duration, err := reg.Execute(context.Background(), measures.MeasureRequest{Measure: DurationMeasure, Params: map[string]string{"window": "this_month"}})
	if err != nil {
		t.Fatalf("execute duration: %v", err)
	}
	// (600000 + 300000) / 2 = 450000 ms.
	if duration.Value != "450000" {
		t.Fatalf("duration answer = %q, want 450000", duration.Value)
	}
	if duration.Provenance.ExecutedQuery == "" || duration.Provenance.ComputedAt.IsZero() {
		t.Fatalf("duration answer lacks provenance: %+v", duration.Provenance)
	}

	downtime, err := reg.Execute(context.Background(), measures.MeasureRequest{Measure: DowntimeMeasure, Params: map[string]string{"window": "this_month"}})
	if err != nil {
		t.Fatalf("execute downtime: %v", err)
	}
	if downtime.Value != "30000" {
		t.Fatalf("downtime answer = %q, want 30000 (unknown excluded)", downtime.Value)
	}

	summary, err := reg.Execute(context.Background(), measures.MeasureRequest{Measure: SummaryMeasure, Params: map[string]string{"window": "this_month"}})
	if err != nil {
		t.Fatalf("execute summary: %v", err)
	}
	got := map[string]string{}
	for _, row := range summary.Fields {
		got[row["statistic"]] = row["value"]
	}
	want := map[string]string{
		"run_count": "2", "duration_count": "2", "duration_avg_ms": "450000",
		"duration_min_ms": "300000", "duration_max_ms": "600000",
		"downtime_count": "1", "downtime_avg_ms": "30000",
		"downtime_min_ms": "30000", "downtime_max_ms": "30000",
		"downtime_unknown_count": "1",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("summary row %s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
}

// TestRegistry_HonestUnknownWhenNoRuns proves an empty window answers "unknown"
// (not a fabricated zero) while still returning a conforming shape.
func TestRegistry_HonestUnknownWhenNoRuns(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC) }
	reg, err := NewRegistry(fakeSource{}, now)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	duration, err := reg.Execute(context.Background(), measures.MeasureRequest{Measure: DurationMeasure, Params: map[string]string{"window": "this_month"}})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if duration.Value != UnknownValue {
		t.Fatalf("empty window duration = %q, want %q", duration.Value, UnknownValue)
	}
	summary, err := reg.Execute(context.Background(), measures.MeasureRequest{Measure: SummaryMeasure, Params: map[string]string{"window": "this_month"}})
	if err != nil {
		t.Fatalf("execute summary: %v", err)
	}
	if len(summary.Fields) == 0 {
		t.Fatalf("summary returned no rows")
	}
}

// TestRegistry_HTTPEndpoint proves the exact wire the measures-health probe and
// the search-hub execution proxy use: GET /declarations harvests the corpus and
// POST /execute answers a measure with provenance.
func TestRegistry_HTTPEndpoint(t *testing.T) {
	dt := int64(30)
	now := func() time.Time { return time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC) }
	reg, err := NewRegistry(fakeSource{rows: []domain.OperationRunRow{runRow(t, 600, &dt)}}, now)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	srv := httptest.NewServer(reg.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/declarations")
	if err != nil {
		t.Fatalf("get declarations: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("declarations status = %d", resp.StatusCode)
	}
	var decls []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&decls); err != nil {
		t.Fatalf("decode declarations: %v", err)
	}
	if len(decls) != 3 {
		t.Fatalf("declarations = %d, want 3", len(decls))
	}

	body, _ := json.Marshal(measures.MeasureRequest{Measure: DurationMeasure, Params: map[string]string{"window": "this_month"}})
	execResp, err := http.Post(srv.URL+"/execute", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	defer execResp.Body.Close()
	if execResp.StatusCode != http.StatusOK {
		t.Fatalf("execute status = %d", execResp.StatusCode)
	}
	var result measures.MeasureResult
	if err := json.NewDecoder(execResp.Body).Decode(&result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result.Value != "600000" {
		t.Fatalf("served duration = %q, want 600000", result.Value)
	}
	if result.Provenance.ExecutedQuery == "" {
		t.Fatalf("served result lacks provenance")
	}
}
