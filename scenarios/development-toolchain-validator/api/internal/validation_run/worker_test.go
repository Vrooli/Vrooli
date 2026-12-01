package validation_run_test

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"
	"time"

	manifest "development-toolchain-validator/internal/manifest"
	vr "development-toolchain-validator/internal/validation_record"
	vrmocks "development-toolchain-validator/internal/validation_record/mocks"
	vrun "development-toolchain-validator/internal/validation_run"
	vrunmocks "development-toolchain-validator/internal/validation_run/mocks"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"

	apidb "github.com/vrooli/api-core/database"

	localdb "development-toolchain-validator/internal/database"
)

func newWorkerDeps(t *testing.T) (vrun.WorkerDeps, vrun.Repository, *vrmocks.FakeRepository) {
	t.Helper()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(vrun.Schema),
	))
	repo := vrun.NewSQLiteRepository(d)
	vrRepo := vrmocks.NewFakeRepository()
	clk := scheduletest.New(time.Date(2026, 5, 18, 12, 0, 0, 0, time.UTC))
	return vrun.WorkerDeps{
		Repo:     repo,
		Records:  vr.NewService(vrRepo, clk),
		AgentMgr: &vrunmocks.FakeAgentManager{},
		Tools:    &vrunmocks.FakeToolRunner{},
		Sandbox:  &vrunmocks.FakeWorkspaceSandbox{},
		Goldens: &vrunmocks.FakeGoldenMaterializer{Goldens: map[string]vrun.MaterializedGolden{
			"ref": {GoldenSlug: "ref", PhysicalPath: "/tmp/generated/ref", LogicalRoot: "goldens/ref"},
		}},
		Manifests: &vrunmocks.FakeManifestSource{Manifests: map[[2]string]manifest.Manifest{}},
		Clock:     clk,
		Logger:    log.New(io.Discard, "", 0),
	}, repo, vrRepo
}

func runToTerminal(t *testing.T, deps vrun.WorkerDeps, repo vrun.Repository, id string, kind vr.TupleKind, subject string) vrun.Run {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, repo.Create(ctx, vrun.Run{
		ID: id, TupleKind: kind, SubjectID: subject, GoldenSlug: "ref",
		Status: vrun.StatusQueued, CreatedAt: deps.Clock.Now(),
	}))
	worker := vrun.NewWorker(deps, vrun.WorkerConfig{PollInterval: 50 * time.Millisecond})
	go worker.Run(ctx)
	worker.Notify()
	waitFor(t, func() bool {
		got, err := repo.Get(context.Background(), id)
		if err != nil || got.Status != vrun.StatusTerminal {
			return false
		}
		records, err := deps.Records.List(context.Background(), vr.ListFilter{}, 10, "")
		return err == nil && len(records.Records) == 1
	}, 3*time.Second)
	got, err := repo.Get(context.Background(), id)
	require.NoError(t, err)
	return got
}

func TestWorker_SkillRun_HappyPath(t *testing.T) {
	deps, repo, vrRepo := newWorkerDeps(t)
	agent := &vrunmocks.FakeAgentManager{
		StartRunID: "amr-1",
		WaitResult: vrun.RunSummary{TokensUsed: 100, CostUSDMicro: 200},
	}
	deps.AgentMgr = agent
	deps.Manifests = &vrunmocks.FakeManifestSource{Manifests: map[[2]string]manifest.Manifest{
		{"plan-skill", "ref"}: {SkillID: "plan-skill", GoldenSlug: "ref", WildcardAllowed: true},
	}}

	clk := deps.Clock
	got := runToTerminal(t, deps, repo, "r-skill", vr.TupleKindSkill, "plan-skill")
	require.Equal(t, vr.VerdictPass, got.TerminalVerdict)
	require.Equal(t, clk.Now(), got.StartedAt, "atomic claim must persist the worker start time")
	require.Equal(t, "amr-1", got.AgentManagerRunID)
	require.Equal(t, "/tmp/generated/ref", agent.LastStartSpec.GoldenPath)

	// A ValidationRecord was appended.
	res, err := deps.Records.List(context.Background(), vr.ListFilter{}, 10, "")
	require.NoError(t, err)
	require.Len(t, res.Records, 1)
	require.Equal(t, vr.VerdictPass, res.Records[0].Verdict)
	_ = vrRepo // silence unused for tests that don't peek
}

func TestWorker_SkillRun_UnexpectedMutation(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	deps.AgentMgr = &vrunmocks.FakeAgentManager{
		StartRunID: "amr-1",
		WaitResult: vrun.RunSummary{
			DiffPaths: []manifest.DiffFile{{Path: "secrets/x"}},
		},
	}
	deps.Manifests = &vrunmocks.FakeManifestSource{Manifests: map[[2]string]manifest.Manifest{
		{"plan-skill", "ref"}: {SkillID: "plan-skill", GoldenSlug: "ref", AllowedPaths: []string{"src/**"}},
	}}

	got := runToTerminal(t, deps, repo, "r-mut", vr.TupleKindSkill, "plan-skill")
	require.Equal(t, vr.VerdictUnexpectedMutation, got.TerminalVerdict)
}

func TestWorker_SkillRun_NormalizesGeneratedDiffPaths(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	deps.AgentMgr = &vrunmocks.FakeAgentManager{
		StartRunID: "amr-1",
		WaitResult: vrun.RunSummary{
			DiffPaths: []manifest.DiffFile{{Path: "/tmp/generated/ref/src/App.tsx"}},
		},
	}
	deps.Manifests = &vrunmocks.FakeManifestSource{Manifests: map[[2]string]manifest.Manifest{
		{"plan-skill", "ref"}: {SkillID: "plan-skill", GoldenSlug: "ref", AllowedPaths: []string{"src/**"}},
	}}

	got := runToTerminal(t, deps, repo, "r-normalize", vr.TupleKindSkill, "plan-skill")
	require.Equal(t, vr.VerdictPass, got.TerminalVerdict)
}

func TestWorker_SkillRun_AgentManagerUnavailable(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	deps.AgentMgr = &vrunmocks.FakeAgentManager{
		StartErr: vrun.ErrDependencyUnavailable{Dependency: "agent-manager", Reason: "scenario not running"},
	}

	got := runToTerminal(t, deps, repo, "r-down", vr.TupleKindSkill, "plan-skill")
	require.Equal(t, vr.VerdictRunFailure, got.TerminalVerdict)
	require.Contains(t, got.ErrorMessage, "scenario not running")
}

func TestWorker_ToolRun_HappyPath(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	now := deps.Clock.Now()
	tools := &vrunmocks.FakeToolRunner{Result: vrun.ToolResult{
		Ran: true, ExpectationMet: true, StartedAt: now, EndedAt: now.Add(time.Second),
	}}
	deps.Tools = tools

	got := runToTerminal(t, deps, repo, "r-tool", vr.TupleKindTool, "test-genie")
	require.Equal(t, vr.VerdictPass, got.TerminalVerdict)
	require.Equal(t, "/tmp/generated/ref", tools.LastPath)
}

// A seam-level invoke error means the tool could not be run at all → this
// is a RUN failure, not a tool/template regression.
func TestWorker_ToolRun_InvokeErrorIsRunFailure(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	deps.Tools = &vrunmocks.FakeToolRunner{Err: errors.New("binary not found")}

	got := runToTerminal(t, deps, repo, "r-toolfail", vr.TupleKindTool, "test-genie")
	require.Equal(t, vr.VerdictRunFailure, got.TerminalVerdict)
}

// The tool ran but its success expectation did not hold → TOOL failure.
func TestWorker_ToolRun_ExpectationMissedIsToolFailure(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	now := deps.Clock.Now()
	deps.Tools = &vrunmocks.FakeToolRunner{Result: vrun.ToolResult{
		Ran: true, ExpectationMet: false, Detail: "2 phase(s) failed: smoke, unit",
		ErrorReason: "2 phase(s) failed: smoke, unit",
		RawOutput:   []byte(`{"success":false}`),
		StartedAt:   now, EndedAt: now.Add(time.Second),
	}}

	got := runToTerminal(t, deps, repo, "r-toolexp", vr.TupleKindTool, "test-genie")
	require.Equal(t, vr.VerdictToolFailure, got.TerminalVerdict)
}

// waitFor polls cond until it returns true or timeout elapses. Fails
// the test if the deadline expires.
func waitFor(t *testing.T, cond func() bool, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("waitFor: condition did not become true within %s", timeout)
}

func TestWorker_SkillRun_ApprovalPendingIsDefinitiveRunFailure(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	deps.AgentMgr = &vrunmocks.FakeAgentManager{
		StartErr: &vrun.AuthorizationApprovalPendingError{Subject: "development-toolchain-validator", Detail: "operator approval pending"},
	}
	got := runToTerminal(t, deps, repo, "r-approval", vr.TupleKindSkill, "plan-skill")
	require.Equal(t, vr.VerdictRunFailure, got.TerminalVerdict)
	require.Contains(t, got.ErrorMessage, "authorization approval pending")
	require.Contains(t, got.ErrorMessage, "operator approval pending")
}

func TestWorker_ToolRun_PersistsStartTimeAndTerminalRecord(t *testing.T) {
	deps, repo, _ := newWorkerDeps(t)
	startedAt := deps.Clock.Now()
	endedAt := startedAt.Add(17 * time.Second)
	rawOutput := []byte(`{"success":true,"phases":14}`)
	deps.Tools = &vrunmocks.FakeToolRunner{Result: vrun.ToolResult{
		Ran: true, ExpectationMet: true, Detail: "all 14 phases passed",
		RawOutput: rawOutput, StartedAt: startedAt, EndedAt: endedAt,
	}}

	got := runToTerminal(t, deps, repo, "r-tool-record", vr.TupleKindTool, "test-genie")
	require.Equal(t, vrun.StatusTerminal, got.Status)
	require.Equal(t, startedAt, got.StartedAt, "the claim must durably start the run before tool execution")
	require.Equal(t, endedAt, got.EndedAt)
	require.Equal(t, vr.VerdictPass, got.TerminalVerdict)

	result, err := deps.Records.List(context.Background(), vr.ListFilter{
		TupleKind: vr.TupleKindTool, SubjectID: "test-genie", GoldenSlug: "ref",
	}, 10, "")
	require.NoError(t, err)
	require.Len(t, result.Records, 1)
	record := result.Records[0]
	require.Equal(t, vr.TupleKindTool, record.TupleKind)
	require.Equal(t, "test-genie", record.SubjectID)
	require.Equal(t, "ref", record.GoldenSlug)
	require.Equal(t, startedAt, record.StartedAt)
	require.Equal(t, endedAt, record.EndedAt)
	require.Equal(t, vr.VerdictPass, record.Verdict)
	require.Equal(t, "all 14 phases passed", record.ToolDetail)
	require.Equal(t, string(rawOutput), record.ToolRawOutput)
}
