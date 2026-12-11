package companion_test

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// Scenario: the broker's upshift callback is accepted by every adopter.
//
// The actuator appends --upshift to the declared verb. Rejecting the flag made
// every declared upshift:true profile fail at the adopter boundary.
func TestCapacityCommandsAcceptTheActuatorUpshiftDirective(t *testing.T) {
	var calls []string
	commands := companion.CapacityCommands("demo", []string{"gpu", "cpu"}, func(_ context.Context, label string) error {
		calls = append(calls, "upshift:"+label)
		return nil
	}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err := commands.Subcommands[1].Run([]string{"--to", "gpu", "--upshift", "--json"}); err != nil {
		t.Fatalf("shared upshift command rejected the actuator directive: %v", err)
	}
	if len(calls) != 1 || calls[0] != "upshift:gpu" {
		t.Fatalf("calls = %v, want one validated upshift", calls)
	}
}

func TestCapacityCommandsAcceptBrokerJSONFlagAndDeclaredLabels(t *testing.T) {
	var calls []string
	commands := companion.CapacityCommands("demo", []string{"large", "small"}, func(_ context.Context, label string) error {
		calls = append(calls, "degrade:"+label)
		return nil
	}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err := commands.Subcommands[0].Run([]string{"--to", "small", "--json"}); err != nil {
		t.Fatalf("shared degrade command rejected broker JSON contract: %v", err)
	}
	if len(calls) != 1 || calls[0] != "degrade:small" {
		t.Fatalf("calls = %v, want one validated application", calls)
	}
	if err := commands.Subcommands[0].Run([]string{"--to", "unknown"}); err == nil {
		t.Fatal("unknown label unexpectedly accepted")
	}
}

func TestRunnerStopsAfterParentDeath(t *testing.T) {
	var log bytes.Buffer
	runner, err := companion.New(companion.Config{
		Resource: "demo",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			t.Fatal("observer ran after parent death")
			return companion.Footprint{}, nil
		}),
		Ledger:      newHost(t).Ledger,
		ParentPID:   4242,
		ParentAlive: func(pid int) bool { return pid != 4242 },
		Interval:    time.Millisecond,
		Log:         &log,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(log.String(), "parent_gone") {
		t.Fatalf("log = %q, want one typed parent_gone state", log.String())
	}
}

func TestRunnerUsesLiveParentPIDWithoutInjectedSeam(t *testing.T) {
	var log bytes.Buffer
	observed := 0
	parent := exec.Command("sleep", "1")
	if err := parent.Start(); err != nil {
		t.Fatalf("start live parent fixture: %v", err)
	}
	defer func() { _ = parent.Process.Kill(); _ = parent.Wait() }()
	runner, err := companion.New(companion.Config{
		Resource: "demo",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			observed++
			return companion.Footprint{}, nil
		}),
		Ledger:    newHost(t).Ledger,
		ParentPID: parent.Process.Pid,
		Interval:  time.Millisecond,
		Log:       &log,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if err := runner.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if observed == 0 {
		t.Fatal("runner with a live production parent PID did not observe once")
	}
	if strings.Contains(log.String(), "parent_gone") {
		t.Fatalf("live parent was incorrectly reported gone: %q", log.String())
	}
}

func TestRunnerDetectsDeadParentPIDWithoutInjectedSeam(t *testing.T) {
	parent := exec.Command("sleep", "60")
	if err := parent.Start(); err != nil {
		t.Fatalf("start parent fixture: %v", err)
	}
	pid := parent.Process.Pid
	if err := parent.Process.Kill(); err != nil {
		t.Fatalf("kill parent fixture: %v", err)
	}
	_ = parent.Wait()

	var log bytes.Buffer
	runner, err := companion.New(companion.Config{
		Resource: "demo",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			t.Fatal("observer ran after production parent check reported death")
			return companion.Footprint{}, nil
		}),
		Ledger:    newHost(t).Ledger,
		ParentPID: pid,
		Interval:  time.Millisecond,
		Log:       &log,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(log.String(), "parent_gone") {
		t.Fatalf("log = %q, want parent_gone from nil ParentAlive branch", log.String())
	}
}

func TestCommandRequiresExplicitParentPID(t *testing.T) {
	err := companion.Run(companion.CommandOptions{
		Config: companion.Config{
			Resource: "demo",
			Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) { return companion.Footprint{}, nil }),
			Ledger:   newHost(t).Ledger,
		},
		Stderr: &bytes.Buffer{},
	}, []string{"--once"})
	if err == nil || !strings.Contains(err.Error(), "--parent-pid is required") {
		t.Fatalf("Run without parent PID = %v, want explicit-parent error", err)
	}
}

// Feature: one reporting loop, three observations
//
//	As the resource CLIs that run the companion
//	I want the claim, release and heartbeat logic in one place
//	So that a fix lands once instead of per resource, and a ledger outage never
//	stops inference.
//
// Every scenario below runs against a real ledger in a temporary directory.

// Scenario: one claim id survives a load, a growing footprint and an unload.
func TestOneClaimIDSurvivesTheWholeCycle(t *testing.T) {
	h := newHost(t)
	footprint := gib(4)
	runner := h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{Bytes: footprint}, nil
	}), func(c *companion.Config) { c.PreferredBytes, c.FloorBytes, c.Priority = gib(11), gib(3), "service" })

	// Given nothing claimed and a model loaded, a claim is created
	runner.SyncOnce(context.Background())
	first := h.Only("ollama")
	if first.AmountBytes != gib(11) || first.Status != "granted" {
		t.Fatalf("claim = %+v, want the declared 11 GiB granted", first)
	}
	row := h.Stored(first.ClaimID)
	if row.OwnerKind != "resource" || row.Priority != engine.PriorityService || row.GPUIndex == nil || *row.GPUIndex != 0 {
		t.Fatalf("stored claim = %+v, want a resource-owned service claim on GPU0", row)
	}

	// And a much larger footprint keeps it: same id, same amount, renewed
	footprint = gib(12)
	h.Advance(time.Minute)
	runner.SyncOnce(context.Background())
	second := h.Only("ollama")
	if second.ClaimID != first.ClaimID || second.AmountBytes != first.AmountBytes {
		t.Fatalf("after growth claim = %+v, want the same claim as %+v", second, first)
	}
	if beat := h.Stored(first.ClaimID).LastHeartbeatAt; beat == nil || !beat.Equal(h.Now()) {
		t.Fatalf("last heartbeat = %v, want the growth sync's heartbeat at %v", beat, h.Now())
	}

	// And everything unloaded releases it, leaving no live claim
	footprint = 0
	runner.SyncOnce(context.Background())
	if live := h.Live("ollama"); len(live) != 0 {
		t.Fatalf("live claims after unload = %+v, want none", live)
	}
	if got := h.Stored(first.ClaimID).Status; got != engine.StatusReleased {
		t.Fatalf("status after unload = %s, want released", got)
	}

	// And the next load is admitted afresh
	footprint = gib(4)
	runner.SyncOnce(context.Background())
	if again := h.Only("ollama"); again.ClaimID == first.ClaimID {
		t.Fatalf("re-load reused released claim %s", again.ClaimID)
	}
}

// Scenario: each heartbeat moves the claim's deadline forward.
func TestHeartbeatsAdvanceTheClaimDeadline(t *testing.T) {
	h := newHost(t)
	runner := h.runner("reranker", observed(gib(2)))
	runner.SyncOnce(context.Background())
	id := h.Only("reranker").ClaimID
	before := h.Stored(id)
	if before.HeartbeatDeadlineAt == nil {
		t.Fatalf("new claim has no heartbeat deadline: %+v", before)
	}

	h.Advance(5 * time.Minute)
	runner.SyncOnce(context.Background())

	after := h.Stored(id)
	if after.HeartbeatDeadlineAt == nil || !after.HeartbeatDeadlineAt.After(*before.HeartbeatDeadlineAt) {
		t.Fatalf("deadline %v did not advance past %v", after.HeartbeatDeadlineAt, before.HeartbeatDeadlineAt)
	}
	if after.LastHeartbeatAt == nil || !after.LastHeartbeatAt.Equal(h.Now()) {
		t.Fatalf("last heartbeat = %v, want %v", after.LastHeartbeatAt, h.Now())
	}
	if after.AmountBytes != before.AmountBytes {
		t.Fatalf("a heartbeat changed the amount from %d to %d", before.AmountBytes, after.AmountBytes)
	}
}

// Scenario: a claim the ledger lost is admitted again.
func TestALostClaimIsReadmitted(t *testing.T) {
	h := newHost(t)
	runner := h.runner("reranker", observed(gib(2)))
	runner.SyncOnce(context.Background())
	lost := h.Only("reranker")

	// Given an operator releases the claim while the resource keeps running
	if _, err := h.Writer().Release(context.Background(), capacityapp.Ref{ClaimID: lost.ClaimID}); err != nil {
		t.Fatal(err)
	}
	if live := h.Live("reranker"); len(live) != 0 {
		t.Fatalf("fixture left live claims: %+v", live)
	}

	// When the companion next syncs
	runner.SyncOnce(context.Background())

	// Then exactly one live claim exists again, and it is a new one
	again := h.Only("reranker")
	if again.ClaimID == lost.ClaimID {
		t.Fatalf("released claim %s was reused", lost.ClaimID)
	}
}

// Scenario: a resource parked at a zero-memory rung keeps its claim.
//
// A device-mode resource degraded to CPU holds no VRAM but is still alive. Its
// claim is the record of that mode; releasing it would erase the degraded state
// and the broker could never upshift it back.
func TestDegradedZeroByteClaimHeartbeatsInsteadOfReleasing(t *testing.T) {
	h := newHost(t)
	profile := `{"steps":[{"label":"gpu","amount_bytes":4294967296},{"label":"cpu","amount_bytes":0}],"upshift":true}`
	request := companiontest.VRAM("ollama", "resource", 0, gib(4), 0)
	request.ProfileJSON = profile
	created := h.Seed(request)
	if _, err := h.Writer().Degrade(context.Background(), capacityapp.Ref{ClaimID: created.ClaimID, ToStep: "cpu"}); err != nil {
		t.Fatal(err)
	}
	parked := h.Only("ollama")
	if parked.Status != "degraded" || parked.AmountBytes != 0 {
		t.Fatalf("fixture claim = %+v, want a degraded zero-byte claim", parked)
	}
	spy := h.spy()
	runner := h.runner("ollama", observed(0), func(c *companion.Config) { c.Ledger = spy })

	runner.SyncOnce(context.Background())

	if spy.heartbeats != 1 || spy.releases != 0 {
		t.Fatalf("heartbeats=%d releases=%d, want a heartbeat for the parked claim and no release", spy.heartbeats, spy.releases)
	}
	if got := h.Only("ollama"); got.ClaimID != parked.ClaimID || got.Status != "degraded" {
		t.Fatalf("claim = %+v, want the parked claim still degraded", got)
	}
}

func TestGrantedZeroFootprintStillReleases(t *testing.T) {
	h := newHost(t)
	h.runner("ollama", observed(gib(4))).SyncOnce(context.Background())
	id := h.Only("ollama").ClaimID

	h.runner("ollama", observed(0)).SyncOnce(context.Background())

	if got := h.Stored(id).Status; got != engine.StatusReleased {
		t.Fatalf("status = %s, a zero footprint on a granted claim is an unload", got)
	}
}

func TestActiveClaimListIsCachedDuringNoopBurst(t *testing.T) {
	h := newHost(t)
	spy := h.spy()
	runner := h.runner("ollama", observed(0), func(c *companion.Config) { c.Ledger = spy })
	runner.SyncOnce(context.Background())
	runner.SyncOnce(context.Background())
	if spy.lists != 1 {
		t.Fatalf("ledger reads = %d, want one during a cached noop burst", spy.lists)
	}
}

// Scenario: an observed size never sets the claim's amount.
//
// The ledger sizes each rung from the measured footprint; the companion only
// reports presence. Whatever the observed size, an existing claim is
// heartbeated and keeps its amount.
func TestObservedFootprintNeverResizesTheClaim(t *testing.T) {
	for _, footprint := range []int64{gib(4) + 1<<20, gib(12), gib(1)} {
		h := newHost(t)
		h.runner("ollama", observed(gib(4))).SyncOnce(context.Background())
		before := h.Only("ollama")
		spy := h.spy()

		h.runner("ollama", observed(footprint), func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())

		after := h.Only("ollama")
		if spy.heartbeats != 1 || spy.releases != 0 || spy.claims != 0 {
			t.Fatalf("footprint %d: heartbeats=%d releases=%d claims=%d, want one heartbeat only", footprint, spy.heartbeats, spy.releases, spy.claims)
		}
		if after.ClaimID != before.ClaimID || after.AmountBytes != before.AmountBytes {
			t.Fatalf("footprint %d changed the claim from %+v to %+v", footprint, before, after)
		}
	}
}

// Scenario: an observation that fails leaves the ledger alone.
//
// Treating "could not tell" as "holds nothing" would release a live
// reservation every time a poll timed out.
func TestFailedObservationLeavesTheLedgerUntouched(t *testing.T) {
	h := newHost(t)
	h.runner("ollama", observed(gib(4))).SyncOnce(context.Background())
	before := h.Only("ollama")
	spy := h.spy()

	h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{}, errors.New("api unavailable")
	}), func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())

	if spy.heartbeats+spy.releases+spy.claims+spy.activities != 0 {
		t.Fatalf("an unavailable observation mutated the ledger: %+v; unknown is not zero", spy)
	}
	if after := h.Only("ollama"); after.Generation != before.Generation {
		t.Fatalf("claim moved from %+v to %+v", before, after)
	}
}

// Scenario: a ledger error never stops the loop, and is reported.
func TestLedgerErrorsFailOpen(t *testing.T) {
	cases := []struct {
		scenario string
		seed     bool
		shape    func(*spy)
		wantLog  string
	}{
		{scenario: "Given the ledger read fails, Then the loop skips mutations and continues", shape: func(s *spy) { s.listErr = errors.New("ledger down") }, wantLog: "ledger unavailable"},
		{scenario: "Given the claim call fails, Then the loop continues", shape: func(s *spy) { s.claimErr = errors.New("ledger down") }, wantLog: "claim failed"},
		{scenario: "Given the heartbeat call fails, Then the loop continues", seed: true, shape: func(s *spy) { s.heartbeatErr = errors.New("ledger down") }, wantLog: "heartbeat failed"},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			h := newHost(t)
			if tc.seed {
				h.runner("ollama", observed(gib(4))).SyncOnce(context.Background())
			}
			spy := h.spy(tc.shape)
			var log strings.Builder
			runner := h.runner("ollama", observed(gib(12)), func(c *companion.Config) { c.Ledger, c.Log = spy, &log })

			runner.SyncOnce(context.Background())

			if !strings.Contains(log.String(), tc.wantLog) {
				t.Fatalf("log = %q, want a visible %q", log.String(), tc.wantLog)
			}
		})
	}
}

// Scenario: an observer that reports activity has it forwarded.
func TestActivityIsForwardedWhenTheObserverReportsIt(t *testing.T) {
	h := newHost(t)
	h.runner("whisper", observed(gib(4))).SyncOnce(context.Background())
	if state := h.Only("whisper").ActivityState; state == "active" {
		t.Fatalf("fixture claim already %s", state)
	}

	h.runner("whisper", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{Bytes: gib(4), Activity: companion.ActivityActive}, nil
	})).SyncOnce(context.Background())

	// The broker is the idleness truth source; it must hold what the work owner said.
	if state := h.Only("whisper").ActivityState; state != "active" {
		t.Fatalf("activity state = %q, want the reported active", state)
	}
}

// Scenario: a misconfigured companion is refused at construction.
func TestNewRefusesAnIncompleteConfig(t *testing.T) {
	ledger := newHost(t).Ledger
	cases := []struct {
		scenario string
		cfg      companion.Config
		wantErr  string
	}{
		{scenario: "Given no resource name, Then it is refused", cfg: companion.Config{Observer: companion.ObserverFunc(nil), Ledger: ledger}, wantErr: "resource name is required"},
		{scenario: "Given no observer, Then it is refused", cfg: companion.Config{Resource: "ollama", Ledger: ledger}, wantErr: "observer is required"},
		{scenario: "Given no ledger, Then it is refused", cfg: companion.Config{Resource: "ollama", Observer: companion.ObserverFunc(nil)}, wantErr: "ledger is required"},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			_, err := companion.New(tc.cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("New() = %v, want an error containing %q", err, tc.wantErr)
			}
		})
	}
}

// Scenario: cancelling the context stops the loop cleanly.
func TestRunReturnsCleanlyOnCancellation(t *testing.T) {
	runner := newHost(t).runner("ollama", observed(0))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Run returns nil: being asked to stop is not a failure
	if err := runner.Run(ctx); err != nil {
		t.Fatalf("Run() = %v, want nil on cancellation", err)
	}
}

// Scenario: a pending model reservation never resizes an existing claim up.
func TestAdmissionRequiredReservationNeverResizesAnExistingClaimUpward(t *testing.T) {
	h := newHost(t)
	h.runner("ollama", observed(gib(4))).SyncOnce(context.Background())
	before := h.Only("ollama")
	var log strings.Builder
	spy := h.spy()
	runner := h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{Bytes: gib(8), AdmissionRequired: true, ObservedBytes: gib(2)}, nil
	}), func(c *companion.Config) { c.Ledger, c.Log, c.PreferredBytes, c.FloorBytes = spy, &log, gib(8), gib(8) })

	runner.SyncOnce(context.Background())

	if after := h.Only("ollama"); after.ClaimID != before.ClaimID || after.AmountBytes != before.AmountBytes {
		t.Fatalf("claim changed from %+v to %+v; a pending reservation cannot bypass admission", before, after)
	}
	if spy.releases+spy.claims != 0 || !strings.Contains(log.String(), "refusing an unadmitted resize") {
		t.Fatalf("releases=%d claims=%d log=%q, want an actionable admission refusal", spy.releases, spy.claims, log.String())
	}
}

func TestEmptyOllamaReleasesAnUndersizedClaimBeforeStrictReadmission(t *testing.T) {
	h := newHost(t)
	h.runner("ollama", observed(gib(4))).SyncOnce(context.Background())
	old := h.Only("ollama")
	runner := h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{Bytes: gib(8), AdmissionRequired: true, ClaimPreferredBytes: gib(8), ClaimFloorBytes: gib(8)}, nil
	}), func(c *companion.Config) { c.PreferredBytes, c.FloorBytes = gib(12), gib(3) })

	runner.SyncOnce(context.Background())

	fresh := h.Only("ollama")
	if fresh.ClaimID == old.ClaimID || fresh.AmountBytes != gib(8) {
		t.Fatalf("claim = %+v, want a fresh exact 8 GiB claim replacing %s", fresh, old.ClaimID)
	}
	if got := h.Stored(old.ClaimID).Status; got != engine.StatusReleased {
		t.Fatalf("undersized claim status = %s, want released", got)
	}
}

func TestModelReservationCreatesAnExactNoReclaimClaim(t *testing.T) {
	h := newHost(t)
	runner := h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{Bytes: gib(8), AdmissionRequired: true, ClaimPreferredBytes: gib(8), ClaimFloorBytes: gib(8)}, nil
	}), func(c *companion.Config) {
		c.PreferredBytes, c.FloorBytes, c.Profile = gib(12), gib(3), `{"steps":[{"label":"small","amount_bytes":3221225472}]}`
	})

	runner.SyncOnce(context.Background())

	claim := h.Only("ollama")
	row := h.Stored(claim.ClaimID)
	if row.AmountBytes != gib(8) || row.PreferredBytes != gib(8) || row.FloorBytes != gib(8) || row.DegradeProfile != nil {
		t.Fatalf("claim = %+v, want the exact model-sized rung without the manifest profile", row)
	}
}

// Scenario: the claim stays untouched unless the whole observe-and-mutate runs
// under the reservation handoff lock.
type observerWithSyncLock struct {
	companion.SyncLocker
	observe func() (companion.Footprint, error)
}

func (o observerWithSyncLock) Observe(context.Context) (companion.Footprint, error) {
	return o.observe()
}

type syncLockFixture struct{ held bool }

func (f *syncLockFixture) LockSync(context.Context) (func(), error) {
	f.held = true
	return func() { f.held = false }, nil
}

func TestSyncOnceHoldsReservationLockAcrossObserveAndLedgerMutation(t *testing.T) {
	h := newHost(t)
	lock := &syncLockFixture{}
	spy := h.spy(func(s *spy) { s.lockHeld = func() bool { return lock.held } })
	runner := h.runner("ollama", observerWithSyncLock{SyncLocker: lock, observe: func() (companion.Footprint, error) {
		if !lock.held {
			t.Fatal("observation ran outside the reservation handoff lock")
		}
		return companion.Footprint{Bytes: gib(8), AdmissionRequired: true, ClaimPreferredBytes: gib(8), ClaimFloorBytes: gib(8)}, nil
	}}, func(c *companion.Config) { c.Ledger = spy })

	runner.SyncOnce(context.Background())

	if lock.held {
		t.Fatal("sync lock remained held after reconciliation")
	}
	if spy.lists == 0 || spy.claims != 1 {
		t.Fatalf("lists=%d claims=%d, want the reconciliation to have read and claimed under the lock", spy.lists, spy.claims)
	}
}

// Scenario: a ledger that cannot be trusted causes no mutation and no cached absence.
func TestUntrustedLedgerCannotCauseMutation(t *testing.T) {
	for _, mode := range []string{"error", "duplicate", "missing-generation"} {
		t.Run(mode, func(t *testing.T) {
			h := newHost(t)
			h.Seed(companiontest.VRAM("ollama", "resource", 0, gib(4), gib(4)))
			spy := h.spy(func(s *spy) {
				s.Ledger = &listShaper{Ledger: h.Ledger, mode: mode}
			})
			runner := h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
				return companion.Footprint{Bytes: gib(4), Activity: "active"}, nil
			}), func(c *companion.Config) { c.Ledger = spy })

			runner.SyncOnce(context.Background())
			runner.SyncOnce(context.Background())

			if spy.heartbeats+spy.releases+spy.claims+spy.activities != 0 || spy.lists != 2 {
				t.Fatalf("untrusted list mutated or cached absence: %+v", spy)
			}
			reporter := companion.Reporter{Resource: "ollama", Ledger: spy.Ledger}
			if claim, ok := reporter.ActiveClaim(context.Background()); ok {
				t.Fatalf("Reporter accepted an untrusted list: %+v", claim)
			}
			reporter.ReportActivity(context.Background(), "active")
			if got := h.Stored(h.Live("ollama")[0].ClaimID).ActivityState; got == "active" {
				t.Fatalf("Reporter wrote activity from an untrusted list")
			}
		})
	}
}

// listShaper answers the claim list the way a damaged ledger would.
type listShaper struct {
	companion.Ledger
	mode string
}

func (l *listShaper) ActiveClaims(ctx context.Context, owner string) ([]companion.LedgerClaim, error) {
	claims, err := l.Ledger.ActiveClaims(ctx, owner)
	switch l.mode {
	case "error":
		return nil, errors.New("list down")
	case "duplicate":
		return append(claims, claims...), err
	case "missing-generation":
		for i := range claims {
			claims[i].Generation = 0
		}
	}
	return claims, err
}

// Scenario: the runner and the reporter pick the same exact claim.
func TestRunnerAndReporterShareExactResourceVRAMGPUSelection(t *testing.T) {
	h := newHost(t)
	decoys := []capacityapp.ClaimView{
		h.Seed(companiontest.VRAM("ollama", "scenario", 0, gib(1), gib(1))),
		h.Seed(companiontest.VRAM("ollama", "op", 0, gib(1), gib(1))),
		h.Seed(companiontest.VRAM("ollama", "resource", 1, gib(1), gib(1))),
		h.Seed(capacityapp.ClaimRequest{OwnerKind: "resource", OwnerID: "ollama", ResourceKind: engine.ResourceKindRAM, PreferredBytes: gib(1), FloorBytes: gib(1), NoReclaim: true}),
	}
	right := h.Seed(companiontest.VRAM("ollama", "resource", 0, gib(2), gib(2)))
	spy := h.spy()

	h.runner("ollama", observed(gib(2)), func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())

	if spy.heartbeats != 1 || spy.heartbeatGenerations[0] != right.Generation {
		t.Fatalf("heartbeats=%d generations=%v, want exactly the right claim at generation %d", spy.heartbeats, spy.heartbeatGenerations, right.Generation)
	}
	for _, decoy := range decoys {
		if got := h.Stored(decoy.ClaimID); got.Generation != decoy.Generation {
			t.Fatalf("decoy %s (%s %s) was touched: %+v", decoy.ClaimID, decoy.OwnerKind, decoy.ResourceKind, got)
		}
	}
	got, ok := (companion.Reporter{Resource: "ollama", Ledger: h.Ledger}).ActiveClaim(context.Background())
	if !ok || got.ClaimID != right.ClaimID {
		t.Fatalf("reporter selected %+v ok=%v, want %s", got, ok, right.ClaimID)
	}
}

// Scenario: a lifecycle-admitted VRAM row without a device is GPU0.
func TestDefaultDeviceVRAMRowIsSelectableAsGPU0(t *testing.T) {
	h := newHost(t)
	lifecycle := h.Seed(capacityapp.ClaimRequest{OwnerKind: "resource", OwnerID: "model", ResourceKind: engine.ResourceKindVRAM, PreferredBytes: gib(4), FloorBytes: gib(4)})
	if row := h.Stored(lifecycle.ClaimID); row.GPUIndex != nil {
		t.Fatal("fixture must exercise the lifecycle-compatible nil device row")
	}

	got, ok := (companion.Reporter{Resource: "model", Ledger: h.Ledger}).ActiveClaim(context.Background())

	if !ok || got.ClaimID != lifecycle.ClaimID || got.GPUIndex == nil || *got.GPUIndex != 0 {
		t.Fatalf("selected=%+v ok=%v, want the lifecycle row as GPU0", got, ok)
	}
}

func TestRAMCompanionUsesRAMClaimWithoutGPUIdentity(t *testing.T) {
	h := newHost(t)
	ram := func(c *companion.Config) { c.ResourceKind, c.PreferredBytes, c.FloorBytes = "ram", gib(2), gib(2) }

	// Given nothing claimed, a RAM claim is created with no device
	h.runner("unstructured-io", observed(1536<<20), ram).SyncOnce(context.Background())
	created := h.Only("unstructured-io")
	if created.ResourceKind != "ram" || h.Stored(created.ClaimID).GPUIndex != nil {
		t.Fatalf("claim = %+v, want a RAM claim without a GPU identity", created)
	}

	// And with a VRAM claim also present, only the RAM claim is renewed
	gpu := h.Seed(companiontest.VRAM("unstructured-io", "resource", 0, gib(4), gib(4)))
	spy := h.spy()
	h.runner("unstructured-io", observed(1536<<20), ram, func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())
	if spy.heartbeats != 1 || spy.heartbeatGenerations[0] != created.Generation {
		t.Fatalf("heartbeats=%v, want one for the RAM claim at generation %d", spy.heartbeatGenerations, created.Generation)
	}
	if h.Stored(gpu.ClaimID).Generation != gpu.Generation {
		t.Fatal("the VRAM claim was touched by a RAM companion")
	}
	got, ok := (companion.Reporter{Resource: "unstructured-io", ResourceKind: "ram", Ledger: h.Ledger}).ActiveClaim(context.Background())
	if !ok || got.ClaimID != created.ClaimID {
		t.Fatalf("Reporter selected %+v ok=%v; want the RAM claim", got, ok)
	}
}

// Scenario: activity is reported only against a claim the mutation proved current.
func TestRunnerUsesCurrentMutationResponseForImmediateActivity(t *testing.T) {
	for _, mode := range []string{"claim", "heartbeat", "heartbeat-error", "unreadable-response", "release"} {
		t.Run(mode, func(t *testing.T) {
			h := newHost(t)
			footprint := gib(8)
			if mode != "claim" {
				h.Seed(companiontest.VRAM("ollama", "resource", 0, gib(4), gib(4)))
			}
			if mode == "release" {
				footprint = 0
			}
			spy := h.spy(func(s *spy) {
				s.blank = mode == "unreadable-response"
				if mode == "heartbeat-error" {
					s.heartbeatErr = errors.New("heartbeat refused")
				}
			})
			runner := h.runner("ollama", companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
				return companion.Footprint{Bytes: footprint, Activity: "active"}, nil
			}), func(c *companion.Config) { c.Ledger = spy })

			runner.SyncOnce(context.Background())

			want := 1
			if mode == "heartbeat-error" || mode == "unreadable-response" || mode == "release" {
				want = 0
			}
			if spy.activities != want {
				t.Fatalf("activities = %d, want %d", spy.activities, want)
			}
			if want == 1 {
				// The ledger took the report at the current generation: it would
				// have refused a stale one.
				if state := h.Only("ollama").ActivityState; state != "active" {
					t.Fatalf("activity state = %q, want active", state)
				}
			}
		})
	}
}

// Feature: a Reporter heartbeat keeps the claim's exact identity and generation.
func TestReporterHeartbeatRejectsForeignIdentityAndPreservesCAS(t *testing.T) {
	for _, mode := range []string{"foreign-owner", "foreign-kind", "missing-generation", "current"} {
		t.Run(mode, func(t *testing.T) {
			h := newHost(t)
			var mine capacityapp.ClaimView
			switch mode {
			case "foreign-owner":
				h.Seed(companiontest.VRAM("ollama", "resource", 0, gib(1), gib(1)))
			case "foreign-kind":
				h.Seed(companiontest.VRAM("model", "op", 0, gib(1), gib(1)))
			default:
				mine = h.Seed(companiontest.VRAM("model", "resource", 0, gib(1), gib(1)))
			}
			spy := h.spy(func(s *spy) {
				if mode == "missing-generation" {
					s.Ledger = &listShaper{Ledger: h.Ledger, mode: mode}
				}
			})
			err := companion.Reporter{Resource: "model", Ledger: spy}.Heartbeat(context.Background())

			if mode == "current" {
				if err != nil || spy.heartbeats != 1 || spy.heartbeatGenerations[0] != mine.Generation {
					t.Fatalf("err=%v heartbeats=%d generations=%v, want one heartbeat at generation %d", err, spy.heartbeats, spy.heartbeatGenerations, mine.Generation)
				}
				return
			}
			if err == nil || spy.heartbeats != 0 {
				t.Fatalf("err=%v heartbeats=%d, want a refusal with no mutation", err, spy.heartbeats)
			}
		})
	}
}
