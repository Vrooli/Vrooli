package orchestrator

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"test-genie/internal/captureprofile"
	"test-genie/internal/orchestrator/phasepolicy"
	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/orchestrator/providerreadiness"
	"test-genie/internal/orchestrator/runnability"
	workspacepkg "test-genie/internal/orchestrator/workspace"
)

func providerDef(name phases.Name, provider string, policy phasepolicy.Policy) phases.Definition {
	return phases.Definition{
		Name:             name,
		Runner:           passingRunner,
		ProviderScenario: provider,
		Policy:           policy,
		Capabilities:     runnability.PhaseCapabilities{Phase: name.String()},
	}
}

func mustAcquireProvider(t *testing.T, manager *providerreadiness.Manager, provider string) func() {
	t.Helper()
	release, err := manager.AcquireProvider(context.Background(), provider)
	if err != nil {
		t.Fatalf("acquire %s provider lease: %v", provider, err)
	}
	return release
}

func TestExecutionConfigurationFingerprintIgnoresCaptureDepth(t *testing.T) {
	defaultRequest := SuiteExecutionRequest{Preset: "comprehensive", CaptureProfile: captureprofile.NameDefault}
	baselineRequest := defaultRequest
	baselineRequest.CaptureProfile = captureprofile.NameBaseline

	if got, want := ExecutionConfigurationFingerprint(defaultRequest, "descriptor:digest"), ExecutionConfigurationFingerprint(baselineRequest, "descriptor:digest"); got != want {
		t.Fatalf("capture depth changed validation configuration fingerprint: default=%q baseline=%q", got, want)
	}
}

func TestCheckProviderReadinessBlocksRequiredProviderAndKeepsActivePhases(t *testing.T) {
	required := phasepolicy.RequiredProviderPolicy()
	required.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	bestEffort := phasepolicy.BestEffortProviderPolicy()
	bestEffort.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	var probes atomic.Int32
	o := &SuiteOrchestrator{
		readiness: &providerreadiness.Manager{
			Probe: func(_ context.Context, in providerreadiness.Input) (providerreadiness.ProbeResult, error) {
				probes.Add(1)
				if in.Phase == "unit" {
					return providerreadiness.ProbeResult{}, errors.New("unit-health unreachable")
				}
				return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
			},
			Lifecycle: noOpProviderLifecycle{},
		},
	}

	defs := []phases.Definition{
		providerDef(phases.Name("unit"), "unit-health", required),
		providerDef(phases.Name("docs"), "knowledge-observatory", bestEffort),
		staticDef(phases.Name("structure")),
	}
	got := o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()}, defs, io.Discard, nil)

	defer got.releaseProviders()
	if probes.Load() != 2 {
		t.Fatalf("probes = %d, want only provider-backed selected phases probed", probes.Load())
	}
	if len(got.Active) != 2 {
		t.Fatalf("active = %d, want docs and structure active", len(got.Active))
	}
	if _, blocked := got.Blocked["unit"]; !blocked {
		t.Fatalf("unit should be blocked: %+v", got.Blocked)
	}
	if len(got.Stages) != 3 || got.Stages[0].Name != "provider_check" || got.Stages[0].Parent != "provider_readiness" || got.Stages[0].Subject != "unit-health" {
		t.Fatalf("readiness stages = %+v", got.Stages)
	}
	if got.Stages[0].Status != string(providerreadiness.OutcomeUnreachable) || got.Stages[0].DurationMilliseconds < 0 {
		t.Fatalf("required provider stage = %+v", got.Stages[0])
	}
}

func TestRunSelectedPhasesReturnsProviderReadinessResultInOrder(t *testing.T) {
	o := &SuiteOrchestrator{projectRoot: t.TempDir(), phaseTimeout: phases.DefaultTimeout}
	runLogDir := t.TempDir()
	defs := []phases.Definition{
		staticDef(phases.Name("structure")),
		providerDef(phases.Name("unit"), "unit-health", phasepolicy.RequiredProviderPolicy()),
	}
	blocked := map[string]providerreadiness.Outcome{
		"unit": {
			Phase:            "unit",
			ProviderScenario: "unit-health",
			Status:           providerreadiness.OutcomeUnreachable,
			Message:          "connection refused",
			Err:              errors.New("connection refused"),
		},
	}

	results, anyFailure := o.runSelectedPhasesWithEvents(context.Background(), workspacepkg.Environment{}, runnability.RunContext{}, runLogDir, defs, blocked, false, nil, nil)
	if !anyFailure {
		t.Fatal("required provider readiness failure should mark the run as failed")
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	if results[0].Name != "structure" || results[0].Status != phaseStatusPassed {
		t.Fatalf("first result = %+v, want passing structure", results[0])
	}
	if results[1].Name != "unit" || results[1].Status != phaseStatusProviderUnavailable {
		t.Fatalf("second result = %+v, want provider_unavailable unit", results[1])
	}
	if results[1].Classification != phases.FailureClassMissingDependency {
		t.Fatalf("classification = %q, want missing dependency", results[1].Classification)
	}
}

func TestCheckProviderReadinessCancellationUnblocksQueuedRun(t *testing.T) {
	manager := providerreadiness.NewManager()
	release := mustAcquireProvider(t, manager, "unit-health")
	defer release()
	policy := phasepolicy.RequiredProviderPolicy()
	policy.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	o := &SuiteOrchestrator{readiness: manager}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	done := make(chan providerReadinessPlan, 1)
	go func() {
		done <- o.checkProviderReadiness(ctx, workspacepkg.Environment{ScenarioName: "demo"},
			[]phases.Definition{providerDef(phases.Name("unit"), "unit-health", policy)}, io.Discard, nil)
	}()
	select {
	case plan := <-done:
		defer plan.releaseProviders()
		if len(plan.Active) != 0 || !errors.Is(plan.Blocked["unit"].Err, context.DeadlineExceeded) {
			t.Fatalf("canceled queued plan = %+v", plan)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled suite stayed in provider readiness")
	}
}

func TestCheckProviderReadinessWaitsForProviderOwnerWithoutSpendingProbeBudget(t *testing.T) {
	manager := &providerreadiness.Manager{}
	probeEntered := make(chan struct{})
	probeHasDeadline := make(chan bool, 1)
	manager.Probe = func(ctx context.Context, _ providerreadiness.Input) (providerreadiness.ProbeResult, error) {
		_, hasDeadline := ctx.Deadline()
		probeHasDeadline <- hasDeadline
		close(probeEntered)
		probeCtx, cancelProbe := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancelProbe()
		if err := probeCtx.Err(); err != nil {
			return providerreadiness.ProbeResult{}, err
		}
		return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
	}
	release := mustAcquireProvider(t, manager, "unit-health")
	policy := phasepolicy.RequiredProviderPolicy()
	policy.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	o := &SuiteOrchestrator{readiness: manager}

	done := make(chan providerReadinessPlan, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		done <- o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo"},
			[]phases.Definition{providerDef(phases.Name("unit"), "unit-health", policy)}, io.Discard, nil)
	}()
	<-started
	// The owner holds longer than the probe's simulated 20ms budget. That budget
	// starts only after the lease is released and the probe actually begins.
	time.Sleep(75 * time.Millisecond)
	release()
	select {
	case plan := <-done:
		defer plan.releaseProviders()
		if len(plan.Active) != 1 || len(plan.Blocked) != 0 {
			t.Fatalf("queued readiness after owner release = %+v, want active provider", plan)
		}
	case <-time.After(time.Second):
		t.Fatal("readiness did not proceed after provider owner released its lease")
	}
	select {
	case <-probeEntered:
	default:
		t.Fatal("provider probe did not run after owner released its lease")
	}
	if hasDeadline := <-probeHasDeadline; hasDeadline {
		t.Fatal("provider ownership wait deadline leaked into the probe context")
	}
}

func TestProviderContentionIdentifiesRunningSuiteAndRecovers(t *testing.T) {
	probes := 0
	manager := &providerreadiness.Manager{
		OwnershipWaitTimeout: 20 * time.Millisecond,
		Probe: func(context.Context, providerreadiness.Input) (providerreadiness.ProbeResult, error) {
			probes++
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
		},
	}
	o := &SuiteOrchestrator{readiness: manager}
	policy := phasepolicy.RequiredProviderPolicy()
	policy.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	def := providerDef(phases.Name("code-facts"), "code-facts", policy)
	prepare := func(target, id string) providerReadinessPlan {
		return o.checkProviderReadiness(t.Context(), workspacepkg.Environment{ScenarioName: target, RunID: id}, []phases.Definition{def}, io.Discard, nil)
	}
	owner := prepare("go-code-graph", "owner-1")
	defer owner.releaseProviders()
	waiting := prepare("prose-studio", "waiting-2")
	defer waiting.releaseProviders()
	outcome := waiting.Blocked[def.Name.Key()]
	if !errors.Is(outcome.Err, context.DeadlineExceeded) || probes != 1 {
		t.Fatalf("expected a lease timeout before the second probe, probes=%d outcome=%+v", probes, outcome)
	}
	if got := outcome.ErrorString(); !strings.Contains(got, "owner-1") || !strings.Contains(got, "go-code-graph") || strings.Contains(got, "waiting-2") {
		t.Fatalf("missing or incorrect owner in %q", got)
	}
	if class := providerreadiness.FailureClass(outcome); class != phases.FailureClassTimeout {
		t.Fatalf("contention classification = %q", class)
	}
	if advice := providerreadiness.Remediation(outcome); !strings.Contains(advice, "retry") || strings.Contains(advice, "scenario start") {
		t.Fatalf("contention guidance = %q", advice)
	}
	owner.releaseProviders()
	retry := prepare("prose-studio", "retry-3")
	defer retry.releaseProviders()
	if len(retry.Active) != 1 || probes != 2 {
		t.Fatalf("retry did not probe and acquire the released provider: %+v", retry)
	}
}

func TestCheckProviderReadinessBoundsAStalledProviderOwner(t *testing.T) {
	manager := &providerreadiness.Manager{OwnershipWaitTimeout: 20 * time.Millisecond}
	release := mustAcquireProvider(t, manager, "unit-health")
	defer release()
	policy := phasepolicy.RequiredProviderPolicy()
	policy.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	o := &SuiteOrchestrator{readiness: manager}
	var events []ExecutionEvent
	started := time.Now()
	plan := o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo"},
		[]phases.Definition{providerDef(phases.Name("unit"), "unit-health", policy)}, io.Discard,
		func(event ExecutionEvent) { events = append(events, event) })
	defer plan.releaseProviders()
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("provider readiness stayed queued for %s", elapsed)
	}
	if len(plan.Active) != 0 || !strings.Contains(plan.Blocked["unit"].ErrorString(), "unit-health ownership wait exceeded 20ms") {
		t.Fatalf("bounded readiness plan = %+v", plan)
	}
	if len(plan.Stages) != 1 || plan.Stages[0].Name != "provider_check" || plan.Stages[0].Status != string(providerreadiness.OutcomeUnreachable) {
		t.Fatalf("provider stage = %+v; events=%+v", plan.Stages, events)
	}
	if len(events) < 2 || !strings.Contains(events[0].Message, "unit-health readiness") || !strings.Contains(events[0].Message, "bounded to 20ms") {
		t.Fatalf("progress events = %+v; want provider-specific bounded wait", events)
	}
}

func TestCheckProviderReadinessBoundsFinalExecutionLease(t *testing.T) {
	t.Setenv("TEST_GENIE_PROVIDER_READINESS_CONCURRENCY", "serial")
	manager := &providerreadiness.Manager{
		OwnershipWaitTimeout: 20 * time.Millisecond,
		Probe: func(context.Context, providerreadiness.Input) (providerreadiness.ProbeResult, error) {
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
		},
	}
	policy := phasepolicy.RequiredProviderPolicy()
	policy.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	o := &SuiteOrchestrator{readiness: manager}
	var executionLeaseRelease func()
	defer func() {
		if executionLeaseRelease != nil {
			executionLeaseRelease()
		}
	}()
	var events []ExecutionEvent
	plan := o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo"},
		[]phases.Definition{providerDef(phases.Name("unit"), "unit-health", policy)}, io.Discard,
		func(event ExecutionEvent) {
			events = append(events, event)
			if strings.HasPrefix(event.Message, "checked unit-health: ready") {
				var err error
				executionLeaseRelease, err = manager.AcquireProvider(context.Background(), "unit-health")
				if err != nil {
					t.Fatalf("hold provider before execution lease: %v", err)
				}
			}
		})
	defer plan.releaseProviders()
	if len(plan.Active) != 0 || !strings.Contains(plan.Blocked["unit"].ErrorString(), "unit-health ownership wait exceeded 20ms") {
		t.Fatalf("final execution lease plan = %+v", plan)
	}
	if len(plan.Stages) != 2 || plan.Stages[1].Name != "provider_execution_lease" || plan.Stages[1].Status != string(providerreadiness.OutcomeUnreachable) {
		t.Fatalf("execution lease stage = %+v", plan.Stages)
	}
	if !strings.Contains(events[len(events)-1].Message, "unit-health ownership wait exceeded 20ms") {
		t.Fatalf("final progress event = %+v; want bounded lease diagnostic", events)
	}
}

func TestCheckProviderReadinessCancellationReleasesPartialExecutionLeases(t *testing.T) {
	t.Setenv("TEST_GENIE_PROVIDER_READINESS_CONCURRENCY", "serial")
	manager := providerreadiness.NewManager()
	blockedProviderRelease := mustAcquireProvider(t, manager, "b-health")
	defer blockedProviderRelease()
	policy := phasepolicy.Policy{
		ProviderReadiness: phasepolicy.ProviderReadinessNone,
		ProviderLifecycle: phasepolicy.ProviderLifecycleNone,
	}
	o := &SuiteOrchestrator{readiness: manager}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan providerReadinessPlan, 1)
	go func() {
		done <- o.checkProviderReadiness(ctx, workspacepkg.Environment{ScenarioName: "demo"}, []phases.Definition{
			providerDef(phases.Name("unit"), "a-health", policy),
			providerDef(phases.Name("api"), "b-health", policy),
		}, io.Discard, nil)
	}()

	// The final acquisition is sorted, so holding b-health makes the run hold
	// a-health while it waits. Repeatedly taking and releasing a-health lets the
	// test distinguish the run's hold from the interval before its goroutine runs.
	for attempt := 0; attempt < 20; attempt++ {
		probeCtx, cancelProbe := context.WithTimeout(context.Background(), 10*time.Millisecond)
		probeRelease, err := manager.LeaseProviderContext(probeCtx, "a-health")
		cancelProbe()
		if errors.Is(err, context.DeadlineExceeded) {
			cancel()
			select {
			case plan := <-done:
				defer plan.releaseProviders()
				if len(plan.Active) != 0 || len(plan.Blocked) != 2 {
					t.Fatalf("canceled partial-lease plan = %+v", plan)
				}
			case <-time.After(time.Second):
				t.Fatal("canceled provider lease wait did not return")
			}
			reacquireCtx, cancelReacquire := context.WithTimeout(context.Background(), time.Second)
			defer cancelReacquire()
			release, err := manager.LeaseProviderContext(reacquireCtx, "a-health")
			if err != nil {
				t.Fatalf("first provider lease remained held after cancellation: %v", err)
			}
			release()
			return
		}
		if err != nil {
			t.Fatalf("checking first provider lease: %v", err)
		}
		// The check goroutine had not acquired a-health yet; release our probe
		// lease and allow it to proceed to the blocked second provider.
		probeRelease()
		time.Sleep(time.Millisecond)
	}
	cancel()
	t.Fatal("readiness did not acquire the first provider before waiting on the held second provider")
}

func TestCheckProviderReadinessConcurrentPreservesOutcomeOrderAndProviderExclusion(t *testing.T) {
	t.Setenv("TEST_GENIE_PROVIDER_READINESS_CONCURRENCY", "4")
	var mu sync.Mutex
	inFlight := map[string]int{}
	maxInFlight := map[string]int{}
	o := &SuiteOrchestrator{readiness: &providerreadiness.Manager{
		Probe: func(_ context.Context, in providerreadiness.Input) (providerreadiness.ProbeResult, error) {
			mu.Lock()
			inFlight[in.ProviderScenario]++
			if inFlight[in.ProviderScenario] > maxInFlight[in.ProviderScenario] {
				maxInFlight[in.ProviderScenario] = inFlight[in.ProviderScenario]
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			inFlight[in.ProviderScenario]--
			mu.Unlock()
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
		}, Lifecycle: noOpProviderLifecycle{},
	}}
	required := phasepolicy.RequiredProviderPolicy()
	defs := []phases.Definition{
		providerDef(phases.Name("unit"), "shared-health", required),
		providerDef(phases.Name("docs"), "docs-health", required),
		providerDef(phases.Name("security"), "shared-health", required),
	}
	got := o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()}, defs, io.Discard, nil)
	if len(got.Active) != len(defs) || len(got.Stages) != len(defs)+2 {
		t.Fatalf("readiness result = %+v, want provider checks and two execution leases staged", got)
	}
	for index, want := range []string{"shared-health", "docs-health", "shared-health"} {
		if got.Stages[index].Name != "provider_check" || got.Stages[index].Subject != want {
			t.Fatalf("provider check stages lost definition order: %+v", got.Stages[:len(defs)])
		}
	}
	if got.Stages[3].Name != "provider_execution_lease" || got.Stages[3].Subject != "docs-health" || got.Stages[4].Subject != "shared-health" {
		t.Fatalf("execution lease stages lost stable provider order: %+v", got.Stages[3:])
	}
	mu.Lock()
	defer mu.Unlock()
	if maxInFlight["shared-health"] > 1 {
		t.Fatalf("same provider was probed concurrently: %v", maxInFlight)
	}
}

func TestCheckProviderReadinessSerialAndConcurrentPreserveOutcomes(t *testing.T) {
	required := phasepolicy.RequiredProviderPolicy()
	required.ProviderLifecycle = phasepolicy.ProviderLifecycleCheckOnly
	defs := []phases.Definition{
		providerDef(phases.Name("unit"), "ready-health", required),
		providerDef(phases.Name("docs"), "contract-health", required),
		providerDef(phases.Name("security"), "ready-health", required),
		providerDef(phases.Name("quality"), "identity-health", required),
	}
	probe := func(_ context.Context, in providerreadiness.Input) (providerreadiness.ProbeResult, error) {
		switch in.ProviderScenario {
		case "contract-health":
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: false, IdentityMatch: true, Message: "contract mismatch"}, nil
		case "identity-health":
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: false, Message: "identity mismatch"}, nil
		default:
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
		}
	}
	check := func(t *testing.T, concurrency string) []providerreadiness.Outcome {
		t.Helper()
		t.Setenv("TEST_GENIE_PROVIDER_READINESS_CONCURRENCY", concurrency)
		o := &SuiteOrchestrator{readiness: &providerreadiness.Manager{Probe: probe, Lifecycle: noOpProviderLifecycle{}}}
		return o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()}, defs, io.Discard, nil).Outcomes
	}

	serial := check(t, "serial")
	concurrent := check(t, "4")
	if len(serial) != len(concurrent) {
		t.Fatalf("serial outcomes = %d, concurrent outcomes = %d", len(serial), len(concurrent))
	}
	for i := range serial {
		got := []providerreadiness.Outcome{serial[i], concurrent[i]}
		for j := range got {
			got[j].Err = nil
		}
		if !reflect.DeepEqual(got[0], got[1]) {
			t.Fatalf("outcome %d changed between serial and concurrent readiness: serial=%+v concurrent=%+v", i, got[0], got[1])
		}
	}
}

func TestCheckProviderReadinessSerialLever(t *testing.T) {
	t.Setenv("TEST_GENIE_PROVIDER_READINESS_CONCURRENCY", "serial")
	var mu sync.Mutex
	inFlight := 0
	maxInFlight := 0
	o := &SuiteOrchestrator{readiness: &providerreadiness.Manager{
		Probe: func(context.Context, providerreadiness.Input) (providerreadiness.ProbeResult, error) {
			mu.Lock()
			inFlight++
			if inFlight > maxInFlight {
				maxInFlight = inFlight
			}
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			inFlight--
			mu.Unlock()
			return providerreadiness.ProbeResult{Reachable: true, ContractValid: true, IdentityMatch: true}, nil
		}, Lifecycle: noOpProviderLifecycle{},
	}}
	defs := []phases.Definition{providerDef(phases.Name("unit"), "one", phasepolicy.RequiredProviderPolicy()), providerDef(phases.Name("docs"), "two", phasepolicy.RequiredProviderPolicy())}
	o.checkProviderReadiness(context.Background(), workspacepkg.Environment{ScenarioName: "demo", ScenarioDir: t.TempDir()}, defs, io.Discard, nil)
	if maxInFlight != 1 {
		t.Fatalf("serial readiness max in-flight = %d, want 1", maxInFlight)
	}
}

func TestSynchronizedWriterAcceptsAbsentRunLog(t *testing.T) {
	w := &synchronizedWriter{}
	payload := []byte("readiness output")
	if n, err := w.Write(payload); err != nil || n != len(payload) {
		t.Fatalf("nil writer write = (%d, %v), want discarded successful write", n, err)
	}
}

type noOpProviderLifecycle struct{}

func (noOpProviderLifecycle) Start(context.Context, string, io.Writer) error {
	return nil
}

func (noOpProviderLifecycle) Restart(context.Context, string, io.Writer) error {
	return nil
}

// TestSlowProviderCheckThresholdIsGenerousButBounded pins the alarm's calibration.
//
// The alarm exists because a 41-minute template-manager start passed unnoticed:
// a slow readiness check is indistinguishable from a fast one in a duration
// column nobody reads. It must be generous enough that ordinary variance never
// fires it — an alarm that cries wolf is an alarm that gets ignored — and tight
// enough that a cold start cannot hide behind it.
func TestSlowProviderCheckThresholdIsGenerousButBounded(t *testing.T) {
	if slowProviderCheckThreshold < 30*time.Second {
		t.Fatalf("threshold %s is tight enough to fire on ordinary variance", slowProviderCheckThreshold)
	}
	if slowProviderCheckThreshold > 5*time.Minute {
		t.Fatalf("threshold %s would let a multi-minute cold start pass unnoticed", slowProviderCheckThreshold)
	}
	// The case that motivated the alarm must trip it by a wide margin.
	const observedPathologicalStart = 41 * time.Minute
	if observedPathologicalStart < slowProviderCheckThreshold {
		t.Fatal("the 41-minute start that motivated this alarm would not fire it")
	}
}
