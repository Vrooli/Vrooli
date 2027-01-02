package catalog

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/catalog"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/gates"
)

func TestReadinessRunReadsLatestManifestAndFindings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	dir := filepath.Join(root, "state", "vrooli", "react-component-library", "gates", "latest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"run_id":"run-7","started_at":"2026-08-26T12:00:00Z","completed_at":"2026-08-26T12:01:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "findings.json"), []byte(`{"runId":"run-7","completedAt":"2026-08-26T12:01:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	run := readinessRun(root)
	if run.GetRunId() != "run-7" || run.GetStartedAt() != "2026-08-26T12:00:00Z" || !run.GetCompleted() {
		t.Fatalf("readiness run = %+v", run)
	}
	if run.GetEvidenceAge() == "missing" || run.GetEvidenceAge() == "unknown" {
		t.Fatalf("evidence age was not derived: %q", run.GetEvidenceAge())
	}
}

func TestReadinessRunPrefersManifestIdentityOverStaleFindings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	dir := filepath.Join(root, "state", "vrooli", "react-component-library", "gates", "latest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"run_id":"run-new","started_at":"2026-08-26T12:00:00Z","completed_at":"2026-08-26T12:01:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "findings.json"), []byte(`{"runId":"run-old","completedAt":"2026-08-25T12:01:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	run := readinessRun(root)
	if run.GetRunId() != "run-new" || run.GetCompletedAt() != "2026-08-26T12:01:00Z" || !run.GetCompleted() {
		t.Fatalf("readiness run = %+v, want manifest identity and completion", run)
	}
}

func TestReadinessRunUsesIndexWhenManifestOmitsStartTime(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	dir := filepath.Join(root, "state", "vrooli", "react-component-library", "gates", "latest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"run_id":"run-current","completed_at":"2026-08-26T12:01:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	index := `[{"run_id":"run-previous","started_at":"2026-08-25T12:00:00Z"},{"run_id":"run-current","started_at":"2026-08-26T11:55:00Z"}]`
	if err := os.WriteFile(filepath.Join(root, "state", "vrooli", "react-component-library", "gates", "runs.index.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}

	run := readinessRun(root)
	if run.GetRunId() != "run-current" || run.GetStartedAt() != "2026-08-26T11:55:00Z" {
		t.Fatalf("readiness run = %+v, want matching index start time", run)
	}
}

func TestReadinessUsesMaturityAndBlastRadius(t *testing.T) {
	report := &catalogcoverage.Report{
		Rows: []catalogcoverage.Row{
			{AssetID: "low", Name: "Low", FailedGates: []string{"a"}, BlocksDownstream: 1, Weight: 1},
			{AssetID: "high", Name: "High", FailedGates: []string{"b"}, BlocksDownstream: 4, Weight: 2},
		},
		Maturity: catalogcoverage.MaturityCoverage{
			CatalogCompletion:       catalogcoverage.CoverageMetric{Numerator: 1, Denominator: 1, Ratio: 1},
			MandatoryGateCoverage:   catalogcoverage.CoverageMetric{Numerator: 1, Denominator: 1, Ratio: 1},
			ProductionReadyCoverage: catalogcoverage.CoverageMetric{Numerator: 0, Denominator: 1, Ratio: 0},
		},
	}
	if got := achievedRung(report); got != "verified" {
		t.Fatalf("achieved rung = %q, want verified", got)
	}
	rows, _ := readinessTriageWithOmitted(report)
	if len(rows) != 2 || rows[0].GetAssetId() != "high" {
		t.Fatalf("triage ordering = %+v", rows)
	}
	if got := rungGap("production-ready", "verified"); got != 1 {
		t.Fatalf("rung gap = %d, want 1", got)
	}
}

func TestReadinessTriageReportsOmittedRows(t *testing.T) {
	report := &catalogcoverage.Report{Rows: make([]catalogcoverage.Row, 0, 51)}
	for i := 0; i < 51; i++ {
		report.Rows = append(report.Rows, catalogcoverage.Row{AssetID: fmt.Sprintf("asset-%02d", i), Name: "Asset", FailedGates: []string{"gate"}})
	}
	rows, omitted := readinessTriageWithOmitted(report)
	if len(rows) != 50 || omitted != 1 {
		t.Fatalf("triage rows=%d omitted=%d, want 50 and 1", len(rows), omitted)
	}
}

func TestReadinessNextStepsSeparateInspectionFromEvidenceWrite(t *testing.T) {
	steps := readinessNextSteps([]*catalogv1.ReadinessTriageRow{{Gate: "utility-class"}})
	if len(steps) != 3 {
		t.Fatalf("next steps = %v, want inspect, persist, then recheck", steps)
	}
	for _, want := range []string{"catalog gates utility-class", "without writing", "catalog record-gate utility-class", "Persist a measurement", "catalog readiness"} {
		found := false
		for _, step := range steps {
			if strings.Contains(step, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("next steps %v do not include %q", steps, want)
		}
	}
}

func TestReadinessListsAssetsAtLeastTwoRungsBelowTarget(t *testing.T) {
	gaps := readinessMaturityGaps([]catalogcoverage.Row{
		{AssetID: "controls.button", Target: "production-ready", Achieved: catalogcoverage.RungImplemented},
		{AssetID: "controls.input", Target: "production-ready", Achieved: catalogcoverage.RungScaffolded},
		{AssetID: "controls.card", Target: "verified", Achieved: catalogcoverage.RungImplemented},
		{AssetID: "controls.link", Target: "scaffolded", Achieved: catalogcoverage.RungScaffolded},
		{AssetID: "controls.unknown", Target: "future-rung", Achieved: catalogcoverage.RungScaffolded},
	})
	if len(gaps) != 2 {
		t.Fatalf("maturity gap count = %d, want 2: %#v", len(gaps), gaps)
	}
	if gaps[0].GetAssetId() != "controls.button" || gaps[0].GetRungGap() != 2 || gaps[1].GetAssetId() != "controls.input" || gaps[1].GetRungGap() != 3 {
		t.Fatalf("maturity gaps = %#v, want only target shortfalls of at least two rungs", gaps)
	}
}

func TestReadinessLoadsCurrentCatalogAndSerializesMaturityGaps(t *testing.T) {
	_, sourcePath, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourcePath), "..", "..", "..", "..", ".."))
	base := filepath.Join(repoRoot, "scenarios", "react-component-library")
	catalogDir := filepath.Join(base, "catalog")
	assets, err := catalogcoverage.LoadCatalog(catalogDir)
	if err != nil {
		t.Fatal(err)
	}
	implementations, err := catalogcoverage.LoadImplementations(filepath.Join(base, "library"))
	if err != nil {
		t.Fatal(err)
	}
	definitions, err := catalogcoverage.LoadGateDefinitions(filepath.Join(catalogDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	expected := catalogcoverage.ComputeWithEvidence(assets, implementations, nil, definitions)
	wanted := map[string]bool{
		"controls.button": true, "forms.input": true, "primitives.card": true,
		"navigation.app-shell": true, "data-display.card-shell": true,
	}
	expectedRows := make(map[string]catalogcoverage.Row, len(expected.Rows))
	for _, row := range expected.Rows {
		expectedRows[row.AssetID] = row
	}
	for id := range wanted {
		if _, ok := expectedRows[id]; !ok {
			t.Fatalf("current catalog coverage omitted %q", id)
		}
	}
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	h := &handler{repoRoot: repoRoot, quarantined: map[string]bool{}}
	h.reports.report = &catalogcoverage.Report{Rows: []catalogcoverage.Row{{AssetID: "removed.asset"}}}
	h.reports.fingerprint = "before-pruning"
	response, err := h.GetReadiness(context.Background(), connect.NewRequest(&catalogv1.GetReadinessRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	rowsByID := make(map[string]*catalogv1.CoverageRow, len(response.Msg.GetCoverage().GetRows()))
	for _, row := range response.Msg.GetCoverage().GetRows() {
		if _, ok := expectedRows[row.GetAssetId()]; !ok {
			t.Fatalf("unexpected cached asset %q", row.GetAssetId())
		}
		rowsByID[row.GetAssetId()] = row
		if wanted[row.GetAssetId()] {
			want := expectedRows[row.GetAssetId()]
			if row.GetTarget() != want.Target || row.GetAchieved() != string(want.Achieved) {
				t.Errorf("%s target/achieved = %q/%q, want current catalog projection %q/%q", row.GetAssetId(), row.GetTarget(), row.GetAchieved(), want.Target, want.Achieved)
			}
		}
	}
	for id := range wanted {
		if rowsByID[id] == nil {
			t.Errorf("readiness coverage omitted %q", id)
		}
	}
	t.Logf("current coverage buckets: %+v", response.Msg.GetCoverage().GetTotals())
	wantGaps := readinessMaturityGaps(expected.Rows)
	if len(response.Msg.GetMaturityGaps()) != len(wantGaps) {
		t.Fatalf("readiness gaps = %d, want data-derived count %d", len(response.Msg.GetMaturityGaps()), len(wantGaps))
	}
	for i, gap := range wantGaps {
		got := response.Msg.GetMaturityGaps()[i]
		if got.GetAssetId() != gap.GetAssetId() || got.GetTarget() != gap.GetTarget() || got.GetAchieved() != gap.GetAchieved() || got.GetRungGap() != gap.GetRungGap() {
			t.Fatalf("readiness gap[%d] = %+v, want %+v", i, got, gap)
		}
	}

	var output bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{JSON: true, Stdout: &output})
	if err := cliapp.RenderProtoOperational(ctx, response.Msg, cliapp.OperationalReport{}); err != nil {
		t.Fatal(err)
	}
	var decoded catalogv1.GetReadinessResponse
	if err := protojson.Unmarshal(output.Bytes(), &decoded); err != nil {
		t.Fatalf("readiness CLI JSON is invalid: %v", err)
	}
	if !proto.Equal(response.Msg, &decoded) {
		t.Fatalf("readiness CLI JSON did not preserve the source response\nJSON: %s", output.String())
	}
}

func TestReadinessAdvancesNamedAssetsFromCurrentImplementedGateEvidence(t *testing.T) {
	_, sourcePath, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourcePath), "..", "..", "..", "..", ".."))
	catalogRoot := filepath.Join(repoRoot, "scenarios", "react-component-library", "catalog")
	assets, err := catalogcoverage.LoadCatalog(catalogRoot)
	if err != nil {
		t.Fatal(err)
	}
	implementations, err := catalogcoverage.LoadImplementations(filepath.Join(repoRoot, "scenarios", "react-component-library", "library"))
	if err != nil {
		t.Fatal(err)
	}
	definitions, err := catalogcoverage.LoadGateDefinitions(filepath.Join(catalogRoot, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	const implemented = catalogcoverage.AchievedRung("implemented")
	ids := []string{"controls.button", "forms.input", "primitives.card", "navigation.app-shell"}
	assetsByID := make(map[string]catalogcoverage.Asset, len(assets))
	for _, asset := range assets {
		assetsByID[asset.ID] = asset
	}
	baseline := catalogcoverage.ComputeWithEvidence(assets, implementations, nil, definitions)
	baselineByID := make(map[string]catalogcoverage.Row, len(baseline.Rows))
	for _, row := range baseline.Rows {
		baselineByID[row.AssetID] = row
	}
	for _, id := range ids {
		row, exists := baselineByID[id]
		if !exists || row.Achieved != catalogcoverage.RungScaffolded {
			t.Fatalf("source-current baseline for %s = %+v (exists=%t), want scaffolded before gate measurements", id, row, exists)
		}
	}

	assetsByGate := make(map[string][]string)
	for _, id := range ids {
		asset, exists := assetsByID[id]
		if !exists {
			t.Fatalf("current catalog is missing %s", id)
		}
		bindings, err := catalogcoverage.ResolveRuleSetFor(catalogRoot, asset, definitions)
		if err != nil {
			t.Fatalf("resolve current gates for %s: %v", id, err)
		}
		for _, binding := range bindings {
			for _, definition := range definitions {
				if definition.ID != binding.GateID || !definition.Blocking || definition.Attribution == "corpus" {
					continue
				}
				if definition.Rung == catalogcoverage.RungScaffolded || definition.Rung == implemented {
					assetsByGate[definition.ID] = append(assetsByGate[definition.ID], id)
				}
			}
		}
	}

	gateIDs := make([]string, 0, len(assetsByGate))
	for gate := range assetsByGate {
		gateIDs = append(gateIDs, gate)
	}
	sort.Strings(gateIDs)
	var evidence []catalogcoverage.GateEvidence
	var failures []string
	for _, gate := range gateIDs {
		selected := assetsByGate[gate]
		sort.Strings(selected)
		selected = compactStrings(selected)
		result, available, err := gates.Run(gate, gates.Scope{Context: context.Background(), Root: repoRoot, Assets: selected})
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s runner error: %v", gate, err))
			continue
		}
		if !available {
			failures = append(failures, fmt.Sprintf("%s has no executable runner", gate))
			continue
		}
		result = gates.NormalizeResult(repoRoot, result)
		gateEvidence, err := catalogcoverage.EvidenceFromResult(context.Background(), repoRoot, catalogcoverage.GateDefinition{ID: gate}, result, selected)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s evidence error: %v", gate, err))
			continue
		}
		evidence = append(evidence, gateEvidence...)
		for _, id := range selected {
			for _, finding := range result.Findings {
				if finding.AssetID == id {
					failures = append(failures, fmt.Sprintf("%s %s: %s (%s)", id, gate, finding.Code, finding.Message))
				}
			}
			for _, unmeasured := range result.UnmeasuredAssets {
				if unmeasured == id {
					failures = append(failures, fmt.Sprintf("%s: %s unmeasured", id, gate))
				}
			}
		}
	}

	current := catalogcoverage.ComputeWithEvidence(assets, implementations, evidence, definitions)
	currentByID := make(map[string]catalogcoverage.Row, len(current.Rows))
	for _, row := range current.Rows {
		currentByID[row.AssetID] = row
	}
	gaps := readinessMaturityGaps(current.Rows)
	gapsByID := make(map[string]int, len(gaps))
	for _, gap := range gaps {
		gapsByID[gap.GetAssetId()] = int(gap.GetRungGap())
	}
	for _, id := range ids {
		row := currentByID[id]
		if row.Achieved != implemented {
			failures = append(failures, fmt.Sprintf("%s achieved %s, want implemented", id, row.Achieved))
		}
		if gapsByID[id] != 2 {
			failures = append(failures, fmt.Sprintf("%s maturity gap=%d, want current 2-rung gap after uplift", id, gapsByID[id]))
		}
		t.Logf("%s: baseline=%s achieved=%s target=%s maturity_gap=%d gates=%d", id, baselineByID[id].Achieved, row.Achieved, row.Target, gapsByID[id], len(assetsByGate))
	}
	if len(failures) > 0 {
		t.Fatalf("source-current gate uplift failed (%d): %s", len(failures), strings.Join(failures, "; "))
	}
}

func compactStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}
