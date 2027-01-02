package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"test-genie/internal/executionevidence"
	"test-genie/internal/orchestrator/phasecache"
	"test-genie/internal/orchestrator/phasecacheidentity"
	phasespkg "test-genie/internal/orchestrator/phases"
	"test-genie/internal/orchestrator/providerreadiness"
	reqsync "test-genie/internal/orchestrator/requirements"
	"test-genie/internal/orchestrator/runnability"
	"test-genie/internal/orchestrator/targetruntime"
	workspacepkg "test-genie/internal/orchestrator/workspace"
	"test-genie/internal/shared"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"

	repocontract "github.com/vrooli/repo-contract-go"

	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestCompletePhaseRunPreservesProviderSkip(t *testing.T) {
	dir := t.TempDir()
	o := &SuiteOrchestrator{}
	run := &phaseRunContext{start: time.Now(), timeout: time.Minute, phaseCtx: context.Background(), projectRoot: dir, logPath: filepath.Join(dir, "phase.log"), definition: phasespkg.Definition{Name: "programs", FindingSource: architecturev1.FindingSource_FINDING_SOURCE_PROGRAMS}}
	got := o.completePhaseRun(run, phasespkg.RunReport{Skipped: true, Observations: []phasespkg.Observation{phasespkg.NewSkipObservation("provider timed out")}}, nil)
	if got.Status != phaseStatusSkipped || got.Error != "" {
		t.Fatalf("provider skip became a pass or failure: %+v", got)
	}
	if got.FindingSource != "" {
		t.Fatalf("skipped provider claimed finding coverage: %s", got.FindingSource)
	}
	index := sharedruns.NewIndex(dir)
	runID := "20261030-120000-skipped1"
	started := time.Now().UTC()
	if err := index.Append(sharedruns.RunRecord{RunID: runID, Scenario: "fixture", StartedAt: started, Status: sharedruns.StatusInProgress}); err != nil {
		t.Fatal(err)
	}
	result := &SuiteExecutionResult{RunID: runID, ScenarioName: "fixture", StartedAt: started, CompletedAt: time.Now().UTC(), Success: true, Verdict: SuiteVerdictPass, PlannedPhases: []string{"programs"}, Phases: []PhaseExecutionResult{got}}
	result.PhaseSummary = SummarizePhases(result.Phases)
	o.finalizeRunRecord(dir, runID, result, buildPhaseResultViews("", result.Phases))
	record, err := index.Find(runID)
	if err != nil || len(record.Phases) != 1 || record.Phases[0].Status != phaseStatusSkipped {
		t.Fatalf("persisted run lost skipped phase: %+v, %v", record, err)
	}
	snapshot, err := index.ReadTerminalSnapshot(runID)
	if err != nil {
		t.Fatal(err)
	}
	var persisted SuiteExecutionResult
	if err := json.Unmarshal(snapshot.Result, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted.Phases) != 1 || persisted.Phases[0].Status != phaseStatusSkipped || persisted.PhaseSummary.Skipped != 1 || persisted.PhaseSummary.Passed != 0 {
		t.Fatalf("terminal result lost skipped phase: %+v", persisted)
	}
}

func TestSummarizePhasesBucketsNotEvaluatedWithoutMarkingItPassedOrFailed(t *testing.T) {
	summary := SummarizePhases([]PhaseExecutionResult{
		{Name: "experience", Status: phaseStatusNotEvaluated},
		{Name: "unit", Status: phaseStatusPassed},
	})
	if summary.Total != 2 || summary.NotEvaluated != 1 || summary.Passed != 1 || summary.Failed != 0 || summary.Skipped != 0 {
		t.Fatalf("summary = %+v; expected a transparent not-evaluated bucket", summary)
	}
}

type maintenanceWindowOutageBroker struct {
	blockedOwner string
	denied       bool
	owners       []string
}

func (b *maintenanceWindowOutageBroker) Admit(_ context.Context, work sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error) {
	owner := work.OwnerID
	b.owners = append(b.owners, owner)
	if owner == b.blockedOwner && !b.denied {
		b.denied = true
		return nil, sharedcapacity.Verdict{Kind: "unknown", Reason: "capacity broker unavailable"}, nil
	}
	return stubLease{}, sharedcapacity.Verdict{Kind: "grant"}, nil
}

func TestCapacityUnknownRecordsFallbackWhileIndependentPhaseFinishesOnce(t *testing.T) {
	const runID = "maintenance-window-unknown-capacity"
	scenarioDir, artifactRoot, logDir := t.TempDir(), t.TempDir(), t.TempDir()
	env := workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: scenarioDir, ArtifactRoot: artifactRoot}
	blockedOwner := sharedcapacity.OwnerIDFor("test-genie", runID, "blocked")
	broker := &maintenanceWindowOutageBroker{blockedOwner: blockedOwner}
	var blockedRuns, independentRuns atomic.Int32
	blocked := staticDef(phasespkg.Name("blocked"))
	blocked.Concurrency = phasespkg.Concurrency{Mode: "parallel-safe"}
	blocked.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		blockedRuns.Add(1)
		return phasespkg.RunReport{Observations: []phasespkg.Observation{phasespkg.NewSuccessObservation("completed")}}
	}
	independent := staticDef(phasespkg.Name("independent"))
	independent.Concurrency = phasespkg.Concurrency{Mode: "parallel-safe"}
	independent.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		independentRuns.Add(1)
		return phasespkg.RunReport{Observations: []phasespkg.Observation{phasespkg.NewSuccessObservation("completed")}}
	}
	orchestrator := &SuiteOrchestrator{capacity: broker, costEstimator: schedulerCostStub{}, phaseTimeout: time.Second}
	first, failed, _ := orchestrator.runSelectedPhasesWithRunID(context.Background(), env, runnability.RunContext{}, runID, logDir,
		[]phasespkg.Definition{blocked, independent}, nil, false, nil, nil, nil)
	if failed || len(first) != 2 || independentRuns.Load() != 1 {
		t.Fatalf("first window failed=%t results=%+v independent runs=%d; want both phases and one independent completion", failed, first, independentRuns.Load())
	}
	foundUnknown := false
	for _, observation := range first[0].Observations {
		foundUnknown = foundUnknown || observation.Prefix == "WARNING" && strings.Contains(observation.Text, "capacity broker unavailable")
	}
	if !foundUnknown {
		t.Fatalf("capacity outage not retained as a warning on its serial fallback result: %+v", first[0].Observations)
	}
	phaseLog, err := os.ReadFile(first[0].LogPath)
	if err != nil || !strings.Contains(string(phaseLog), "capacity broker unavailable") {
		t.Fatalf("capacity outage warning log %q err=%v; want durable reason in phase log", first[0].LogPath, err)
	}

	// Recover only the stable blocked phase owner. The independent completed
	// phase is not resubmitted, so its work has one terminal result.
	recovered, failed, _ := orchestrator.runSelectedPhasesWithRunID(context.Background(), env, runnability.RunContext{}, runID, logDir,
		[]phasespkg.Definition{blocked}, nil, false, nil, nil, nil)
	if failed || len(recovered) != 1 || blockedRuns.Load() != 2 || independentRuns.Load() != 1 {
		t.Fatalf("recovery failed=%t results=%+v blocked=%d independent=%d; want same blocked owner recovered and independent exactly once",
			failed, recovered, blockedRuns.Load(), independentRuns.Load())
	}
	if len(broker.owners) != 3 || broker.owners[0] != blockedOwner || broker.owners[1] == blockedOwner || broker.owners[2] != blockedOwner {
		t.Fatalf("capacity owner sequence = %v; want unknown, independent grant, same-owner recovery", broker.owners)
	}

	started := time.Now().UTC()
	index := sharedruns.NewIndex(scenarioDir)
	if err := index.Append(sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: started, Status: sharedruns.StatusInProgress}); err != nil {
		t.Fatal(err)
	}
	blockedFinal := recovered[0]
	blockedFinal.Observations = append(blockedFinal.Observations, first[0].Observations...)
	observationCount := uint32(len(blockedFinal.Observations))
	blockedFinal.ObservationCount = &observationCount
	terminalPhases := []PhaseExecutionResult{blockedFinal, first[1]}
	terminal := &SuiteExecutionResult{RunID: runID, ScenarioName: "demo", StartedAt: started, CompletedAt: time.Now().UTC(),
		Success: true, Verdict: SuiteVerdictPass, PlannedPhases: []string{"blocked", "independent"}, Phases: terminalPhases,
		PhaseSummary: SummarizePhases(terminalPhases)}
	orchestrator.finalizeRunRecord(scenarioDir, runID, terminal, buildPhaseResultViews("", terminalPhases))
	record, err := index.Find(runID)
	if err != nil || len(record.Phases) != 2 || record.Status != sharedruns.StatusPassed {
		t.Fatalf("terminal index phases=%+v err=%v; want one disposition for each stable phase", record.Phases, err)
	}
	snapshot, err := index.ReadTerminalSnapshot(runID)
	if err != nil {
		t.Fatalf("read terminal snapshot: %v", err)
	}
	var persisted SuiteExecutionResult
	if err := json.Unmarshal(snapshot.Result, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted.Phases) != 2 || persisted.Phases[0].Status != phaseStatusPassed || persisted.Phases[1].Status != phaseStatusPassed {
		t.Fatalf("durable terminal snapshot lost exactly-once phase disposition: %+v", persisted)
	}
}

func TestIsLinkedWorktreeDistinguishesPrimaryAndStrictWorktree(t *testing.T) {
	primary := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", primary}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "tests@example.invalid")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(primary, "tracked.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "tracked.txt")
	runGit("commit", "-m", "fixture")
	linked := filepath.Join(t.TempDir(), "linked")
	runGit("worktree", "add", linked)
	if isLinkedWorktree(primary) {
		t.Fatal("primary checkout must not satisfy strict linked-worktree provenance")
	}
	if !isLinkedWorktree(linked) {
		t.Fatal("linked worktree must satisfy strict provenance precondition")
	}
}

func TestFileDeterminedProviderPhasesAreCacheEligible(t *testing.T) {
	repoRoot, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	o, err := NewSuiteOrchestrator(filepath.Join(repoRoot, "scenarios"))
	if err != nil {
		t.Fatalf("NewSuiteOrchestrator: %v", err)
	}
	defs, err := o.discoverPhaseDefinitions(workspacepkg.Environment{})
	if err != nil {
		t.Fatalf("discover phase definitions: %v", err)
	}
	env := workspacepkg.Environment{
		ScenarioDir:                  filepath.Join(repoRoot, "scenarios", "meta-optimization-manager"),
		DescriptorSnapshotDigest:     "descriptor:test",
		ExecutionConfigurationDigest: "config:test",
	}
	eligible := 0
	for _, def := range defs {
		if strings.TrimSpace(def.Determinism.Default) != "file-determined" {
			continue
		}
		eligible++
		if digest, digestErr := phasecache.ScopedDigest(env.ScenarioDir, def.Determinism.Inputs); digestErr != nil {
			t.Errorf("phase %s scoped digest: %v", def.Name, digestErr)
		} else {
			readiness := map[string]providerreadiness.Outcome{}
			if def.ProviderScenario != "" {
				readiness[def.Name.Key()] = providerreadiness.Outcome{
					Phase: def.Name.String(), ProviderScenario: def.ProviderScenario,
					BuildRevision: "test-build", BinaryModifiedAt: "2026-10-18T00:00:00Z",
					FreshnessDigest: "test-freshness",
				}
			}
			if _, ok := phasecacheidentity.Identity(env, def, readiness); !ok {
				t.Errorf("file-determined phase %s was not cache eligible with live identity (digest %q provider %q)", def.Name, digest, def.ProviderScenario)
			}
		}
	}
	if eligible == 0 {
		t.Fatal("descriptor catalog exposed no file-determined phases")
	}
}

func TestLoadCachedPhaseResultWritesLogToCurrentRunDirectory(t *testing.T) {
	scenarioDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName:                 "demo",
		ScenarioDir:                  scenarioDir,
		ArtifactRoot:                 scenarioDir,
		DescriptorSnapshotDigest:     "descriptor:test",
		ExecutionConfigurationDigest: "config:test",
	}
	phase := phasespkg.Definition{
		Name:        "structure",
		Determinism: phasespkg.Determinism{Default: "file-determined", Inputs: []string{"**"}},
	}
	identity, ok := phasecacheidentity.Identity(env, phase, nil)
	if !ok {
		t.Fatal("phase should be cache eligible")
	}
	if err := phasecache.New(env.ArtifactRoot).Save(phasecache.Key(identity), "source-run", phasespkg.ExecutionResult{Name: "structure", Status: "passed", DurationMilliseconds: 250}); err != nil {
		t.Fatal(err)
	}
	runLogDir := filepath.Join(scenarioDir, "coverage", "logs", "current-run")
	if err := os.MkdirAll(runLogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := phasecacheidentity.Load("", env, "current-run", filepath.Join(runLogDir, "structure.log"), phase, nil)
	if !lookup.Found || lookup.Audit || !lookup.Result.CacheHit || lookup.Result.CacheSourceRunID != "source-run" {
		t.Fatalf("cache lookup = %+v", lookup)
	}
	if _, err := os.Stat(filepath.Join(runLogDir, "structure.log")); err != nil {
		t.Fatalf("cache-hit log not written under current run directory: %v", err)
	}
}

func TestReadyProviderOutcomeRemainsExecutableWithLiveCacheIdentity(t *testing.T) {
	var calls atomic.Int32
	scenarioDir := t.TempDir()
	phase := staticDef(phasespkg.Name("unit"))
	phase.ProviderScenario = "unit-health"
	phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"**"}}
	phase.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		calls.Add(1)
		return phasespkg.RunReport{Observations: []phasespkg.Observation{phasespkg.NewSuccessObservation("executed")}}
	}
	readiness := map[string]providerreadiness.Outcome{
		"unit": {
			Phase: "unit", ProviderScenario: "unit-health", Status: providerreadiness.OutcomeReady, Ready: true,
			BuildRevision: "current-build", BinaryModifiedAt: "2026-10-18T00:00:00Z", FreshnessDigest: "current-inputs",
		},
	}
	env := workspacepkg.Environment{
		ScenarioName: "demo", ScenarioDir: scenarioDir, ArtifactRoot: filepath.Join(t.TempDir(), "artifacts"),
		DescriptorSnapshotDigest: "descriptor:v1", ExecutionConfigurationDigest: "config:v1",
	}
	results, failed, _ := (&SuiteOrchestrator{phaseTimeout: time.Second}).runSelectedPhasesWithRunID(
		context.Background(), env, runnability.RunContext{}, "current-run", t.TempDir(), []phasespkg.Definition{phase}, readiness, false, nil, nil, nil,
	)
	if failed || len(results) != 1 || results[0].Status != phaseStatusPassed || results[0].CacheHit {
		t.Fatalf("ready provider phase result = failed:%t results:%+v, want a fresh pass", failed, results)
	}
	if calls.Load() != 1 {
		t.Fatalf("runner calls = %d, want 1; ready outcome may have been mistaken for a block", calls.Load())
	}
}

func TestPhaseCacheIdentityChangesWhenProviderBinaryIsRebuilt(t *testing.T) {
	scenarioDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioDir: scenarioDir, DescriptorSnapshotDigest: "descriptor:test", ExecutionConfigurationDigest: "config:test",
	}
	phase := phasespkg.Definition{
		Name: "unit", ProviderScenario: "unit-health",
		Determinism: phasespkg.Determinism{Default: "file-determined", Inputs: []string{"**"}},
	}
	before, ok := phasecacheidentity.Identity(env, phase, map[string]providerreadiness.Outcome{
		"unit": {ProviderScenario: "unit-health", SpecVersion: "2", FreshnessDigest: "unchanged", BinaryModifiedAt: "2026-09-05T00:40:00Z"},
	})
	if !ok {
		t.Fatal("initial identity is not cacheable")
	}
	after, ok := phasecacheidentity.Identity(env, phase, map[string]providerreadiness.Outcome{
		"unit": {ProviderScenario: "unit-health", SpecVersion: "2", FreshnessDigest: "unchanged", BinaryModifiedAt: "2026-09-05T00:42:00Z"},
	})
	if !ok {
		t.Fatal("rebuilt identity is not cacheable")
	}
	if before.ProviderBuildIdentity == after.ProviderBuildIdentity || phasecache.Key(before) == phasecache.Key(after) {
		t.Fatalf("provider rebuild reused cache identity: before=%q after=%q", before.ProviderBuildIdentity, after.ProviderBuildIdentity)
	}
}

func TestRunSelectedPhasesServesCacheBeforeAdmission(t *testing.T) {
	scenarioDir := t.TempDir()
	env := workspacepkg.Environment{
		ScenarioName:                 "demo",
		ScenarioDir:                  scenarioDir,
		ArtifactRoot:                 scenarioDir,
		DescriptorSnapshotDigest:     "descriptor:test",
		ExecutionConfigurationDigest: "config:test",
	}
	phase := staticDef(phasespkg.Name("structure"))
	phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"**"}}
	phase.Concurrency = phasespkg.Concurrency{Mode: "parallel-safe"}
	identity, ok := phasecacheidentity.Identity(env, phase, nil)
	if !ok {
		t.Fatal("phase should be cache eligible")
	}
	if err := phasecache.New(env.ArtifactRoot).Save(phasecache.Key(identity), "source-run", phasespkg.ExecutionResult{Name: "structure", Status: "passed", DurationMilliseconds: 250}); err != nil {
		t.Fatal(err)
	}

	broker := &schedulerBrokerStub{kind: "deny", reason: "cache hit must not be admitted"}
	o := &SuiteOrchestrator{capacity: broker, costEstimator: schedulerCostStub{}, phaseTimeout: time.Second}
	results, failed, metrics := o.runSelectedPhasesWithRunID(context.Background(), env, runnability.RunContext{}, "current-run", t.TempDir(), []phasespkg.Definition{phase}, nil, false, nil, nil, nil)
	if failed || len(results) != 1 || !results[0].CacheHit {
		t.Fatalf("cached execution = failed:%t results:%+v, want one cache hit", failed, results)
	}
	if results[0].ObservationCount != nil {
		t.Fatalf("legacy cache entry without retained detail became known zero: %v", *results[0].ObservationCount)
	}
	if broker.acquires != 0 || metrics.AdmissionAttempts != 0 || metrics.BatchCount != 0 {
		t.Fatalf("cache hit entered scheduler: acquires=%d attempts=%d batches=%d", broker.acquires, metrics.AdmissionAttempts, metrics.BatchCount)
	}
}

func TestRunSelectedPhasesCachesKnownZeroObservationCount(t *testing.T) {
	var calls atomic.Int32
	scenarioDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName: "demo", ScenarioDir: scenarioDir,
		PhaseCacheRoot:           filepath.Join(t.TempDir(), "cache"),
		DescriptorSnapshotDigest: "descriptor:test", ExecutionConfigurationDigest: "config:test",
	}
	phase := staticDef(phasespkg.Name("structure"))
	phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"input.txt"}}
	phase.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		calls.Add(1)
		return phasespkg.RunReport{}
	}
	orchestrator := &SuiteOrchestrator{phaseTimeout: time.Second}

	fresh, failed, _ := orchestrator.runSelectedPhasesWithRunID(
		context.Background(), env, runnability.RunContext{}, "fresh-run", t.TempDir(),
		[]phasespkg.Definition{phase}, nil, false, nil, nil, nil,
	)
	if failed || len(fresh) != 1 || fresh[0].CacheHit || fresh[0].ObservationCount == nil || *fresh[0].ObservationCount != 0 {
		t.Fatalf("fresh empty phase = failed:%t results:%+v; want a fresh result with known zero count", failed, fresh)
	}

	hit, failed, _ := orchestrator.runSelectedPhasesWithRunID(
		context.Background(), env, runnability.RunContext{}, "cache-hit-run", t.TempDir(),
		[]phasespkg.Definition{phase}, nil, false, nil, nil, nil,
	)
	if failed || len(hit) != 1 || !hit[0].CacheHit || hit[0].ObservationCount == nil || *hit[0].ObservationCount != 0 {
		t.Fatalf("cached empty phase = failed:%t results:%+v; want cache hit preserving known zero count", failed, hit)
	}
	if calls.Load() != 1 {
		t.Fatalf("phase runner calls=%d; want one fresh execution and one cache hit", calls.Load())
	}
}

func TestBaselineCaptureExecutesDespiteReusableCacheEntry(t *testing.T) {
	var calls atomic.Int32
	scenarioDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName: "demo", ScenarioDir: scenarioDir, CaptureProfile: "baseline",
		ArtifactRoot:             filepath.Join(t.TempDir(), "cache"),
		DescriptorSnapshotDigest: "descriptor:test", ExecutionConfigurationDigest: "config:test",
	}
	phase := staticDef(phasespkg.Name("structure"))
	phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"input.txt"}}
	identity, ok := phasecacheidentity.Identity(env, phase, nil)
	if !ok {
		t.Fatal("phase should have a cache identity")
	}
	if err := phasecache.New(env.EffectivePhaseCacheRoot()).Save(phasecache.Key(identity), "prior-run", phasespkg.ExecutionResult{Name: "structure", Status: phaseStatusPassed}); err != nil {
		t.Fatal(err)
	}
	phase.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		calls.Add(1)
		return phasespkg.RunReport{Observations: []phasespkg.Observation{phasespkg.NewSuccessObservation("baseline execution")}}
	}
	results, failed, _ := (&SuiteOrchestrator{phaseTimeout: time.Second}).runSelectedPhasesWithRunID(
		context.Background(), env, runnability.RunContext{}, "baseline-run", t.TempDir(),
		[]phasespkg.Definition{phase}, nil, false, nil, nil, nil,
	)
	if failed || len(results) != 1 || results[0].CacheHit || calls.Load() != 1 {
		t.Fatalf("baseline run = failed:%t results:%+v calls:%d; want fresh phase execution", failed, results, calls.Load())
	}
}

func TestPhaseCacheDoesNotPublishWhenInputsChangeDuringExecution(t *testing.T) {
	for _, status := range []string{phaseStatusPassed, phaseStatusFailed} {
		for _, changeInput := range []bool{false, true} {
			name := status + "/input-unchanged"
			if changeInput {
				name = status + "/input-changed"
			}
			t.Run(name, func(t *testing.T) {
				scenarioDir := t.TempDir()
				inputPath := filepath.Join(scenarioDir, "input.txt")
				if err := os.WriteFile(inputPath, []byte("before"), 0o644); err != nil {
					t.Fatal(err)
				}
				env := workspacepkg.Environment{
					ScenarioName: "demo", ScenarioDir: scenarioDir,
					ArtifactRoot:             filepath.Join(t.TempDir(), "cache"),
					DescriptorSnapshotDigest: "descriptor:test", ExecutionConfigurationDigest: "config:test",
				}
				phase := staticDef(phasespkg.Name("structure"))
				phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"input.txt"}}
				started := make(chan struct{})
				release := make(chan struct{})
				phase.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
					close(started)
					<-release
					if status == phaseStatusFailed {
						return phasespkg.RunReport{Err: errors.New("fixture failure")}
					}
					return phasespkg.RunReport{Observations: []phasespkg.Observation{phasespkg.NewSuccessObservation("fixture pass")}}
				}
				before, ok := phasecacheidentity.Identity(env, phase, nil)
				if !ok {
					t.Fatal("pre-execution cache identity unavailable")
				}
				runLogDir := t.TempDir()
				type execution struct {
					results []PhaseExecutionResult
					failed  bool
				}
				done := make(chan execution, 1)
				go func() {
					results, failed, _ := (&SuiteOrchestrator{phaseTimeout: 5 * time.Second}).runSelectedPhasesWithRunID(
						context.Background(), env, runnability.RunContext{}, "current-run", runLogDir,
						[]phasespkg.Definition{phase}, nil, false, nil, nil, nil,
					)
					done <- execution{results: results, failed: failed}
				}()
				select {
				case <-started:
				case <-time.After(5 * time.Second):
					close(release)
					t.Fatal("phase did not start")
				}
				if changeInput {
					if err := os.WriteFile(inputPath, []byte("after"), 0o644); err != nil {
						close(release)
						t.Fatal(err)
					}
				}
				close(release)
				var got execution
				select {
				case got = <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("phase did not finish")
				}
				if len(got.results) != 1 || got.results[0].Status != status || got.failed != (status == phaseStatusFailed) {
					t.Fatalf("execution = failed:%t results:%+v, want status %s", got.failed, got.results, status)
				}
				store := phasecache.New(env.EffectivePhaseCacheRoot())
				_, foundBefore, err := store.Load(phasecache.Key(before))
				if err != nil {
					t.Fatal(err)
				}
				if !changeInput {
					if !foundBefore {
						t.Fatalf("unchanged-input %s result was not cached", status)
					}
					return
				}
				if foundBefore {
					t.Fatalf("%s result was cached under pre-execution identity after input changed", status)
				}
				after, ok := phasecacheidentity.Identity(env, phase, nil)
				if !ok {
					t.Fatal("post-execution cache identity unavailable")
				}
				_, foundAfter, err := store.Load(phasecache.Key(after))
				if err != nil {
					t.Fatal(err)
				}
				if foundAfter {
					t.Fatalf("%s result was cached under post-edit identity despite running across an input change", status)
				}
			})
		}
	}
}

func TestPhaseCacheAuditInputChangeDoesNotDemoteAnotherIdentity(t *testing.T) {
	t.Setenv("TEST_GENIE_PHASE_CACHE_AUDIT_PERCENT", "100")
	scenarioDir := t.TempDir()
	inputPath := filepath.Join(scenarioDir, "input.txt")
	if err := os.WriteFile(inputPath, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName: "demo", ScenarioDir: scenarioDir,
		ArtifactRoot:             filepath.Join(t.TempDir(), "cache"),
		DescriptorSnapshotDigest: "descriptor:test", ExecutionConfigurationDigest: "config:test",
	}
	phase := staticDef(phasespkg.Name("structure"))
	phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"input.txt"}}
	before, ok := phasecacheidentity.Identity(env, phase, nil)
	if !ok {
		t.Fatal("pre-execution cache identity unavailable")
	}
	if err := os.WriteFile(inputPath, []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, ok := phasecacheidentity.Identity(env, phase, nil)
	if !ok {
		t.Fatal("post-edit cache identity unavailable")
	}
	store := phasecache.New(env.EffectivePhaseCacheRoot())
	seed := phasespkg.ExecutionResult{Name: "structure", Status: phaseStatusPassed}
	for key, runID := range map[string]string{phasecache.Key(before): "before-run", phasecache.Key(after): "after-run"} {
		if err := store.Save(key, runID, seed); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(inputPath, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	phase.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		close(started)
		<-release
		return phasespkg.RunReport{Err: errors.New("different audited verdict")}
	}
	runLogDir := t.TempDir()
	type auditExecution struct {
		results []PhaseExecutionResult
		failed  bool
	}
	done := make(chan auditExecution, 1)
	go func() {
		results, failed, _ := (&SuiteOrchestrator{phaseTimeout: 5 * time.Second}).runSelectedPhasesWithRunID(
			context.Background(), env, runnability.RunContext{}, "audit-run", runLogDir,
			[]phasespkg.Definition{phase}, nil, false, nil, nil, nil,
		)
		done <- auditExecution{results: results, failed: failed}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("audit phase did not start")
	}
	if err := os.WriteFile(inputPath, []byte("after"), 0o644); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	select {
	case got := <-done:
		if len(got.results) != 1 || !got.results[0].CacheAudit || got.results[0].CacheAuditMismatch {
			t.Fatalf("changed-input audit result = failed:%t results:%+v, want an inconclusive audit without mismatch", got.failed, got.results)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("audit phase did not finish")
	}
	for label, identity := range map[string]phasecache.Identity{"pre-execution": before, "post-edit": after} {
		entry, found, err := store.Load(phasecache.Key(identity))
		if err != nil {
			t.Fatal(err)
		}
		if !found || entry.Phase.Status != phaseStatusPassed {
			t.Fatalf("%s cache entry was changed/demoted after incomparable audit: found=%t entry=%+v", label, found, entry)
		}
	}
}

func TestPrunedPhaseCacheEntryRecomputesIdenticalVerdict(t *testing.T) {
	t.Setenv("TEST_GENIE_PHASE_CACHE_AUDIT_PERCENT", "0")
	scenarioDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(scenarioDir, "input.txt"), []byte("stable"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := workspacepkg.Environment{
		ScenarioName:                 "demo",
		ScenarioDir:                  scenarioDir,
		ArtifactRoot:                 scenarioDir,
		DescriptorSnapshotDigest:     "descriptor:test",
		ExecutionConfigurationDigest: "config:test",
	}
	phase := staticDef(phasespkg.Name("structure"))
	phase.Determinism = phasespkg.Determinism{Default: "file-determined", Inputs: []string{"**"}}
	identity, ok := phasecacheidentity.Identity(env, phase, nil)
	if !ok {
		t.Fatal("phase should be cache eligible")
	}
	expected := phasespkg.ExecutionResult{Name: "structure", Status: "failed", Findings: []*architecturev1.ArchitectureFinding{{Code: "stable-finding"}}}
	store := phasecache.New(env.ArtifactRoot)
	if err := store.Save(phasecache.Key(identity), "source-run", expected); err != nil {
		t.Fatal(err)
	}
	cached := phasecacheidentity.Load("", env, "cached-run", filepath.Join(t.TempDir(), "cached.log"), phase, nil)
	if !cached.Found {
		t.Fatal("expected the seeded cache entry to load")
	}

	pruned, err := store.Prune(context.Background(), phasecache.PrunePolicy{MaxBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned.DeletedEntries) != 1 {
		t.Fatalf("prune result = %+v", pruned)
	}
	if lookup := phasecacheidentity.Load("", env, "recompute-run", filepath.Join(t.TempDir(), "recompute.log"), phase, nil); lookup.Found {
		t.Fatal("evicted entry must become a cache miss")
	}

	recomputed := phasespkg.ExecutionResult{Name: "structure", Status: "failed", Findings: []*architecturev1.ArchitectureFinding{{Code: "stable-finding"}}}
	if !phasecache.Equivalent(cached.Result, recomputed) {
		t.Fatalf("recomputed verdict differs from cached verdict: cached=%+v recomputed=%+v", cached.Result, recomputed)
	}
}

func TestPrepareExecutionRebasesAdmissionIdentityBeforeExecution(t *testing.T) {
	tests := []struct {
		name   string
		queued bool
	}{
		{name: "immediate request uses current plan", queued: false},
		{name: "queued request uses current plan", queued: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			createScenarioLayout(t, root, "demo")
			o, err := NewSuiteOrchestrator(root)
			if err != nil {
				t.Fatalf("NewSuiteOrchestrator: %v", err)
			}

			const runID = "20260827-queued-rebase"
			request := SuiteExecutionRequest{
				ScenarioName:                 "demo",
				RunID:                        runID,
				CaptureProfile:               "baseline",
				DiagnosticsPreset:            "full",
				Preset:                       "comprehensive",
				ResolvedPhases:               []string{"structure"},
				AdmissionTreeDigest:          "stale-tree",
				AdmissionPhaseSetDigest:      "stale-phase-set",
				AdmissionDescriptorDigest:    "stale-descriptor",
				AdmissionConfigurationDigest: "stale-configuration",
				AdmissionQueued:              tt.queued,
			}
			prepared, err := o.prepareExecution(context.Background(), request)
			if err != nil {
				t.Fatalf("prepareExecution: %v", err)
			}
			if prepared.request.AdmissionTreeDigest == "stale-tree" || prepared.request.AdmissionPhaseSetDigest == "stale-phase-set" || prepared.request.AdmissionDescriptorDigest == "stale-descriptor" || prepared.request.AdmissionConfigurationDigest == "stale-configuration" {
				t.Fatalf("queued request retained stale admission identity: %+v", prepared.request)
			}
			if len(prepared.plan.Selected) <= 1 {
				t.Fatalf("rebased plan selected %d phases, want current comprehensive selection", len(prepared.plan.Selected))
			}
			if prepared.env.RunID != runID || prepared.env.CaptureProfile != "baseline" || prepared.env.DiagnosticsPreset != "full" {
				t.Fatalf("queued rebase dropped execution environment: %+v", prepared.env)
			}
			foundWarning := false
			for _, warning := range prepared.result.Warnings {
				if strings.Contains(warning, "admission identity changed before execution") {
					foundWarning = true
					break
				}
			}
			if !foundWarning {
				t.Fatalf("rebased result warnings = %v, want queued rebase warning", prepared.result.Warnings)
			}
		})
	}
}

type adaptivePlanResolverFunc func(context.Context, SuiteExecutionRequest) (AdaptivePlanResolution, error)

func (fn adaptivePlanResolverFunc) ResolveAdaptivePlan(ctx context.Context, req SuiteExecutionRequest) (AdaptivePlanResolution, error) {
	return fn(ctx, req)
}

func TestPrepareExecutionReplansAdaptivePresetAfterAdmissionDrift(t *testing.T) {
	root := t.TempDir()
	createScenarioLayout(t, root, "demo")
	o, err := NewSuiteOrchestrator(root)
	if err != nil {
		t.Fatalf("NewSuiteOrchestrator: %v", err)
	}
	called := false
	o.SetAdaptivePlanResolver(adaptivePlanResolverFunc(func(_ context.Context, req SuiteExecutionRequest) (AdaptivePlanResolution, error) {
		called = true
		if req.Preset != "quick" || len(req.ResolvedPhases) != 0 {
			t.Fatalf("resolver received stale selection: preset=%q resolved=%v", req.Preset, req.ResolvedPhases)
		}
		return AdaptivePlanResolution{
			ResolvedPhases:                      []string{"structure"},
			PredictedPhaseDurationsMilliseconds: map[string]int64{"structure": 12000},
		}, nil
	}))

	prepared, err := o.prepareExecution(context.Background(), SuiteExecutionRequest{
		ScenarioName:                 "demo",
		Preset:                       "quick",
		ResolvedPhases:               []string{"unit"},
		AdmissionTreeDigest:          "stale-tree",
		AdmissionPhaseSetDigest:      "stale-phase-set",
		AdmissionDescriptorDigest:    "stale-descriptor",
		AdmissionConfigurationDigest: "stale-configuration",
	})
	if err != nil {
		t.Fatalf("prepareExecution: %v", err)
	}
	if !called {
		t.Fatal("adaptive planner was not called after admission drift")
	}
	if prepared.request.Preset != "quick" || len(prepared.request.ResolvedPhases) != 1 || prepared.request.ResolvedPhases[0] != "structure" {
		t.Fatalf("rebased request = %+v, want quick with freshly resolved structure phase", prepared.request)
	}
	if got := prepared.request.PredictedPhaseDurationsMilliseconds["structure"]; got != 12000 {
		t.Fatalf("rebased estimate = %d, want 12000ms", got)
	}
}

func TestAppendPhaseCacheFindingNamesPhaseAndCapability(t *testing.T) {
	result := PhaseExecutionResult{PhasePresentation: &commonv1.PhasePresentation{FocusCapabilityId: "endpoint_proof"}}
	appendPhaseCacheFinding(&result, "demo", "proto", "test_genie.phase_cache_audit_mismatch", "cache mismatch")
	if len(result.Findings) != 1 || result.Findings[0].Code != "test_genie.phase_cache_audit_mismatch" {
		t.Fatalf("findings = %+v", result.Findings)
	}
	if !strings.Contains(result.Findings[0].Message, "phase proto capability endpoint_proof") || result.FindingsSummary.GetWarnings() != 1 {
		t.Fatalf("finding attribution = %+v summary=%+v", result.Findings[0], result.FindingsSummary)
	}
}

type stubRequirementsSyncer struct {
	calls         int
	snapshotCalls int
	last          reqsync.SyncInput
	err           error
	outcome       *reqsync.SyncOutcome
}

func TestCompactTerminalSnapshotDropsDetailedPhasePayloads(t *testing.T) {
	result := &SuiteExecutionResult{Phases: []PhaseExecutionResult{{
		Name: "security", Status: "failed", DurationSeconds: 3,
		Classification: "missing_dependency", ClassificationSource: phasespkg.ClassificationSourceProvider,
		Observations: []phasespkg.Observation{phasespkg.NewErrorObservation("large observation")},
		Findings:     []*architecturev1.ArchitectureFinding{{Code: "detailed.finding"}},
		LogPath:      "coverage/logs/security.log",
	}}}
	compact := CompactTerminalSnapshot(result)
	if compact == result || len(compact.Phases) != 1 {
		t.Fatalf("compact snapshot = %+v", compact)
	}
	phase := compact.Phases[0]
	if phase.LogPath != "" || len(phase.Observations) != 0 || len(phase.Findings) != 0 || phase.Metrics != nil {
		t.Fatalf("snapshot retained detailed phase payload: %+v", phase)
	}
	if phase.ObservationCount == nil || *phase.ObservationCount != 1 {
		t.Fatalf("snapshot observation count = %v, want 1", phase.ObservationCount)
	}
	if phase.Name != "security" || phase.Status != "failed" || phase.DurationSeconds != 3 || phase.ClassificationSource != phasespkg.ClassificationSourceProvider {
		t.Fatalf("snapshot lost compact phase summary: %+v", phase)
	}
}

func TestObservationCountPresenceSurvivesCompactionSummaryAndManifest(t *testing.T) {
	unknown := PhaseExecutionResult{Name: "unit", Status: phaseStatusPassed}
	compact := CompactTerminalSnapshot(&SuiteExecutionResult{Phases: []PhaseExecutionResult{unknown}})
	if compact.Phases[0].ObservationCount != nil {
		t.Fatalf("legacy compact phase became known zero: %+v", compact.Phases[0])
	}
	if got := SummarizePhases([]PhaseExecutionResult{unknown}); got.ObservationCount != nil {
		t.Fatalf("summary of unknown phase count = %v, want unknown", got.ObservationCount)
	}
	zero := uint32(0)
	knownZero := PhaseExecutionResult{Name: "unit", Status: phaseStatusPassed, ObservationCount: &zero}
	if got := SummarizePhases([]PhaseExecutionResult{knownZero}); got.ObservationCount == nil || *got.ObservationCount != 0 {
		t.Fatalf("known zero summary = %v, want present zero", got.ObservationCount)
	}
	if got := SummarizePhases([]PhaseExecutionResult{knownZero, unknown}); got.ObservationCount != nil {
		t.Fatalf("mixed known and unknown total = %v, want unknown", got.ObservationCount)
	}

	scenarioDir := t.TempDir()
	runID := "unknown-observation-count"
	runDir := sharedartifacts.RunDir(scenarioDir, runID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sharedartifacts.RunFindingsArtifactPath(scenarioDir, runID), []byte(`{"phases":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeEvidenceManifest(scenarioDir, runID, "demo", SuiteVerdictPass, time.Now(), []phaseResultView{{Name: "unit", Status: phaseStatusPassed}}); err != nil {
		t.Fatalf("write evidence manifest: %v", err)
	}
	manifest, err := executionevidence.ReadManifest(runDir)
	if err != nil {
		t.Fatalf("read evidence manifest: %v", err)
	}
	if manifest.Phases[0].ObservationCount != nil {
		t.Fatalf("manifest turned unknown phase count into zero: %v", *manifest.Phases[0].ObservationCount)
	}
}

func TestFreshPhaseWithNoObservationsRecordsKnownZero(t *testing.T) {
	phase := staticDef(phasespkg.Name("unit"))
	phase.Runner = func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		return phasespkg.RunReport{}
	}
	results, failed, _ := (&SuiteOrchestrator{phaseTimeout: time.Second}).runSelectedPhasesWithRunID(
		context.Background(), workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()},
		runnability.RunContext{}, "empty-observations", t.TempDir(), []phasespkg.Definition{phase}, nil, false, nil, nil, nil,
	)
	if failed || len(results) != 1 || results[0].ObservationCount == nil || *results[0].ObservationCount != 0 {
		t.Fatalf("fresh zero-observation phase = failed:%t results:%+v", failed, results)
	}
}

func TestFinalizeRunRecordPersistsCanonicalTerminalSnapshot(t *testing.T) {
	dir := t.TempDir()
	runID := "20260710-142937-ae6a753e"
	started := time.Now().UTC().Add(-12 * time.Second).Truncate(time.Second)
	completed := started.Add(12 * time.Second)
	idx := sharedruns.NewIndex(dir)
	if err := idx.Append(sharedruns.RunRecord{
		RunID: runID, Scenario: "demo", StartedAt: started, Status: sharedruns.StatusInProgress,
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	result := &SuiteExecutionResult{
		RunID: runID, ScenarioName: "demo", StartedAt: started, CompletedAt: completed,
		Success: false, Verdict: SuiteVerdictFail, PlannedPhases: []string{"unit"},
		Phases: []PhaseExecutionResult{{Name: "unit", Status: "failed", DurationSeconds: 12, Observations: []phasespkg.Observation{phasespkg.NewErrorObservation("failure 1"), phasespkg.NewErrorObservation("failure 2"), phasespkg.NewErrorObservation("failure 3")}}},
	}
	(&SuiteOrchestrator{}).finalizeRunRecord(dir, runID, result, []phaseResultView{{
		Name: "unit", Status: "failed", DurationSeconds: 12,
	}})

	rec, err := idx.Find(runID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if rec.Status != sharedruns.StatusFailed || len(rec.Phases) != 1 {
		t.Fatalf("terminal index = %+v", rec)
	}
	snapshot, err := idx.ReadTerminalSnapshot(runID)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	var persisted SuiteExecutionResult
	if err := json.Unmarshal(snapshot.Result, &persisted); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if persisted.RunID != runID || len(persisted.Phases) != 1 || persisted.Phases[0].DurationSeconds != 12 {
		t.Fatalf("persisted terminal result = %+v", persisted)
	}
	if persisted.Phases[0].ObservationCount == nil || *persisted.Phases[0].ObservationCount != 3 || len(persisted.Phases[0].Observations) != 0 {
		t.Fatalf("persisted phase summary should retain count only: %+v", persisted.Phases[0])
	}
}

func TestWriteArtifactCatalogUsesCapturedDescriptorEvidenceKinds(t *testing.T) { // [REQ:TESTGENIE-TYPED-EVIDENCE-P0]
	dir := t.TempDir()
	runID := "run-artifacts"
	snapshot, err := sharedruns.NewDescriptorSnapshot([]sharedruns.PhaseDescriptorSnapshot{{
		Phase: "future-visual", EvidenceKinds: []string{sharedartifacts.ArtifactKindScreenshot},
		Applicability: sharedruns.ApplicabilityDecisionSnapshot{Status: "applies", Planned: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := sharedruns.WriteDescriptorSnapshot(dir, runID, snapshot); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(sharedartifacts.RunUISmokePagesDir(dir, runID), "home", "screenshot.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeArtifactCatalog(dir, runID, time.Unix(100, 0)); err != nil {
		t.Fatalf("writeArtifactCatalog: %v", err)
	}
	catalog, err := sharedartifacts.ReadArtifactCatalog(dir, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Artifacts) != 1 || catalog.Artifacts[0].ProducingPhase != "future-visual" {
		t.Fatalf("catalog = %+v", catalog)
	}
}

func (s *stubRequirementsSyncer) Sync(ctx context.Context, input reqsync.SyncInput) (*reqsync.SyncOutcome, error) {
	s.calls++
	s.last = input
	return s.outcome, s.err
}

func (s *stubRequirementsSyncer) Snapshot(ctx context.Context, input reqsync.SyncInput) (*reqsync.SyncOutcome, error) {
	s.snapshotCalls++
	s.last = input
	return s.outcome, s.err
}

func createScenarioLayout(t *testing.T, root, name string) string {
	t.Helper()
	scenarioDir := filepath.Join(root, name)
	requiredDirs := []string{
		"api",
		"cli",
		"requirements",
		"ui",
		"docs",
		"test",
		"bas",
		filepath.Join("bas", "cases"),
		".vrooli",
	}
	for _, rel := range requiredDirs {
		if err := os.MkdirAll(filepath.Join(scenarioDir, rel), 0o755); err != nil {
			t.Fatalf("failed to create required directory %s: %v", rel, err)
		}
	}
	apiEntryPoint := filepath.Join(scenarioDir, "api", "main.go")
	if err := os.WriteFile(apiEntryPoint, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("failed to seed api/main.go: %v", err)
	}
	goMod := filepath.Join(scenarioDir, "api", "go.mod")
	if err := os.WriteFile(goMod, []byte("module "+name+"\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("failed to seed api/go.mod: %v", err)
	}
	manifest := fmt.Sprintf(`{"service":{"name":"%s"},"cli":{"enabled":true,"command":"%s","adapter":{"kind":"go_module","module_dir":"cli"},"source_build":{"kind":"go_module"},"invoke":{"kind":"installed_command","command":"%s"},"freshness":{"inputs":["cli/**",".vrooli/service.json"]}},"lifecycle":{"health":{"checks":[{"name":"api"}]}}}`, name, name, name)
	manifestPath := filepath.Join(scenarioDir, ".vrooli", "service.json")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatalf("failed to write manifest: %v", err)
	}
	indexPath := filepath.Join(scenarioDir, "requirements", "index.json")
	if err := os.WriteFile(indexPath, []byte(`{"imports":["01-internal-orchestrator/module.json"]}`), 0o644); err != nil {
		t.Fatalf("failed to seed requirements index: %v", err)
	}
	moduleDir := filepath.Join(scenarioDir, "requirements", "01-internal-orchestrator")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("failed to create module dir: %v", err)
	}
	module := `{
  "_metadata": {"module_name":"Sample"},
  "requirements": [
    {
      "id": "REQ-1",
      "title": "Seed requirement",
      "criticality": "P0",
      "status": "planned",
      "validation": [{"type":"test","ref":"test/sample.sh"}]
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(moduleDir, "module.json"), []byte(module), 0o644); err != nil {
		t.Fatalf("failed to seed module.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cli", "go.mod"), []byte("module "+name+"/cli\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("failed to seed scenario CLI module: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cli", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("failed to seed scenario CLI source: %v", err)
	}
	playbookRegistry := fmt.Sprintf(`{"scenario":"%s","playbooks":[]}`, name)
	registryPath := filepath.Join(scenarioDir, "bas", "registry.json")
	if err := os.WriteFile(registryPath, []byte(playbookRegistry), 0o644); err != nil {
		t.Fatalf("failed to seed playbook registry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "README.md"), []byte("# README\n"), 0o644); err != nil {
		t.Fatalf("failed to seed README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "PRD.md"), []byte("# PRD\n"), 0o644); err != nil {
		t.Fatalf("failed to seed PRD: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "Makefile"), []byte("all:\n\techo ok\n"), 0o644); err != nil {
		t.Fatalf("failed to seed Makefile: %v", err)
	}
	testingConfig := filepath.Join(scenarioDir, ".vrooli", "testing.json")
	if err := os.WriteFile(testingConfig, []byte(`{"structure":{"ui_smoke":{"enabled":false}}}`), 0o644); err != nil {
		t.Fatalf("failed to seed testing config: %v", err)
	}
	return scenarioDir
}

func stubRuntimePhaseRunners(t *testing.T, orchestrator *SuiteOrchestrator) {
	t.Helper()
	noOp := func(ctx context.Context, env workspacepkg.Environment, logWriter io.Writer) phasespkg.RunReport {
		return phasespkg.RunReport{}
	}
	// Provider-backed phases are covered in the phase package. Orchestration
	// tests replace every discovered runner and install test-only readiness, so
	// a future provider phase needs no fixture registration and a minimal fake
	// scenario never depends on live provider APIs or host lifecycle commands.
	for _, spec := range orchestrator.catalog.All() {
		spec.Runner = noOp
		spec.Delegated = nil
		orchestrator.catalog.Register(spec)
	}
	stubProviderReadiness(t, orchestrator)
}

// Execute orchestration tests exercise phase selection and scheduling with
// temporary scenarios. Their provider readiness must stay in-process too: the
// default manager can invoke `vrooli scenario start` when a provider probe
// fails, which would mutate the developer's running scenario during `go test`.
func stubProviderReadiness(t *testing.T, orchestrator *SuiteOrchestrator) {
	t.Helper()
	orchestrator.readiness = &providerreadiness.Manager{
		Probe: func(context.Context, providerreadiness.Input) (providerreadiness.ProbeResult, error) {
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
		},
		Lifecycle: rejectingTestProviderLifecycle{t: t},
	}
}

type rejectingTestProviderLifecycle struct{ t *testing.T }

func (l rejectingTestProviderLifecycle) Start(context.Context, string, io.Writer) error {
	l.t.Errorf("provider lifecycle start must not run in orchestration unit tests")
	return errors.New("provider lifecycle start is forbidden in orchestration unit tests")
}

func (l rejectingTestProviderLifecycle) Restart(context.Context, string, io.Writer) error {
	l.t.Errorf("provider lifecycle restart must not run in orchestration unit tests")
	return errors.New("provider lifecycle restart is forbidden in orchestration unit tests")
}

func TestDiscoverPhaseDefinitionsIgnoresScenarioLocalScripts(t *testing.T) {
	testDir := t.TempDir()
	phaseDir := filepath.Join(testDir, "phases")
	if err := os.MkdirAll(phaseDir, 0o755); err != nil {
		t.Fatalf("create phase dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(phaseDir, "test-unit.sh"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write script phase: %v", err)
	}

	orchestrator := &SuiteOrchestrator{phaseTimeout: time.Minute}
	defs, err := orchestrator.discoverPhaseDefinitions(workspacepkg.Environment{CoverageDir: testDir})
	if err != nil {
		t.Fatalf("discover phases: %v", err)
	}
	if len(defs) != 0 {
		t.Fatalf("script phases must be ignored, got %d definitions: %#v", len(defs), defs)
	}
}

func TestSuiteOrchestratorExecutesPhases(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] orchestrator runs catalog phases", func(t *testing.T) {
		root := t.TempDir()
		createScenarioLayout(t, root, "demo")
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})
		stubPhaseCommandExecutor(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) error {
			// Unknown command check expects failure for unknown commands
			if len(args) > 0 && strings.HasPrefix(args[0], "__test_genie") {
				return fmt.Errorf("unknown command: %s", args[0])
			}
			return nil
		})
		stubPhaseCommandCapture(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) (string, error) {
			switch {
			case isAPIHealthCommand(name, args):
				return apiHealthStubOutput(args[2]), nil
			case isDependencyHealthCommand(name, args):
				return dependencyHealthStubOutput(args[1]), nil
			case strings.Contains(name, filepath.Join("cli", "demo")) && len(args) > 0 && args[0] == "version":
				return "demo version 1.0.0", nil
			case strings.Contains(name, filepath.Join("cli", "test-genie")) && len(args) > 0 && args[0] == "version":
				return "test-genie version 1.0.0", nil
			default:
				return "", nil
			}
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		futurePhase := phasespkg.Name("future-provider-fixture")
		orchestrator.catalog.Register(phasespkg.Spec{
			Name: futurePhase,
			Runner: func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
				return phasespkg.RunReport{}
			},
		})
		stubRuntimePhaseRunners(t, orchestrator)

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			UIURL:        "http://127.0.0.1:1",
			APIURL:       "http://127.0.0.1:2",
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if !result.Success {
			t.Fatalf("expected success, got failure: %#v", result)
		}
		// Derive expectations from the execution plan so descriptor applicability
		// changes, such as search applying only to search-enabled scenarios, do
		// not require a hand-maintained fixture list.
		expected := append([]string(nil), result.PlannedPhases...)
		futurePlanned := false
		for _, name := range expected {
			if name == futurePhase.String() {
				futurePlanned = true
				break
			}
		}
		if !futurePlanned {
			t.Fatalf("synthetic phase %q was not planned; orchestration fixtures must accept catalog extensions without registration", futurePhase)
		}
		if len(result.Phases) != len(expected) {
			t.Fatalf("expected %d phases, got %d", len(expected), len(result.Phases))
		}
		for _, phase := range result.Phases {
			if phase.Status != "passed" {
				t.Fatalf("phase %s expected passed, got %s", phase.Name, phase.Status)
			}
			if phase.LogPath == "" {
				t.Fatalf("phase %s missing log path", phase.Name)
			}
		}
		actualNames := make([]string, len(result.Phases))
		for i, p := range result.Phases {
			actualNames[i] = p.Name
		}
		for i, name := range expected {
			if result.Phases[i].Name != name {
				t.Fatalf("expected phase %d to be %s but got %s (actual=%v)", i, name, result.Phases[i].Name, actualNames)
			}
		}
	})
}

func TestBuildWarningSummaryGroupsWarningObservationsByPhase(t *testing.T) {
	results := []PhaseExecutionResult{
		{
			Name:    "structure",
			LogPath: "coverage/logs/run/structure.log",
			Observations: []phasespkg.Observation{
				phasespkg.NewSuccessObservation("structure passed"),
				phasespkg.NewWarningObservation("starter Device Control registry is empty"),
			},
		},
		{
			Name:    "performance",
			LogPath: "coverage/logs/run/performance.log",
			Observations: []phasespkg.Observation{
				phasespkg.NewWarningObservation("seo: 82% below warning threshold 90%"),
				phasespkg.NewInfoObservation("lighthouse artifact written"),
			},
		},
	}

	summary := BuildWarningSummary("20251208-151044-warnsum0", results)
	if summary.Total != 2 {
		t.Fatalf("expected two warnings, got %#v", summary)
	}
	if len(summary.Phases) != 2 {
		t.Fatalf("expected two phase groups, got %#v", summary.Phases)
	}
	if summary.Phases[0].Name != "structure" || summary.Phases[0].Count != 1 {
		t.Fatalf("unexpected first phase summary: %#v", summary.Phases[0])
	}
	warning := summary.Phases[1].Warnings[0]
	if warning.Message != "seo: 82% below warning threshold 90%" {
		t.Fatalf("unexpected warning message: %#v", warning)
	}
	if warning.Source != "observation" {
		t.Fatalf("expected observation source, got %q", warning.Source)
	}
	if warning.LogPath != "coverage/logs/run/performance.log" {
		t.Fatalf("expected log path to be copied, got %q", warning.LogPath)
	}
	if warning.ArtifactPath != filepath.Join("coverage", "runs", "20251208-151044-warnsum0", "phase-results", "performance.json") {
		t.Fatalf("expected artifact path, got %q", warning.ArtifactPath)
	}
}

func TestSuiteOrchestratorPreviewExecutionUsesConfiguredTimeouts(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-PREVIEW-P0] preview reflects selected phases and timeout overrides", func(t *testing.T) {
		root := t.TempDir()
		scenarioDir := createScenarioLayout(t, root, "demo")
		testingConfig := `{
  "phases": {
    "unit": {"timeout": "25s"},
    "performance": {"enabled": false}
  },
  "presets": {
    "focused": ["unit", "performance"],
    "architecture-audit": ["performance"]
  }
}`
		if err := os.WriteFile(filepath.Join(scenarioDir, ".vrooli", "testing.json"), []byte(testingConfig), 0o644); err != nil {
			t.Fatalf("failed to write testing config: %v", err)
		}

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}

		preview, err := orchestrator.PreviewExecution(SuiteExecutionRequest{
			ScenarioName: "demo",
			Preset:       "focused",
		})
		if err != nil {
			t.Fatalf("preview failed: %v", err)
		}
		if preview.PresetUsed != "focused" {
			t.Fatalf("expected preset to be preserved, got %q", preview.PresetUsed)
		}
		if len(preview.Phases) != 1 {
			t.Fatalf("expected disabled phase to be omitted, got %#v", preview.Phases)
		}
		if preview.Phases[0].Name != "unit" {
			t.Fatalf("expected unit phase, got %#v", preview.Phases[0])
		}
		disabled, ok := plannedPhase(preview.OmittedPhases, "performance")
		if !ok || len(disabled.OmissionReasons) != 1 || disabled.OmissionReasons[0] != "scenario_config_disabled" {
			t.Fatalf("expected scenario-disabled omission, got %#v", preview.OmittedPhases)
		}

		if reasons := preview.Phases[0].SelectionReasons; len(reasons) != 1 || reasons[0] != "preset_selection" {
			t.Fatalf("expected preset selection reason, got %v", reasons)
		}
		if preview.Phases[0].TimeoutSeconds != 25 {
			t.Fatalf("expected configured timeout 25s, got %d", preview.Phases[0].TimeoutSeconds)
		}
		_, err = orchestrator.PreviewExecution(SuiteExecutionRequest{
			ScenarioName: "demo",
			Preset:       "focused",
			Skip:         []string{"unit"},
		})
		if !shared.IsValidationError(err) || !strings.Contains(err.Error(), "Phase 'unit' was skipped by request.") {
			t.Fatalf("empty selection must identify its skip, got %v", err)
		}
		_, err = orchestrator.PreviewExecution(SuiteExecutionRequest{
			ScenarioName: "demo",
			Preset:       "architecture-audit",
		})
		if !shared.IsValidationError(err) || !strings.Contains(err.Error(), "has no enabled, applicable phases") {
			t.Fatalf("filtered preset must fail closed instead of inheriting the default, got %v", err)
		}
		_, err = orchestrator.PreviewExecution(SuiteExecutionRequest{
			ScenarioName: "demo",
			Phases:       []string{"performance"},
		})
		if !shared.IsValidationError(err) || !strings.Contains(err.Error(), "phase 'performance' is disabled in .vrooli/testing.json") {
			t.Fatalf("expected the requested phase to name its configuration block, got %v", err)
		}
	})
}

func TestSuiteOrchestratorPreviewExecutionAppliesDescriptorApplicability(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-PREVIEW-P0] descriptor phase is omitted when target is not applicable", func(t *testing.T) {
		repoRoot := t.TempDir()
		root := filepath.Join(repoRoot, "scenarios")
		createScenarioLayout(t, root, "demo")
		writeTestGenieDescriptor(t, root, "unit-health", testPhaseDescriptor("unit-health", "unit", `"applicability":{"default":"applies"}`))
		writeTestGenieDescriptor(t, root, "search-hub", searchDescriptor("search-hub"))

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}

		preview, err := orchestrator.PreviewExecution(SuiteExecutionRequest{ScenarioName: "demo"})
		if err != nil {
			t.Fatalf("preview failed: %v", err)
		}
		if hasPlannedPhase(preview.Phases, "search") {
			t.Fatalf("search phase should not be selected for non-search target: %#v", preview.Phases)
		}
		search, ok := plannedPhase(preview.NotApplicablePhases, "search")
		if !ok {
			t.Fatalf("search phase should be reported as not applicable: %#v", preview.NotApplicablePhases)
		}
		if search.ApplicabilityStatus != "not_applicable" {
			t.Fatalf("search applicability = %q, want not_applicable", search.ApplicabilityStatus)
		}
	})

	t.Run("[REQ:TESTGENIE-ORCH-PREVIEW-P0] descriptor phase is selected when target applicability matches", func(t *testing.T) {
		repoRoot := t.TempDir()
		root := filepath.Join(repoRoot, "scenarios")
		scenarioDir := createScenarioLayout(t, root, "demo")
		if err := os.WriteFile(filepath.Join(scenarioDir, ".vrooli", "search.json"), []byte(`{"enabled":true}`), 0o644); err != nil {
			t.Fatalf("failed to seed search config: %v", err)
		}
		writeTestGenieDescriptor(t, root, "unit-health", testPhaseDescriptor("unit-health", "unit", `"applicability":{"default":"applies"}`))
		writeTestGenieDescriptor(t, root, "search-hub", searchDescriptor("search-hub"))

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}

		preview, err := orchestrator.PreviewExecution(SuiteExecutionRequest{ScenarioName: "demo"})
		if err != nil {
			t.Fatalf("preview failed: %v", err)
		}
		search, ok := plannedPhase(preview.Phases, "search")
		if !ok {
			t.Fatalf("search phase should be selected for search target: %#v", preview.Phases)
		}
		if search.ApplicabilityStatus != "applies" {
			t.Fatalf("search applicability = %q, want applies", search.ApplicabilityStatus)
		}
		if search.ProviderReadiness != "required_when_applicable" {
			t.Fatalf("provider readiness = %q, want required_when_applicable", search.ProviderReadiness)
		}
	})
}

func TestSuiteOrchestratorPreviewRespectsLaunchVideoMediaTargetApplicability(t *testing.T) {
	repoRoot := t.TempDir()
	scenariosRoot := filepath.Join(repoRoot, "scenarios")
	imageToolsDir := createScenarioLayout(t, scenariosRoot, "image-tools")
	promptManagerDir := createScenarioLayout(t, scenariosRoot, "prompt-manager")
	writeTestGenieDescriptor(t, scenariosRoot, "unit-health", testPhaseDescriptor("unit-health", "unit", `"applicability":{"default":"applies"}`))
	packOrderPath := filepath.Join(promptManagerDir, "store", "skills", "_pack-order.json")
	if err := os.MkdirAll(filepath.Dir(packOrderPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packOrderPath, []byte(`{"activePacks":["fixture"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureSkill := filepath.Join(promptManagerDir, "store", "skills", "packs", "fixture", "test", "skill.json")
	if err := os.MkdirAll(filepath.Dir(fixtureSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixtureSkill, []byte(`{"id":"test"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	descriptorPath := filepath.Join(sourceRepoRoot(), "scenarios", "prompt-manager", ".vrooli", "test-genie-launch-video-media.json")
	descriptor, err := os.ReadFile(descriptorPath)
	if err != nil {
		t.Fatalf("read launch-video-media provider descriptor: %v", err)
	}
	writeTestGenieDescriptor(t, scenariosRoot, "prompt-manager", string(descriptor))

	marker := "store/skills/packs/core/launch-video/scripts/test_production_gate_corpus.py"
	markerPath := filepath.Join(promptManagerDir, filepath.FromSlash(marker))
	if err := os.MkdirAll(filepath.Dir(markerPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(markerPath, []byte("package fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(imageToolsDir, filepath.FromSlash(marker))) {
		t.Fatal("image-tools fixture unexpectedly has prompt-manager's launch-video marker")
	}

	orchestrator, err := NewSuiteOrchestrator(scenariosRoot)
	if err != nil {
		t.Fatalf("create suite orchestrator: %v", err)
	}

	imageTools, err := orchestrator.PreviewExecution(SuiteExecutionRequest{ScenarioName: "image-tools", Preset: "comprehensive"})
	if err != nil {
		t.Fatalf("preview image-tools suite: %v", err)
	}
	if hasPlannedPhase(imageTools.Phases, "launch-video-media") {
		t.Fatal("image-tools selected the prompt-manager-only launch-video-media phase")
	}
	notApplicable, ok := plannedPhase(imageTools.NotApplicablePhases, "launch-video-media")
	if !ok || notApplicable.ApplicabilityStatus != "not_applicable" {
		t.Fatalf("image-tools phase result = %#v, want explicit not_applicable", notApplicable)
	}

	promptManager, err := orchestrator.PreviewExecution(SuiteExecutionRequest{
		ScenarioName: "prompt-manager",
		Phases:       []string{"launch-video-media"},
	})
	if err != nil {
		t.Fatalf("preview explicit prompt-manager media phase: %v", err)
	}
	selected, ok := plannedPhase(promptManager.Phases, "launch-video-media")
	if !ok || selected.ApplicabilityStatus != "applies" {
		t.Fatalf("prompt-manager phase result = %#v, want selected and applicable", selected)
	}
}

func TestSuiteOrchestratorPlansBrowserPhasesForUISurfaces(t *testing.T) {
	scenariosRoot := filepath.Join(sourceRepoRoot(), "scenarios")
	root := filepath.Join(t.TempDir(), "scenarios")
	for _, provider := range []string{"ui-health", "workflow-health", "performance-health"} {
		path := filepath.Join(scenariosRoot, provider, ".vrooli", "test-genie.json")
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeTestGenieDescriptor(t, root, provider, string(body))
	}
	const apiOnly = `{"service":{"name":"demo"},"ports":{"api":{"env_var":"API_PORT"}}}`
	const declaredUI = `{"service":{"name":"demo"},"ports":{"api":{"env_var":"API_PORT"},"ui":{"env_var":"UI_PORT"}}}`
	for _, tc := range []struct {
		name     string
		manifest string
		uiDir    bool
		uiURL    string
		wantUI   bool
	}{
		{name: "API only", manifest: apiOnly},
		{name: "declared UI", manifest: declaredUI, wantUI: true},
		{name: "UI source", manifest: apiOnly, uiDir: true, wantUI: true},
		{name: "explicit UI URL", manifest: apiOnly, uiURL: "http://127.0.0.1:1", wantUI: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := createScenarioLayout(t, root, "demo")
			if err := os.WriteFile(filepath.Join(dir, ".vrooli", "service.json"), []byte(tc.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			if !tc.uiDir {
				if err := os.Remove(filepath.Join(dir, "ui")); err != nil {
					t.Fatal(err)
				}
			}
			o, err := NewSuiteOrchestrator(root)
			if err != nil {
				t.Fatal(err)
			}
			req := SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", UIURL: tc.uiURL}
			preview, err := o.PreviewExecution(req)
			if err != nil {
				t.Fatal(err)
			}
			for _, phase := range []string{"experience", "workflow"} {
				if hasPlannedPhase(preview.Phases, phase) != tc.wantUI || hasPlannedPhase(preview.NotApplicablePhases, phase) == tc.wantUI {
					t.Errorf("%s selected or marked not applicable incorrectly for UI presence %t", phase, tc.wantUI)
				}
			}
			if !hasPlannedPhase(preview.Phases, "performance") {
				t.Fatal("performance should apply with or without a UI")
			}
			plan, err := o.loadExecutionPlanContext(SuiteExecutionRequest{ScenarioName: "demo", Phases: []string{"performance"}, UIURL: tc.uiURL})
			if err != nil {
				t.Fatal(err)
			}
			if got := runtimeNeeds(plan.plan.Selected, hasTargetUI(plan.env)).UI; got != tc.wantUI {
				t.Errorf("performance requests UI runtime = %t, want %t", got, tc.wantUI)
			}
		})
	}
	t.Run("math-research", func(t *testing.T) {
		o, err := NewSuiteOrchestrator(scenariosRoot)
		if err != nil {
			t.Fatal(err)
		}
		preview, err := o.PreviewExecution(SuiteExecutionRequest{Target: "scenario:math-research", Preset: "comprehensive"})
		if err != nil {
			t.Fatal(err)
		}
		for _, phase := range []string{"experience", "workflow"} {
			if !hasPlannedPhase(preview.NotApplicablePhases, phase) || hasPlannedPhase(preview.Phases, phase) {
				t.Errorf("%s should be inapplicable to Math Research", phase)
			}
		}
		for _, phase := range []string{"unit", "business", "performance"} {
			if !hasPlannedPhase(preview.Phases, phase) {
				t.Errorf("%s should remain selected for Math Research", phase)
			}
		}
	})
}

func TestSuiteOrchestratorPhasePlanRequiresDescriptorMetadata(t *testing.T) {
	catalog := phasespkg.NewCatalogFromSpecs(time.Minute, phasespkg.Spec{
		Name:        phasespkg.Name("search"),
		Description: "catalog-only fixture",
		Source:      "validation-provider",
		Delegated:   &phasespkg.Delegated{ProviderScenario: "search-hub"},
	})
	orchestrator := &SuiteOrchestrator{catalog: catalog}

	_, err := orchestrator.buildPhasePlan(workspacepkg.Environment{
		ScenarioName: "demo",
		ScenarioDir:  t.TempDir(),
	}, &workspacepkg.Config{}, SuiteExecutionRequest{})
	if err == nil {
		t.Fatal("buildPhasePlan succeeded without descriptor metadata")
	}
	if !strings.Contains(err.Error(), "phase_applicability_descriptor_missing") {
		t.Fatalf("error = %q, want phase_applicability_descriptor_missing", err.Error())
	}
}

func TestSuiteOrchestratorExecuteCapturesSelectionMetadata(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-META-P0] execution results retain requested and planned phase metadata", func(t *testing.T) {
		root := t.TempDir()
		createScenarioLayout(t, root, "demo")
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})
		stubPhaseCommandExecutor(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) error {
			if len(args) > 0 && strings.HasPrefix(args[0], "__test_genie") {
				return fmt.Errorf("unknown command: %s", args[0])
			}
			return nil
		})
		stubPhaseCommandCapture(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) (string, error) {
			if strings.Contains(name, filepath.Join("cli", "demo")) && len(args) > 0 && args[0] == "version" {
				return "demo version 1.0.0", nil
			}
			if strings.Contains(name, filepath.Join("cli", "test-genie")) && len(args) > 0 && args[0] == "version" {
				return "test-genie version 1.0.0", nil
			}
			if isDependencyHealthCommand(name, args) {
				return dependencyHealthStubOutput(args[1]), nil
			}
			return "", nil
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubRuntimePhaseRunners(t, orchestrator)

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			Phases:       []string{"structure", "unit", "docs"},
			Skip:         []string{"docs"},
			FailFast:     true,
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if !result.FailFast {
			t.Fatalf("expected failFast to be preserved")
		}
		expectedRequested := []string{"structure", "unit", "docs"}
		if strings.Join(result.RequestedPhases, ",") != strings.Join(expectedRequested, ",") {
			t.Fatalf("unexpected requested phases: %#v", result.RequestedPhases)
		}
		if strings.Join(result.RequestedSkipPhases, ",") != "docs" {
			t.Fatalf("unexpected requested skip phases: %#v", result.RequestedSkipPhases)
		}
		if strings.Join(result.PlannedPhases, ",") != "structure,unit" {
			t.Fatalf("unexpected planned phases: %#v", result.PlannedPhases)
		}
		if len(result.Phases) != 2 || result.Phases[0].Name != "structure" || result.Phases[1].Name != "unit" {
			t.Fatalf("unexpected executed phases: %#v", result.Phases)
		}
	})
}

func writeTestGenieDescriptor(t *testing.T, root, scenario, body string) {
	t.Helper()
	dir := filepath.Join(root, scenario, ".vrooli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test-genie.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func searchDescriptor(scenario string) string {
	return `{
  "schemaVersion":"1.0.0",
  "scenario":"` + scenario + `",
  "phase":"search",
  "description":"Validates search registration.",
  "source":"validation-provider",
  "orderHint":2000,
  "timeout":"120s",
  "validation":{"contract":"scenario-validation/v1","includeExecution":true},
  "targets":{"kinds":["scenario"],"selection":"enumerate"},
  "applicability":{"default":"not_applicable","any":[{"fileExists":".vrooli/search.json"},{"serviceCapability":"search"}]},
  "policy":{
    "selection":"default_when_applicable",
    "providerReadiness":"required_when_applicable",
    "providerLifecycle":"start_if_needed",
    "freshness":"require_live_contract",
    "resultGating":"gating",
    "unavailable":"fail"
  },
  "runnability":{"needsUI":false,"needsAPI":false,"requiredResources":[]},
  "docs":{"path":"scenarios/test-genie/docs/phases/search/README.md"},
  "maturity":{
    "version":"2.0.0",
    "capabilities":[{"id":"registration","label":"Search registration","levels":[{"id":"L0","name":"Missing","description":"Missing search registration.","entry_criteria":[],"exit_criteria":[]}]}],
    "findings":{
      "SEARCH_REGISTRATION_MISSING":{
        "capability_id":"registration",
        "local_level_impact":"L0",
        "global_impact":"capability_gap",
        "dimension":"operational-targets",
        "severity_default":"SEVERITY_ERROR",
        "recommended_skill_ids":["search"],
        "clean_requirement":"required",
        "fix_class":"manual",
        "reason":"Requires provider-specific judgment."
      }
    },
    "fallback":{"capability_id":"registration","local_level_impact":"L0","global_impact":"unknown","dimension":"operational-targets","severity_default":"SEVERITY_WARNING","clean_requirement":"advisory"}
  }
}`
}

func testPhaseDescriptor(scenario, phase, applicability string) string {
	return `{
  "schemaVersion":"1.0.0",
  "scenario":"` + scenario + `",
  "phase":"` + phase + `",
  "description":"Validates ` + phase + ` health.",
  "source":"validation-provider",
  "orderHint":100,
  "timeout":"120s",
  "validation":{"contract":"scenario-validation/v1","includeExecution":true},
  "targets":{"kinds":["scenario"],"selection":"enumerate"},
  ` + applicability + `,
  "policy":{
    "selection":"default_when_applicable",
    "providerReadiness":"required_when_applicable",
    "providerLifecycle":"start_if_needed",
    "freshness":"require_live_contract",
    "resultGating":"gating",
    "unavailable":"fail"
  },
  "runnability":{"needsUI":false,"needsAPI":false,"requiredResources":[]},
  "docs":{"path":"scenarios/test-genie/docs/phases/` + phase + `/README.md"},
  "maturity":{
    "version":"2.0.0",
    "capabilities":[{"id":"contract","label":"Contract","levels":[{"id":"L0","name":"Missing","description":"Missing contract.","entry_criteria":[],"exit_criteria":[]}]}],
    "findings":{
      "TEST_FINDING":{
        "capability_id":"contract",
        "local_level_impact":"L0",
        "global_impact":"capability_gap",
        "dimension":"operational-targets",
        "severity_default":"SEVERITY_ERROR",
        "recommended_skill_ids":["test"],
        "clean_requirement":"required",
        "fix_class":"manual",
        "reason":"Requires provider-specific judgment."
      }
    },
    "fallback":{"capability_id":"contract","local_level_impact":"L0","global_impact":"unknown","dimension":"operational-targets","severity_default":"SEVERITY_WARNING","clean_requirement":"advisory"}
  }
}`
}

func hasPlannedPhase(phases []PlannedPhase, name string) bool {
	_, ok := plannedPhase(phases, name)
	return ok
}

func plannedPhase(phases []PlannedPhase, name string) (PlannedPhase, bool) {
	for _, phase := range phases {
		if phase.Name == name {
			return phase, true
		}
	}
	return PlannedPhase{}, false
}

func TestSuiteOrchestratorSyncsRequirementsAfterFullRun(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] full suites trigger requirement sync", func(t *testing.T) {
		root := t.TempDir()
		createScenarioLayout(t, root, "demo")
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})
		stubPhaseCommandExecutor(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) error {
			// Unknown command check expects failure for unknown commands
			if len(args) > 0 && strings.HasPrefix(args[0], "__test_genie") {
				return fmt.Errorf("unknown command: %s", args[0])
			}
			return nil
		})
		stubPhaseCommandCapture(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) (string, error) {
			switch {
			case isAPIHealthCommand(name, args):
				return apiHealthStubOutput(args[2]), nil
			case isDependencyHealthCommand(name, args):
				return dependencyHealthStubOutput(args[1]), nil
			case strings.Contains(name, filepath.Join("cli", "demo")) && len(args) > 0 && args[0] == "version":
				return "demo version 1.0.0", nil
			case strings.Contains(name, filepath.Join("cli", "test-genie")) && len(args) > 0 && args[0] == "version":
				return "test-genie version 1.0.0", nil
			default:
				return "", nil
			}
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubRuntimePhaseRunners(t, orchestrator)
		stubSyncer := &stubRequirementsSyncer{
			outcome: &reqsync.SyncOutcome{Synced: true, OTComplete: 1, OTTotal: 3},
		}
		orchestrator.requirements = stubSyncer

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			UIURL:        "http://127.0.0.1:1",
			APIURL:       "http://127.0.0.1:2",
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if !result.Success {
			t.Fatalf("expected orchestration to succeed")
		}
		if stubSyncer.calls != 1 {
			t.Fatalf("expected requirements sync to run once, got %d", stubSyncer.calls)
		}
		// A full suite run syncs (not snapshots) and the outcome is attached to
		// the execution result for the report to render.
		if stubSyncer.snapshotCalls != 0 {
			t.Fatalf("expected no snapshot calls on a full suite, got %d", stubSyncer.snapshotCalls)
		}
		if result.Requirements == nil {
			t.Fatalf("expected requirements outcome attached to result")
		}
		if result.Requirements.OTTotal != 3 || result.Requirements.OTComplete != 1 {
			t.Fatalf("unexpected requirements counts on result: %#v", result.Requirements)
		}
		if stubSyncer.last.ScenarioName != "demo" {
			t.Fatalf("unexpected scenario name in sync payload: %#v", stubSyncer.last)
		}
		if len(stubSyncer.last.PhaseResults) != len(stubSyncer.last.PhaseDefinitions) {
			t.Fatalf("expected phase metadata to be recorded for sync")
		}
	})
}

func TestSyncRequirementsSnapshotsDuringValidationRun(t *testing.T) {
	stubSyncer := &stubRequirementsSyncer{
		outcome: &reqsync.SyncOutcome{OTComplete: 2, OTTotal: 4},
	}
	orchestrator := &SuiteOrchestrator{requirements: stubSyncer}
	phase := phasespkg.Definition{Name: phasespkg.Name("unit")}
	plan := &phasePlan{Definitions: []phasespkg.Definition{phase}, Selected: []phasespkg.Definition{phase}}

	outcome := orchestrator.syncRequirementsIfNeeded(
		context.Background(),
		workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()},
		nil,
		SuiteExecutionRequest{ValidationRun: true},
		plan,
		[]PhaseExecutionResult{{Name: "unit", Status: "passed"}},
	)
	if stubSyncer.calls != 0 {
		t.Fatalf("validation run must not mutate requirements, sync calls = %d", stubSyncer.calls)
	}
	if stubSyncer.snapshotCalls != 1 {
		t.Fatalf("validation run should snapshot requirements once, snapshot calls = %d", stubSyncer.snapshotCalls)
	}
	if outcome == nil || outcome.SkipReason != "validation run — requirements not updated" {
		t.Fatalf("unexpected validation requirements result: %#v", outcome)
	}
}

func TestPrepareTargetRuntimeIgnoresGenericPortEnvironment(t *testing.T) {
	t.Setenv("UI_PORT", "21223")
	t.Setenv("API_PORT", "15421")

	var started bool
	orch := &SuiteOrchestrator{
		newRuntime: func(name, scenarioDir string) *targetruntime.Manager {
			return targetruntime.New(name, scenarioDir).
				WithHome(t.TempDir()).
				WithProbes(func(context.Context, int) bool { return true }, func(int) bool { return true }).
				WithCommandRunner(func(ctx context.Context, dir string, env map[string]string, logWriter io.Writer, command string, args ...string) error {
					started = true
					return fmt.Errorf("expected start because generic env vars are not runtime discovery")
				})
		},
	}

	env := workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: filepath.Join(t.TempDir(), "demo")}
	uiPhaseName := phasespkg.Name("performance")
	uiPhaseDef := phasespkg.Definition{Name: uiPhaseName, Capabilities: runnability.PhaseCapabilities{Phase: uiPhaseName.String(), NeedsUI: true}}
	_, _, _, _, err := orch.prepareTargetRuntime(context.Background(), env, []phasespkg.Definition{uiPhaseDef}, SuiteExecutionRequest{}, io.Discard)
	if err == nil {
		t.Fatal("expected runtime start failure")
	}
	if !started {
		t.Fatal("expected target runtime start attempt")
	}
	if strings.Contains(err.Error(), "21223") || strings.Contains(err.Error(), "15421") {
		t.Fatalf("generic runtime env leaked into error: %v", err)
	}
}

func TestNewRunIDIsUniqueAndSortable(t *testing.T) {
	first := newRunID()
	time.Sleep(10 * time.Millisecond)
	second := newRunID()

	if first == second {
		t.Fatal("expected unique run IDs")
	}

	pattern := regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{8}$`)
	if !pattern.MatchString(first) {
		t.Fatalf("expected first run ID to match timestamp-uuid suffix, got %q", first)
	}
	if !pattern.MatchString(second) {
		t.Fatalf("expected second run ID to match timestamp-uuid suffix, got %q", second)
	}
}

func TestSuiteOrchestratorFailFastStopsExecution(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] fail-fast halts remaining phases", func(t *testing.T) {
		root := t.TempDir()
		createScenarioLayout(t, root, "demo")
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubRuntimePhaseRunners(t, orchestrator)
		// Force structure to fail so fail-fast halts the rest. Descriptor-
		// discovered prerequisites (including portability) run before structure;
		// the failure is injected via the runner rather than by corrupting the
		// fake layout.
		orchestrator.catalog.Register(phasespkg.Spec{Name: phasespkg.Name("structure"), Runner: func(ctx context.Context, env workspacepkg.Environment, logWriter io.Writer) phasespkg.RunReport {
			return phasespkg.RunReport{Err: fmt.Errorf("forced structure failure")}
		}})

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			FailFast:     true,
			UIURL:        "http://127.0.0.1:1",
			APIURL:       "http://127.0.0.1:2",
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if result.Success {
			t.Fatalf("expected failure when first phase exits non-zero")
		}
		if len(result.Phases) < 2 {
			t.Fatalf("expected at least one prerequisite plus the failing structure phase, got %d", len(result.Phases))
		}
		if result.Phases[0].Name != "portability" || result.Phases[0].Status != "passed" {
			t.Fatalf("unexpected portability phase result: %#v", result.Phases[0])
		}
		structureIndex := -1
		for index, phase := range result.Phases {
			if phase.Name == "structure" {
				structureIndex = index
				if phase.Status != "failed" {
					t.Fatalf("unexpected structure phase result: %#v", phase)
				}
				break
			}
			if phase.Status != "passed" {
				t.Fatalf("fail-fast ran a prerequisite that did not pass: %#v", phase)
			}
		}
		if structureIndex < 0 {
			t.Fatalf("structure failure was not retained: %#v", result.Phases)
		}
		for _, notRun := range result.Phases[structureIndex+1:] {
			if notRun.Status != phaseStatusMissing {
				t.Fatalf("fail-fast executed %s after structure failed: %#v", notRun.Name, notRun)
			}
		}
	})
}

func TestSuiteOrchestratorPresetFromFile(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] custom presets are honored", func(t *testing.T) {
		root := t.TempDir()
		createScenarioLayout(t, root, "demo")
		workspace, err := workspacepkg.New(root, "demo")
		if err != nil {
			t.Fatalf("failed to resolve test workspace: %v", err)
		}

		if err := os.WriteFile(filepath.Join(workspace.CoverageDir, "presets.json"), []byte(`{"focused":["unit"]}`), 0o644); err != nil {
			t.Fatalf("failed to write preset: %v", err)
		}
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})
		stubPhaseCommandExecutor(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) error {
			// Unknown command check expects failure for unknown commands
			if len(args) > 0 && strings.HasPrefix(args[0], "__test_genie") {
				return fmt.Errorf("unknown command: %s", args[0])
			}
			return nil
		})
		stubPhaseCommandCapture(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) (string, error) {
			if isAPIHealthCommand(name, args) {
				return apiHealthStubOutput(args[2]), nil
			}
			if isDependencyHealthCommand(name, args) {
				return dependencyHealthStubOutput(args[1]), nil
			}
			return "", nil
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubRuntimePhaseRunners(t, orchestrator)

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			Preset:       "focused",
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if len(result.Phases) != 1 || result.Phases[0].Name != "unit" {
			t.Fatalf("expected only unit phase, got %#v", result.Phases)
		}
	})
}

func TestSuiteOrchestratorRejectsInvalidScenarioNames(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] scenario names are validated", func(t *testing.T) {
		root := t.TempDir()
		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}

		_, err = orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "../bad",
		})
		if err == nil || !strings.Contains(err.Error(), "scenarioName") {
			t.Fatalf("expected validation error for invalid scenario name, got %v", err)
		}
	})
}

func TestSuiteOrchestratorHonorsTestingConfigPhaseToggles(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] testing config disables phases", func(t *testing.T) {
		root := t.TempDir()
		scenarioDir := createScenarioLayout(t, root, "demo")
		configPath := filepath.Join(scenarioDir, ".vrooli", "testing.json")
		if err := os.WriteFile(configPath, []byte(`{"phases":{"docs":{"enabled":false}}}`), 0o644); err != nil {
			t.Fatalf("failed to write testing config: %v", err)
		}
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})
		stubPhaseCommandExecutor(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) error {
			// Unknown command check expects failure for unknown commands
			if len(args) > 0 && strings.HasPrefix(args[0], "__test_genie") {
				return fmt.Errorf("unknown command: %s", args[0])
			}
			return nil
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubRuntimePhaseRunners(t, orchestrator)

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			UIURL:        "http://127.0.0.1:1",
			APIURL:       "http://127.0.0.1:2",
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		for _, phase := range result.Phases {
			if phase.Name == "docs" {
				t.Fatalf("expected docs phase to be disabled via testing config")
			}
		}
		// All applicable planned phases run except the one disabled via testing
		// config (docs). Descriptor-only non-applicable phases, such as search on
		// a non-search target, are omitted before execution.
		expectedPhases := len(result.PlannedPhases)
		if len(result.Phases) != expectedPhases {
			t.Fatalf("expected %d phases after disabling docs, got %d", expectedPhases, len(result.Phases))
		}
	})
}

func TestSuiteOrchestratorHonorsTestingConfigPresets(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] config presets constrain execution order", func(t *testing.T) {
		root := t.TempDir()
		scenarioDir := createScenarioLayout(t, root, "demo")
		configPath := filepath.Join(scenarioDir, ".vrooli", "testing.json")
		if err := os.WriteFile(configPath, []byte(`{"presets":{"focused":["unit","performance"]}}`), 0o644); err != nil {
			t.Fatalf("failed to write testing config: %v", err)
		}
		stubCommandLookup(t, func(name string) (string, error) {
			return "/tmp/" + name, nil
		})
		stubPhaseCommandExecutor(t, func(ctx context.Context, dir string, logWriter io.Writer, name string, args ...string) error {
			// Unknown command check expects failure for unknown commands
			if len(args) > 0 && strings.HasPrefix(args[0], "__test_genie") {
				return fmt.Errorf("unknown command: %s", args[0])
			}
			return nil
		})

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubProviderReadiness(t, orchestrator)

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			Preset:       "focused",
			UIURL:        "http://127.0.0.1:1",
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if len(result.Phases) != 2 {
			t.Fatalf("expected preset to run two phases, got %d", len(result.Phases))
		}
		if result.Phases[0].Name != "unit" || result.Phases[1].Name != "performance" {
			t.Fatalf("unexpected preset order: %#v", result.Phases)
		}
		if result.PresetUsed != "focused" {
			t.Fatalf("expected presetUsed to be recorded, got %s", result.PresetUsed)
		}
	})
}

func TestSuiteOrchestratorRespectsPhaseTimeoutOverrides(t *testing.T) {
	t.Run("[REQ:TESTGENIE-ORCH-P0] per-phase timeouts guard against hangs", func(t *testing.T) {
		root := t.TempDir()
		scenarioDir := createScenarioLayout(t, root, "demo")
		configPath := filepath.Join(scenarioDir, ".vrooli", "testing.json")
		if err := os.WriteFile(configPath, []byte(`{"phases":{"slow":{"timeout":"1s"}}}`), 0o644); err != nil {
			t.Fatalf("failed to write testing config: %v", err)
		}

		orchestrator, err := NewSuiteOrchestrator(root)
		if err != nil {
			t.Fatalf("failed to init orchestrator: %v", err)
		}
		stubProviderReadiness(t, orchestrator)
		orchestrator.catalog.Register(phaseSpec{
			Name: PhaseName("slow"),
			Runner: func(ctx context.Context, env PhaseEnvironment, logWriter io.Writer) PhaseRunReport {
				select {
				case <-ctx.Done():
					return PhaseRunReport{Err: ctx.Err()}
				case <-time.After(2 * time.Second):
					return PhaseRunReport{}
				}
			},
		})

		result, err := orchestrator.Execute(context.Background(), SuiteExecutionRequest{
			ScenarioName: "demo",
			Phases:       []string{"slow"},
		})
		if err != nil {
			t.Fatalf("execution failed: %v", err)
		}
		if len(result.Phases) != 1 {
			t.Fatalf("expected only slow phase to run, got %d phases", len(result.Phases))
		}
		phase := result.Phases[0]
		if phase.Status != "failed" {
			t.Fatalf("expected slow phase to fail due to timeout, got %s", phase.Status)
		}
		if phase.Classification != failureClassTimeout {
			t.Fatalf("expected timeout classification, got %s", phase.Classification)
		}
		if !strings.Contains(phase.Error, "timed out") {
			t.Fatalf("expected timeout message, got %s", phase.Error)
		}
		if len(phase.Findings) != 1 || phase.Findings[0].GetSeverity().String() != "FINDING_SEVERITY_BLOCKER" {
			t.Fatalf("expected one blocking timeout finding, got %#v", phase.Findings)
		}
		if !strings.Contains(phase.Findings[0].GetMessage(), "1s deadline") {
			t.Fatalf("timeout finding must name the deadline, got %q", phase.Findings[0].GetMessage())
		}
	})
}

func TestRequirementsSyncDecision(t *testing.T) {
	defs := []phaseDefinition{{Name: phasespkg.Name("structure")}, {Name: phasespkg.Name("unit")}}
	selected := append([]phaseDefinition(nil), defs...)
	fullPlan := &phasePlan{
		Definitions: defs,
		Selected:    selected,
	}
	results := []PhaseExecutionResult{
		{Name: "structure", Status: "passed"},
		{Name: "unit", Status: "failed"},
	}

	t.Run("[REQ:TESTGENIE-ORCH-P0] full suite attempts sync even on failure", func(t *testing.T) {
		t.Setenv("TESTING_REQUIREMENTS_SYNC", "")
		decision := newRequirementsSyncDecision(nil, fullPlan, results)
		if !decision.Execute {
			t.Fatalf("expected sync decision to allow execution: %+v", decision)
		}
	})

	t.Run("[REQ:TESTGENIE-ORCH-P0] config flag disables sync", func(t *testing.T) {
		cfg := &workspacepkg.Config{
			Requirements: workspacepkg.SyncRequirementSettings{
				Sync: boolPtr(false),
			},
		}
		if decision := newRequirementsSyncDecision(cfg, fullPlan, results); decision.Execute {
			t.Fatalf("expected config-disabled sync to be skipped")
		}
	})

	t.Run("[REQ:TESTGENIE-ORCH-P0] env flag disables sync", func(t *testing.T) {
		t.Setenv("TESTING_REQUIREMENTS_SYNC", "0")
		if decision := newRequirementsSyncDecision(nil, fullPlan, results); decision.Execute {
			t.Fatalf("expected env-disabled sync to be skipped")
		}
	})

	t.Run("[REQ:TESTGENIE-ORCH-P0] missing required phases block sync", func(t *testing.T) {
		t.Setenv("TESTING_REQUIREMENTS_SYNC", "")
		partialResults := results[:1]
		if decision := newRequirementsSyncDecision(nil, fullPlan, partialResults); decision.Execute {
			t.Fatalf("expected missing phases to skip sync")
		}
	})

	t.Run("[REQ:TESTGENIE-ORCH-P0] force flag overrides missing phases", func(t *testing.T) {
		t.Setenv("TESTING_REQUIREMENTS_SYNC_FORCE", "1")
		partialResults := results[:1]
		decision := newRequirementsSyncDecision(nil, fullPlan, partialResults)
		if !decision.Execute || !decision.Forced {
			t.Fatalf("expected forced sync to execute: %+v", decision)
		}
	})
}

func TestBuildCommandHistory(t *testing.T) {
	req := SuiteExecutionRequest{
		ScenarioName: "demo",
		Phases:       []string{"structure"},
		Skip:         []string{"unit"},
		FailFast:     true,
	}
	plan := &phasePlan{
		PresetUsed: "quick",
		Selected:   []phaseDefinition{{Name: phasespkg.Name("structure")}, {Name: phasespkg.Name("dependencies")}},
	}

	history := buildCommandHistory(req, plan)
	if len(history) != 2 {
		t.Fatalf("expected two history entries, got %d", len(history))
	}
	if history[0] == "" || history[1] == "" {
		t.Fatalf("history entries should not be empty: %#v", history)
	}
}

func TestSelectPhases(t *testing.T) {
	defs := []phaseDefinition{
		{Name: phasespkg.Name("structure")},
		{Name: phasespkg.Name("dependencies")},
		{Name: phasespkg.Name("unit")},
	}
	presets := map[string][]string{
		"quick": {"structure", "unit"},
	}

	// A request with no preset and no explicit phases runs every applicable
	// phase, which is exactly what "comprehensive" names. Reporting "" for it
	// made Git Control Tower treat a full run as ineligible for baseline reuse.
	t.Run("defaults to all phases when no hints provided", func(t *testing.T) {
		selected, preset, notices, err := selectPhases(defs, presets, SuiteExecutionRequest{}, PhaseToggleConfig{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if preset != phasespkg.PresetComprehensive.String() {
			t.Fatalf("expected comprehensive preset usage, got %s", preset)
		}
		if len(selected) != len(defs) {
			t.Fatalf("expected %d phases, got %d", len(defs), len(selected))
		}
		if len(notices.Skipped) != 0 || len(notices.Explicit) != 0 {
			t.Fatalf("expected no disabled notices, got %#v", notices)
		}
	})

	t.Run("resolves presets case-insensitively", func(t *testing.T) {
		selected, preset, notices, err := selectPhases(defs, presets, SuiteExecutionRequest{Preset: "Quick"}, PhaseToggleConfig{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if preset != "quick" {
			t.Fatalf("expected preset quick, got %s", preset)
		}
		if len(selected) != 2 || selected[0].Name != phasespkg.Name("structure") || selected[1].Name != phasespkg.Name("unit") {
			t.Fatalf("unexpected preset selection: %#v", selected)
		}
		if len(notices.Skipped) != 0 {
			t.Fatalf("expected no skipped phases, got %#v", notices.Skipped)
		}
	})

	t.Run("errors when requested phase missing", func(t *testing.T) {
		_, _, _, err := selectPhases(defs, presets, SuiteExecutionRequest{Phases: []string{"structure", "invalid"}}, PhaseToggleConfig{})
		if err == nil {
			t.Fatalf("expected error for invalid phase selection")
		}
	})

	t.Run("applies skip list", func(t *testing.T) {
		selected, _, _, err := selectPhases(defs, presets, SuiteExecutionRequest{Skip: []string{"dependencies"}}, PhaseToggleConfig{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, def := range selected {
			if def.Name == phasespkg.Name("dependencies") {
				t.Fatalf("dependency phase should have been skipped")
			}
		}
	})

	t.Run("records skip list notices", func(t *testing.T) {
		selected, _, notices, err := selectPhases(defs, presets, SuiteExecutionRequest{Skip: []string{"dependencies"}}, PhaseToggleConfig{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(selected) != 2 {
			t.Fatalf("expected 2 selected phases, got %d", len(selected))
		}
		if len(notices.Skipped) != 1 || notices.Skipped[0].Name != "dependencies" || !notices.Skipped[0].Requested {
			t.Fatalf("expected requested skip notice for dependencies, got %#v", notices.Skipped)
		}
		if warnings := buildPlanWarnings(&phasePlan{DisabledByDefault: notices.Skipped}); len(warnings) != 1 || !strings.Contains(warnings[0], "skipped by request") {
			t.Fatalf("expected requested skip warning, got %#v", warnings)
		}
	})

	t.Run("honors env disabled phases before execution", func(t *testing.T) {
		t.Setenv("TEST_GENIE_SKIP_UNIT", "1")
		defsWithEnv := append([]phaseDefinition(nil), defs...)
		for i := range defsWithEnv {
			if defsWithEnv[i].Name == phasespkg.Name("unit") {
				defsWithEnv[i].SkipEnvVar = "TEST_GENIE_SKIP_UNIT"
			}
		}
		selected, _, notices, err := selectPhases(defsWithEnv, presets, SuiteExecutionRequest{}, PhaseToggleConfig{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, def := range selected {
			if def.Name == phasespkg.Name("unit") {
				t.Fatalf("unit phase should have been skipped via env before execution")
			}
		}
		if len(notices.Skipped) != 1 || notices.Skipped[0].Name != "unit" || notices.Skipped[0].EnvVar != "TEST_GENIE_SKIP_UNIT" {
			t.Fatalf("expected env skip notice for unit, got %#v", notices.Skipped)
		}
		if warnings := buildPlanWarnings(&phasePlan{DisabledByDefault: notices.Skipped}); len(warnings) != 1 || !strings.Contains(warnings[0], "TEST_GENIE_SKIP_UNIT=1") {
			t.Fatalf("expected env skip warning, got %#v", warnings)
		}
	})

	t.Run("env disabled phase is skipped even when explicit", func(t *testing.T) {
		t.Setenv("TEST_GENIE_SKIP_UNIT", "1")
		defsWithEnv := append([]phaseDefinition(nil), defs...)
		for i := range defsWithEnv {
			if defsWithEnv[i].Name == phasespkg.Name("unit") {
				defsWithEnv[i].SkipEnvVar = "TEST_GENIE_SKIP_UNIT"
			}
		}
		selected, _, notices, err := selectPhases(defsWithEnv, presets, SuiteExecutionRequest{Phases: []string{"unit"}}, PhaseToggleConfig{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(selected) != 0 {
			t.Fatalf("expected explicit env-disabled unit to stay unselected, got %#v", selected)
		}
		if len(notices.Skipped) != 1 || notices.Skipped[0].EnvVar != "TEST_GENIE_SKIP_UNIT" {
			t.Fatalf("expected env skip notice, got %#v", notices.Skipped)
		}
	})

	t.Run("honors global disabled phases", func(t *testing.T) {
		toggles := PhaseToggleConfig{
			Phases: map[string]PhaseToggle{
				"unit": {Disabled: true, Reason: "flaky"},
			},
		}
		selected, preset, notices, err := selectPhases(defs, presets, SuiteExecutionRequest{}, toggles)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// Naming the preset must not change what a toggle does to selection.
		if preset != phasespkg.PresetComprehensive.String() {
			t.Fatalf("expected comprehensive preset usage, got %s", preset)
		}
		if len(selected) != 2 {
			t.Fatalf("expected 2 phases after disabling unit, got %d", len(selected))
		}
		if len(notices.Skipped) != 1 || notices.Skipped[0].Name != "unit" {
			t.Fatalf("expected unit to be skipped with notice, got %#v", notices)
		}
	})

	t.Run("allows explicitly requesting disabled phases with notice", func(t *testing.T) {
		toggles := PhaseToggleConfig{
			Phases: map[string]PhaseToggle{
				"unit": {Disabled: true, Reason: "investigating"},
			},
		}
		selected, preset, notices, err := selectPhases(defs, presets, SuiteExecutionRequest{Phases: []string{"unit"}}, toggles)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if preset != "" {
			t.Fatalf("expected empty preset usage, got %s", preset)
		}
		if len(selected) != 1 || selected[0].Name != phasespkg.Name("unit") {
			t.Fatalf("expected only unit to be selected, got %#v", selected)
		}
		if len(notices.Explicit) != 1 || notices.Explicit[0].Name != "unit" {
			t.Fatalf("expected explicit notice for unit, got %#v", notices)
		}
	})

	t.Run("does not record an override for an explicitly skipped phase", func(t *testing.T) {
		toggles := PhaseToggleConfig{Phases: map[string]PhaseToggle{"unit": {Disabled: true}}}
		selected, _, notices, err := selectPhases(defs, presets, SuiteExecutionRequest{
			Phases: []string{"unit", "structure"},
			Skip:   []string{"unit"},
		}, toggles)
		if err != nil || len(selected) != 1 || selected[0].Name.String() != "structure" {
			t.Fatalf("selection = %#v, err = %v", selected, err)
		}
		if len(notices.Explicit) != 0 || len(notices.Skipped) != 1 || !notices.Skipped[0].Requested {
			t.Fatalf("expected only a request skip, got %#v", notices)
		}
	})

}

func TestValidateTestingConfigPhasesReportsUnknownKeys(t *testing.T) {
	defs := []phaseDefinition{
		{Name: phasespkg.Name("structure")},
		{Name: phasespkg.Name("unit")},
	}
	cfg := &workspacepkg.Config{Phases: map[string]workspacepkg.PhaseSettings{
		"strcuture": {},
	}}

	err := validateTestingConfigPhases(defs, cfg)
	if err == nil {
		t.Fatal("expected unknown phase error")
	}
	msg := err.Error()
	for _, needle := range []string{`unknown phase "strcuture"`, "available phases: structure, unit"} {
		if !strings.Contains(msg, needle) {
			t.Fatalf("error %q missing %q", msg, needle)
		}
	}
}

func TestValidateTestingConfigUsesCanonicalExperiencePhase(t *testing.T) {
	defs := []phaseDefinition{{Name: phasespkg.Name("experience")}}

	if err := validateTestingConfigPhases(defs, &workspacepkg.Config{Phases: map[string]workspacepkg.PhaseSettings{
		"experience": {Timeout: 15 * time.Minute},
	}}); err != nil {
		t.Fatalf("canonical experience override should validate: %v", err)
	}
	if err := validateTestingConfigPhases(defs, &workspacepkg.Config{Phases: map[string]workspacepkg.PhaseSettings{
		"ui-health": {Timeout: 15 * time.Minute},
	}}); err == nil || !strings.Contains(err.Error(), `unknown phase "ui-health"`) {
		t.Fatalf("retired ui-health phase override should be rejected, got %v", err)
	}
}

func boolPtr(value bool) *bool {
	v := value
	return &v
}

func isDependencyHealthCommand(name string, args []string) bool {
	return name == "scenario-dependency-analyzer" &&
		len(args) >= 3 &&
		args[0] == "health" &&
		args[1] != "" &&
		args[2] == "--json"
}

func isAPIHealthCommand(name string, args []string) bool {
	return name == "api-health" &&
		len(args) >= 4 &&
		args[0] == "validate" &&
		args[1] == "scenario" &&
		args[2] != "" &&
		args[3] == "--json"
}

func apiHealthStubOutput(scenario string) string {
	return fmt.Sprintf(`{
		"scenario": %q,
		"status": "VALIDATION_STATUS_PASSED",
		"assessment": {
			"scenario": %q,
			"provider": "api-health",
			"phase": "api",
			"version": "1.0.0",
			"local": {"currentLevel": "L5", "nextLevel": ""}
		},
		"metrics": {"wallClockMs": "1"}
	}`, scenario, scenario)
}

func dependencyHealthStubOutput(scenario string) string {
	return fmt.Sprintf(`{
		"scenario": %q,
		"passed": true,
		"summary": {"sections": 6, "findings": 0, "errors": 0, "warnings": 0, "infos": 0},
		"sections": [
			{"id": "surfaces", "title": "Code surfaces", "status": "pass"},
			{"id": "readiness", "title": "Dependency readiness", "status": "pass"},
			{"id": "runtime", "title": "Runtime dependencies", "status": "pass"},
			{"id": "governance", "title": "Approved dependency governance", "status": "pass"},
			{"id": "release-age", "title": "Package release-age policy", "status": "pass"},
			{"id": "graph", "title": "Dependency graph drift", "status": "pass"}
		],
		"findings": [],
		"assessment": {
			"scenario": %q,
			"provider": "scenario-dependency-analyzer",
			"phase": "dependencies",
			"version": "1.0.0",
			"local": {"currentLevel": "L5", "nextLevel": ""}
		}
	}`, scenario, scenario)
}

func stubCommandLookup(t *testing.T, fn func(string) (string, error)) {
	t.Helper()
	restore := phasespkg.OverrideCommandLookup(fn)
	t.Cleanup(restore)
}

func stubPhaseCommandExecutor(t *testing.T, fn func(context.Context, string, io.Writer, string, ...string) error) {
	t.Helper()
	restore := phasespkg.OverrideCommandExecutor(fn)
	t.Cleanup(restore)
}

func stubPhaseCommandCapture(t *testing.T, fn func(context.Context, string, io.Writer, string, ...string) (string, error)) {
	t.Helper()
	restore := phasespkg.OverrideCommandCapture(fn)
	t.Cleanup(restore)
}

func TestSafePathGlobRejectsEscapesAndOnlyReturnsContainedFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli", "agent-profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(root, ".vrooli", "agent-profiles", "default.json")
	if err := os.WriteFile(profile, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	matches, err := safePathGlob(root, ".vrooli/agent-profiles/*.json")
	if err != nil || len(matches) != 1 || matches[0] != ".vrooli/agent-profiles/default.json" {
		t.Fatalf("safePathGlob = %v, %v", matches, err)
	}
	for _, pattern := range []string{"/etc/*", "../*.json", "["} {
		if _, err := safePathGlob(root, pattern); err == nil {
			t.Fatalf("safePathGlob(%q) succeeded, want rejection", pattern)
		}
	}
}

func TestSuiteLifetimeLossCannotPublishSuccessfulRunnerResult(t *testing.T) {
	root := t.TempDir()
	createScenarioLayout(t, root, "demo")
	stubCommandLookup(t, func(name string) (string, error) { return "/tmp/" + name, nil })
	orchestrator, err := NewSuiteOrchestrator(root)
	if err != nil {
		t.Fatal(err)
	}
	stubRuntimePhaseRunners(t, orchestrator)
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	cause := errors.New("renew demand lease job-test: owner unavailable")
	orchestrator.catalog.Register(phasespkg.Spec{Name: phasespkg.Name("structure"), Runner: func(context.Context, workspacepkg.Environment, io.Writer) phasespkg.RunReport {
		cancel(cause)
		// A non-cooperative provider returning success must not turn the
		// loss of the suite's target lifetime into a successful receipt.
		return phasespkg.RunReport{}
	}})
	result, err := orchestrator.Execute(ctx, SuiteExecutionRequest{
		ScenarioName: "demo", Phases: []string{"structure"},
		UIURL: "http://127.0.0.1:1", APIURL: "http://127.0.0.1:2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Success || result.Verdict != SuiteVerdictFail || !strings.Contains(result.FailureReason, cause.Error()) {
		t.Fatalf("lost lifetime yielded success=%v verdict=%s reason=%q", result.Success, result.Verdict, result.FailureReason)
	}
}

func TestCanceledPhaseLifetimeDoesNotAdmitWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	broker := &schedulerBrokerStub{kind: "deny", reason: "canceled work must not be admitted"}
	o := &SuiteOrchestrator{capacity: broker, costEstimator: schedulerCostStub{}, phaseTimeout: time.Second}
	results, failed, metrics := o.runSelectedPhasesWithRunID(ctx, workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()}, runnability.RunContext{}, "canceled-run", t.TempDir(), []phasespkg.Definition{staticDef(phasespkg.Name("structure"))}, nil, false, nil, nil, nil)
	if !failed || len(results) != 0 || metrics.AdmissionAttempts != 0 || broker.acquires != 0 {
		t.Fatalf("canceled lifetime admitted work: failed=%v results=%v metrics=%+v acquires=%d", failed, results, metrics, broker.acquires)
	}
}
