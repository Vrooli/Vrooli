package library

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/provenance"
	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library"

	programspb "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	"google.golang.org/protobuf/types/known/structpb"
	internalbindings "program-runtime/internal/bindings"
	"program-runtime/internal/contracts"
	"program-runtime/internal/library"
	"program-runtime/internal/programs"
	"program-runtime/internal/sessions"
)

type captureRunner struct {
	source       chan string
	materialized bool
	helper       *programs.HelperContract
	stdout       string
	programID    string
	bindings     []programs.BindingSpec
	grants       map[string]struct{}
	sessions     *sessions.Manager
}

type heldRunner struct{ release chan struct{} }

type countedDeclaredRunner struct {
	calls   atomic.Int32
	release chan struct{}
}

func TestAgentProvenanceIsRefusedBeforeDeclaredProgramEffects(t *testing.T) {
	manager := sessions.NewManager(sessions.Options{})
	runner := &countedDeclaredRunner{}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: contracts.NewIndex(), sessions: manager, programs: service}
	request := &programsv1.RunDeclaredProgramRequest{Name: "missing.program", Provenance: programspb.Provenance_PROVENANCE_AGENT}
	_, err := h.RunDeclaredProgram(context.Background(), connect.NewRequest(request))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = h.CloseDeclaredAdmission(context.Background(), connect.NewRequest(request))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Empty(t, manager.List(context.Background()))
	require.Zero(t, runner.calls.Load())
}

func (r *countedDeclaredRunner) Execute(context.Context, string, string, bool) (programs.Result, error) {
	r.calls.Add(1)
	if r.release != nil {
		<-r.release
	}
	return programs.Result{Stdout: `{"status":"ok"}`}, nil
}

func (r *countedDeclaredRunner) ExecuteWithMetadataAndLimitsAndCallerAndBindings(ctx context.Context, sessionID, _, _, _ string, _ programs.Caller, _ bool, _ programs.ExecutionLimits, _ []programs.BindingSpec) (programs.Result, error) {
	return r.Execute(ctx, sessionID, "", false)
}

func TestGetDeclaredExecutionIsReadOnlyAndPreservesOriginalReceipt(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("command-center", "vision-walk-prep")
	require.True(t, ok)
	manager := sessions.NewManager(sessions.Options{})
	runner := &countedDeclaredRunner{}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, sessions: manager, programs: service}
	query := &programsv1.GetDeclaredExecutionRequest{Name: contract.ID, IdempotencyKey: "observe-original"}
	missing, err := h.GetDeclaredExecution(t.Context(), connect.NewRequest(query))
	require.NoError(t, err)
	require.EqualValues(t, 2, missing.Msg.AdmissionContractVersion)
	require.False(t, missing.Msg.Found)
	require.Nil(t, missing.Msg.Program)
	require.Empty(t, manager.List(t.Context()))
	require.Zero(t, runner.calls.Load())
	admitted, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{Name: contract.ID, ExpectedDigest: contract.Digest, IdempotencyKey: query.IdempotencyKey, AdmissionDeadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Provenance: programspb.Provenance_PROVENANCE_TEST}))
	require.NoError(t, err)
	for range 2 {
		// Recreating the handler must only observe the same durable identity.
		observed, err := (&handler{programs: service}).GetDeclaredExecution(t.Context(), connect.NewRequest(query))
		require.NoError(t, err)
		require.True(t, observed.Msg.Found)
		require.Equal(t, admitted.Msg.Program.Id, observed.Msg.Program.Id)
		require.Equal(t, admitted.Msg.Program.RequestDigest, observed.Msg.Program.RequestDigest)
		require.Equal(t, admitted.Msg.Program.Status, observed.Msg.Program.Status)
		require.Empty(t, observed.Msg.Program.Source)
	}
	require.EqualValues(t, 1, runner.calls.Load())
	for _, key := range []string{"", " padded", "line\nbreak", strings.Repeat("x", 129)} {
		_, err := h.GetDeclaredExecution(t.Context(), connect.NewRequest(&programsv1.GetDeclaredExecutionRequest{Name: contract.ID, IdempotencyKey: key}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	require.EqualValues(t, 1, runner.calls.Load())
}

func TestVerifiedDeclaredExecutionReplayAndGetRequireSameOwner(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("command-center", "vision-walk-prep")
	require.True(t, ok)
	manager := sessions.NewManager(sessions.Options{})
	runner := &countedDeclaredRunner{}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, sessions: manager, programs: service}
	owner := provenance.NewContext(t.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "owner-run", ProfileKey: "codex"})
	other := provenance.NewContext(t.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "other-run", ProfileKey: "codex"})
	key := "owner-bound-replay"
	deadline := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	caller := &programspb.Caller{RunId: "spoofed-run", AgentProfile: "spoofed-profile"}
	request := &programsv1.RunDeclaredProgramRequest{Name: contract.ID, ExpectedDigest: contract.Digest, IdempotencyKey: key, AdmissionDeadline: deadline, Provenance: programspb.Provenance_PROVENANCE_AGENT, Caller: caller}
	accepted, err := h.RunDeclaredProgram(owner, connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, "owner-run", accepted.Msg.Program.CallerRunId)
	require.Equal(t, "codex", accepted.Msg.Program.CallerAgentProfile)
	require.True(t, accepted.Msg.Program.CallerIdentityVerified)
	require.EqualValues(t, 1, runner.calls.Load())

	query := &programsv1.GetDeclaredExecutionRequest{Name: contract.ID, IdempotencyKey: key}
	_, err = h.GetDeclaredExecution(t.Context(), connect.NewRequest(query))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = h.GetDeclaredExecution(other, connect.NewRequest(query))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	observed, err := h.GetDeclaredExecution(owner, connect.NewRequest(query))
	require.NoError(t, err)
	require.True(t, observed.Msg.Found)
	require.Equal(t, accepted.Msg.Program.Id, observed.Msg.Program.Id)
	require.Equal(t, "owner-run", observed.Msg.Program.CallerRunId)

	_, err = h.RunDeclaredProgram(other, connect.NewRequest(request))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.EqualValues(t, 1, runner.calls.Load(), "cross-run replay must not execute or replace the stored record")
}

func TestCloseDeclaredAdmissionPreservesAlreadyRunningExecution(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("command-center", "vision-walk-prep")
	require.True(t, ok)
	manager := sessions.NewManager(sessions.Options{})
	runner := &countedDeclaredRunner{release: make(chan struct{})}
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(runner.release) }) })
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, programs: service, sessions: manager}
	req := &programsv1.RunDeclaredProgramRequest{Name: contract.ID, ExpectedDigest: contract.Digest, IdempotencyKey: "already-running", AdmissionDeadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Provenance: programspb.Provenance_PROVENANCE_TEST, Async: true}
	admitted, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	closed, err := h.CloseDeclaredAdmission(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	require.Equal(t, admitted.Msg.Program.Id, closed.Msg.Program.Id)
	require.False(t, closed.Msg.Terminal, "closure falsely stopped already-admitted work")
	require.Len(t, manager.List(t.Context()), 1)
	once.Do(func() { close(runner.release) })
	terminal, done, err := service.Wait(t.Context(), admitted.Msg.Program.Id, 5*time.Second)
	require.NoError(t, err)
	require.True(t, done)
	require.Equal(t, programspb.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, terminal.Status)
	require.EqualValues(t, 1, runner.calls.Load())
	// An unused key is closed without a session or even a session manager.
	req.IdempotencyKey = "never-dispatched"
	closed, err = (&handler{contracts: index, programs: service}).CloseDeclaredAdmission(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	require.True(t, closed.Msg.Terminal)
	require.Empty(t, closed.Msg.Program.SessionId)
	require.Empty(t, closed.Msg.Program.Source)
}

func TestDeclaredGrantsAreExplicitAndLimitedToPinnedDestructiveBindings(t *testing.T) {
	contract := contracts.Contract{Bindings: []contracts.BindingRef{{ID: "workspace-sandbox/change/promote", Effect: "destructive"}, {ID: "test-genie/validation/get", Effect: "read"}, {ID: "workspace-sandbox/replay-seal/create", Effect: "write"}}}
	grants, err := declaredGrants(contract, []string{"binding:workspace-sandbox/change/promote", "binding:workspace-sandbox/change/promote"})
	require.NoError(t, err)
	require.Equal(t, []string{"binding:workspace-sandbox/change/promote"}, grants)
	for _, grant := range []string{"effect:destructive", "filesystem:write", "network:internal", "binding:workspace-sandbox/*", "binding:test-genie/validation/get", "binding:workspace-sandbox/replay-seal/create", "binding:unrelated/ops/delete"} {
		_, err := declaredGrants(contract, []string{grant})
		require.Error(t, err, "overbroad or undeclared grant: %s", grant)
	}
	none, err := declaredGrants(contract, nil)
	require.NoError(t, err)
	require.Empty(t, none, "contract declaration must not mint authority")
}

func TestDeclaredKeyConcurrentHandlersReclaimOnlyUnusedSessions(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("command-center", "vision-walk-prep")
	require.True(t, ok)
	const count = 4
	ready, release := make(chan struct{}, count), make(chan struct{})
	runner := &countedDeclaredRunner{release: make(chan struct{})}
	var once, preflightOnce sync.Once
	t.Cleanup(func() { preflightOnce.Do(func() { close(release) }); once.Do(func() { close(runner.release) }) })
	manager := sessions.NewManager(sessions.Options{})
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission, Preflight: func(string) []*programspb.Diagnostic { ready <- struct{}{}; <-release; return nil }})
	h := &handler{contracts: index, sessions: manager, programs: service}
	request := &programsv1.RunDeclaredProgramRequest{Name: contract.ID, ExpectedDigest: contract.Digest, IdempotencyKey: "concurrent-handler", AdmissionDeadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Provenance: programspb.Provenance_PROVENANCE_TEST, Async: true}
	type result struct {
		response *connect.Response[programsv1.RunDeclaredProgramResponse]
		err      error
	}
	results := make(chan result, count)
	for range count {
		go func() {
			r, e := h.RunDeclaredProgram(t.Context(), connect.NewRequest(request))
			results <- result{r, e}
		}()
	}
	for range count {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			t.Fatal("handlers did not rendezvous")
		}
	}
	preflightOnce.Do(func() { close(release) })
	var id, session string
	for range count {
		r := <-results
		require.NoError(t, r.err)
		if id == "" {
			id, session = r.response.Msg.Program.Id, r.response.Msg.Program.SessionId
		}
		require.Equal(t, id, r.response.Msg.Program.Id)
		require.Equal(t, session, r.response.Msg.Program.SessionId)
	}
	require.Len(t, manager.List(t.Context()), 1, "losing admissions leaked sessions")
	_, err = manager.Get(t.Context(), session)
	require.NoError(t, err, "a replay reclaimed the winner's active session")
	once.Do(func() { close(runner.release) })
	request.Async = false
	r, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.True(t, r.Msg.Terminal)
	require.Equal(t, id, r.Msg.Program.Id)
	require.EqualValues(t, 1, runner.calls.Load())
}

func TestDeclaredKeyInvalidTransportIsRejectedWithoutSessions(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("command-center", "vision-walk-prep")
	require.True(t, ok)
	manager := sessions.NewManager(sessions.Options{})
	runner := &countedDeclaredRunner{}
	h := &handler{contracts: index, sessions: manager, programs: programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})}
	for _, missing := range []string{"digest", "deadline", "key"} {
		r := &programsv1.RunDeclaredProgramRequest{Name: contract.ID, ExpectedDigest: contract.Digest, IdempotencyKey: "key", AdmissionDeadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Provenance: programspb.Provenance_PROVENANCE_TEST}
		switch missing {
		case "digest":
			r.ExpectedDigest = ""
		case "deadline":
			r.AdmissionDeadline = ""
		case "key":
			r.IdempotencyKey = ""
		}
		_, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(r))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), missing)
	}
	require.Empty(t, manager.List(t.Context()))
	require.Zero(t, runner.calls.Load())
}

func TestDeclaredRequestKeyReattachesAfterOwnerRestartWithoutRepeatingEffects(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("command-center", "vision-walk-prep")
	require.True(t, ok)
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(programs.Schema)))
	runner := &countedDeclaredRunner{}
	newHandler := func() *handler {
		manager := sessions.NewManager(sessions.Options{})
		return &handler{contracts: index, sessions: manager, programs: programs.NewService(programs.Options{Store: db, Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})}
	}
	request := &programsv1.RunDeclaredProgramRequest{Name: contract.ID, ExpectedDigest: contract.Digest, IdempotencyKey: "qualification-attempt-1", AdmissionDeadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Provenance: programspb.Provenance_PROVENANCE_TEST}
	first, err := newHandler().RunDeclaredProgram(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.True(t, first.Msg.Terminal)
	recovered, err := newHandler().RunDeclaredProgram(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, first.Msg.Program.Id, recovered.Msg.Program.Id, "lost response must recover the retained execution")
	require.EqualValues(t, 1, runner.calls.Load(), "reattachment repeated effects")
}

func (r *heldRunner) Execute(context.Context, string, string, bool) (programs.Result, error) {
	<-r.release
	return programs.Result{Stdout: `{"status":"ok"}`}, nil
}

func (r *heldRunner) ExecuteWithMetadataAndLimitsAndCallerAndBindings(ctx context.Context, sessionID, _, _, _ string, _ programs.Caller, _ bool, _ programs.ExecutionLimits, _ []programs.BindingSpec) (programs.Result, error) {
	return r.Execute(ctx, sessionID, "", false)
}

func TestDeclaredAsyncAcceptanceSurvivesObserverCancellation(t *testing.T) { // [REQ:PRT-P0-010]
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	manager := sessions.NewManager(sessions.Options{})
	runner := &heldRunner{release: make(chan struct{})}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, sessions: manager, programs: service}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	response, err := h.RunDeclaredProgram(ctx, connect.NewRequest(&programsv1.RunDeclaredProgramRequest{
		Name: "command-center.vision-walk-prep", Provenance: programspb.Provenance_PROVENANCE_TEST, Async: true,
	}))
	require.NoError(t, err)
	require.NotEmpty(t, response.Msg.GetProgram().GetId())
	require.False(t, response.Msg.Terminal)
	cancel()
	_, err = manager.Get(context.Background(), response.Msg.Program.SessionId)
	require.NoError(t, err, "observation cancellation must not reclaim an active execution")
	close(runner.release)
	program, terminal, err := service.Wait(context.Background(), response.Msg.Program.Id, time.Second)
	require.NoError(t, err)
	require.True(t, terminal)
	require.Equal(t, programspb.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, program.Status)
}

func (r *captureRunner) Execute(_ context.Context, _ string, source string, materialized bool) (programs.Result, error) {
	r.materialized = materialized
	r.source <- source
	if r.stdout != "" {
		return programs.Result{Stdout: r.stdout}, nil
	}
	return programs.Result{Stdout: "{'status': 'ok'}\n"}, nil
}

func (r *captureRunner) ExecuteWithMetadataAndLimitsAndCaller(ctx context.Context, sessionID, _, _, source string, _ programs.Caller, materialized bool, limits programs.ExecutionLimits) (programs.Result, error) {
	r.helper = limits.DeclaredContract
	return r.Execute(ctx, sessionID, source, materialized)
}

func (r *captureRunner) ExecuteWithMetadataAndLimitsAndCallerAndBindings(ctx context.Context, sessionID, programID, _, source string, _ programs.Caller, materialized bool, limits programs.ExecutionLimits, bindings []programs.BindingSpec) (programs.Result, error) {
	r.programID = programID
	r.bindings = append([]programs.BindingSpec(nil), bindings...)
	r.helper = limits.DeclaredContract
	if r.sessions != nil {
		if session, err := r.sessions.Get(ctx, sessionID); err == nil {
			r.grants = session.Grants
		}
	}
	return r.Execute(ctx, sessionID, source, materialized)
}

func TestDeclaredRunCarriesPinnedHelperContractToRealKernel(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	child, ok := index.Get("web-console", "native-thread-state")
	require.True(t, ok)
	parent, ok := index.Get("program-runtime", "research-supervision-read")
	require.True(t, ok)
	engine := filepath.Join(root, "scenarios", "program-runtime", "kernel", "host", "engine.py")
	runner := programs.NewSubprocessRunner(engine)
	defer runner.Close()
	runner.SetLibraryProvider(func() []programs.LibrarySpec {
		return []programs.LibrarySpec{{
			Name: child.Name, Scenario: child.Scenario, Contract: true, Current: true, Version: 1,
			Declaration: child.Declaration, Digest: child.Digest,
			Source: `import json
print(json.dumps({"program":"web-console.native-thread-state","version":"1","status":"ok","phase":"report","inputs":{},"signals":{"threads":[]},"errors":[],"evidence":[]}))`,
		}}
	})
	manager := sessions.NewManager(sessions.Options{})
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission, ValidateSession: func(id string) bool {
		_, err := manager.Get(context.Background(), id)
		return err == nil
	}})
	h := &handler{contracts: index, sessions: manager, programs: service}
	inputs, err := structpb.NewStruct(map[string]any{"session_id": "session", "threads": []any{"thread"}})
	require.NoError(t, err)
	result, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{
		Name: parent.ID, ExpectedDigest: parent.Digest, Inputs: inputs, Provenance: programspb.Provenance_PROVENANCE_TEST,
	}))
	require.NoError(t, err)
	require.Equal(t, programspb.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, result.Msg.GetProgram().GetStatus(), result.Msg.GetProgram().GetFailureDetail())
	require.Equal(t, parent.Digest, result.Msg.GetProgram().GetProgramDigest(), "declared parent is executed from its exact pinned artifact")
	var envelope struct {
		Evidence []struct {
			Program  string            `json:"program"`
			Artifact map[string]string `json:"artifact"`
		} `json:"evidence"`
		Signals struct {
			Sources map[string]struct {
				Status string `json:"status"`
			} `json:"sources"`
		} `json:"signals"`
	}
	require.NoError(t, json.Unmarshal([]byte(result.Msg.GetProgram().GetStdout()), &envelope))
	require.Equal(t, "ok", envelope.Signals.Sources["native_state"].Status)
	require.Len(t, envelope.Evidence, 1)
	require.Equal(t, "native_state", envelope.Evidence[0].Program)
	require.Equal(t, child.Digest, envelope.Evidence[0].Artifact["digest"], "composed child evidence names the exact pinned library artifact")
}

func TestListLibraryWithoutQueryIncludesDeclaredContractRows(t *testing.T) {
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), db,
		apidb.SchemaProviderFunc(programs.Schema),
		apidb.SchemaProviderFunc(internalbindings.Schema),
		apidb.SchemaProviderFunc(library.Schema)))

	repoRoot, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(repoRoot))

	h := &handler{repo: library.NewRepository(db), contracts: index}
	response, err := h.ListLibrary(context.Background(), connect.NewRequest(&programsv1.ListLibraryRequest{Limit: 100}))
	require.NoError(t, err)

	var found bool
	for _, program := range response.Msg.GetPrograms() {
		if program.GetName() == "program-runtime.setpoint-read" {
			found = true
			require.Equal(t, "contract", program.GetKind())
			require.Equal(t, "program-runtime", program.GetScenario())
			break
		}
	}
	require.True(t, found, "bare library list must include declared contract rows")
	got, err := h.GetLibrary(context.Background(), connect.NewRequest(&programsv1.GetLibraryRequest{Name: "device-control.browser-smoke-flow"}))
	require.NoError(t, err)
	require.Contains(t, got.Msg.GetProgram().GetSource(), "smoke-flow")
	require.Equal(t, "contract", got.Msg.GetProgram().GetKind())
}

func TestListLibraryRefreshesChangedDeclaredSource(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "program-runtime")

	liveRoot, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	for _, file := range []struct{ source, destination string }{
		{filepath.Join(liveRoot, "scenarios", "program-runtime", "schemas", "program-contract.schema.json"), filepath.Join(fixture.Root, "scenarios", "program-runtime", "schemas", "program-contract.schema.json")},
		{filepath.Join(liveRoot, "scenarios", "program-runtime", ".vrooli", "program-runtime", "failure-triage.json"), filepath.Join(fixture.Root, "scenarios", "program-runtime", ".vrooli", "program-runtime", "failure-triage.json")},
		{filepath.Join(liveRoot, "scenarios", "program-runtime", ".vrooli", "program-runtime", "failure-triage.py"), filepath.Join(fixture.Root, "scenarios", "program-runtime", ".vrooli", "program-runtime", "failure-triage.py")},
	} {
		data, readErr := os.ReadFile(file.source)
		require.NoError(t, readErr)
		require.NoError(t, os.MkdirAll(filepath.Dir(file.destination), 0o755))
		require.NoError(t, os.WriteFile(file.destination, data, 0o644))
	}

	index := contracts.NewIndex()
	require.NoError(t, index.Load(fixture.Root))
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(library.Schema)))
	h := &handler{repo: library.NewRepository(db), contracts: index, repoRoot: fixture.Root}
	list := func() string {
		response, listErr := h.ListLibrary(context.Background(), connect.NewRequest(&programsv1.ListLibraryRequest{Limit: 100}))
		require.NoError(t, listErr)
		for _, program := range response.Msg.GetPrograms() {
			if program.GetName() == "program-runtime.failure-triage" {
				return program.GetContentDigest()
			}
		}
		t.Fatal("declared failure-triage program missing from library listing")
		return ""
	}
	initialDigest := list()

	sourcePath := filepath.Join(fixture.Root, "scenarios", "program-runtime", ".vrooli", "program-runtime", "failure-triage.py")
	source, err := os.ReadFile(sourcePath)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(sourcePath, append(source, []byte("# changed after index load\n")...), 0o644))
	future := time.Now().Add(time.Second)
	require.NoError(t, os.Chtimes(sourcePath, future, future))

	refreshedDigest := list()
	require.NotEqual(t, initialDigest, refreshedDigest, "library discovery must publish the current source digest after an edit")
}

func TestListLibraryReturnsUnavailableWhenRefreshFails(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "scenarios"), []byte("not a directory"), 0o644))
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(library.Schema)))
	h := &handler{repo: library.NewRepository(db), contracts: contracts.NewIndex(), repoRoot: root}

	_, err := h.ListLibrary(t.Context(), connect.NewRequest(&programsv1.ListLibraryRequest{Limit: 100}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

func BenchmarkListLibraryRefreshCost(b *testing.B) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		b.Fatal(err)
	}
	index := contracts.NewIndex()
	if err := index.Load(root); err != nil {
		b.Fatal(err)
	}

	b.Run("before_cached_index_only", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = index.List()
		}
	})
	b.Run("after_refresh_before_list", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := index.Refresh(root); err != nil {
				b.Fatal(err)
			}
			_ = index.List()
		}
	})
}

func TestRunDeclaredProgramResolvesDefaultsWaitsAndReclaimsSession(t *testing.T) { // [REQ:REQ-P2-010]
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))

	manager := sessions.NewManager(sessions.Options{})
	runner := &captureRunner{source: make(chan string, 1), stdout: `{"program":"agent-manager.supervision-evaluate","version":"1","status":"ok","phase":"report","inputs":{},"signals":{"disposition":"quiet","classification":"quiet","confidence":null,"abstained":false,"recommended_action":"observe","next_cursor":null,"cursor_reset":false,"wake_condition":{"kind":"immediate","after_seconds":0},"policy_version":"fixture-v1","inference_calls":0,"event_count":0,"friction_count":0,"run_count":0},"errors":[],"evidence":[]}`}
	store := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), store, apidb.SchemaProviderFunc(programs.Schema)))
	service := programs.NewService(programs.Options{
		Store:            store,
		Runner:           runner,
		AuthorizeSession: manager.AuthorizeSubmission,
		UsageReceipt: func(ctx context.Context, id string) (programs.UsageReceipt, error) {
			session, err := manager.Get(ctx, id)
			if err != nil {
				return programs.UsageReceipt{}, err
			}
			if !strings.HasPrefix(session.Name, "declared-program:") {
				return programs.UsageReceipt{}, nil
			}
			return programs.UsageReceipt{AccountingComplete: true, ChargeMeasured: true, Basis: "dedicated_declared_session"}, nil
		},
		ValidateSession: func(id string) bool {
			_, getErr := manager.Get(context.Background(), id)
			return getErr == nil
		},
	})
	h := &handler{contracts: index, repoRoot: root, sessions: manager, programs: service}
	input, err := structpb.NewStruct(map[string]any{
		"policy": map[string]any{
			"version": "fixture-v1", "event_count_threshold": 3.0,
			"friction_threshold": 0.8, "quiet_seconds": 30.0,
			"event_count_enabled": false, "friction_enabled": false, "terminal_enabled": false,
			"deadline_reached": false, "quiet_reached": false,
			"allowed_actions": []any{"observe", "park"},
		},
		"current_cursor":       "cursor-1",
		"proposed_next_cursor": "cursor-1",
		"allow_inference":      false,
	})
	require.NoError(t, err)
	contract, _ := index.Get("agent-manager", "supervision-evaluate")
	require.Len(t, contract.Digest, 64)
	response, err := h.RunDeclaredProgram(context.Background(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{
		Name: "agent-manager.supervision-evaluate", ExpectedDigest: contract.Digest, Inputs: input, Provenance: programspb.Provenance_PROVENANCE_TEST,
	}))
	require.NoError(t, err)
	require.True(t, response.Msg.GetTerminal())
	require.Equal(t, programspb.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, response.Msg.GetProgram().GetStatus())
	rows := service.List(context.Background(), response.Msg.GetProgram().GetSessionId(), true)
	require.NotEmpty(t, rows)
	require.Equal(t, "agent-manager.supervision-evaluate", rows[0].GetProgramName()) // [REQ:PRT-P1-006]
	require.Equal(t, contract.Digest, rows[0].GetProgramDigest())
	require.Empty(t, response.Msg.GetProgram().GetSource(), "execution response must not echo executable source")
	require.Less(t, response.Msg.GetWaitedMillis(), int64(1000), "waited time must report elapsed time, not the configured ceiling")
	_, driftErr := h.RunDeclaredProgram(context.Background(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{Name: "agent-manager.supervision-evaluate", ExpectedDigest: strings.Repeat("0", 64), Inputs: input, Provenance: programspb.Provenance_PROVENANCE_TEST}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(driftErr))
	source := <-runner.source
	require.NotNil(t, runner.helper, "declared execution must carry its pinned helper contract")
	var outputs map[string]any
	require.NoError(t, json.Unmarshal(runner.helper.Outputs, &outputs))
	require.Contains(t, outputs, "status")
	require.Contains(t, source, `\"allow_inference\":false`)
	require.Contains(t, source, `\"events\":[]`)
	require.True(t, strings.Contains(source, "json.loads(") && strings.Contains(source, "supervision-evaluate"))
	_, getErr := manager.Get(context.Background(), response.Msg.GetProgram().GetSessionId())
	require.True(t, errors.Is(getErr, sessions.ErrNotFound))
	restarted := programs.NewService(programs.Options{Store: store})
	retained, err := restarted.Get(context.Background(), response.Msg.GetProgram().GetId())
	require.NoError(t, err)
	require.True(t, retained.GetUsageAccountingComplete())
	require.True(t, retained.GetUsageChargeMeasured())
	require.Equal(t, "dedicated_declared_session", retained.GetUsageBasis())
}

func TestOperatorPayloadAdmissionKeepsExactBrowserBindingScope(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("device-control", "browser-do-task")
	require.True(t, ok)

	registry, err := internalbindings.Load(root)
	require.NoError(t, err)
	registry.SetReachabilityResolver(func(context.Context, string) (string, error) { return "http://127.0.0.1", nil })
	manager := sessions.NewManager(sessions.Options{})
	runner := &captureRunner{
		source:   make(chan string, 1),
		sessions: manager,
		stdout:   `{"program":"device-control.browser-do-task","version":"6","status":"ok","phase":"report","inputs":{},"signals":{"result":null,"candidates":[],"search_degradations":[],"reused_workflow":false,"outcome":"unknown","learning":{}},"errors":[],"evidence":[]}`,
	}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, repoRoot: root, bindings: registry, sessions: manager, programs: service}
	inputs, err := structpb.NewStruct(map[string]any{
		"task":                 "Open the product listing and verify the public price",
		"workflow_id":          "8d393a2b-7b93-4d39-8cd4-62d8e7d93322",
		"version":              4,
		"parameters":           map[string]any{"sku": "public-item-17", "expected_currency": "USD"},
		"postconditions":       []any{map[string]any{"selector": "[data-testid='price']", "mode": "text_contains", "value": "$"}},
		"effect_policy":        "read_only",
		"authorized_workflows": []any{"8d393a2b-7b93-4d39-8cd4-62d8e7d93322@4"},
	})
	require.NoError(t, err)
	response, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{
		Name: contract.ID, ExpectedDigest: contract.Digest, Inputs: inputs,
		IdempotencyKey: "mb3-operator-payload-admission", AdmissionDeadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano),
		Provenance: programspb.Provenance_PROVENANCE_TEST,
		Caller:     &programspb.Caller{Harness: "mb3-operator-contract-test"},
	}))
	require.NoError(t, err)
	require.True(t, response.Msg.GetTerminal())
	require.Equal(t, programspb.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, response.Msg.GetProgram().GetStatus())
	require.Equal(t, contract.ID, response.Msg.GetProgram().GetProgramName())
	require.Equal(t, contract.Digest, response.Msg.GetProgram().GetProgramDigest())
	require.NotEmpty(t, response.Msg.GetProgram().GetId())
	require.Equal(t, response.Msg.GetProgram().GetId(), runner.programID, "the bridge execution must use the durable accepted identity")
	require.Equal(t, contract.BindingIDs, bindingSpecIDs(runner.bindings), "kernel route namespace must equal the pinned contract allowlist")
	require.Empty(t, runner.grants, "this read-only payload derives no destructive grant")
	source := <-runner.source
	require.Contains(t, source, "Open the product listing and verify the public price")
	require.Contains(t, source, "public-item-17")
	require.Contains(t, source, "8d393a2b-7b93-4d39-8cd4-62d8e7d93322")
	require.NotContains(t, source, "binding:unrelated")

	stored, err := h.GetDeclaredExecution(t.Context(), connect.NewRequest(&programsv1.GetDeclaredExecutionRequest{Name: contract.ID, IdempotencyKey: "mb3-operator-payload-admission"}))
	require.NoError(t, err)
	require.True(t, stored.Msg.GetFound())
	require.Equal(t, response.Msg.GetProgram().GetId(), stored.Msg.GetProgram().GetId())
	require.Equal(t, contract.ID, stored.Msg.GetProgram().GetProgramName())
	require.Equal(t, contract.Digest, stored.Msg.GetProgram().GetProgramDigest())
	require.Empty(t, stored.Msg.GetProgram().GetSource(), "durable readers do not need executable source to prove identity")
}

func bindingSpecIDs(bindings []programs.BindingSpec) []string {
	ids := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		ids = append(ids, binding.ID)
	}
	return ids
}

func TestDeclaredGrantIsDerivedAtAdmissionAndOverbroadGrantNeverRuns(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	contract, ok := index.Get("program-runtime", "optimize")
	require.True(t, ok)
	registry, err := internalbindings.Load(root)
	require.NoError(t, err)
	registry.SetReachabilityResolver(func(context.Context, string) (string, error) { return "http://127.0.0.1", nil })
	manager := sessions.NewManager(sessions.Options{})
	runner := &captureRunner{source: make(chan string, 2), sessions: manager}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, repoRoot: root, bindings: registry, sessions: manager, programs: service}
	inputs, err := structpb.NewStruct(map[string]any{"request": map[string]any{"run_id": "mb3-admission-grant-proof"}, "wait_ms": 1})
	require.NoError(t, err)
	grant := "binding:program-runtime/optimization/submit"
	accepted, err := h.RunDeclaredProgram(t.Context(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{
		Name: contract.ID, ExpectedDigest: contract.Digest, Inputs: inputs,
		Provenance: programspb.Provenance_PROVENANCE_TEST, Async: true, Grants: []string{grant},
	}))
	require.NoError(t, err)
	require.False(t, accepted.Msg.GetTerminal())
	<-runner.source
	require.Equal(t, []string{grant}, sessionGrantList(runner.grants))
	require.Equal(t, contract.BindingIDs, bindingSpecIDs(runner.bindings))

	_, err = h.RunDeclaredProgram(t.Context(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{
		Name: contract.ID, ExpectedDigest: contract.Digest, Inputs: inputs,
		Provenance: programspb.Provenance_PROVENANCE_TEST, Async: true,
		Grants: []string{"binding:program-runtime/optimization/*"},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	select {
	case <-runner.source:
		t.Fatal("overbroad grant dispatched a second declared execution")
	default:
	}
}

func sessionGrantList(grants map[string]struct{}) []string {
	values := make([]string, 0, len(grants))
	for grant := range grants {
		values = append(values, grant)
	}
	return values
}

func TestDeclaredBriefingSelectsExpandedOutputTier(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	manager := sessions.NewManager(sessions.Options{})
	runner := &captureRunner{source: make(chan string, 1)}
	service := programs.NewService(programs.Options{Runner: runner, AuthorizeSession: manager.AuthorizeSubmission})
	h := &handler{contracts: index, repoRoot: root, sessions: manager, programs: service}
	result, err := h.RunDeclaredProgram(context.Background(), connect.NewRequest(&programsv1.RunDeclaredProgramRequest{Name: "command-center.vision-walk-prep", Provenance: programspb.Provenance_PROVENANCE_TEST}))
	require.NoError(t, err)
	require.True(t, result.Msg.Terminal)
	require.True(t, runner.materialized, "complete briefing must use the declared 64 KB output tier")
}

// All checked-in browser programs must resolve against the installed command
// tree. Nested commands share a group with the native device commands.
func TestBrowserProgramsResolveToExactOwnerEffects(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	index := contracts.NewIndex()
	require.NoError(t, index.Load(root))
	registry, err := internalbindings.Load(root)
	require.NoError(t, err)
	registry.SetReachabilityResolver(func(context.Context, string) (string, error) { return "http://127.0.0.1", nil })
	programs := map[string]bool{}
	for _, contract := range index.List() {
		if contract.Research {
			continue
		}
		browser := strings.HasPrefix(contract.ID, "device-control.browser-")
		for _, ref := range contract.Bindings {
			if strings.HasPrefix(ref.ID, "device-control/browser/") {
				browser = true
			}
		}
		if !browser {
			continue
		}
		programs[contract.ID] = true
		t.Run(contract.ID, func(t *testing.T) {
			require.Empty(t, contract.ValidationError)
			for _, ref := range contract.Bindings {
				binding, ok := registry.Binding(ref.ID)
				if !ok {
					t.Errorf("missing binding %q", ref.ID)
					continue
				}
				require.Equal(t, ref.Effect, binding.GetEffect(), "effect mismatch for %s", ref.ID)
				if strings.HasPrefix(ref.ID, "device-control/browser/") {
					require.Equal(t, "device-control", binding.GetScenario())
					require.Equal(t, "browser", binding.GetGroup())
					require.Equal(t, strings.TrimPrefix(ref.ID, "device-control/browser/"), binding.GetCommand())
				}
			}
		})
	}
	for _, name := range []string{"browser-author-flow", "browser-capture-surface", "browser-do-task", "browser-find-flows", "browser-learning-read", "browser-navigate-intent", "browser-setpoint-read", "browser-smoke-flow"} {
		require.True(t, programs["device-control."+name], "missing %s", name)
	}
	require.True(t, programs["program-runtime.cross-surface-task"])
	require.True(t, programs["portal.do-task"])
	require.True(t, programs["react-component-library.capture-story"])
}
