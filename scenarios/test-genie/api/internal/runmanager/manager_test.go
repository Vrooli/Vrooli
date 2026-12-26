package runmanager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"test-genie/internal/execution"
	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/browsergrant"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"
	"test-genie/internal/targetmodel"

	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/freshness-go/treedigest"
	repocontract "github.com/vrooli/repo-contract-go"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

type authorityExecutor struct {
	contexts chan context.Context
	release  chan struct{}
}

func (e *authorityExecutor) ExecuteWithEvents(ctx context.Context, _ execution.SuiteExecutionInput, _ orchestrator.ExecutionEventCallback) (*orchestrator.SuiteExecutionResult, error) {
	e.contexts <- ctx
	<-e.release
	return &orchestrator.SuiteExecutionResult{Success: true}, nil
}

func verifiedContext(t *testing.T, token string) context.Context {
	t.Helper()
	var got context.Context
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: token}}, nil
	})
	handler := provenance.Middleware(verifier)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Context() }))
	req := httptest.NewRequest(http.MethodPost, "/runs", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, token)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

type pairVerifier struct{}

func (pairVerifier) Verify(string) (*cliutil.VerifyResult, error) {
	return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "same-agent"}}, nil
}

func (pairVerifier) VerifyPair(_ context.Context, _, operation string) (*cliutil.VerifyPairResult, error) {
	grant := fmt.Sprintf(`{"id":%q,"approver":"owner","expires_at":%q}`, operation, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	return &cliutil.VerifyPairResult{Valid: true, Operation: &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{Meta: map[string]string{"operation_grant": grant}}}}, nil
}

func verifiedPairContext(operation string) context.Context {
	var got context.Context
	handler := provenance.Middleware(pairVerifier{})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Context() }))
	req := httptest.NewRequest(http.MethodPost, "/runs", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "same-baseline")
	req.Header.Set(cliutil.HeaderAgentOperationToken, operation)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestDurableRunPreservesAndPartitionsSupplementalProof(t *testing.T) {
	exec := &authorityExecutor{contexts: make(chan context.Context, 1), release: make(chan struct{})}
	m := managedManagerAt(t, exec, t.TempDir())
	defer close(exec.release)
	ctx, cancel := context.WithCancel(verifiedPairContext("proof-a"))
	input := startInput("demo")
	input.Request.RunID = "explicit-proof"
	started, err := m.Start(StartOptions{Input: input, Initiator: ctx})
	if err != nil {
		t.Fatal(err)
	}
	runCtx := <-exec.contexts
	cancel()
	if runCtx.Err() != nil || provenance.ForwardedIdentityToken(runCtx) != "same-baseline" || provenance.ForwardedOperationToken(runCtx) != "proof-a" {
		t.Fatal("durable context did not preserve the verified pair after request cancellation")
	}
	if got := m.CoalescedRunID(verifiedPairContext("proof-a"), input.Request); got != started.RunID {
		t.Fatalf("same pair did not coalesce: %q", got)
	}
	if got := m.CoalescedRunID(verifiedPairContext("proof-b"), input.Request); got != "" {
		t.Fatalf("distinct proof coalesced: %q", got)
	}
	if got := m.CoalescedRunID(verifiedContext(t, "same-baseline"), input.Request); got != "" {
		t.Fatalf("baseline without proof coalesced: %q", got)
	}
	if _, err := m.Start(StartOptions{Input: input, Initiator: verifiedPairContext("proof-b")}); err == nil {
		t.Fatal("distinct proof attached to active run")
	}
}

func TestDurableRunCarriesOnlyVerifiedBrowserGrantRequestLocally(t *testing.T) {
	exec := &authorityExecutor{contexts: make(chan context.Context, 2), release: make(chan struct{})}
	m := managedManagerAt(t, exec, t.TempDir())
	defer close(exec.release)

	verifiedInitiator := browsergrant.AttachRequestReceipt(verifiedContext(t, "agent-request-token"), []string{"opaque-browser-grant"})
	input := startInput("audio-tools")
	input.Request.RunID = "audio-grant-context-run"
	if _, err := m.Start(StartOptions{Input: input, Initiator: verifiedInitiator}); err != nil {
		t.Fatal(err)
	}
	active := <-exec.contexts
	if got := provenance.ForwardedIdentityToken(active); got != "agent-request-token" {
		t.Fatalf("active run identity token = %q", got)
	}
	if got := browsergrant.Receipt(active); got != "opaque-browser-grant" {
		t.Fatalf("active run browser grant = %q", got)
	}

	unverifiedInitiator := browsergrant.AttachRequestReceipt(context.Background(), []string{"untrusted-browser-grant"})
	input = startInput("other-audio-tools")
	input.Request.RunID = "audio-grant-context-unverified"
	if _, err := m.Start(StartOptions{Input: input, Initiator: unverifiedInitiator}); err != nil {
		t.Fatal(err)
	}
	unverifiedActive := <-exec.contexts
	if got := browsergrant.Receipt(unverifiedActive); got != "" {
		t.Fatalf("unverified run propagated browser grant %q", got)
	}
}

func TestDurableRunCarriesVerifiedAuthorityAndPartitionsCoalescing(t *testing.T) {
	exec := &authorityExecutor{contexts: make(chan context.Context, 1), release: make(chan struct{})}
	m := managedManagerAt(t, exec, t.TempDir())
	defer close(exec.release)
	ctx, cancel := context.WithCancel(verifiedContext(t, "agent-a"))
	input := startInput("demo")
	started, err := m.Start(StartOptions{Input: input, Initiator: ctx})
	if err != nil {
		t.Fatal(err)
	}
	runCtx := <-exec.contexts
	cancel()
	if runCtx.Err() != nil || provenance.ForwardedIdentityToken(runCtx) != "agent-a" {
		t.Fatal("durable context lost verified identity or inherited request cancellation")
	}
	if got := m.CoalescedRunID(verifiedContext(t, "agent-a"), input.Request); got != started.RunID {
		t.Fatalf("same authority did not coalesce: %q", got)
	}
	if got := m.CoalescedRunID(verifiedContext(t, "agent-b"), input.Request); got != "" {
		t.Fatalf("different authority coalesced: %q", got)
	}
	if got := m.CoalescedRunID(context.Background(), input.Request); got != "" {
		t.Fatalf("anonymous authority coalesced: %q", got)
	}
	var invalid context.Context
	provenance.Middleware(provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: false}, nil
	}))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { invalid = r.Context() })).ServeHTTP(httptest.NewRecorder(), func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/runs", nil)
		r.Header.Set(cliutil.HeaderAgentIdentityToken, "invalid")
		return r
	}())
	if got := m.CoalescedRunID(invalid, input.Request); got != "" {
		t.Fatalf("invalid authority coalesced with verified run: %q", got)
	}
	if _, err := m.Start(StartOptions{Input: input, Initiator: verifiedContext(t, "agent-b")}); err == nil {
		t.Fatal("different authority must not attach to active run")
	}
}

func TestQueuedAndRunningAuthorityIsReverifiedAtDownstreamBoundary(t *testing.T) {
	t.Setenv("TEST_GENIE_MAX_CONCURRENT_RUNS", "1")
	exec := &authorityExecutor{contexts: make(chan context.Context, 2), release: make(chan struct{}, 2)}
	root := t.TempDir()
	m := managedManagerAt(t, exec, root)
	defer func() { exec.release <- struct{}{}; exec.release <- struct{}{} }()
	var valid atomic.Bool
	valid.Store(true)
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: valid.Load(), Claims: &cliutil.VerifiedClaims{RunID: "owner"}}, nil
	})
	server := httptest.NewServer(provenance.Middleware(verifier)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !provenance.FromContext(r.Context()).IsVerifiedAgent() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	defer server.Close()
	client := &http.Client{Transport: provenance.ForwardingTransport{}}
	check := func(ctx context.Context, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("downstream status = %d, want %d", resp.StatusCode, want)
		}
	}
	secret := "test-opaque-credential-never-persisted"
	initiator := verifiedContext(t, secret)
	if _, err := m.Start(StartOptions{Input: startInput("running"), Initiator: initiator}); err != nil {
		t.Fatal(err)
	}
	running := <-exec.contexts
	check(running, http.StatusNoContent)
	if _, err := m.Start(StartOptions{Input: startInput("queued"), Initiator: initiator}); err != nil {
		t.Fatal(err)
	}
	valid.Store(false) // models either expiration or revocation at the token owner.
	check(running, http.StatusUnauthorized)
	exec.release <- struct{}{}
	select {
	case queued := <-exec.contexts:
		check(queued, http.StatusUnauthorized)
	case <-time.After(5 * time.Second):
		t.Fatal("queued run did not start")
	}
	if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), secret) {
			t.Errorf("credential persisted in %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// fakeExecutor is a scriptable stand-in for *execution.SuiteExecutionService. It
// records an in-progress index entry (like the real orchestrator), emits the
// scripted events, then either blocks until released or until the context is
// cancelled — letting tests exercise decouple/fan-out/abort deterministically.
type fakeExecutor struct {
	scenarioDir string
	events      []orchestrator.ExecutionEvent
	result      *orchestrator.SuiteExecutionResult

	blockOnCtx bool
	release    chan struct{}
	// returnErr simulates the orchestrator erroring AFTER it appended the
	// in_progress record but BEFORE it finalized (e.g. the target scenario never
	// came up). The terminal durable Update is skipped, exactly like the real
	// early-return path, so a test can prove drive() reconciles the record itself.
	returnErr error

	startedOnce sync.Once
	started     chan struct{}
	// calls counts how many times ExecuteWithEvents was invoked — i.e. how many
	// suites were actually driven. The one-run-per-scenario guard's whole point
	// is that coalesced/rejected requests never increment this.
	calls int32
	// queuedInputs proves the dispatcher marks delayed requests so the
	// orchestrator can rebase their admission identity at promotion time.
	queuedInputs int32
}

func (f *fakeExecutor) driveCount() int32 { return atomic.LoadInt32(&f.calls) }

func (f *fakeExecutor) queuedInputCount() int32 { return atomic.LoadInt32(&f.queuedInputs) }

func newFakeExecutor(scenarioDir string) *fakeExecutor {
	return &fakeExecutor{
		scenarioDir: scenarioDir,
		release:     make(chan struct{}),
		started:     make(chan struct{}),
	}
}

type shadowTestLease struct {
	released   atomic.Int32
	heartbeats atomic.Int32
	// failAfter makes every heartbeat past this many fail; zero never fails.
	failAfter int32
}

func (l *shadowTestLease) Heartbeat(context.Context) error {
	if n := l.heartbeats.Add(1); l.failAfter > 0 && n > l.failAfter {
		return errors.New("ledger refused the renewal")
	}
	return nil
}

func (l *shadowTestLease) Release(context.Context) error {
	l.released.Add(1)
	return nil
}

type shadowTestBroker struct {
	lease    *shadowTestLease
	verdict  sharedcapacity.Verdict
	err      error
	acquires atomic.Int32
}

func (b *shadowTestBroker) Admit(context.Context, sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error) {
	b.acquires.Add(1)
	if b.lease == nil {
		return nil, b.verdict, b.err
	}
	return b.lease, b.verdict, b.err
}

func (b *shadowTestBroker) ObserveHostState(context.Context) (sharedcapacity.HostObservation, error) {
	return sharedcapacity.HostObservation{AvailableRAMBytes: 8 << 30, Load1: 0.25, SwapUsedPercent: 3}, nil
}

func (f *fakeExecutor) ExecuteWithEvents(ctx context.Context, input execution.SuiteExecutionInput, emit orchestrator.ExecutionEventCallback) (*orchestrator.SuiteExecutionResult, error) {
	atomic.AddInt32(&f.calls, 1)
	if input.Request.AdmissionQueued {
		atomic.AddInt32(&f.queuedInputs, 1)
	}
	runID := input.Request.RunID
	if f.scenarioDir != "" {
		_ = sharedruns.NewIndex(f.scenarioDir).Append(sharedruns.RunRecord{
			RunID:     runID,
			Scenario:  input.Request.ScenarioName,
			StartedAt: time.Now().UTC(),
			Status:    sharedruns.StatusInProgress,
		})
	}
	f.startedOnce.Do(func() { close(f.started) })

	for _, ev := range f.events {
		if emit != nil {
			emit(ev)
		}
	}

	if f.returnErr != nil {
		// Early return without finalizing the durable record (skipped-finalize
		// path). drive() is responsible for reconciling it to a terminal state.
		return nil, f.returnErr
	}

	if f.blockOnCtx {
		<-ctx.Done()
	} else {
		<-f.release
	}

	if f.scenarioDir != "" {
		status := sharedruns.StatusPassed
		if f.result != nil && !f.result.Success {
			status = sharedruns.StatusFailed
		}
		_ = sharedruns.NewIndex(f.scenarioDir).Update(runID, func(r *sharedruns.RunRecord) error {
			r.Status = status
			r.CompletedAt = time.Now().UTC()
			return nil
		})
	}
	return f.result, nil
}

func phaseEvent(t orchestrator.ExecutionEventType, phase, status string) orchestrator.ExecutionEvent {
	return orchestrator.ExecutionEvent{Type: t, Phase: phase, Status: status, PhaseIndex: 1, PhaseTotal: 1, Timestamp: time.Now()}
}

func startInput(scenario string) execution.SuiteExecutionInput {
	return execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: scenario}}
}

// managedManagerAt owns Manager cleanup for one test. Executors with a release
// channel should release it through a test defer; Go defers run before t.Cleanup,
// so shutdown always happens after the test has let active executions finish.
func managedManagerAt(t *testing.T, exec Executor, artifactRoot string) *Manager {
	t.Helper()
	m := New(exec, artifactRoot)
	t.Cleanup(m.Shutdown)
	return m
}

// startRun starts a run and fails the test on a (non-busy) error, returning the
// run id. Tests that assert coalescing/rejection call m.Start directly.
func startRun(t *testing.T, m *Manager, opts StartOptions) string {
	t.Helper()
	res, err := m.Start(opts)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	return res.RunID
}

func kindSeq(replay []Event, ch <-chan Event) []string {
	kinds := make([]string, 0, len(replay)+8)
	for _, e := range replay {
		kinds = append(kinds, e.Kind)
	}
	for e := range ch {
		kinds = append(kinds, e.Kind)
	}
	return kinds
}

func contains(seq []string, want string) bool {
	for _, s := range seq {
		if s == want {
			return true
		}
	}
	return false
}

// TestStartRejectsEmptyScenario guards the one synchronous validation Start does.
func TestStartRejectsEmptyScenario(t *testing.T) {
	m := New(newFakeExecutor(""), "")
	if _, err := m.Start(StartOptions{Input: startInput("")}); err == nil {
		t.Fatal("expected error for empty scenarioName")
	}
}

func TestEvidenceProducerUsesDurableRunAdmissionWithoutSuitePlanning(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor(root)
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "provider", Success: true, Verdict: "PRODUCER_COMPLETED"}
	m := managedManagerAt(t, exec, root)
	m.SetCapacityBroker(&shadowTestBroker{lease: &shadowTestLease{}, verdict: sharedcapacity.Verdict{Kind: "grant"}})
	m.WithSuiteEnvelopeProvider(func(context.Context) ([]execution.SuiteEnvelopeEstimate, error) {
		t.Fatal("producer entered suite planning")
		return nil, nil
	})
	input := execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "provider", RunID: "evidence-run", ValidationRun: true, RetainForEvidence: true}, EvidenceProducer: &execution.EvidenceProducerCommand{Provider: "provider", Name: "refresh", Argv: []string{"/bin/true"}, WorkingDirectory: "/tmp", OutputRoot: "/tmp/evidence", Timeout: time.Second, MaximumOutputBytes: 128, DescriptorDigest: "sha256:descriptor", SourceIdentity: "candidate-identity"}}
	started, err := m.Start(StartOptions{Input: input})
	if err != nil {
		t.Fatal(err)
	}
	close(exec.release)
	status, err := m.Wait(context.Background(), "provider", started.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != sharedruns.StatusPassed {
		t.Fatalf("producer durable run status=%s", status.Status)
	}
	if got := exec.driveCount(); got != 1 {
		t.Fatalf("executor calls=%d, want one durable command branch", got)
	}
	record, err := sharedruns.NewIndex(filepath.Join(root, "provider")).Find(started.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(record.AdmissionIntentDigest, "sha256:") {
		t.Fatalf("pinned intent digest=%q", record.AdmissionIntentDigest)
	}
}

func TestEvidenceProducerAbortFencePreventsLateStartAndRestartReplay(t *testing.T) {
	root := t.TempDir()
	input := execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "provider", RunID: "fenced-before-start", ValidationRun: true, RetainForEvidence: true}, EvidenceProducer: &execution.EvidenceProducerCommand{Provider: "provider", Name: "refresh", Argv: []string{"/bin/true"}, WorkingDirectory: "/tmp", OutputRoot: "/tmp/output", Timeout: time.Second, MaximumOutputBytes: 64, DescriptorDigest: "sha256:descriptor", SourceIdentity: "source"}}
	firstExecutor := newFakeExecutor(root)
	first := New(firstExecutor, root)
	status, err := first.AbortEvidenceProducer(context.Background(), StartOptions{Input: input})
	if err != nil || status.Status != sharedruns.StatusAborted {
		t.Fatalf("prelaunch abort=%+v err=%v", status, err)
	}
	record, err := sharedruns.NewIndex(filepath.Join(root, "provider")).Find(input.Request.RunID)
	if err != nil || record.Status != sharedruns.StatusAborted || record.AdmissionIntentDigest == "" {
		t.Fatalf("abort fence=%+v err=%v", record, err)
	}
	late, err := first.Start(StartOptions{Input: input})
	if err != nil {
		t.Fatalf("late same-input Start: %v", err)
	}
	if !late.Coalesced {
		t.Fatal("late Start did not reconcile against the abort fence")
	}
	if got := firstExecutor.driveCount(); got != 0 {
		t.Fatalf("late Start executed %d times", got)
	}
	first.Shutdown()

	restartedExecutor := newFakeExecutor(root)
	restarted := New(restartedExecutor, root)
	defer restarted.Shutdown()
	replay, err := restarted.Start(StartOptions{Input: input})
	if err != nil {
		t.Fatalf("restart replay Start: %v", err)
	}
	if !replay.Coalesced {
		t.Fatal("restart replay did not reconcile against the persisted abort fence")
	}
	if got := restartedExecutor.driveCount(); got != 0 {
		t.Fatalf("restart replay executed %d times", got)
	}
	changed := input
	changed.EvidenceProducer = &execution.EvidenceProducerCommand{Provider: "provider", Name: "refresh", Argv: []string{"/bin/false"}, WorkingDirectory: "/tmp", OutputRoot: "/tmp/output", Timeout: time.Second, MaximumOutputBytes: 64, DescriptorDigest: "sha256:descriptor", SourceIdentity: "source"}
	if _, err := restarted.Start(StartOptions{Input: changed}); err == nil {
		t.Fatal("abort fence accepted changed pinned input")
	}
}

func TestTypedScenarioAdmissionUsesCanonicalScenarioID(t *testing.T) {
	sourceRepoRoot, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	contract, err := os.ReadFile(filepath.Join(sourceRepoRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatalf("read source repository contract: %v", err)
	}
	repoRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoRoot, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, ".vrooli", "repo-contract.json"), contract, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"templates", "scenarios", "resources", "packages", "cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(repoRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(repoRoot, "packages", "fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "go.mod"), []byte("module fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scenariosRoot := filepath.Join(repoRoot, "scenarios")
	manifestDir := filepath.Join(scenariosRoot, "demo", ".vrooli")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manifestDir, "service.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	artifactRoot := filepath.Join(t.TempDir(), "governed", "demo")
	qualifiedRoot := filepath.Join(t.TempDir(), "misrouted", "scenario-demo")
	var resolvedID string
	resolver := func(id string) (string, error) {
		resolvedID = id
		if id == "scenario:demo" {
			return qualifiedRoot, nil
		}
		return artifactRoot, nil
	}
	exec := newFakeExecutor("")
	m := New(exec, scenariosRoot).WithArtifactRootResolver(resolver)
	defer func() {
		close(exec.release)
		m.Shutdown()
	}()

	started, err := m.Start(StartOptions{Input: execution.SuiteExecutionInput{
		Request: orchestrator.SuiteExecutionRequest{ScenarioName: "scenario:demo", RunID: "typed-scenario-run"},
	}})
	if err != nil {
		t.Fatalf("typed scenario admission: %v", err)
	}
	if started.RunID == "" {
		t.Fatal("typed scenario admission returned an empty run ID")
	}
	if _, err := sharedruns.NewIndex(artifactRoot).Find(started.RunID); err != nil {
		t.Fatalf("canonical scenario owner cannot find admitted run: %v", err)
	}
	if resolvedID != "demo" {
		t.Fatalf("artifact root resolver received %q, want canonical scenario ID demo", resolvedID)
	}
	standaloneTarget, err := targetmodel.Resolve(repoRoot, "package:fixture")
	if err != nil {
		t.Fatalf("resolve standalone target fixture: %v", err)
	}
	standaloneOwner, err := targetmodel.ArtifactRoot(repoRoot, standaloneTarget)
	if err != nil {
		t.Fatalf("resolve standalone target owner: %v", err)
	}
	resolvedStandaloneOwner, err := m.resolveArtifactRoot("package:fixture")
	if err != nil || resolvedStandaloneOwner != standaloneOwner {
		t.Fatalf("standalone artifact owner = %q, err %v; want targetmodel owner %q", resolvedStandaloneOwner, err, standaloneOwner)
	}
	if resolvedID != "demo" {
		t.Fatalf("standalone target unexpectedly used scenario resolver with %q", resolvedID)
	}
}

func TestEvidenceProducerAbortFenceUsesPinnedRootAcrossResolverTransition(t *testing.T) {
	sourceRoot := t.TempDir()
	artifactRoot := filepath.Join(t.TempDir(), "governed", "provider")
	var calls atomic.Int32
	var failSecond atomic.Bool
	failSecond.Store(true)
	resolver := func(string) (string, error) {
		call := calls.Add(1)
		if call == 2 && failSecond.Load() {
			return "", errors.New("injected transient root failure")
		}
		return artifactRoot, nil
	}
	input := execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{
		ScenarioName: "provider", RunID: "resolver-transition-fence", ValidationRun: true, RetainForEvidence: true,
	}, EvidenceProducer: &execution.EvidenceProducerCommand{
		Provider: "provider", Name: "refresh", Argv: []string{"/bin/true"}, WorkingDirectory: "/tmp",
		OutputRoot: "/tmp/output", Timeout: time.Second, MaximumOutputBytes: 64,
		DescriptorDigest: "sha256:descriptor", SourceIdentity: "source",
	}}
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := New(exec, sourceRoot).WithArtifactRootResolver(resolver)
	defer func() {
		close(exec.release)
		m.Shutdown()
	}()

	status, err := m.AbortEvidenceProducer(context.Background(), StartOptions{Input: input})
	if err != nil || status.Status != sharedruns.StatusAborted {
		t.Fatalf("prelaunch abort=%+v err=%v", status, err)
	}
	fenced, err := sharedruns.NewIndex(artifactRoot).Find(input.Request.RunID)
	if err != nil || fenced.Status != sharedruns.StatusAborted {
		t.Fatalf("pinned owner abort fence=%+v err=%v", fenced, err)
	}
	if _, err := sharedruns.NewIndex(filepath.Join(sourceRoot, "provider")).Find(input.Request.RunID); !errors.Is(err, sharedruns.ErrRunNotFound) {
		t.Fatalf("source fallback unexpectedly contains abort fence: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("abort resolved artifact owner %d times; want one pinned resolution", got)
	}

	failSecond.Store(false)
	late, err := m.Start(StartOptions{Input: input})
	if err != nil {
		t.Fatalf("late same-input Start: %v", err)
	}
	if !late.Coalesced {
		t.Fatal("late Start did not coalesce with the abort fence")
	}
	m.Shutdown()
	if got := exec.driveCount(); got != 0 {
		t.Fatalf("late Start executed %d times", got)
	}
}

func TestRetiredRunReadReportsArtifactRootFailureInsteadOfSourceFallback(t *testing.T) {
	root := t.TempDir()
	index := sharedruns.NewIndex(filepath.Join(root, "demo"))
	if err := index.Append(sharedruns.RunRecord{
		RunID: "retired-source-only", Scenario: "demo", Status: sharedruns.StatusPassed,
		StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed source-only record: %v", err)
	}
	manager := New(nil, root).WithArtifactRootResolver(func(string) (string, error) {
		return "", errors.New("injected artifact root unavailable")
	})
	if status, err := manager.Status("demo", "retired-source-only"); err == nil {
		t.Fatalf("retired run status=%+v; source fallback must not claim owner availability", status)
	}
}

func TestEvidenceProducerAbortAfterIndexedStartCancelsExecutor(t *testing.T) {
	root := t.TempDir()
	executor := newFakeExecutor(root)
	executor.blockOnCtx = true
	manager := New(executor, root)
	defer manager.Shutdown()
	input := execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "provider", RunID: "started-before-abort", ValidationRun: true, RetainForEvidence: true}, EvidenceProducer: &execution.EvidenceProducerCommand{Provider: "provider", Name: "refresh", Argv: []string{"/bin/true"}, WorkingDirectory: "/tmp", OutputRoot: "/tmp/output", Timeout: time.Second, MaximumOutputBytes: 64, DescriptorDigest: "sha256:descriptor", SourceIdentity: "source"}}
	if _, err := manager.Start(StartOptions{Input: input}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-executor.started:
	case <-time.After(time.Second):
		t.Fatal("executor did not reach start barrier")
	}
	status, err := manager.AbortEvidenceProducer(context.Background(), StartOptions{Input: input})
	if err != nil || status.Status != sharedruns.StatusAborted {
		t.Fatalf("post-index abort=%+v err=%v", status, err)
	}
	final, err := manager.Wait(context.Background(), "provider", input.Request.RunID)
	if err != nil || final.Status != sharedruns.StatusAborted {
		t.Fatalf("executor terminal=%+v err=%v", final, err)
	}
	if got := executor.driveCount(); got != 1 {
		t.Fatalf("executor drives=%d, want only the original start", got)
	}
}

type evidenceExecutionRecorder struct {
	record *execution.SuiteExecutionRecord
}

func (r *evidenceExecutionRecorder) Create(_ context.Context, record *execution.SuiteExecutionRecord) error {
	r.record = record
	return nil
}

func TestEvidenceProducerContainedExecutionPublishesBoundedRunArtifacts(t *testing.T) {
	if err := execution.CheckEvidenceProducerContainment(context.Background()); err != nil {
		t.Fatalf("required Linux containment unavailable: %v", err)
	}
	providerRoot, artifactRoot := t.TempDir(), t.TempDir()
	runID := "contained-evidence-run"
	outputRoot := filepath.Join(providerRoot, ".vrooli", "evidence")
	recorder := &evidenceExecutionRecorder{}
	execService := execution.NewSuiteExecutionService(nil, recorder)
	m := managedManagerAt(t, execService, providerRoot).WithArtifactRootResolver(func(string) (string, error) { return artifactRoot, nil })
	command := &execution.EvidenceProducerCommand{Provider: "provider", Name: "refresh", Argv: []string{"/bin/sh", "-c", "printf producer-output; printf retained-file > /dev/shm/tg-output/receipt.json"}, WorkingDirectory: providerRoot, OutputRoot: outputRoot, Timeout: 2 * time.Second, MaximumOutputBytes: 32, DescriptorDigest: "sha256:descriptor", SourceIdentity: "candidate-id"}
	started, err := m.Start(StartOptions{Input: execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "provider", RunID: runID, RetainForEvidence: true}, EvidenceProducer: command}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	status, err := m.Wait(ctx, "provider", started.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != sharedruns.StatusPassed || status.Verdict != "PRODUCER_COMPLETED" {
		t.Fatalf("producer status=%+v", status)
	}
	if recorder.record == nil || len(recorder.record.PlannedPhases) != 0 || len(recorder.record.Phases) != 0 {
		t.Fatalf("producer manufactured validation phases: %+v", recorder.record)
	}
	runDir := sharedartifacts.RunDir(artifactRoot, runID)
	logData, err := os.ReadFile(filepath.Join(runDir, "evidence-producer", "output.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(logData) != "producer-output" {
		t.Fatalf("run artifact output=%q", logData)
	}
	catalog, err := sharedartifacts.ReadArtifactCatalog(artifactRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Artifacts) == 0 {
		t.Fatal("producer logs were not published in the run artifact catalog")
	}
	if catalog.LegacyDiscovered {
		t.Fatal("producer artifacts must be published, not legacy-discovered")
	}
	var outputID string
	for _, artifact := range catalog.Artifacts {
		if artifact.StoragePath == "evidence-producer/output/receipt.json" {
			outputID = artifact.ID
		}
	}
	if outputID == "" {
		t.Fatal("producer file output is missing from its run-owned catalog")
	}
	_, retainedPath, err := sharedartifacts.ResolveCatalogArtifact(artifactRoot, runID, outputID, nil)
	if err != nil {
		t.Fatal(err)
	}
	retained, err := os.ReadFile(retainedPath)
	if err != nil || string(retained) != "retained-file" {
		t.Fatalf("opaque artifact lookup did not retain exact producer bytes: %q, %v", retained, err)
	}
	if _, err := os.Stat(outputRoot); !os.IsNotExist(err) {
		t.Fatalf("producer created a second evidence tree: %v", err)
	}
	meta, err := os.ReadFile(filepath.Join(runDir, "evidence-producer", "metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(meta), "sha256:") || !strings.Contains(string(meta), "candidate-id") {
		t.Fatalf("pinned output metadata missing: %s", meta)
	}
}

func TestRetainedEvidenceSetUsesPublishedCatalogAndOwnerByteChecksums(t *testing.T) {
	root := t.TempDir()
	manager := New(newFakeExecutor(""), root).WithArtifactRootResolver(func(string) (string, error) { return root, nil })
	defer manager.Shutdown()
	const runID = "owner-evidence-set"
	outputDir := filepath.Join(sharedartifacts.RunDir(root, runID), "evidence-producer", "output")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outputs := map[string][]byte{
		"receipt.json":       []byte(`{"schemaVersion":1,"contractRow":"evidence-completeness"}`),
		"owner-test-1.jsonl": []byte(`{"Action":"pass","Test":"owner-one"}` + "\n"),
		"owner-test-2.jsonl": []byte(`{"Action":"pass","Test":"owner-two"}` + "\n"),
	}
	for name, body := range outputs {
		if err := os.WriteFile(filepath.Join(outputDir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := sharedartifacts.RefreshArtifactCatalog(root, runID, nil, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := sharedartifacts.WriteArtifactCatalog(root, catalog); err != nil {
		t.Fatal(err)
	}
	catalog, err = sharedartifacts.ReadArtifactCatalog(root, runID)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.LegacyDiscovered || len(catalog.Artifacts) != 3 {
		t.Fatalf("catalog is not the authoritative complete three-file output: %+v", catalog)
	}
	set, err := manager.RetainedEvidenceSet("owner", runID, "producer-receipt", "evidence-completeness", "ci:v1:candidate")
	if err != nil {
		t.Fatal(err)
	}
	if set.GetProducerReceiptId() != "producer-receipt" || set.GetCatalogDigest() != catalog.Digest || set.GetCandidateIdentity() != "ci:v1:candidate" || len(set.GetArtifacts()) != 3 {
		t.Fatalf("owner retained evidence identity=%+v", set)
	}
	wantKinds := map[string]string{"receipt.json": sharedartifacts.ArtifactKindGenericFile, "owner-test-1.jsonl": sharedartifacts.ArtifactKindCommandOutput, "owner-test-2.jsonl": sharedartifacts.ArtifactKindCommandOutput}
	nameByDigest := make(map[string]string, len(outputs))
	for name, body := range outputs {
		digest := sha256.Sum256(body)
		nameByDigest[hex.EncodeToString(digest[:])] = name
	}
	for _, ref := range set.GetArtifacts() {
		name := nameByDigest[ref.GetChecksum()]
		body, ok := outputs[name]
		if !ok {
			t.Fatalf("owner exposed unexpected retained artifact: %+v", ref)
		}
		digest := sha256.Sum256(body)
		if ref.GetKind() != wantKinds[name] || ref.GetChecksum() != hex.EncodeToString(digest[:]) || ref.GetSizeBytes() != int64(len(body)) {
			t.Fatalf("owner retained artifact %s=%+v want kind=%s owner checksum and exact size", name, ref, wantKinds[name])
		}
	}
	if _, err := manager.RetainedEvidenceSet("owner", "missing", "producer-receipt", "evidence-completeness", "ci:v1:candidate"); err == nil {
		t.Fatal("missing catalog was accepted")
	}
}

func TestNewPreservesConcurrentRunFloor(t *testing.T) {
	t.Setenv("TEST_GENIE_MAX_CONCURRENT_RUNS", "0")
	m := managedManagerAt(t, newFakeExecutor(""), "")

	if m.maxConcurrentRuns != defaultMaxConcurrentRuns {
		t.Fatalf("max concurrent runs = %d, want default %d", m.maxConcurrentRuns, defaultMaxConcurrentRuns)
	}
}

func TestAdaptiveConcurrencyRespectsFloorCeilingAndHoldVerdicts(t *testing.T) {
	m := managedManagerAt(t, newFakeExecutor(""), "")
	m.maxConcurrentRuns, m.minConcurrentRuns = 4, 2
	m.EnableAdaptiveConcurrency()
	if m.effectiveConcurrent != 2 {
		t.Fatalf("enabled effective concurrency = %d, want floor 2", m.effectiveConcurrent)
	}
	for _, verdict := range []string{"unknown", "error"} {
		m.applyShadowVerdict(verdict)
		if m.effectiveConcurrent != 2 {
			t.Fatalf("%s changed effective concurrency to %d", verdict, m.effectiveConcurrent)
		}
	}
	for i := 0; i < 3; i++ {
		m.applyShadowVerdict("admit")
	}
	if m.effectiveConcurrent != 3 {
		t.Fatalf("three grants raised effective concurrency to %d, want 3", m.effectiveConcurrent)
	}
	for i := 0; i < 3; i++ {
		m.applyShadowVerdict("admit")
	}
	if m.effectiveConcurrent != 4 {
		t.Fatalf("six grants raised effective concurrency to %d, want ceiling 4", m.effectiveConcurrent)
	}
	m.applyShadowVerdict("admit")
	if m.effectiveConcurrent != 4 {
		t.Fatalf("ceiling changed after extra grant: %d", m.effectiveConcurrent)
	}
	m.applyShadowVerdict("defer")
	if m.effectiveConcurrent != 2 {
		t.Fatalf("defer changed effective concurrency to %d, want floor 2", m.effectiveConcurrent)
	}
}

func TestShadowAdmissionDoesNotChangeIntegerAdmission(t *testing.T) {
	exec := newFakeExecutor("")
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS"}
	m := managedManagerAt(t, exec, t.TempDir())
	lease := &shadowTestLease{}
	broker := &shadowTestBroker{lease: lease, verdict: sharedcapacity.Verdict{Kind: "defer", Reason: "test saturation"}}
	m.SetCapacityBroker(broker)
	m.WithSuiteEnvelopeProvider(func(context.Context) ([]execution.SuiteEnvelopeEstimate, error) {
		return []execution.SuiteEnvelopeEstimate{{Scenario: "demo", Preset: "comprehensive", RAMBytes: 1, CPUMilli: 1, Reliable: true}}, nil
	})

	res, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
	if err != nil {
		t.Fatalf("shadow defer must not reject the run: %v", err)
	}
	if res.RunID == "" || broker.acquires.Load() != 1 || lease.released.Load() != 1 {
		t.Fatalf("shadow lifecycle = run %q, acquires %d, releases %d; want one admitted and released probe", res.RunID, broker.acquires.Load(), lease.released.Load())
	}
	if got := m.AdmissionStatus().ShadowDecisions.WouldDefer; got != 1 {
		t.Fatalf("shadow would-defer count = %d, want 1", got)
	}
	close(exec.release)
}

func TestShadowBrokerErrorDoesNotFailRun(t *testing.T) {
	exec := newFakeExecutor("")
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS"}
	m := managedManagerAt(t, exec, t.TempDir())
	broker := &shadowTestBroker{err: errors.New("broker unavailable")}
	m.SetCapacityBroker(broker)
	m.WithSuiteEnvelopeProvider(func(context.Context) ([]execution.SuiteEnvelopeEstimate, error) {
		return []execution.SuiteEnvelopeEstimate{{Scenario: "demo", Preset: "comprehensive", RAMBytes: 1, CPUMilli: 1, Reliable: true}}, nil
	})

	if _, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")}); err != nil {
		t.Fatalf("shadow broker error must not fail the run: %v", err)
	}
	if got := m.AdmissionStatus().ShadowDecisions.Errors; got != 1 {
		t.Fatalf("shadow error count = %d, want 1", got)
	}
	close(exec.release)
}

func TestAdaptiveSuiteLeaseReleasesOnTerminalRun(t *testing.T) {
	exec := newFakeExecutor("")
	m := managedManagerAt(t, exec, t.TempDir())
	lease := &shadowTestLease{}
	broker := &shadowTestBroker{lease: lease, verdict: sharedcapacity.Verdict{Kind: "grant"}}
	m.SetCapacityBroker(broker)
	m.WithSuiteEnvelopeProvider(func(context.Context) ([]execution.SuiteEnvelopeEstimate, error) {
		return []execution.SuiteEnvelopeEstimate{{Scenario: "demo", Preset: "comprehensive", RAMBytes: 1, CPUMilli: 1, Reliable: true}}, nil
	})
	m.EnableAdaptiveConcurrency()
	started, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
	if err != nil {
		t.Fatal(err)
	}
	if started.RunID == "" || lease.released.Load() != 0 {
		t.Fatalf("lease was not held for an active run: run=%q releases=%d", started.RunID, lease.released.Load())
	}
	close(exec.release)
	m.Shutdown()
	if got := lease.released.Load(); got != 1 {
		t.Fatalf("suite lease releases = %d, want 1", got)
	}
}

func adaptiveSuiteManager(t *testing.T, exec Executor, lease *shadowTestLease) *Manager {
	t.Helper()
	m := managedManagerAt(t, exec, t.TempDir())
	m.suiteRenewEvery = 5 * time.Millisecond
	m.SetCapacityBroker(&shadowTestBroker{lease: lease, verdict: sharedcapacity.Verdict{Kind: "grant"}})
	m.WithSuiteEnvelopeProvider(func(context.Context) ([]execution.SuiteEnvelopeEstimate, error) {
		return []execution.SuiteEnvelopeEstimate{{Scenario: "demo", Preset: "comprehensive", RAMBytes: 1, CPUMilli: 1, Reliable: true}}, nil
	})
	m.EnableAdaptiveConcurrency()
	return m
}

// The suite lease is renewed for exactly as long as the suite runs: without
// renewal a long suite outlives the lease's TTL and the ledger reaps its claim
// while the suite is still consuming the capacity it reserved.
func TestAdaptiveSuiteLeaseIsRenewedWhileTheRunExecutesAndNotAfter(t *testing.T) {
	exec := newFakeExecutor("")
	lease := &shadowTestLease{}
	m := adaptiveSuiteManager(t, exec, lease)
	defer func() {
		select {
		case <-exec.release:
		default:
			close(exec.release)
		}
	}()
	started, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for lease.heartbeats.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("a running suite's lease was renewed %d times, want it renewed continuously", lease.heartbeats.Load())
		}
		time.Sleep(2 * time.Millisecond)
	}
	if lease.released.Load() != 0 {
		t.Fatal("the lease was released while the suite was still running")
	}
	close(exec.release)
	final, err := m.Wait(context.Background(), "demo", started.RunID)
	if err != nil || final.Status != sharedruns.StatusPassed {
		t.Fatalf("run = %+v, %v; want passed", final, err)
	}
	if got := lease.released.Load(); got != 1 {
		t.Fatalf("suite lease releases = %d, want 1", got)
	}
	settled := lease.heartbeats.Load()
	time.Sleep(60 * time.Millisecond)
	if after := lease.heartbeats.Load(); after != settled {
		t.Fatalf("lease renewed %d more times after the run ended", after-settled)
	}
}

// A lease the ledger refuses to renew cancels the suite and fails the run with
// the reason in its result; it is not an abort and is not silently ignored.
func TestAdaptiveSuiteLeaseLossFailsTheRunAndSaysWhy(t *testing.T) {
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	lease := &shadowTestLease{failAfter: 2}
	m := adaptiveSuiteManager(t, exec, lease)
	started, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	final, err := m.Wait(ctx, "demo", started.RunID)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if final.Status != sharedruns.StatusFailed {
		t.Fatalf("run status = %q, want failed (not aborted) after losing the suite lease", final.Status)
	}
	if !strings.Contains(final.Error, "suite capacity lease lost") || !strings.Contains(final.Error, "ledger refused the renewal") {
		t.Fatalf("run error = %q, want the lost-lease reason", final.Error)
	}
	if got := lease.released.Load(); got != 1 {
		t.Fatalf("suite lease releases = %d, want 1", got)
	}
}

func TestTwelveMemberReservationUsesItsOwnQueueBucket(t *testing.T) {
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, t.TempDir())
	m.maxConcurrentRuns = 1
	m.effectiveConcurrent = 1
	const reservationID = "gct:collection:1:agi:sample"
	for i := 0; i < 12; i++ {
		input := inputWith(fmt.Sprintf("member-%d", i), "comprehensive")
		input.Request.CollectionReservationID = reservationID
		input.Request.CollectionReservationMemberCount = 12
		if _, err := m.Start(StartOptions{Input: input, Caller: "git-control-tower:baseline"}); err != nil {
			t.Fatalf("member %d rejected: %v", i, err)
		}
	}
	if got := m.AdmissionStatus().Queued; got != 11 {
		t.Fatalf("queued reservation members = %d, want 11", got)
	}
	if got := atomic.LoadUint64(&m.queueRejectedTotal); got != 0 {
		t.Fatalf("queue rejections = %d, want 0", got)
	}
}

func TestCompatibleRunCoalescesAcrossCollectionReservations(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()

	first := inputWith("demo", "comprehensive")
	first.Request.CollectionReservationID = "gct:collection:1:agi:before"
	first.Request.CollectionReservationMemberCount = 9
	started, err := m.Start(StartOptions{Input: first, Caller: "git-control-tower:baseline"})
	if err != nil {
		t.Fatal(err)
	}

	replacement := inputWith("demo", "comprehensive")
	replacement.Request.CollectionReservationID = "gct:collection:1:agi:replacement"
	replacement.Request.CollectionReservationMemberCount = 4
	attached, err := m.Start(StartOptions{Input: replacement, Caller: "git-control-tower:baseline"})
	if err != nil {
		t.Fatalf("compatible replacement collection did not attach: %v", err)
	}
	if !attached.Coalesced || attached.RunID != started.RunID {
		t.Fatalf("attached run = %#v, want coalesced run %q", attached, started.RunID)
	}
	<-exec.started
	if got := exec.driveCount(); got != 1 {
		t.Fatalf("producer executions = %d, want 1", got)
	}
}

func TestReservationExpiresWhenDeclaredMembersTerminate(t *testing.T) {
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, t.TempDir())
	input := inputWith("member", "comprehensive")
	input.Request.CollectionReservationID = "gct:collection:2:agi:sample"
	input.Request.CollectionReservationMemberCount = 1
	started, err := m.Start(StartOptions{Input: input})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Abort(context.Background(), "member", started.RunID); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.reservations[input.Request.CollectionReservationID]; exists {
		t.Fatal("reservation remains after its declared member terminated")
	}
}

// TestStartedRunSurvivesWaiterCancellation is the keystone proof: cancelling the
// context of a caller waiting on the run does NOT cancel the run.
func TestStartedRunSurvivesWaiterCancellation(t *testing.T) {
	exec := newFakeExecutor("")
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS", CompletedAt: time.Now().UTC()}
	m := managedManagerAt(t, exec, t.TempDir())

	runID := startRun(t, m, StartOptions{Input: startInput("demo")})
	<-exec.started

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	st, err := m.Wait(ctx, "demo", runID)
	if err == nil {
		t.Fatal("expected ctx error from cancelled waiter")
	}
	if st.Status != sharedruns.StatusInProgress {
		t.Fatalf("run must stay in_progress after waiter cancel, got %q", st.Status)
	}
	if m.lookup("demo", runID) == nil {
		t.Fatal("run must remain active after waiter cancel")
	}

	close(exec.release)
	final, err := m.Wait(context.Background(), "demo", runID)
	if err != nil {
		t.Fatalf("final wait: %v", err)
	}
	if final.Status != sharedruns.StatusPassed {
		t.Fatalf("final status = %q, want passed", final.Status)
	}
}

// TestPreparationProgressIsVisibleBeforeTheFirstPhase guards the lifecycle
// gap where a legitimate long preflight looked indistinguishable from a stuck
// run because activePhase was only set by phase_start events.
func TestPreparationProgressIsVisibleBeforeTheFirstPhase(t *testing.T) {
	exec := newFakeExecutor("")
	exec.events = []orchestrator.ExecutionEvent{{
		Type:      orchestrator.EventProgress,
		Phase:     "preparing:target_runtime",
		Message:   "starting",
		Timestamp: time.Now(),
	}}
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS", CompletedAt: time.Now().UTC()}
	m := managedManagerAt(t, exec, t.TempDir())

	runID := startRun(t, m, StartOptions{Input: startInput("demo")})
	<-exec.started

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	replay, events, err := m.Follow(ctx, "demo", runID)
	if err != nil {
		t.Fatalf("follow: %v", err)
	}
	allEvents := append([]Event(nil), replay...)
	for {
		for len(allEvents) > 0 {
			event := allEvents[0]
			allEvents = allEvents[1:]
			if event.Kind != EventPhaseProgress || event.Phase != "preparing:target_runtime" {
				continue
			}
			st, err := m.Status("demo", runID)
			if err != nil {
				t.Fatalf("status: %v", err)
			}
			if st.ActivePhase != "preparing:target_runtime" {
				t.Fatalf("active phase = %q, want preparation stage", st.ActivePhase)
			}
			if st.LastProgressAt.Before(st.StartedAt) {
				t.Fatalf("last progress %s precedes start %s", st.LastProgressAt, st.StartedAt)
			}
			close(exec.release)
			return
		}
		select {
		case event := <-events:
			allEvents = append(allEvents, event)
		case <-ctx.Done():
			t.Fatal("did not receive preparation progress")
		}
	}
}

// TestMultipleFollowersSeeFullSequence verifies two followers of one run both
// receive the complete canonical event sequence.
func TestMultipleFollowersSeeFullSequence(t *testing.T) {
	exec := newFakeExecutor("")
	exec.events = []orchestrator.ExecutionEvent{
		phaseEvent(orchestrator.EventPhaseStart, "standards", ""),
		phaseEvent(orchestrator.EventPhaseEnd, "standards", "passed"),
	}
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS", CompletedAt: time.Now().UTC()}
	m := managedManagerAt(t, exec, t.TempDir())

	runID := startRun(t, m, StartOptions{Input: startInput("demo")})
	<-exec.started

	r1, c1, err := m.Follow(context.Background(), "demo", runID)
	if err != nil {
		t.Fatalf("follow 1: %v", err)
	}
	r2, c2, err := m.Follow(context.Background(), "demo", runID)
	if err != nil {
		t.Fatalf("follow 2: %v", err)
	}

	close(exec.release)

	seq1 := kindSeq(r1, c1)
	seq2 := kindSeq(r2, c2)

	for _, want := range []string{EventRunStarted, EventPhaseStarted, EventPhaseCompleted, EventRunCompleted} {
		if !contains(seq1, want) {
			t.Errorf("follower 1 missing %s: %v", want, seq1)
		}
		if !contains(seq2, want) {
			t.Errorf("follower 2 missing %s: %v", want, seq2)
		}
	}
	if seq1[len(seq1)-1] != EventRunCompleted {
		t.Errorf("follower 1 last event = %s, want run_completed", seq1[len(seq1)-1])
	}
	if seq2[len(seq2)-1] != EventRunCompleted {
		t.Errorf("follower 2 last event = %s, want run_completed", seq2[len(seq2)-1])
	}
}

// TestDurableTerminalReconciliationPreservesNotEvaluatedVerdict protects the
// suite verdict when the durable record only has a coarse failed status.
func TestDurableTerminalReconciliationPreservesNotEvaluatedVerdict(t *testing.T) {
	root := t.TempDir()
	scenarioDir := filepath.Join(root, "demo")
	exec := newFakeExecutor(scenarioDir)
	exec.result = &orchestrator.SuiteExecutionResult{
		ScenarioName: "demo",
		Success:      false,
		Verdict:      orchestrator.SuiteVerdictNotEvaluated,
		CompletedAt:  time.Now().UTC(),
		Phases: []orchestrator.PhaseExecutionResult{
			{Name: "experience", Status: "not_evaluated"},
			{Name: "unit", Status: "skipped"},
		},
	}
	m := managedManagerAt(t, exec, root)

	runID := startRun(t, m, StartOptions{Input: startInput("demo")})
	<-exec.started
	close(exec.release)
	status, err := m.Wait(context.Background(), "demo", runID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Success || status.Verdict != orchestrator.SuiteVerdictNotEvaluated {
		t.Fatalf("terminal status = success:%t verdict:%q; want non-passing NOT_EVALUATED", status.Success, status.Verdict)
	}
	snapshot, err := sharedruns.NewIndex(scenarioDir).ReadTerminalSnapshot(runID)
	if err != nil {
		t.Fatal(err)
	}
	var persisted orchestrator.SuiteExecutionResult
	if err := json.Unmarshal(snapshot.Result, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Success || persisted.Verdict != orchestrator.SuiteVerdictNotEvaluated {
		t.Fatalf("persisted terminal result = success:%t verdict:%q; want non-passing NOT_EVALUATED", persisted.Success, persisted.Verdict)
	}
}

// TestAbortTransitionsToAborted verifies AbortRun cancels the run, transitions
// the durable record to aborted, and stops the goroutine.
func TestAbortTransitionsToAborted(t *testing.T) {
	root := t.TempDir()
	scenarioDir := root + "/demo"
	exec := newFakeExecutor(scenarioDir)
	exec.blockOnCtx = true
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: false, Verdict: "FAIL", CompletedAt: time.Now().UTC()}
	m := New(exec, root)

	runID := startRun(t, m, StartOptions{Input: execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "demo"}}})
	<-exec.started

	st, err := m.Abort(context.Background(), "demo", runID)
	if err != nil {
		t.Fatalf("abort: %v", err)
	}
	if st.Status != sharedruns.StatusAborted {
		t.Fatalf("abort status = %q, want aborted", st.Status)
	}

	rec, err := sharedruns.NewIndex(scenarioDir).Find(runID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if rec.Status != sharedruns.StatusAborted {
		t.Fatalf("durable status = %q, want aborted", rec.Status)
	}
	if catalog, err := sharedartifacts.ReadArtifactCatalog(scenarioDir, runID); err != nil || catalog.LegacyDiscovered {
		t.Fatalf("aborted run artifact catalog = %+v err=%v", catalog, err)
	}
}

func TestAbortDeadlineReturnsNonterminalStatusAndError(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor(root + "/demo")
	// This executor deliberately ignores the run's cancellation and waits for an
	// external release, so Abort must expose its caller deadline instead of
	// returning an in-progress snapshot as a successful terminal result.
	m := managedManagerAt(t, exec, root)
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(exec.release) }) }
	defer release()

	runID := startRun(t, m, StartOptions{Input: execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "demo"}}})
	<-exec.started

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	status, err := m.Abort(ctx, "demo", runID)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("abort error = %v, want deadline exceeded", err)
	}
	if status.Status != sharedruns.StatusInProgress {
		t.Fatalf("timed-out abort status = %q, want in_progress", status.Status)
	}

	release()
	settled, err := m.Wait(context.Background(), "demo", runID)
	if err != nil {
		t.Fatalf("wait for cancelled executor: %v", err)
	}
	if settled.Status != sharedruns.StatusAborted {
		t.Fatalf("settled status = %q, want aborted", settled.Status)
	}
}

func TestAbortOwnerBoundReturnsNonterminalStatusForBackgroundCaller(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor(root + "/demo")
	m := managedManagerAt(t, exec, root)
	m.abortWait = 20 * time.Millisecond
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(exec.release) }) }
	defer release()

	runID := startRun(t, m, StartOptions{Input: execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "demo"}}})
	<-exec.started

	status, err := m.Abort(context.Background(), "demo", runID)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("background abort error = %v, want owner deadline exceeded", err)
	}
	if status.Status != sharedruns.StatusInProgress {
		t.Fatalf("background abort status = %q, want in_progress", status.Status)
	}

	release()
	settled, err := m.Wait(context.Background(), "demo", runID)
	if err != nil {
		t.Fatalf("wait for cancelled executor: %v", err)
	}
	if settled.Status != sharedruns.StatusAborted {
		t.Fatalf("settled status = %q, want aborted", settled.Status)
	}
}

// TestSweepDowngradesOrphansOnce verifies the startup sweep marks an orphaned
// in_progress record aborted exactly once (idempotent).
func TestSweepDowngradesOrphansOnce(t *testing.T) {
	_, root := sweepRepositoryFixture(t)
	scenario := "demo"
	dir := filepath.Join(root, scenario)
	if err := sharedruns.NewIndex(dir).Append(sharedruns.RunRecord{
		RunID:     "20260101-000000-deadbeef",
		Scenario:  scenario,
		StartedAt: time.Now().UTC(),
		Status:    sharedruns.StatusInProgress,
	}); err != nil {
		t.Fatalf("seed index: %v", err)
	}

	m := New(nil, root)
	n, err := m.Sweep()
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n != 1 {
		t.Fatalf("sweep count = %d, want 1", n)
	}
	rec, err := sharedruns.NewIndex(dir).Find("20260101-000000-deadbeef")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if rec.Status != sharedruns.StatusAborted {
		t.Fatalf("status = %q, want aborted", rec.Status)
	}

	n2, err := m.Sweep()
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if n2 != 0 {
		t.Fatalf("second sweep count = %d, want 0 (idempotent)", n2)
	}
}

func TestSweepRecoversNonRuntimeTargetsAndPreservesLiveScenarioRun(t *testing.T) {
	repoRoot, scenariosRoot := sweepRepositoryFixture(t)
	target, err := targetmodel.Resolve(repoRoot, "package:fixture")
	if err != nil {
		t.Fatal(err)
	}
	packageRoot, err := targetmodel.ArtifactRoot(repoRoot, target)
	if err != nil {
		t.Fatal(err)
	}
	scenarioRoot := filepath.Join(t.TempDir(), "scenario-artifacts")
	seed := func(dir, runID, scenario string, status string) {
		t.Helper()
		if err := sharedruns.NewIndex(dir).Append(sharedruns.RunRecord{RunID: runID, Scenario: scenario, StartedAt: time.Now().UTC(), Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	seed(scenarioRoot, "scenario-orphan", "scenario:demo", sharedruns.StatusInProgress)
	seed(packageRoot, "package-orphan", "package:fixture", sharedruns.StatusQueued)

	exec := newFakeExecutor(scenarioRoot)
	manager := New(exec, scenariosRoot).WithArtifactRootResolver(func(string) (string, error) { return scenarioRoot, nil })
	defer func() {
		close(exec.release)
		manager.Shutdown()
	}()
	started, err := manager.Start(StartOptions{Input: execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{ScenarioName: "scenario:demo", RunID: "scenario-live"}}})
	if err != nil {
		t.Fatalf("start live typed scenario run: %v", err)
	}
	<-exec.started

	swept, err := manager.Sweep()
	if err != nil || swept != 2 {
		t.Fatalf("sweep count=%d err=%v, want two orphan records and no sweep error", swept, err)
	}
	for _, check := range []struct {
		dir, runID string
		want       string
	}{
		{scenarioRoot, "scenario-orphan", sharedruns.StatusAborted},
		{packageRoot, "package-orphan", sharedruns.StatusAborted},
		{scenarioRoot, started.RunID, sharedruns.StatusInProgress},
	} {
		record, findErr := sharedruns.NewIndex(check.dir).Find(check.runID)
		if findErr != nil || record.Status != check.want {
			t.Fatalf("run %s status=%q err=%v, want %q", check.runID, record.Status, findErr, check.want)
		}
	}
}

func TestSweepReturnsScenarioResolverFailureWhileRecoveringOtherOwners(t *testing.T) {
	repoRoot, scenariosRoot := sweepRepositoryFixture(t)
	target, err := targetmodel.Resolve(repoRoot, "package:fixture")
	if err != nil {
		t.Fatal(err)
	}
	packageRoot, err := targetmodel.ArtifactRoot(repoRoot, target)
	if err != nil {
		t.Fatal(err)
	}
	scenarioSourceRoot := filepath.Join(scenariosRoot, "demo")
	if err := sharedruns.NewIndex(scenarioSourceRoot).Append(sharedruns.RunRecord{RunID: "scenario-unresolved", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusInProgress}); err != nil {
		t.Fatal(err)
	}
	if err := sharedruns.NewIndex(packageRoot).Append(sharedruns.RunRecord{RunID: "package-recoverable", Scenario: "package:fixture", StartedAt: time.Now().UTC(), Status: sharedruns.StatusInProgress}); err != nil {
		t.Fatal(err)
	}
	manager := New(nil, scenariosRoot).WithArtifactRootResolver(func(string) (string, error) { return "", errors.New("injected scenario owner unavailable") })
	swept, err := manager.Sweep()
	if err == nil || !strings.Contains(err.Error(), "injected scenario owner unavailable") || swept != 1 {
		t.Fatalf("sweep count=%d err=%v; want package recovery plus surfaced scenario resolver error", swept, err)
	}
	scenarioRecord, err := sharedruns.NewIndex(scenarioSourceRoot).Find("scenario-unresolved")
	if err != nil || scenarioRecord.Status != sharedruns.StatusInProgress {
		t.Fatalf("unresolved scenario owner was modified: record=%+v err=%v", scenarioRecord, err)
	}
	packageRecord, err := sharedruns.NewIndex(packageRoot).Find("package-recoverable")
	if err != nil || packageRecord.Status != sharedruns.StatusAborted {
		t.Fatalf("available package owner was not recovered: record=%+v err=%v", packageRecord, err)
	}
}

func sweepRepositoryFixture(t *testing.T) (repoRoot, scenariosRoot string) {
	t.Helper()
	sourceRepoRoot, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	contract, err := os.ReadFile(filepath.Join(sourceRepoRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatalf("read source repository contract: %v", err)
	}
	repoRoot = t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoRoot, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, ".vrooli", "repo-contract.json"), contract, 0o644); err != nil {
		t.Fatal(err)
	}
	scenariosRoot = filepath.Join(repoRoot, "scenarios")
	if err := os.MkdirAll(filepath.Join(scenariosRoot, "demo", ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenariosRoot, "demo", ".vrooli", "service.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoRoot, "packages", "fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(repoRoot, "test-home"))
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("resolve temporary HOME: %v", err)
	}
	packageTarget, err := targetmodel.Resolve(repoRoot, "package:fixture")
	if err != nil {
		t.Fatalf("resolve temporary package target: %v", err)
	}
	packageRoot, err := targetmodel.ArtifactRoot(repoRoot, packageTarget)
	if err != nil {
		t.Fatalf("resolve temporary package artifact root: %v", err)
	}
	packageRelative, err := filepath.Rel(home, packageRoot)
	if err != nil || packageRelative == "." || packageRelative == ".." || strings.HasPrefix(packageRelative, ".."+string(filepath.Separator)) {
		t.Fatalf("package artifact root %q is not beneath temporary HOME %q (relative=%q err=%v)", packageRoot, home, packageRelative, err)
	}
	return repoRoot, scenariosRoot
}

// inputWith builds a run input with a preset/phases so admission-key divergence
// can be exercised.
func inputWith(scenario, preset string, phases ...string) execution.SuiteExecutionInput {
	return execution.SuiteExecutionInput{Request: orchestrator.SuiteExecutionRequest{
		ScenarioName: scenario,
		Preset:       preset,
		Phases:       phases,
	}}
}

func TestAdmissionKeyIncludesReleaseIdentity(t *testing.T) {
	base := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "quick"}
	first := base
	first.ReleaseIdentity = &orchestrator.ReleaseIdentity{ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:a", Targets: []string{"linux", "windows"}, Channel: "stable", PolicyVersion: 2}
	second := base
	second.ReleaseIdentity = &orchestrator.ReleaseIdentity{ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:b", Targets: []string{"windows", "linux"}, Channel: "stable", PolicyVersion: 2}
	if admissionKey(first) == admissionKey(second) {
		t.Fatal("different release artifact identities were coalesced")
	}
	if admissionKey(first) != admissionKey(orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "quick", ReleaseIdentity: &orchestrator.ReleaseIdentity{ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:a", Targets: []string{"windows", "linux"}, Channel: "stable", PolicyVersion: 2}}) {
		t.Fatal("equivalent target ordering changed release admission identity")
	}
}

// blockingManager returns a manager whose runs block until released, plus the
// fake executor (so tests can assert drive counts) and a cleanup that releases.
func blockingManager(t *testing.T) (*Manager, *fakeExecutor, func()) {
	t.Helper()
	exec := newFakeExecutor("")
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS", CompletedAt: time.Now().UTC()}
	m := managedManagerAt(t, exec, t.TempDir())
	released := false
	return m, exec, func() {
		if !released {
			released = true
			close(exec.release)
		}
	}
}

// TestStartCoalescesIdenticalInFlight proves an identical re-request rides the
// in-flight run instead of stacking a second suite (§6b row 3).
func TestStartCoalescesIdenticalInFlight(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()

	first := startRun(t, m, StartOptions{Input: inputWith("demo", "comprehensive")})
	<-exec.started

	res, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	if !res.Coalesced {
		t.Fatal("second identical start must coalesce")
	}
	if res.RunID != first {
		t.Fatalf("coalesced run id = %q, want in-flight %q", res.RunID, first)
	}
	if n := exec.driveCount(); n != 1 {
		t.Fatalf("drive count = %d, want 1 (no second suite)", n)
	}
}

func TestExplicitRunIDReplaysDurableTerminalIntentAndRejectsChanges(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor(filepath.Join(root, "demo"))
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS", CompletedAt: time.Now().UTC()}
	m := New(exec, root)
	input := inputWith("demo", "comprehensive")
	input.Request.RunID = "validation-explicit-replay"
	first, err := m.Start(StartOptions{Input: input, Initiator: verifiedContext(t, "agent-a")})
	if err != nil {
		t.Fatal(err)
	}
	close(exec.release)
	if _, err := m.Wait(context.Background(), "demo", first.RunID); err != nil {
		t.Fatal(err)
	}
	m.Shutdown()

	// A fresh manager models broker/process restart; terminal work is still the
	// original operation and does not reach the executor again.
	secondExec := newFakeExecutor(filepath.Join(root, "demo"))
	second := New(secondExec, root)
	defer second.Shutdown()
	replay, err := second.Start(StartOptions{Input: input, Initiator: verifiedContext(t, "agent-b")})
	if err != nil || !replay.Coalesced || replay.RunID != first.RunID {
		t.Fatalf("terminal replay = %+v, %v; want original %q", replay, err, first.RunID)
	}
	if secondExec.driveCount() != 0 {
		t.Fatalf("replay dispatched %d suites", secondExec.driveCount())
	}

	changed := input
	changed.Request.Preset = "quick"
	if _, err := second.Start(StartOptions{Input: changed}); err == nil {
		t.Fatal("changed explicit run intent was accepted")
	}
}

func TestExplicitRunIDWithUnknownPriorIntentFailsClosed(t *testing.T) {
	root := t.TempDir()
	if err := sharedruns.NewIndex(filepath.Join(root, "demo")).Append(sharedruns.RunRecord{
		RunID: "legacy-explicit", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
	}); err != nil {
		t.Fatal(err)
	}
	exec := newFakeExecutor(filepath.Join(root, "demo"))
	m := managedManagerAt(t, exec, root)
	input := inputWith("demo", "comprehensive")
	input.Request.RunID = "legacy-explicit"
	if _, err := m.Start(StartOptions{Input: input}); err == nil {
		t.Fatal("explicit ID with unknown historical intent was accepted")
	}
	if exec.driveCount() != 0 {
		t.Fatalf("unknown intent dispatched %d suites", exec.driveCount())
	}
}

func TestExplicitRunIDDoesNotCoalesceWithDifferentID(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()
	firstInput := inputWith("demo", "comprehensive")
	firstInput.Request.RunID = "explicit-one"
	if _, err := m.Start(StartOptions{Input: firstInput}); err != nil {
		t.Fatal(err)
	}
	<-exec.started
	secondInput := inputWith("demo", "comprehensive")
	secondInput.Request.RunID = "explicit-two"
	res, err := m.Start(StartOptions{Input: secondInput})
	var busy *BusyError
	if !errors.As(err, &busy) || res.RunID == "explicit-one" {
		t.Fatalf("different explicit ID fuzzy-coalesced: %+v, %v", res, err)
	}
}

func TestConcurrentExplicitDuplicateReturnsOneOriginalRun(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()
	const n = 12
	var wg sync.WaitGroup
	results := make([]StartResult, n)
	errs := make([]error, n)
	input := inputWith("demo", "comprehensive")
	input.Request.RunID = "same-explicit-operation"
	for i := range results {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i], errs[i] = m.Start(StartOptions{Input: input}) }(i)
	}
	wg.Wait()
	<-exec.started
	for i := range results {
		if errs[i] != nil || results[i].RunID != input.Request.RunID {
			t.Fatalf("duplicate %d = %+v, %v", i, results[i], errs[i])
		}
	}
	if exec.driveCount() != 1 {
		t.Fatalf("explicit duplicate drove %d suites", exec.driveCount())
	}
}

func TestConcurrentExplicitIDChangedIntentDoesNotCoalesce(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()
	base := inputWith("demo", "comprehensive")
	base.Request.RunID = "same-explicit-changed-intent"
	changed := base
	changed.Request.DiagnosticsPreset = "full" // deliberately omitted by admissionKey
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]StartResult, 2)
	errs := make([]error, 2)
	for i, input := range []execution.SuiteExecutionInput{base, changed} {
		wg.Add(1)
		go func(i int, input execution.SuiteExecutionInput) {
			defer wg.Done()
			<-start
			results[i], errs[i] = m.Start(StartOptions{Input: input})
		}(i, input)
	}
	close(start)
	wg.Wait()
	<-exec.started
	accepted, rejected := 0, 0
	for i := range errs {
		if errs[i] == nil {
			accepted++
		} else {
			rejected++
		}
	}
	if accepted != 1 || rejected != 1 || exec.driveCount() != 1 {
		t.Fatalf("concurrent changed-intent outcomes accepted=%d rejected=%d runs=%d results=%+v errors=%v", accepted, rejected, exec.driveCount(), results, errs)
	}
}

// TestStartRejectsDivergentInFlight proves a divergent request (different
// preset) is rejected with a typed BusyError carrying the in-flight run id +
// preset, and no second suite is driven (§6b row 4).
func TestStartRejectsDivergentInFlight(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()

	first := startRun(t, m, StartOptions{Input: inputWith("demo", "comprehensive")})
	<-exec.started

	_, err := m.Start(StartOptions{Input: inputWith("demo", "quick")})
	var busy *BusyError
	if !errors.As(err, &busy) {
		t.Fatalf("divergent start error = %v, want *BusyError", err)
	}
	if busy.RunID != first {
		t.Fatalf("busy run id = %q, want %q", busy.RunID, first)
	}
	if busy.Preset != "comprehensive" {
		t.Fatalf("busy preset = %q, want comprehensive", busy.Preset)
	}
	if busy.Scenario != "demo" {
		t.Fatalf("busy scenario = %q, want demo", busy.Scenario)
	}
	if n := exec.driveCount(); n != 1 {
		t.Fatalf("drive count = %d, want 1 (divergent rejected, no second suite)", n)
	}
}

// TestStartDifferentScenariosRunConcurrently proves the cap is per-scenario:
// different scenarios are never serialized against each other.
func TestStartDifferentScenariosRunConcurrently(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()

	a := startRun(t, m, StartOptions{Input: inputWith("alpha", "comprehensive")})
	b := startRun(t, m, StartOptions{Input: inputWith("beta", "comprehensive")})
	if a == b {
		t.Fatal("different scenarios must get distinct runs")
	}
	// Both drives must run; wait until both ExecuteWithEvents have been entered.
	deadline := time.After(2 * time.Second)
	for exec.driveCount() < 2 {
		select {
		case <-deadline:
			t.Fatalf("drive count = %d, want 2 concurrent runs", exec.driveCount())
		case <-time.After(2 * time.Millisecond):
		}
	}
}

// TestRetireGraceLingererDoesNotBlock proves a just-finished (terminal) run
// lingering in the registry within retireGrace neither blocks nor coalesces a
// fresh start (§6b row 13).
func TestRetireGraceLingererDoesNotBlock(t *testing.T) {
	exec := newFakeExecutor("")
	exec.result = &orchestrator.SuiteExecutionResult{ScenarioName: "demo", Success: true, Verdict: "PASS", CompletedAt: time.Now().UTC()}
	m := managedManagerAt(t, exec, t.TempDir())

	first := startRun(t, m, StartOptions{Input: inputWith("demo", "comprehensive")})
	<-exec.started
	close(exec.release)
	if _, err := m.Wait(context.Background(), "demo", first); err != nil {
		t.Fatalf("wait first: %v", err)
	}
	// The terminal run still lingers in the registry (retireGrace is 60s).
	if m.lookup("demo", first) == nil {
		t.Fatal("precondition: terminal run should still linger in registry")
	}

	// A fresh identical request must NOT coalesce onto the terminal lingerer.
	exec.release = make(chan struct{}) // re-arm so the second run blocks
	res, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	if res.Coalesced {
		t.Fatal("must not coalesce onto a terminal lingering run")
	}
	if res.RunID == first {
		t.Fatal("fresh start must mint a new run id, not reuse the terminal one")
	}
	close(exec.release)
	if _, err := m.Wait(context.Background(), "demo", res.RunID); err != nil {
		t.Fatalf("wait second: %v", err)
	}
}

// TestStartAdmissionIsRaceFree fires many identical Starts concurrently and
// proves exactly one suite is driven and every caller observes the same run id
// (the scan+decide+insert is atomic under m.mu — no TOCTOU). Run under -race.
func TestStartAdmissionIsRaceFree(t *testing.T) {
	m, exec, release := blockingManager(t)
	defer release()

	const n = 24
	var wg sync.WaitGroup
	ids := make([]string, n)
	coalesced := make([]bool, n)
	errs := make([]error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			res, err := m.Start(StartOptions{Input: inputWith("demo", "comprehensive")})
			ids[i] = res.RunID
			coalesced[i] = res.Coalesced
			errs[i] = err
		}(i)
	}
	wg.Wait()
	<-exec.started

	fresh := 0
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("start %d errored: %v", i, errs[i])
		}
		if !coalesced[i] {
			fresh++
		}
		if ids[i] != ids[0] {
			t.Fatalf("start %d id = %q, want all equal to %q", i, ids[i], ids[0])
		}
	}
	if fresh != 1 {
		t.Fatalf("fresh (non-coalesced) starts = %d, want exactly 1", fresh)
	}
	if c := exec.driveCount(); c != 1 {
		t.Fatalf("drive count = %d, want exactly 1 suite", c)
	}
}

// TestAdmissionKeyCoalescingIdentity locks the run-key semantics: phase order is
// irrelevant (sorted), but a different phase set or preset is a distinct key.
func TestAdmissionKeyCoalescingIdentity(t *testing.T) {
	base := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", Phases: []string{"unit", "smoke"}}
	reordered := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", Phases: []string{"smoke", "unit"}}
	if admissionKey(base) != admissionKey(reordered) {
		t.Fatal("phase order must not change the admission key")
	}
	diffPhases := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", Phases: []string{"unit"}}
	if admissionKey(base) == admissionKey(diffPhases) {
		t.Fatal("a different phase set must produce a different admission key")
	}
	diffPreset := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "quick", Phases: []string{"unit", "smoke"}}
	if admissionKey(base) == admissionKey(diffPreset) {
		t.Fatal("a different preset must produce a different admission key")
	}
	diffScenario := orchestrator.SuiteExecutionRequest{ScenarioName: "other", Preset: "comprehensive", Phases: []string{"unit", "smoke"}}
	if admissionKey(base) == admissionKey(diffScenario) {
		t.Fatal("a different scenario must produce a different admission key")
	}
	reservation := base
	reservation.CollectionReservationID = "gct:collection:1:agi:before"
	reservation.CollectionReservationMemberCount = 9
	otherReservation := base
	otherReservation.CollectionReservationID = "gct:collection:1:agi:replacement"
	otherReservation.CollectionReservationMemberCount = 4
	if admissionKey(reservation) != admissionKey(otherReservation) {
		t.Fatal("collection reservation is admission scheduling metadata and must not prevent compatible active-work coalescing")
	}
}

func TestAdmissionKeyDistinguishesImmutableExecutionIdentity(t *testing.T) {
	base := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", AdmissionTreeDigest: "td:a", AdmissionPhaseSetDigest: "ps:a", AdmissionDescriptorDigest: "ds:a", AdmissionConfigurationDigest: "cfg:a"}
	changedTree := base
	changedTree.AdmissionTreeDigest = "td:b"
	changedPlan := base
	changedPlan.AdmissionDescriptorDigest = "ds:b"
	if admissionKey(base) == admissionKey(changedTree) {
		t.Fatal("different source trees must not coalesce")
	}
	if admissionKey(base) == admissionKey(changedPlan) {
		t.Fatal("different validation plans must not coalesce")
	}
}

// waitForStatus polls a run's in-memory status until it equals want or the
// deadline elapses. Used where promotion happens on a background goroutine.
func waitForStatus(t *testing.T, m *Manager, scenario, runID, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := m.Status(scenario, runID); err == nil && st.Status == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	st, _ := m.Status(scenario, runID)
	t.Fatalf("run %s/%s status = %q, want %q", scenario, runID, st.Status, want)
}

func waitForDriveCount(t *testing.T, exec *fakeExecutor, want int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if exec.driveCount() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("drive count = %d, want %d", exec.driveCount(), want)
}

// TestGlobalCapQueuesBeyondLimit verifies that once the global concurrency cap is
// reached, a run for a DIFFERENT scenario is admitted as queued (not rejected,
// not driven) and persisted so it is visible in the durable index.
func TestGlobalCapQueuesBeyondLimit(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, root)
	m.maxConcurrentRuns = 1

	aID := startRun(t, m, StartOptions{Input: startInput("a")})
	if st, _ := m.Status("a", aID); st.Status != sharedruns.StatusInProgress {
		t.Fatalf("run a status = %q, want in_progress", st.Status)
	}

	bID := startRun(t, m, StartOptions{Input: startInput("b")})
	if st, _ := m.Status("b", bID); st.Status != sharedruns.StatusQueued {
		t.Fatalf("run b status = %q, want queued", st.Status)
	}
	// The first drive starts asynchronously; wait for its observable start
	// before asserting that the queued run has not been driven.
	waitForDriveCount(t, exec, 1)
	// The queued run is persisted for visibility in `runs list`.
	rec, err := sharedruns.NewIndex(root + "/b").Find(bID)
	if err != nil {
		t.Fatalf("queued run not in durable index: %v", err)
	}
	if rec.Status != sharedruns.StatusQueued {
		t.Fatalf("durable status = %q, want queued", rec.Status)
	}
}

func TestExclusiveBASResourceQueuesAcrossScenarios(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, root)
	m.maxConcurrentRuns = 2

	firstInput := inputWith("bas-owner", "comprehensive")
	firstInput.Request.AdmissionResources = []string{"workflow-engine"}
	firstID := startRun(t, m, StartOptions{Input: firstInput})
	<-exec.started

	secondInput := inputWith("bas-contender", "comprehensive")
	secondInput.Request.AdmissionResources = []string{"workflow-engine"}
	secondID := startRun(t, m, StartOptions{Input: secondInput})
	if status, _ := m.Status("bas-contender", secondID); status.Status != sharedruns.StatusQueued {
		t.Fatalf("contending Device Control run status = %q, want queued", status.Status)
	}
	if got := exec.driveCount(); got != 1 {
		t.Fatalf("driven suites = %d, want only the first while Device Control is occupied", got)
	}

	if _, err := m.Abort(context.Background(), "bas-owner", firstID); err != nil {
		t.Fatalf("abort first Device Control run: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if status, _ := m.Status("bas-contender", secondID); status.Status == sharedruns.StatusInProgress {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("contending Device Control run never promoted after first run released")
}

func TestPreviewAdmissionIsNonBlockingAndBounded(t *testing.T) {
	m := managedManagerAt(t, newFakeExecutor(""), t.TempDir())
	m.previewTokens = make(chan struct{}, 1)
	m.maxPreviewPerCaller = 2 // exercise the global gate in this test
	release, err := m.TryAcquirePreview()
	if err != nil {
		t.Fatalf("first TryAcquirePreview: %v", err)
	}
	if _, err := m.TryAcquirePreview(); err == nil {
		t.Fatal("second TryAcquirePreview succeeded with a full gate")
	} else {
		var saturated *SaturatedError
		if !errors.As(err, &saturated) || saturated.Limit != "preview capacity" {
			t.Fatalf("preview saturation = %v, want preview-capacity SaturatedError", err)
		}
	}
	release()
	if release, err := m.TryAcquirePreview(); err != nil {
		t.Fatalf("acquire after release: %v", err)
	} else {
		release()
	}
}

func TestAdmissionStatusReportsOccupancyLimitsAndOutcomes(t *testing.T) {
	fake := newFakeExecutor(t.TempDir())
	m := managedManagerAt(t, fake, t.TempDir())
	m.maxConcurrentRuns = 1
	m.maxQueuedRuns = 1
	m.previewTokens = make(chan struct{}, 1)

	if _, err := m.Start(StartOptions{Input: inputWith("alpha", "")}); err != nil {
		t.Fatalf("start alpha: %v", err)
	}
	<-fake.started
	if _, err := m.Start(StartOptions{Input: inputWith("beta", "")}); err != nil {
		t.Fatalf("start beta: %v", err)
	}
	if _, err := m.Start(StartOptions{Input: inputWith("gamma", "")}); err == nil {
		t.Fatal("start gamma succeeded despite full queue")
	}
	release, err := m.TryAcquirePreview()
	if err != nil {
		t.Fatalf("acquire preview: %v", err)
	}
	defer release()
	if _, err := m.TryAcquirePreview(); err == nil {
		t.Fatal("second preview acquire succeeded despite full gate")
	}
	if _, err := m.Start(StartOptions{Input: inputWith("alpha", "")}); err != nil {
		t.Fatalf("coalesced alpha: %v", err)
	}

	status := m.AdmissionStatus()
	if status.Running != 1 || status.Queued != 1 || status.PreviewInFlight != 1 {
		t.Fatalf("occupancy = %#v, want running=1 queued=1 preview=1", status)
	}
	if status.MaxConcurrentRuns != 1 || status.MaxQueuedRuns != 1 || status.MaxPreviewRuns != 1 {
		t.Fatalf("limits = %#v, want all 1", status)
	}
	if status.QueueRejectedTotal != 1 || status.PreviewRejectedTotal != 1 || status.CoalescedTotal != 1 {
		t.Fatalf("outcomes = %#v, want one queue reject, preview reject, and coalesce", status)
	}
	close(fake.release)
}

func TestAdmissionStatusAccumulatesSchedulerAdmissionCounters(t *testing.T) {
	fake := newFakeExecutor("")
	fake.result = &orchestrator.SuiteExecutionResult{
		ScenarioName:                 "demo",
		Success:                      true,
		Verdict:                      "PASS",
		SchedulerEstimatedAdmissions: 2,
		SchedulerPhaseAdmissions:     3,
		CompletedAt:                  time.Now().UTC(),
	}
	m := managedManagerAt(t, fake, t.TempDir())

	runID := startRun(t, m, StartOptions{Input: startInput("demo")})
	<-fake.started
	close(fake.release)
	if _, err := m.Wait(context.Background(), "demo", runID); err != nil {
		t.Fatalf("wait: %v", err)
	}

	status := m.AdmissionStatus()
	if status.FallbackAdmissionsTotal != 2 || status.PhaseAdmissionsTotal != 3 {
		t.Fatalf("scheduler counters = fallback:%d phases:%d, want fallback:2 phases:3", status.FallbackAdmissionsTotal, status.PhaseAdmissionsTotal)
	}
}

func TestQueuedStatusReportsFIFOPositionAndWaitEstimate(t *testing.T) {
	fake := newFakeExecutor("")
	m := managedManagerAt(t, fake, t.TempDir())
	m.maxConcurrentRuns = 1
	m.maxQueuedRuns = 2

	if _, err := m.Start(StartOptions{Input: startInput("alpha"), EstimatedTotalSeconds: 120}); err != nil {
		t.Fatalf("start alpha: %v", err)
	}
	<-fake.started
	queued, err := m.Start(StartOptions{Input: startInput("beta"), EstimatedTotalSeconds: 90})
	if err != nil {
		t.Fatalf("queue beta: %v", err)
	}
	status, err := m.Status("beta", queued.RunID)
	if err != nil {
		t.Fatalf("status beta: %v", err)
	}
	if status.Status != sharedruns.StatusQueued || status.QueuePosition != 1 || !status.QueueWaitKnown || status.EstimatedQueueWaitSeconds <= 0 {
		t.Fatalf("queued status = %+v, want FIFO position 1 and known wait", status)
	}
	close(fake.release)
}

func TestQueuedStatusReportsUnknownWaitWithoutRunningEstimate(t *testing.T) {
	fake := newFakeExecutor("")
	m := managedManagerAt(t, fake, t.TempDir())
	m.maxConcurrentRuns = 1
	m.maxQueuedRuns = 1

	if _, err := m.Start(StartOptions{Input: startInput("alpha")}); err != nil {
		t.Fatalf("start alpha: %v", err)
	}
	<-fake.started
	queued, err := m.Start(StartOptions{Input: startInput("beta")})
	if err != nil {
		t.Fatalf("queue beta: %v", err)
	}
	status, err := m.Status("beta", queued.RunID)
	if err != nil {
		t.Fatalf("status beta: %v", err)
	}
	if status.QueuePosition != 1 || status.QueueWaitKnown || status.EstimatedQueueWaitSeconds != 0 {
		t.Fatalf("queued unknown status = %+v, want position 1 and unknown wait", status)
	}
	close(fake.release)
}

func TestCoalescedRunBypassesPreviewSaturation(t *testing.T) {
	fake := newFakeExecutor(t.TempDir())
	m := New(fake, t.TempDir())
	firstInput := inputWith("alpha", "")
	first, err := m.Start(StartOptions{Input: firstInput})
	if err != nil {
		t.Fatalf("start first: %v", err)
	}
	<-fake.started
	m.previewTokens = make(chan struct{}, 1)
	release, err := m.TryAcquirePreview()
	if err != nil {
		t.Fatalf("fill preview gate: %v", err)
	}
	defer release()
	if got := m.CoalescedRunID(context.Background(), firstInput.Request); got != first.RunID {
		t.Fatalf("CoalescedRunID = %q, want %q while preview gate is full", got, first.RunID)
	}
	close(fake.release)
	m.Shutdown()
}

func TestGlobalQueuedAdmissionIsBounded(t *testing.T) {
	ctx := context.Background()
	fake := newFakeExecutor(t.TempDir())
	m := New(fake, t.TempDir())
	m.maxConcurrentRuns = 1
	m.maxQueuedRuns = 1
	if _, err := m.Start(StartOptions{Input: inputWith("alpha", "")}); err != nil {
		t.Fatalf("start alpha: %v", err)
	}
	<-fake.started
	if _, err := m.Start(StartOptions{Input: inputWith("beta", "")}); err != nil {
		t.Fatalf("start beta queued: %v", err)
	}
	if _, err := m.Start(StartOptions{Input: inputWith("gamma", "")}); err == nil {
		t.Fatal("start gamma succeeded despite a full queued admission cap")
	} else {
		var saturated *SaturatedError
		if !errors.As(err, &saturated) || saturated.Limit != "queued run capacity" {
			t.Fatalf("queue saturation = %v", err)
		}
	}
	_ = ctx
	close(fake.release)
	m.Shutdown()
}

func TestCallerQueueLimitDoesNotStarveOtherCallers(t *testing.T) {
	fake := newFakeExecutor(t.TempDir())
	m := managedManagerAt(t, fake, t.TempDir())
	m.maxConcurrentRuns = 1
	m.maxQueuedRuns = 3
	m.maxQueuedPerCaller = 1

	if _, err := m.Start(StartOptions{Input: inputWith("running", ""), Caller: "alice"}); err != nil {
		t.Fatalf("start running: %v", err)
	}
	<-fake.started
	if _, err := m.Start(StartOptions{Input: inputWith("alice-queued", ""), Caller: "alice"}); err != nil {
		t.Fatalf("queue alice: %v", err)
	}
	if _, err := m.Start(StartOptions{Input: inputWith("alice-rejected", ""), Caller: "alice"}); err == nil {
		t.Fatal("second queued run for alice succeeded")
	} else {
		var saturated *SaturatedError
		if !errors.As(err, &saturated) || saturated.Limit != "caller queued run capacity" {
			t.Fatalf("alice saturation = %v", err)
		}
	}
	if _, err := m.Start(StartOptions{Input: inputWith("bob-queued", ""), Caller: "bob"}); err != nil {
		t.Fatalf("queue bob despite alice cap: %v", err)
	}
	close(fake.release)
}

func TestCallerPreviewLimitDoesNotStarveOtherCallers(t *testing.T) {
	m := managedManagerAt(t, newFakeExecutor(""), t.TempDir())
	m.previewTokens = make(chan struct{}, 2)
	m.maxPreviewPerCaller = 1
	aliceRelease, err := m.TryAcquirePreviewFor("alice")
	if err != nil {
		t.Fatalf("acquire alice preview: %v", err)
	}
	defer aliceRelease()
	if _, err := m.TryAcquirePreviewFor("alice"); err == nil {
		t.Fatal("second alice preview succeeded")
	}
	bobRelease, err := m.TryAcquirePreviewFor("bob")
	if err != nil {
		t.Fatalf("bob preview was starved by alice: %v", err)
	}
	defer bobRelease()
}

func TestMixedBurstKeepsAdmissionBounded(t *testing.T) {
	fake := newFakeExecutor(t.TempDir())
	m := managedManagerAt(t, fake, t.TempDir())
	m.maxConcurrentRuns = 2
	m.maxQueuedRuns = 16
	m.maxQueuedPerCaller = 16

	const requests = 288
	var wg sync.WaitGroup
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Unique scenarios prevent per-scenario coalescing from masking the
			// global queue bound; callers rotate to exercise fair-share state.
			_, _ = m.Start(StartOptions{Input: inputWith(fmt.Sprintf("burst-%03d", i), ""), Caller: fmt.Sprintf("caller-%d", i%8)})
		}(i)
	}
	wg.Wait()
	status := m.AdmissionStatus()
	if status.Running > m.maxConcurrentRuns || status.Queued > m.maxQueuedRuns {
		t.Fatalf("burst exceeded admission bounds: %#v", status)
	}
	if status.QueueRejectedTotal < uint64(requests-m.maxConcurrentRuns-m.maxQueuedRuns) {
		t.Fatalf("queue rejections = %d, want at least %d", status.QueueRejectedTotal, requests-m.maxConcurrentRuns-m.maxQueuedRuns)
	}
	close(fake.release)
}

// TestQueuedRunPromotedOnSlotFree verifies the dispatcher promotes a queued run
// to in_progress (and drives it) when a running run completes.
func TestQueuedRunPromotedOnSlotFree(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, root)
	m.maxConcurrentRuns = 1

	aID := startRun(t, m, StartOptions{Input: startInput("a")})
	bID := startRun(t, m, StartOptions{Input: startInput("b")})
	if st, _ := m.Status("b", bID); st.Status != sharedruns.StatusQueued {
		t.Fatalf("run b status = %q, want queued", st.Status)
	}

	// Free the only slot; dispatch must promote b.
	if _, err := m.Abort(context.Background(), "a", aID); err != nil {
		t.Fatalf("abort a: %v", err)
	}
	waitForStatus(t, m, "b", bID, sharedruns.StatusInProgress)
	waitForDriveCount(t, exec, 2)
	if got := exec.queuedInputCount(); got != 1 {
		t.Fatalf("queued input markers = %d, want 1", got)
	}
}

// TestQueuedRunPromotedWhenCapacityChangesWithoutTerminalEvent verifies that
// an external/operator capacity change wakes a queued run even when no local
// run has completed to trigger the event-driven dispatcher.
func TestQueuedRunPromotedWhenCapacityChangesWithoutTerminalEvent(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, root)
	m.maxConcurrentRuns = 1

	firstID := startRun(t, m, StartOptions{Input: startInput("capacity-owner")})
	secondID := startRun(t, m, StartOptions{Input: startInput("capacity-waiter")})
	if status, _ := m.Status("capacity-waiter", secondID); status.Status != sharedruns.StatusQueued {
		t.Fatalf("queued status = %q, want queued", status.Status)
	}

	// Simulate the operator increasing the global capacity while the first
	// suite remains live. No terminal event is emitted to trigger dispatch.
	m.mu.Lock()
	m.maxConcurrentRuns = 2
	m.mu.Unlock()
	waitForStatus(t, m, "capacity-waiter", secondID, sharedruns.StatusInProgress)
	waitForDriveCount(t, exec, 2)

	if _, err := m.Abort(context.Background(), "capacity-owner", firstID); err != nil {
		t.Fatalf("abort owner: %v", err)
	}
}

// TestAbortQueuedRun verifies a queued run can be aborted directly (it has no
// executor goroutine) without consuming a slot or blocking.
func TestAbortQueuedRun(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor("")
	exec.blockOnCtx = true
	m := managedManagerAt(t, exec, root)
	m.maxConcurrentRuns = 1

	_ = startRun(t, m, StartOptions{Input: startInput("a")})
	bID := startRun(t, m, StartOptions{Input: startInput("b")})

	st, err := m.Abort(context.Background(), "b", bID)
	if err != nil {
		t.Fatalf("abort queued: %v", err)
	}
	if st.Status != sharedruns.StatusAborted {
		t.Fatalf("aborted-queued status = %q, want aborted", st.Status)
	}
	rec, err := sharedruns.NewIndex(root + "/b").Find(bID)
	if err != nil {
		t.Fatalf("find b: %v", err)
	}
	if rec.Status != sharedruns.StatusAborted {
		t.Fatalf("durable status = %q, want aborted", rec.Status)
	}
	// The queued run never drove, and a was untouched (still the lone running run).
	if c := exec.driveCount(); c != 1 {
		t.Fatalf("drive count = %d, want 1", c)
	}
}

// TestOrphanRunOperationsRecoverDurableTerminalStatus is the regression guard
// for the 2026-06-21 incident: no live owner means an in-progress run cannot
// make progress, so every recovery operation must durably mark it aborted.
func TestOrphanRunOperationsRecoverDurableTerminalStatus(t *testing.T) {
	operations := []struct {
		name string
		call func(*Manager, string, string) (LiveStatus, error)
	}{
		{
			name: "abort",
			call: func(manager *Manager, scenario, runID string) (LiveStatus, error) {
				return manager.Abort(context.Background(), scenario, runID)
			},
		},
		{
			name: "wait",
			call: func(manager *Manager, scenario, runID string) (LiveStatus, error) {
				return manager.Wait(context.Background(), scenario, runID)
			},
		},
		{
			name: "status",
			call: func(manager *Manager, scenario, runID string) (LiveStatus, error) {
				return manager.Status(scenario, runID)
			},
		},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			root := t.TempDir()
			scenario, runID := "demo", "orphan-run"
			index := sharedruns.NewIndex(filepath.Join(root, scenario))
			if err := index.Append(sharedruns.RunRecord{
				RunID: runID, Scenario: scenario, StartedAt: time.Now().UTC(), Status: sharedruns.StatusInProgress,
			}); err != nil {
				t.Fatalf("seed orphan: %v", err)
			}

			status, err := operation.call(New(nil, root), scenario, runID)
			if err != nil {
				t.Fatalf("%s orphan: %v", operation.name, err)
			}
			if status.Status != sharedruns.StatusAborted {
				t.Fatalf("%s status = %q, want aborted", operation.name, status.Status)
			}
			record, err := index.Find(runID)
			if err != nil {
				t.Fatalf("find durable orphan: %v", err)
			}
			if record.Status != sharedruns.StatusAborted || record.CompletedAt.IsZero() {
				t.Fatalf("durable orphan = status %q completed %v; want aborted with completion time", record.Status, record.CompletedAt)
			}
		})
	}
}

// TestFailedRunReconcilesDurableRecord is the regression guard for the orphan
// factory: when the executor returns an error before the orchestrator finalizes
// (leaving the durable record at in_progress), drive() must reconcile it to a
// terminal status — not leave it to linger as an orphan after retire.
func TestFailedRunReconcilesDurableRecord(t *testing.T) {
	root := t.TempDir()
	scenarioDir := root + "/demo"
	exec := newFakeExecutor(scenarioDir)
	exec.returnErr = errors.New("timeout waiting for target scenario runtime URLs")
	m := managedManagerAt(t, exec, root)

	runID := startRun(t, m, StartOptions{Input: startInput("demo")})
	// Wait for the run to leave in_progress (drive sets failed, reconciles record).
	waitForStatus(t, m, "demo", runID, sharedruns.StatusFailed)

	rec, err := sharedruns.NewIndex(scenarioDir).Find(runID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if rec.Status != sharedruns.StatusFailed {
		t.Fatalf("durable status = %q, want failed (must not orphan at in_progress)", rec.Status)
	}
	if rec.CompletedAt.IsZero() {
		t.Fatal("reconciled record must carry a CompletedAt")
	}
}

func TestFailedRunPersistsExecutorErrorForTerminalWaiters(t *testing.T) {
	root := t.TempDir()
	scenario := "demo"
	scenarioDir := root + "/" + scenario
	exec := newFakeExecutor(scenarioDir)
	exec.returnErr = errors.New("start target scenario demo: required host tool secret-tool is unavailable")
	m := managedManagerAt(t, exec, root)

	runID := startRun(t, m, StartOptions{Input: startInput(scenario)})
	status, err := m.Wait(context.Background(), scenario, runID)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if status.Status != sharedruns.StatusFailed {
		t.Fatalf("status = %q, want failed", status.Status)
	}
	if status.Error != exec.returnErr.Error() {
		t.Fatalf("terminal error = %q, want %q", status.Error, exec.returnErr)
	}
}

func TestImmediateAdmissionPersistsBeforeExecutorPlanning(t *testing.T) {
	root := t.TempDir()
	scenario := "demo"
	exec := newFakeExecutor("") // Fail before the executor can append its own run record.
	exec.returnErr = errors.New("admission identity changed (source); retry to measure the current validation contract")
	m := managedManagerAt(t, exec, root)

	runID := startRun(t, m, StartOptions{Input: startInput(scenario)})
	status, err := m.Wait(context.Background(), scenario, runID)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if status.TerminalSnapshotSchemaVersion == 0 || status.TerminalRecord == nil {
		t.Fatalf("terminal status = %+v, want canonical persisted snapshot", status)
	}
	for _, reason := range status.DegradedReasons {
		if strings.Contains(reason, "canonical terminal persistence unavailable") {
			t.Fatalf("terminal status fell back to live-only evidence: %+v", status)
		}
	}
	record, err := sharedruns.NewIndex(filepath.Join(root, scenario)).Find(runID)
	if err != nil {
		t.Fatalf("find admitted run: %v", err)
	}
	if record.Status != sharedruns.StatusFailed {
		t.Fatalf("durable status = %q, want failed", record.Status)
	}
}

func TestEvidenceRunGetsRetentionLeaseBeforeExecutorStarts(t *testing.T) {
	root := t.TempDir()
	exec := newFakeExecutor("")
	m := managedManagerAt(t, exec, root)

	input := startInput("calibration")
	input.Request.RetainForEvidence = true
	input.Request.RetentionReason = "phase measurement calibration"
	runID := startRun(t, m, StartOptions{Input: input})

	leases, err := sharedruns.NewPinLeaseStore(filepath.Join(root, "calibration")).ActiveForRun(runID, time.Now().UTC())
	if err != nil {
		t.Fatalf("read retention lease: %v", err)
	}
	if len(leases) != 1 {
		t.Fatalf("retention leases = %d, want one before execution", len(leases))
	}
	if leases[0].Reason != "phase measurement calibration" {
		t.Fatalf("retention reason = %q", leases[0].Reason)
	}
	close(exec.release)
	if _, err := m.Wait(context.Background(), "calibration", runID); err != nil {
		t.Fatalf("wait for evidence run: %v", err)
	}
}

func TestTerminalFailureResultCarriesStableSourceEvidence(t *testing.T) {
	root := t.TempDir()
	scenario := "demo"
	scenarioDir := filepath.Join(root, scenario)
	if err := os.MkdirAll(scenarioDir, 0o755); err != nil {
		t.Fatalf("mkdir scenario: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "source.txt"), []byte("stable\n"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	digest, err := treedigest.Compute(scenarioDir)
	if err != nil {
		t.Fatalf("compute source digest: %v", err)
	}
	runID := "20260806-070000-371abe2e"
	if err := sharedruns.NewIndex(scenarioDir).Append(sharedruns.RunRecord{
		RunID:                    runID,
		Scenario:                 scenario,
		StartedAt:                time.Now().UTC(),
		Status:                   sharedruns.StatusInProgress,
		TreeDigest:               digest,
		DescriptorSnapshotDigest: "ds:test",
		PhaseSetDigest:           "ps:test",
		PlannedPhases:            []string{"structure"},
	}); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	request := orchestrator.SuiteExecutionRequest{
		ScenarioName: scenario, RunID: runID, Preset: "comprehensive", CaptureProfile: "baseline",
	}
	ar := &activeRun{
		runID: runID, scenario: scenario, startedAt: time.Now().UTC(),
		input: execution.SuiteExecutionInput{Request: request},
	}
	m := &Manager{scenariosRoot: root}
	result := m.terminalFailureResult(nil, ar, errors.New("target scenario failed health checks"))

	if !result.SourceStable || result.SourceFingerprint != digest {
		t.Fatalf("source evidence = stable:%t fingerprint:%q, want stable digest %q", result.SourceStable, result.SourceFingerprint, digest)
	}
	if result.SourceScope != "scenario:"+scenario {
		t.Fatalf("source scope = %q, want scenario:%s", result.SourceScope, scenario)
	}
	wantConfig := orchestrator.ExecutionConfigurationFingerprint(request, "ds:test")
	if result.ConfigurationFingerprint != wantConfig {
		t.Fatalf("configuration fingerprint = %q, want %q", result.ConfigurationFingerprint, wantConfig)
	}
	if result.Verdict != "FAIL" || result.Success || result.FailureReason == "" {
		t.Fatalf("terminal result = %+v, want durable failure", result)
	}
}

func TestWaitHydratesCanonicalTerminalSnapshotAfterRestart(t *testing.T) { // [REQ:TESTGENIE-RUN-SNAPSHOT-P0]
	root := t.TempDir()
	scenario := "demo"
	runID := "20260710-142937-ae6a753e"
	started := time.Now().UTC().Add(-20 * time.Second).Truncate(time.Second)
	completed := started.Add(15 * time.Second)
	idx := sharedruns.NewIndex(root + "/" + scenario)
	descriptorSnapshot, err := sharedruns.NewDescriptorSnapshot([]sharedruns.PhaseDescriptorSnapshot{{
		Phase: "unit", DisplayName: "Unit", Applicability: sharedruns.ApplicabilityDecisionSnapshot{Status: "applies", Planned: true},
	}})
	if err != nil {
		t.Fatalf("build descriptor snapshot: %v", err)
	}
	if err := sharedruns.WriteDescriptorSnapshot(root+"/"+scenario, runID, descriptorSnapshot); err != nil {
		t.Fatalf("write descriptor snapshot: %v", err)
	}
	if err := idx.Append(sharedruns.RunRecord{
		RunID:                           runID,
		Scenario:                        scenario,
		StartedAt:                       started,
		Status:                          sharedruns.StatusInProgress,
		DescriptorSnapshotSchemaVersion: descriptorSnapshot.SchemaVersion,
		DescriptorSnapshotDigest:        descriptorSnapshot.Digest,
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	result := &orchestrator.SuiteExecutionResult{
		RunID:        runID,
		ScenarioName: scenario,
		StartedAt:    started,
		CompletedAt:  completed,
		Success:      false,
		Verdict:      "FAIL",
		Phases: []orchestrator.PhaseExecutionResult{
			{Name: "unit", Status: "failed", DurationSeconds: 15},
		},
	}
	if err := idx.Finalize(runID, result, func(r *sharedruns.RunRecord) error {
		r.Status = sharedruns.StatusFailed
		r.CompletedAt = completed
		r.Phases = []sharedruns.PhaseRecord{{Name: "unit", Status: "failed", DurationSeconds: 15}}
		return nil
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}

	// A new manager has no live registry state; Wait must hydrate the same full
	// terminal truth from the persisted snapshot rather than return zero phases.
	m := New(nil, root)
	status, err := m.Wait(context.Background(), scenario, runID)
	if err != nil {
		t.Fatalf("wait after restart: %v", err)
	}
	if status.Result == nil || len(status.Result.Phases) != 1 {
		t.Fatalf("terminal result phases = %+v, want one persisted phase", status.Result)
	}
	if got := status.Result.Phases[0]; got.Name != "unit" || got.Status != "failed" || got.DurationSeconds != 15 {
		t.Fatalf("persisted phase = %+v", got)
	}
	if status.Verdict != "FAIL" || status.ElapsedSeconds != 15 || len(status.DegradedReasons) != 0 {
		t.Fatalf("hydrated status = %+v", status)
	}
}

func TestWaitMarksLegacyTerminalProjectionDegraded(t *testing.T) {
	root := t.TempDir()
	scenario := "demo"
	runID := "legacy-run"
	if err := sharedruns.NewIndex(root + "/" + scenario).Append(sharedruns.RunRecord{
		RunID: runID, Scenario: scenario, StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	status, err := New(nil, root).Wait(context.Background(), scenario, runID)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if status.Result != nil || len(status.DegradedReasons) != 2 {
		t.Fatalf("legacy status must be explicit degraded evidence: %+v", status)
	}
}

func TestArtifactRootResolverOwnsLifecycleIndexPath(t *testing.T) {
	sourceRoot := t.TempDir()
	artifactRoot := filepath.Join(t.TempDir(), "governed", "demo")
	m := New(nil, sourceRoot).WithArtifactRootResolver(func(scenario string) (string, error) {
		if scenario != "demo" {
			t.Fatalf("resolver scenario = %q, want demo", scenario)
		}
		return artifactRoot, nil
	})
	resolvedRoot, err := m.resolveArtifactRoot("demo")
	if err != nil || resolvedRoot != artifactRoot {
		t.Fatalf("resolved artifact root = %q, err %v; want %q", resolvedRoot, err, artifactRoot)
	}
	if got := sharedruns.NewIndex(resolvedRoot).Path(); got != sharedruns.NewIndex(artifactRoot).Path() {
		t.Fatalf("lifecycle index = %q, want governed root index", got)
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "demo", "coverage")); !os.IsNotExist(err) {
		t.Fatalf("resolver materialized source coverage: %v", err)
	}
}

type lifecycleSuiteExecutor struct {
	started  chan string
	contexts chan context.Context
	release  map[string]chan struct{}
}

func (e *lifecycleSuiteExecutor) ExecuteWithEvents(ctx context.Context, input execution.SuiteExecutionInput, _ orchestrator.ExecutionEventCallback) (*orchestrator.SuiteExecutionResult, error) {
	e.started <- input.Request.ScenarioName
	e.contexts <- ctx
	select {
	case <-e.release[input.Request.ScenarioName]:
		return &orchestrator.SuiteExecutionResult{RunID: input.Request.RunID, ScenarioName: input.Request.ScenarioName, Success: true, Verdict: "PASS", CompletedAt: time.Now()}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func releaseLifecycleTests(e *lifecycleSuiteExecutor) {
	for _, ch := range e.release {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}
func TestLifecycleInventoryDrainsAsyncQueueAndPreviewWithoutCanceling(t *testing.T) {
	e := &lifecycleSuiteExecutor{started: make(chan string, 3), contexts: make(chan context.Context, 3), release: map[string]chan struct{}{"first": make(chan struct{}), "second": make(chan struct{}), "third": make(chan struct{})}}
	m := managedManagerAt(t, e, t.TempDir())
	defer releaseLifecycleTests(e)
	m.mu.Lock()
	m.maxConcurrentRuns = 1
	m.effectiveConcurrent = 1
	m.mu.Unlock()
	preview, err := m.TryAcquirePreviewFor("synthetic-caller")
	if err != nil {
		t.Fatal(err)
	}
	request, cancel := context.WithCancel(t.Context())
	first := startRun(t, m, StartOptions{Input: startInput("first"), Initiator: request})
	<-e.started
	firstCtx := <-e.contexts
	cancel()
	second := startRun(t, m, StartOptions{Input: startInput("second")})
	inv, err := m.LifecycleInventory(t.Context())
	if err != nil || !inv.Complete || inv.Remaining != 3 || len(inv.Work) != 3 {
		t.Fatal("async run, queued run and preview were not completely inventoried", inv, err)
	}
	if firstCtx.Err() != nil {
		t.Fatal("request cancellation canceled admitted suite")
	}
	if err := m.QuiesceLifecycle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(StartOptions{Input: startInput("third")}); !errors.Is(err, ErrLifecycleAdmissionClosed) {
		t.Fatal("maintenance admitted a new suite", err)
	}
	if _, err := m.TryAcquirePreviewFor("other"); !errors.Is(err, ErrLifecycleAdmissionClosed) {
		t.Fatal("maintenance admitted a new preview", err)
	}
	inv, err = m.LifecycleInventory(t.Context())
	if err != nil || inv.Remaining != 3 || firstCtx.Err() != nil {
		t.Fatal("quiescence canceled or erased admitted work", inv, err)
	}
	preview()
	close(e.release["first"])
	if got := <-e.started; got != "second" {
		t.Fatal("queued suite was not naturally promoted", got)
	}
	secondCtx := <-e.contexts
	<-m.lookup("first", first).done
	inv, err = m.LifecycleInventory(t.Context())
	if err != nil || inv.Remaining != 1 || len(inv.Work) != 1 || inv.Work[0].Id != "second/"+second || inv.Work[0].Status != sharedruns.StatusInProgress || secondCtx.Err() != nil {
		t.Fatal("queue promotion lost exact running ownership", inv, err)
	}
	close(e.release["second"])
	<-m.lookup("second", second).done
	inv, err = m.LifecycleInventory(t.Context())
	if err != nil || !inv.Complete || inv.Remaining != 0 || len(inv.Work) != 0 {
		t.Fatal("naturally completed suites did not drain", inv, err)
	}
	if err := m.ResumeLifecycle(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(e.release["third"])
	third := startRun(t, m, StartOptions{Input: startInput("third")})
	<-m.lookup("third", third).done
}

type lifecycleFinalizer struct{ entered, release chan struct{} }

func (r *lifecycleFinalizer) ReleaseRun(context.Context, string, string) error {
	close(r.entered)
	<-r.release
	return nil
}
func TestLifecycleInventoryKeepsTerminalFinalizationUntilDone(t *testing.T) {
	e := newFakeExecutor("")
	close(e.release)
	cleanup := &lifecycleFinalizer{entered: make(chan struct{}), release: make(chan struct{})}
	m := New(e, t.TempDir()).WithRunClaimReleaser(cleanup)
	defer func() {
		select {
		case <-cleanup.release:
		default:
			close(cleanup.release)
		}
		m.Shutdown()
	}()
	id := startRun(t, m, StartOptions{Input: startInput("finalizing")})
	<-cleanup.entered
	if got := m.AdmissionStatus(); got.Running != 0 {
		t.Fatal("fixture did not reach terminal status")
	}
	inv, err := m.LifecycleInventory(t.Context())
	if err != nil || inv.Remaining != 1 || len(inv.Work) != 1 || inv.Work[0].Id != "finalizing/"+id || inv.Work[0].Status != "finalizing" {
		t.Fatal("terminal status falsely proved finalized work absent", inv, err)
	}
	close(cleanup.release)
	<-m.lookup("finalizing", id).done
	inv, err = m.LifecycleInventory(t.Context())
	if err != nil || inv.Remaining != 0 {
		t.Fatal("finalization completion was not observed", inv, err)
	}
}

func TestLifecycleInventoryCoversAdmissionBeforeRunRegistration(t *testing.T) {
	entered, resolve := make(chan struct{}), make(chan struct{})
	var once sync.Once
	e := newFakeExecutor("")
	root := t.TempDir()
	m := managedManagerAt(t, e, root).WithArtifactRootResolver(func(string) (string, error) { once.Do(func() { close(entered) }); <-resolve; return root, nil })
	defer func() {
		select {
		case <-resolve:
		default:
			close(resolve)
		}
		select {
		case <-e.release:
		default:
			close(e.release)
		}
	}()
	done := make(chan StartResult, 1)
	errs := make(chan error, 1)
	go func() { r, err := m.Start(StartOptions{Input: startInput("handoff")}); done <- r; errs <- err }()
	<-entered
	if err := m.QuiesceLifecycle(t.Context()); err != nil {
		t.Fatal(err)
	}
	inv, err := m.LifecycleInventory(t.Context())
	if err != nil || inv.Remaining != 1 || len(inv.Work) != 1 || inv.Work[0].Kind != "suite-admission" {
		t.Fatal("pre-registration admission disappeared from lifecycle inventory", inv, err)
	}
	close(resolve)
	r := <-done
	if err := <-errs; err != nil {
		t.Fatal("already admitted preparation was canceled by closure", err)
	}
	<-e.started
	inv, err = m.LifecycleInventory(t.Context())
	if err != nil || inv.Remaining != 1 || inv.Work[0].Id != "handoff/"+r.RunID {
		t.Fatal("admission transfer lost its run identity", inv, err)
	}
	close(e.release)
	<-m.lookup("handoff", r.RunID).done
}

func TestLifecycleInventoryRefusesUnknownAndHonorsDeadline(t *testing.T) {
	var missing *Manager
	inv, err := missing.LifecycleInventory(t.Context())
	if err == nil || inv.Complete || inv.Remaining != -1 {
		t.Fatal("missing manager implied drain", inv, err)
	}
	e := newFakeExecutor("")
	m := managedManagerAt(t, e, t.TempDir())
	m.mu.Lock()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	start := time.Now()
	inv, err = m.LifecycleInventory(ctx)
	cancel()
	m.mu.Unlock()
	if !errors.Is(err, context.DeadlineExceeded) || inv.Complete || inv.Remaining != -1 || time.Since(start) > time.Second {
		t.Fatal("busy inventory ignored its caller bound or implied zero", inv, err)
	}
	m.mu.Lock()
	m.runs["broken"] = &activeRun{runID: "broken", scenario: "demo", status: sharedruns.StatusInProgress, cancel: func() {}}
	m.mu.Unlock()
	inv, err = m.LifecycleInventory(t.Context())
	if err == nil || inv.Complete || inv.Remaining != -1 {
		t.Fatal("incomplete execution owner implied drain", inv, err)
	}
	m.mu.Lock()
	delete(m.runs, "broken")
	m.mu.Unlock()

	m.mu.Lock()
	m.lifecycleAdmissions = lifecycleInventoryLimit + 1
	m.mu.Unlock()
	inv, err = m.LifecycleInventory(t.Context())
	if err == nil || inv.Complete || inv.Remaining != -1 {
		t.Fatal("oversized inventory implied complete or zero", inv, err)
	}
	m.mu.Lock()
	m.lifecycleAdmissions = 0
	m.previewByCaller["unaccounted"] = 1
	m.mu.Unlock()
	inv, err = m.LifecycleInventory(t.Context())
	if err == nil || inv.Complete || inv.Remaining != -1 {
		t.Fatal("inconsistent preview accounting implied zero", inv, err)
	}
	m.mu.Lock()
	delete(m.previewByCaller, "unaccounted")
	m.mu.Unlock()
}

func TestLifecycleFinalizationDoesNotMutateBorrowedExecutorResult(t *testing.T) {
	shared := &orchestrator.SuiteExecutionResult{Success: true, Verdict: "PASS", Warnings: []string{"immutable producer note"}}
	e := newFakeExecutor("")
	e.result = shared
	m := New(e, t.TempDir())
	first := startRun(t, m, StartOptions{Input: startInput("alpha")})
	second := startRun(t, m, StartOptions{Input: startInput("beta")})
	deadline := time.Now().Add(time.Second)
	for e.driveCount() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(e.release)
	m.Shutdown()
	if !shared.Success || shared.Verdict != "PASS" || shared.RunID != "" || shared.ScenarioName != "" || !shared.CompletedAt.IsZero() || len(shared.Warnings) != 1 || shared.Warnings[0] != "immutable producer note" {
		t.Fatal("manager settlement mutated borrowed concurrent executor output")
	}
	if first == second {
		t.Fatal("independent runs reused one identity")
	}
}

func TestLifecycleShutdownKeepsAdmissionClosed(t *testing.T) {
	m := New(newFakeExecutor(""), t.TempDir())
	m.Shutdown()
	if _, err := m.Start(StartOptions{Input: startInput("after-shutdown")}); !errors.Is(err, ErrLifecycleAdmissionClosed) {
		t.Fatal("shutdown admitted new suite preparation", err)
	}
	if _, err := m.TryAcquirePreviewFor("after-shutdown"); !errors.Is(err, ErrLifecycleAdmissionClosed) {
		t.Fatal("shutdown admitted a new preview", err)
	}
	if err := m.ResumeLifecycle(t.Context()); err == nil {
		t.Fatal("shutdown manager reopened admission")
	}
	inv, err := m.LifecycleInventory(t.Context())
	if err == nil || inv.Complete || inv.Remaining != -1 {
		t.Fatal("shutdown manager implied a complete zero inventory", inv, err)
	}
}
