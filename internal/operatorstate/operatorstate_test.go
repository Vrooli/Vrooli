package operatorstate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

func testService(t *testing.T) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(current), "..", ".."))
	stateRoot := filepath.Join(root, "state", "vrooli", "vrooli-onboarding")
	return New(Config{RepoRoot: root, StateRoot: stateRoot, SchemaPath: filepath.Join(repoRoot, SchemaPath), MayMove: func() (bool, error) { return true, nil }, Now: func() time.Time {
		return time.Date(2026, 8, 11, 1, 0, 0, 0, time.UTC)
	}}), root
}

func TestApplyPreservesFieldsThisWriterDoesNotModel(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	first, err := service.Apply(ctx, []byte(`{"trust_posture":"shared","future_permission":{"enabled":true}}`))
	if err != nil {
		t.Fatalf("initial apply: %v", err)
	}
	if first.TrustPosture != "shared" {
		t.Fatalf("typed fields were not retained: %#v", first)
	}
	second, err := service.Apply(ctx, []byte(`{"apps":{"alpha":{"mode":"always_on"}}}`))
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if _, ok := second.RawFields["future_permission"]; !ok {
		t.Fatal("future field was discarded")
	}
	state, err := service.Load(ctx)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if string(state.RawFields["future_permission"]) != `{"enabled":true}` {
		t.Fatalf("future field bytes = %s", state.RawFields["future_permission"])
	}
}

func TestApplyRejectsInvalidPatchWithoutChangingStoredDocument(t *testing.T) {
	service, root := testService(t)
	ctx := context.Background()
	if _, err := service.Apply(ctx, []byte(`{"trust_posture":"personal"}`)); err != nil {
		t.Fatalf("initial apply: %v", err)
	}
	path := filepath.Join(root, "state", "vrooli", "vrooli-onboarding", StateFile)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}
	if _, err := service.Apply(ctx, []byte(`{"trust_posture":"not-a-posture"}`)); err == nil || !strings.Contains(err.Error(), "/trust_posture") {
		t.Fatalf("invalid patch error = %v, want JSON path", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if string(before) != string(after) {
		t.Fatal("invalid patch changed stored state")
	}
}

func TestHostWorkloadPostureDefaultsAndValidates(t *testing.T) {
	service, _ := testService(t)
	doc, err := service.Load(context.Background())
	if err != nil || doc.HostWorkloadPosture != "vrooli_only" {
		t.Fatalf("default posture = %q, err=%v", doc.HostWorkloadPosture, err)
	}
	if _, err := service.Apply(context.Background(), []byte(`{"host_workload_posture":"operator_machine"}`)); err == nil || !strings.Contains(err.Error(), "/host_workload_posture") {
		t.Fatalf("invalid posture error = %v", err)
	}
}

func TestCapacityPostureDefaultsAndValidates(t *testing.T) {
	service, _ := testService(t)
	doc, err := service.Load(context.Background())
	if err != nil || doc.CapacityPosture != "balanced" {
		t.Fatalf("default capacity posture = %q, err=%v", doc.CapacityPosture, err)
	}
	if _, err := service.Apply(context.Background(), []byte(`{"capacity_posture":"maximum"}`)); err == nil || !strings.Contains(err.Error(), "/capacity_posture") {
		t.Fatalf("invalid capacity posture error = %v", err)
	}
}

func TestAccelerationPreferenceDefaultsFromPostureAndValidates(t *testing.T) {
	tests := []struct {
		name string
		doc  Document
		want string
	}{
		{name: "ordinary posture", doc: Document{CapacityPosture: "balanced"}, want: AccelPreferenceAuto},
		{name: "minimal posture", doc: Document{CapacityPosture: "minimal"}, want: AccelPreferenceForceCPU},
		{name: "explicit gpu", doc: Document{CapacityPosture: "minimal", AccelPreference: AccelPreferencePreferGPU}, want: AccelPreferencePreferGPU},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.doc.EffectiveAccelPreference(); got != tt.want {
				t.Fatalf("EffectiveAccelPreference() = %q, want %q", got, tt.want)
			}
		})
	}

	service, _ := testService(t)
	if _, err := service.Apply(context.Background(), []byte(`{"accel_preference":"fastest"}`)); err == nil || !strings.Contains(err.Error(), "/accel_preference") {
		t.Fatalf("invalid acceleration preference error = %v", err)
	}
}

func TestCapacityChoicesSurviveLedgerWipe(t *testing.T) {
	service, root := testService(t)
	ctx := context.Background()
	if _, err := service.Apply(ctx, []byte(`{"resources":{"ollama":{"capacity":{"rung":"qwen3.5:4b","priority":"interactive","tunables":{"num_parallel":2}}}}}`)); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(root, "state", "vrooli", "vrooli-onboarding", "capacity.db")
	if err := os.MkdirAll(filepath.Dir(ledger), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ledger, []byte("replaceable observations"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ledger); err != nil {
		t.Fatal(err)
	}
	doc, err := service.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	choice := doc.Resources["ollama"].Capacity
	if choice == nil || choice.Rung != "qwen3.5:4b" || choice.Priority != "interactive" || choice.Tunables["num_parallel"] != float64(2) {
		t.Fatalf("capacity choice after ledger wipe = %#v", choice)
	}
}

func TestDisjointConcurrentPatchesBothLand(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	var group sync.WaitGroup
	errs := make(chan error, 2)
	for _, patch := range []string{`{"apps":{"alpha":{"mode":"always_on"}}}`, `{"resources":{"ollama":{"enabled":true}}}`} {
		group.Add(1)
		go func(patch string) {
			defer group.Done()
			_, err := service.Apply(ctx, []byte(patch))
			errs <- err
		}(patch)
	}
	group.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent apply: %v", err)
		}
	}
	doc, err := service.Load(ctx)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if doc.AppMode("alpha") != ModeAlwaysOn || doc.Resources["ollama"].Enabled == nil || !*doc.Resources["ollama"].Enabled {
		t.Fatalf("disjoint patches did not both land: %#v", doc)
	}
}

func TestApplyAtRevisionRejectsStaleWriterWithoutChangingState(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	initial, err := service.Apply(ctx, []byte(`{"apps":{"alpha":{"mode":"always_on"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Apply(ctx, []byte(`{"resources":{"ollama":{"enabled":true}}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyAtRevision(ctx, Revision(initial), []byte(`{"apps":{"alpha":{"mode":"put_away"}}}`)); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale apply error = %v, want revision conflict", err)
	}
	current, err := service.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current.AppMode("alpha") != ModeAlwaysOn {
		t.Fatalf("stale patch changed state: %#v", current.Scenarios["alpha"])
	}
}

func TestApplyAtRevisionWithReceiptReplaysAtomicallyAcrossServiceRestart(t *testing.T) {
	service, root := testService(t)
	ctx := context.Background()
	initial, err := service.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	binding := MutationReceiptBinding{Owner: "vrooli-onboarding", PermissionID: "onboarding/operator-state", ActorID: "operator-a", Target: "local", Subject: "operator-state-document:local", RequestID: "request-1", ExpectedRevision: Revision(initial), RequestDigest: strings.Repeat("a", 64), DecisionRef: "authz:operator-a"}
	patch := []byte(`{"trust_posture":"shared"}`)
	first, receipt, replayed, err := service.ApplyAtRevisionWithReceipt(ctx, binding.ExpectedRevision, patch, nil, binding)
	if err != nil || replayed {
		t.Fatalf("first apply doc=%+v receipt=%+v replayed=%t err=%v", first, receipt, replayed, err)
	}
	if receipt.ID == "" || receipt.ResultRevision != Revision(first) || receipt.RequestID != binding.RequestID || receipt.RequestDigest != binding.RequestDigest || receipt.Outcome != permissionReceiptOutcomeUpdated {
		t.Fatalf("receipt=%+v", receipt)
	}
	path := filepath.Join(root, "state", "vrooli", "vrooli-onboarding", StateFile)
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), string(patch)) || !strings.Contains(string(stored), binding.RequestDigest) {
		t.Fatalf("receipt ledger should persist metadata only: %s", stored)
	}
	secondService, _ := testServiceWithRoot(t, root)
	second, replayReceipt, replayed, err := secondService.ApplyAtRevisionWithReceipt(ctx, binding.ExpectedRevision, patch, nil, binding)
	if err != nil || !replayed || replayReceipt != receipt || Revision(second) != Revision(first) {
		t.Fatalf("replay doc=%+v receipt=%+v replayed=%t err=%v", second, replayReceipt, replayed, err)
	}
	changed := binding
	changed.RequestDigest = strings.Repeat("b", 64)
	if _, _, _, err := secondService.ApplyAtRevisionWithReceipt(ctx, binding.ExpectedRevision, patch, nil, changed); !errors.Is(err, ErrMutationReceiptConflict) {
		t.Fatalf("changed request reuse error = %v, want receipt conflict", err)
	}
	changed = binding
	changed.ActorID = "operator-b"
	if _, _, _, err := secondService.ApplyAtRevisionWithReceipt(ctx, binding.ExpectedRevision, patch, nil, changed); !errors.Is(err, ErrMutationReceiptConflict) {
		t.Fatalf("changed actor reuse error = %v, want receipt conflict", err)
	}
	if _, _, _, err := secondService.ApplyAtRevisionWithReceipt(ctx, "stale", []byte(`{"update_control":"guard"}`), nil, bindingForRequest(binding, "new-request", "stale")); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale mutation error = %v, want revision conflict", err)
	}
}

func testServiceWithRoot(t *testing.T, root string) (*Service, string) {
	t.Helper()
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(current), "..", ".."))
	stateRoot := filepath.Join(root, "state", "vrooli", "vrooli-onboarding")
	return New(Config{RepoRoot: root, StateRoot: stateRoot, SchemaPath: filepath.Join(repoRoot, SchemaPath), Now: func() time.Time { return time.Date(2026, 8, 11, 1, 0, 0, 0, time.UTC) }}), root
}

func bindingForRequest(binding MutationReceiptBinding, requestID, revision string) MutationReceiptBinding {
	binding.RequestID, binding.ExpectedRevision = requestID, revision
	return binding
}

func TestHandoffsPersistWithTargetAndRevisionFences(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	created, err := service.Apply(ctx, []byte(`{"handoffs":{"handoff-1":{"id":"handoff-1","request_key":"request-1","deployment_id":"deployment-1","target":"node-1","machine_id":"machine-1","node_id":"node-1","enrollment_generation":7,"desired_revision":12,"actor_scope":"scenario-auth:operator-1","selection_digest":"sha256:selection","selection":{"schema_version":"v1","scenarios":["alpha"],"operating_mode":{"alpha":"manual"}},"state":"pending","created_at":"2026-08-11T01:00:00Z","updated_at":"2026-08-11T01:00:00Z"}}}`))
	if err != nil {
		t.Fatalf("persist handoff: %v", err)
	}
	loaded, err := service.Load(ctx)
	if err != nil {
		t.Fatalf("load handoff: %v", err)
	}
	handoff, ok := loaded.Handoffs["handoff-1"]
	if !ok || handoff.EnrollmentGeneration != 7 || handoff.DesiredRevision != 12 || handoff.Selection.OperatingMode["alpha"] != "manual" {
		t.Fatalf("handoff = %#v", loaded.Handoffs)
	}
	if Revision(created) == "" {
		t.Fatal("handoff write did not advance the operator-state revision")
	}
}

func TestOnlyOperatorStatePackageWritesTheOperatorState(t *testing.T) {
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(current), "..", ".."))
	var writers []string
	visit := func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			// Nobody writes source here, and these hold most of the files. A
			// testutil only ever writes into a test's own folder.
			switch name := entry.Name(); {
			case name == ".git", name == "node_modules", name == "dist", name == "testutil", strings.HasPrefix(name, "vrooli-build-"):
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		source := string(data)
		if strings.Contains(source, "operator-state.json") && (strings.Contains(source, "WriteFile") || strings.Contains(source, "os.Create") || strings.Contains(source, "os.OpenFile")) && !strings.HasSuffix(path, filepath.Join("internal", "operatorstate", "operatorstate.go")) {
			writers = append(writers, path)
		}
		return nil
	}
	for _, folder := range []string{"cmd", "internal", "packages", "resources", "scenarios", "tools"} {
		if err := filepath.WalkDir(filepath.Join(repoRoot, folder), visit); err != nil {
			t.Fatalf("scan source: %v", err)
		}
	}
	if len(writers) != 0 {
		t.Fatalf("operator-state path has writers outside operatorstate: %v", writers)
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, "internal", "operatorstate", "operatorstate.go"))
	if err != nil {
		t.Fatalf("read operatorstate writer: %v", err)
	}
	if !strings.Contains(string(data), "storage.WriteFileAtomic") {
		t.Fatal("operatorstate package does not contain the atomic writer")
	}
}

func TestConfigForOperatorUsesNativeLogicalHomePolicy(t *testing.T) {
	cfg := ConfigForOperator("/project", "/operator-home")
	if cfg.RepoRoot != "/project" {
		t.Fatalf("RepoRoot = %q, want /project", cfg.RepoRoot)
	}
	wantHome := ""
	platform := hostreqspec.Platform(hostreqspec.CurrentPlatform())
	if platform == hostreqspec.PlatformMacOS || platform == hostreqspec.PlatformWindows {
		wantHome = "/operator-home"
	}
	if cfg.LogicalOperatorHome != wantHome {
		t.Fatalf("LogicalOperatorHome = %q, want %q for %s", cfg.LogicalOperatorHome, wantHome, platform)
	}
}
