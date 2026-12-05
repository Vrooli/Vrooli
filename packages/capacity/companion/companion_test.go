package companion_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/companion"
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
		Exec:        func(context.Context, string, ...string) ([]byte, error) { return []byte(`{"claims":[]}`), nil },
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
		Exec:      func(context.Context, string, ...string) ([]byte, error) { return []byte(`{"claims":[]}`), nil },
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
		Exec:      func(context.Context, string, ...string) ([]byte, error) { return []byte(`{"claims":[]}`), nil },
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
			Exec:     func(context.Context, string, ...string) ([]byte, error) { return []byte(`{"claims":[]}`), nil },
		},
		Stderr: &bytes.Buffer{},
	}, []string{"--once"})
	if err == nil || !strings.Contains(err.Error(), "--parent-pid is required") {
		t.Fatalf("Run without parent PID = %v, want explicit-parent error", err)
	}
}

// Feature: one reporting loop, three observations
//
//	As three resource CLIs
//	I want the claim, resize, release and heartbeat logic in one place
//	So that a fix lands once instead of three times, and a broker outage never
//	stops inference.

// recorder captures the CLI calls the loop makes.
type recorder struct {
	calls   []string
	list    string
	listErr error
	failOn  string
	// claimResp is the JSON a successful `capacity claim` returns.
	claimResp   string
	releaseResp string
}

func (r *recorder) exec(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, call)
	if len(args) >= 2 && args[1] == "list" {
		if r.listErr != nil {
			return nil, r.listErr
		}
		return []byte(r.list), nil
	}
	if r.failOn != "" && strings.Contains(call, r.failOn) {
		return nil, errors.New("broker unavailable")
	}
	if len(args) >= 2 && args[1] == "release" && r.releaseResp != "" {
		return []byte(r.releaseResp), nil
	}
	if len(args) >= 2 && args[1] == "claim" && r.claimResp != "" {
		return []byte(r.claimResp), nil
	}
	if len(args) >= 2 && (args[1] == "heartbeat" || args[1] == "resize") {
		var payload struct {
			Claims []map[string]any `json:"claims"`
		}
		if json.Unmarshal([]byte(r.list), &payload) == nil && len(payload.Claims) == 1 {
			c := payload.Claims[0]
			if args[1] == "resize" {
				c["generation"] = c["generation"].(float64) + 1
			}
			return json.Marshal(c)
		}
	}
	return []byte(`{}`), nil
}

func (r *recorder) sawCall(fragment string) bool {
	return slices.ContainsFunc(r.calls, func(call string) bool { return strings.Contains(call, fragment) })
}

func runnerFor(t *testing.T, rec *recorder, footprint companion.Footprint, observeErr error) *companion.Runner {
	t.Helper()
	runner, err := companion.New(companion.Config{
		Resource: "ollama",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return footprint, observeErr
		}),
		Exec:           rec.exec,
		PreferredBytes: 11 << 30,
		FloorBytes:     3 << 30,
		Priority:       "service",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return runner
}

const noClaims = `{"claims":[]}`

func oneClaim(amount int64) string {
	return `{"claims":[{"claim_id":"clm-o","owner_id":"ollama","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"amount_bytes":` + itoa(amount) + `,"generation":3,"status":"granted"}]}`
}

func TestAdmissionRequiredReservationNeverResizesAnExistingClaimUpward(t *testing.T) {
	rec := &recorder{list: oneClaim(4 << 30)}
	var log bytes.Buffer
	runner, err := companion.New(companion.Config{
		Resource: "ollama",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return companion.Footprint{Bytes: 8 << 30, AdmissionRequired: true, ObservedBytes: 2 << 30}, nil
		}),
		Exec:           rec.exec,
		PreferredBytes: 8 << 30,
		FloorBytes:     8 << 30,
		Log:            &log,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	runner.SyncOnce(context.Background())
	if rec.sawCall("capacity resize") {
		t.Fatalf("calls = %v; a pending reservation cannot bypass admission by resizing an existing claim", rec.calls)
	}
	if !strings.Contains(log.String(), "refusing an unadmitted resize") {
		t.Fatal("expected an actionable admission refusal in companion log")
	}
}

func TestEmptyOllamaReleasesAnUndersizedClaimBeforeStrictReadmission(t *testing.T) {
	rec := &recorder{
		list:        oneClaim(4 << 30),
		releaseResp: `{"claim_id":"clm-o","owner_id":"ollama","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"amount_bytes":4294967296,"generation":4,"status":"released"}`,
		claimResp:   `{"claim":{"claim_id":"clm-new","owner_id":"ollama","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"amount_bytes":8589934592,"generation":1,"status":"granted"}}`,
	}
	runner, err := companion.New(companion.Config{
		Resource: "ollama",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return companion.Footprint{Bytes: 8 << 30, AdmissionRequired: true, ClaimPreferredBytes: 8 << 30, ClaimFloorBytes: 8 << 30}, nil
		}),
		Exec:           rec.exec,
		PreferredBytes: 12 << 30,
		FloorBytes:     3 << 30,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	runner.SyncOnce(context.Background())
	if !rec.sawCall("capacity release --claim-id clm-o") || !rec.sawCall("capacity claim --no-reclaim") {
		t.Fatalf("calls = %v, want release followed by fresh no-reclaim claim", rec.calls)
	}
	if rec.sawCall("capacity resize") {
		t.Fatalf("calls = %v, undersized claim must not be resized upward", rec.calls)
	}
}

func TestModelReservationCreatesAnExactNoReclaimClaim(t *testing.T) {
	rec := &recorder{list: noClaims}
	runner, err := companion.New(companion.Config{
		Resource: "ollama",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return companion.Footprint{Bytes: 8 << 30, AdmissionRequired: true, ClaimPreferredBytes: 8 << 30, ClaimFloorBytes: 8 << 30}, nil
		}),
		Exec:           rec.exec,
		PreferredBytes: 12 << 30,
		FloorBytes:     3 << 30,
		Profile:        `{"steps":[{"label":"small"}]}`,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	runner.SyncOnce(context.Background())
	if len(rec.calls) < 2 {
		t.Fatalf("calls = %v, want list and exact claim", rec.calls)
	}
	claim := rec.calls[1]
	if !strings.Contains(claim, "--no-reclaim") || !strings.Contains(claim, "--preferred 8589934592") || !strings.Contains(claim, "--floor 8589934592") || strings.Contains(claim, "--profile") {
		t.Fatalf("claim = %q, want exact model-sized no-reclaim rung without manifest profile", claim)
	}
}

type syncLockFixture struct{ held bool }

func (f *syncLockFixture) LockSync(context.Context) (func(), error) {
	f.held = true
	return func() { f.held = false }, nil
}

func TestSyncOnceHoldsReservationLockAcrossObserveAndBrokerMutation(t *testing.T) {
	lock := &syncLockFixture{}
	var log bytes.Buffer
	runner, err := companion.New(companion.Config{
		Resource: "ollama",
		Observer: observerWithSyncLock{SyncLocker: lock, observe: func() (companion.Footprint, error) {
			if !lock.held {
				t.Fatal("observation ran outside the reservation handoff lock")
			}
			return companion.Footprint{Bytes: 8 << 30, AdmissionRequired: true, ClaimPreferredBytes: 8 << 30, ClaimFloorBytes: 8 << 30}, nil
		}},
		Exec: func(context.Context, string, ...string) ([]byte, error) {
			if !lock.held {
				t.Fatal("broker mutation ran outside the reservation handoff lock")
			}
			return []byte(`{"claims":[]}`), nil
		},
		Log: &log,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	runner.SyncOnce(context.Background())
	if lock.held {
		t.Fatal("sync lock remained held after reconciliation")
	}
}

type observerWithSyncLock struct {
	companion.SyncLocker
	observe func() (companion.Footprint, error)
}

func (o observerWithSyncLock) Observe(context.Context) (companion.Footprint, error) {
	return o.observe()
}

func itoa(v int64) string {
	digits := ""
	if v == 0 {
		return "0"
	}
	for v > 0 {
		digits = string(rune('0'+v%10)) + digits
		v /= 10
	}
	return digits
}

// Scenario: one claim id survives a claim, resize and release cycle.
func TestOneClaimIDSurvivesTheWholeCycle(t *testing.T) {
	// Given a resource that loads a model, grows, then unloads
	steps := []struct {
		scenario  string
		ledger    string
		footprint int64
		wantCall  string
		banned    string
	}{
		{
			scenario:  "Given nothing claimed and a model loaded, Then a claim is created",
			ledger:    noClaims,
			footprint: 4 << 30,
			wantCall:  "capacity claim --no-reclaim --owner-kind resource --owner-id ollama",
		},
		{
			scenario:  "Given a claim and a materially larger footprint, Then it is resized in place",
			ledger:    oneClaim(4 << 30),
			footprint: 12 << 30,
			wantCall:  "capacity resize --claim-id clm-o --generation 3",
			banned:    "capacity release",
		},
		{
			scenario:  "Given a claim and everything unloaded, Then it is released",
			ledger:    oneClaim(12 << 30),
			footprint: 0,
			wantCall:  "capacity release --claim-id clm-o",
		},
	}

	for _, step := range steps {
		t.Run(step.scenario, func(t *testing.T) {
			rec := &recorder{list: step.ledger}
			runner := runnerFor(t, rec, companion.Footprint{Bytes: step.footprint}, nil)

			// When the loop syncs once
			runner.SyncOnce(context.Background())

			// Then it takes the expected ledger action
			if !rec.sawCall(step.wantCall) {
				t.Fatalf("calls = %v, want one containing %q", rec.calls, step.wantCall)
			}
			// And never the one that would churn the ledger
			if step.banned != "" && rec.sawCall(step.banned) {
				t.Fatalf("calls = %v, must not contain %q", rec.calls, step.banned)
			}
		})
	}
}

// Scenario: a resource parked at a zero-memory rung keeps its claim.
//
// A device-mode resource degraded to CPU holds no VRAM but is still alive. Its
// claim is the record of that mode; releasing it would erase the degraded state
// and the broker could never upshift it back.
func TestDegradedZeroByteClaimHeartbeatsInsteadOfReleasing(t *testing.T) {
	rec := &recorder{list: strings.Replace(oneClaim(0), `"status":"granted"`, `"status":"degraded"`, 1)}
	runner := runnerFor(t, rec, companion.Footprint{Bytes: 0}, nil)

	runner.SyncOnce(context.Background())

	if !rec.sawCall("capacity heartbeat --claim-id clm-o") {
		t.Fatalf("calls = %v, want a heartbeat for the parked claim", rec.calls)
	}
	if rec.sawCall("capacity release") {
		t.Fatalf("calls = %v, a parked claim must not be released", rec.calls)
	}
}

func TestGrantedZeroFootprintStillReleases(t *testing.T) {
	rec := &recorder{list: oneClaim(0)}
	runner := runnerFor(t, rec, companion.Footprint{Bytes: 0}, nil)

	runner.SyncOnce(context.Background())

	if !rec.sawCall("capacity release --claim-id clm-o") {
		t.Fatalf("calls = %v, a zero footprint on a granted claim is an unload", rec.calls)
	}
}

func TestActiveClaimListIsCachedDuringNoopBurst(t *testing.T) {
	rec := &recorder{list: noClaims}
	runner := runnerFor(t, rec, companion.Footprint{Bytes: 0}, nil)
	runner.SyncOnce(context.Background())
	runner.SyncOnce(context.Background())
	listCalls := 0
	for _, call := range rec.calls {
		if strings.Contains(call, "capacity list") {
			listCalls++
		}
	}
	if listCalls != 1 {
		t.Fatalf("capacity list calls = %d, want one during a cached noop burst: %v", listCalls, rec.calls)
	}
}

// Scenario: footprint jitter heartbeats instead of resizing.
func TestSmallFootprintChangeHeartbeatsInsteadOfResizing(t *testing.T) {
	// Given a claim and a footprint that moved less than the threshold
	rec := &recorder{list: oneClaim(4 << 30)}
	runner := runnerFor(t, rec, companion.Footprint{Bytes: 4<<30 + 1<<20}, nil)

	// When the loop syncs
	runner.SyncOnce(context.Background())

	// Then it heartbeats rather than resizing, so jitter does not churn
	if !rec.sawCall("capacity heartbeat --claim-id clm-o") {
		t.Fatalf("calls = %v, want a heartbeat", rec.calls)
	}
	if rec.sawCall("capacity resize") {
		t.Fatalf("calls = %v, jitter must not trigger a resize", rec.calls)
	}
}

// Scenario: an observation that fails leaves the ledger alone.
//
// Treating "could not tell" as "holds nothing" would release a live
// reservation every time a poll timed out.
func TestFailedObservationLeavesTheLedgerUntouched(t *testing.T) {
	// Given an observer that cannot answer
	rec := &recorder{list: oneClaim(4 << 30)}
	runner := runnerFor(t, rec, companion.Footprint{}, errors.New("api unavailable"))

	// When the loop syncs
	runner.SyncOnce(context.Background())

	// Then no ledger mutation happens at all
	for _, call := range rec.calls {
		for _, mutation := range []string{"capacity claim", "capacity release", "capacity resize", "capacity heartbeat"} {
			if strings.Contains(call, mutation) {
				t.Fatalf("an unavailable observation caused %q; unknown is not zero", call)
			}
		}
	}
}

// Scenario: a broker error never stops the loop.
func TestLedgerErrorsFailOpen(t *testing.T) {
	cases := []struct {
		scenario string
		rec      *recorder
	}{
		{scenario: "Given the ledger listing fails, Then the loop skips mutations and continues", rec: &recorder{listErr: errors.New("broker down")}},
		{scenario: "Given the claim call fails, Then the loop continues", rec: &recorder{list: noClaims, failOn: "capacity claim"}},
		{scenario: "Given the resize call fails, Then the loop continues", rec: &recorder{list: oneClaim(1 << 30), failOn: "capacity resize"}},
	}

	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			// Given a broker that errors
			var log strings.Builder
			runner, err := companion.New(companion.Config{
				Resource: "ollama",
				Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
					return companion.Footprint{Bytes: 12 << 30}, nil
				}),
				Exec: tc.rec.exec,
				Log:  &log,
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			// When the loop syncs
			// Then it does not panic and does not stop
			runner.SyncOnce(context.Background())

			// And the failure is reported rather than swallowed silently
			if tc.rec.failOn != "" && !strings.Contains(log.String(), "failed") {
				t.Fatalf("log = %q, want a visible mutation failure", log.String())
			}
		})
	}
}

// Scenario: an observer that reports activity has it forwarded.
func TestActivityIsForwardedWhenTheObserverReportsIt(t *testing.T) {
	// Given an observer that knows the resource is working
	rec := &recorder{list: oneClaim(4 << 30)}
	runner, err := companion.New(companion.Config{
		Resource: "whisper",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return companion.Footprint{Bytes: 4 << 30, Activity: companion.ActivityActive}, nil
		}),
		Exec: rec.exec,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec.list = `{"claims":[{"claim_id":"clm-w","owner_id":"whisper","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"amount_bytes":4294967296,"generation":2,"status":"granted"}]}`

	// When the loop syncs
	runner.SyncOnce(context.Background())

	// Then the activity state reaches the broker, which is the idleness truth
	// source and must never be inferred from the footprint alone
	if !rec.sawCall("capacity activity --claim-id clm-w --generation 2 --state active") {
		t.Fatalf("calls = %v, want the activity report", rec.calls)
	}
}

// Scenario: a misconfigured companion is refused at construction.
func TestNewRefusesAnIncompleteConfig(t *testing.T) {
	cases := []struct {
		scenario string
		cfg      companion.Config
		wantErr  string
	}{
		{scenario: "Given no resource name, Then it is refused", cfg: companion.Config{Observer: companion.ObserverFunc(nil), Exec: func(context.Context, string, ...string) ([]byte, error) { return nil, nil }}, wantErr: "resource name is required"},
		{scenario: "Given no observer, Then it is refused", cfg: companion.Config{Resource: "ollama", Exec: func(context.Context, string, ...string) ([]byte, error) { return nil, nil }}, wantErr: "observer is required"},
		{scenario: "Given no exec seam, Then it is refused", cfg: companion.Config{Resource: "ollama", Observer: companion.ObserverFunc(nil)}, wantErr: "exec seam is required"},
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
	// Given a running loop
	rec := &recorder{list: noClaims}
	runner := runnerFor(t, rec, companion.Footprint{}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// When the context is already cancelled
	// Then Run returns nil: being asked to stop is not a failure
	if err := runner.Run(ctx); err != nil {
		t.Fatalf("Run() = %v, want nil on cancellation", err)
	}
}

func TestReporterHeartbeatRejectsForeignIdentityAndPreservesCAS(t *testing.T) {
	for _, mode := range []string{"foreign-owner", "foreign-kind", "missing-generation", "stale-generation"} {
		t.Run(mode, func(t *testing.T) {
			heartbeats := 0
			payload := `{"claims":[{"claim_id":"mine","owner_id":"model","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"status":"granted","generation":7}]}`
			switch mode {
			case "foreign-owner":
				payload = strings.ReplaceAll(payload, `"model"`, `"ollama"`)
			case "foreign-kind":
				payload = strings.ReplaceAll(payload, `"resource"`, `"op"`)
			case "missing-generation":
				payload = strings.ReplaceAll(payload, `:7`, `:0`)
			}
			r := companion.Reporter{Resource: "model", Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[1] == "list" {
					return []byte(payload), nil
				}
				if args[1] != "heartbeat" {
					t.Fatalf("liveness attempted other mutation: %v", args)
				}
				heartbeats++
				joined := strings.Join(args, " ")
				if !strings.Contains(joined, "--claim-id mine --generation 7") {
					t.Fatalf("lost exact identity/CAS: %v", args)
				}
				return nil, errors.New("stale generation")
			}}
			if err := r.Heartbeat(context.Background()); err == nil {
				t.Fatal("bad/stale identity accepted")
			}
			want := 0
			if mode == "stale-generation" {
				want = 1
			}
			if heartbeats != want {
				t.Fatalf("mutations=%d want%d", heartbeats, want)
			}
		})
	}
}

func TestUntrustedLedgerCannotCauseMutation(t *testing.T) {
	valid := `{"claim_id":"mine","owner_id":"ollama","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"generation":3,"status":"granted","amount_bytes":4294967296}`
	for _, mode := range []string{"error", "malformed", "missing-claims", "null-claims", "duplicate", "missing-gpu", "missing-generation", "unknown-owner-kind", "unknown-resource-kind", "unknown-status"} {
		t.Run(mode, func(t *testing.T) {
			payload := `{"claims":[` + valid + `]}`
			switch mode {
			case "malformed":
				payload = "{"
			case "missing-claims":
				payload = "{}"
			case "null-claims":
				payload = `{"claims":null}`
			case "duplicate":
				payload = `{"claims":[` + valid + `,` + valid + `]}`
			case "missing-gpu":
				payload = strings.ReplaceAll(payload, `"gpu_index":0,`, "")
			case "missing-generation":
				payload = strings.ReplaceAll(payload, `"generation":3,`, "")
			case "unknown-owner-kind":
				payload = strings.ReplaceAll(payload, `"owner_kind":"resource"`, `"owner_kind":"resourc"`)
			case "unknown-resource-kind":
				payload = strings.ReplaceAll(payload, `"resource_kind":"vram"`, `"resource_kind":"vrma"`)
			case "unknown-status":
				payload = strings.ReplaceAll(payload, `"status":"granted"`, `"status":"grantd"`)
			}
			lists, mutations := 0, 0
			runner, err := companion.New(companion.Config{Resource: "ollama", Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
				return companion.Footprint{Bytes: 4 << 30, Activity: "active"}, nil
			}), Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[1] == "list" {
					lists++
					if mode == "error" {
						return nil, errors.New("list down")
					}
					return []byte(payload), nil
				}
				mutations++
				return nil, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			runner.SyncOnce(context.Background())
			runner.SyncOnce(context.Background())
			if mutations != 0 || lists != 2 {
				t.Fatalf("unknown list mutated or cached absence: mutations=%d lists=%d", mutations, lists)
			}
			reporterPayload := payload
			if strings.HasPrefix(mode, "unknown-") {
				reporterPayload = `{"claims":[` + strings.TrimSuffix(strings.TrimPrefix(payload, `{"claims":[`), `]}`) + `,` + valid + `]}`
			}
			reporter := companion.Reporter{Resource: "ollama", Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[1] != "list" {
					t.Fatalf("unknown Reporter evidence caused mutation: %v", args)
				}
				if mode == "error" {
					return nil, errors.New("list down")
				}
				return []byte(reporterPayload), nil
			}}
			if claim, ok := reporter.ActiveClaim(context.Background()); ok {
				t.Fatalf("Reporter accepted untrusted list: %+v", claim)
			}
			reporter.ReportActivity(context.Background(), "active")
		})
	}
}

func TestRunnerAndReporterShareExactResourceVRAMGPUSelection(t *testing.T) {
	payload := `{"claims":[{"claim_id":"scenario","owner_id":"ollama","owner_kind":"scenario","resource_kind":"vram","gpu_index":0,"generation":1,"status":"granted"},{"claim_id":"cpu","owner_id":"ollama","owner_kind":"resource","resource_kind":"cpu","generation":1,"status":"granted"},{"claim_id":"ram","owner_id":"ollama","owner_kind":"resource","resource_kind":"ram","generation":1,"status":"granted"},{"claim_id":"operation","owner_id":"ollama","owner_kind":"op","resource_kind":"vram","gpu_index":0,"generation":1,"status":"granted"},{"claim_id":"other-gpu","owner_id":"ollama","owner_kind":"resource","resource_kind":"vram","gpu_index":1,"generation":1,"status":"granted"},{"claim_id":"right","owner_id":"ollama","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"generation":7,"status":"degraded","amount_bytes":4294967296}]}`
	var calls []string
	exec := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[1] == "list" {
			return []byte(payload), nil
		}
		return []byte(`{}`), nil
	}
	runner, err := companion.New(companion.Config{Resource: "ollama", Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) { return companion.Footprint{Bytes: 4 << 30}, nil }), Exec: exec})
	if err != nil {
		t.Fatal(err)
	}
	runner.SyncOnce(context.Background())
	if len(calls) != 2 || !strings.Contains(calls[1], "heartbeat --claim-id right --generation 7") {
		t.Fatalf("wrong selection: %v", calls)
	}
	r := companion.Reporter{Resource: "ollama", Exec: exec}
	got, ok := r.ActiveClaim(context.Background())
	if !ok || got.ClaimID != "right" {
		t.Fatalf("reporter selection differs: %+v %v", got, ok)
	}
}

func TestRAMCompanionUsesRAMClaimWithoutGPUIdentity(t *testing.T) {
	noClaims := &recorder{list: `{"claims":[]}`}
	runner, err := companion.New(companion.Config{
		Resource:     "unstructured-io",
		ResourceKind: "ram",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return companion.Footprint{Bytes: 1536 << 20}, nil
		}),
		Exec: noClaims.exec,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	runner.SyncOnce(context.Background())
	if !noClaims.sawCall("capacity claim --no-reclaim --owner-kind resource --owner-id unstructured-io --resource-kind ram") {
		t.Fatalf("calls = %v, want a RAM capacity claim", noClaims.calls)
	}
	if noClaims.sawCall("--gpu-index") {
		t.Fatalf("RAM claim unexpectedly included a GPU identity: %v", noClaims.calls)
	}

	withBothKinds := `{"claims":[{"claim_id":"gpu","owner_id":"unstructured-io","owner_kind":"resource","resource_kind":"vram","gpu_index":0,"amount_bytes":4294967296,"generation":1,"status":"granted"},{"claim_id":"ram","owner_id":"unstructured-io","owner_kind":"resource","resource_kind":"ram","amount_bytes":1610612736,"generation":7,"status":"granted"}]}`
	var calls []string
	exec := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[1] == "list" {
			return []byte(withBothKinds), nil
		}
		return []byte(`{"claim_id":"ram","owner_id":"unstructured-io","owner_kind":"resource","resource_kind":"ram","amount_bytes":1610612736,"generation":7,"status":"granted"}`), nil
	}
	runner, err = companion.New(companion.Config{
		Resource:     "unstructured-io",
		ResourceKind: "ram",
		Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
			return companion.Footprint{Bytes: 1536 << 20}, nil
		}),
		Exec: exec,
	})
	if err != nil {
		t.Fatalf("New with existing claim: %v", err)
	}
	runner.SyncOnce(context.Background())
	if len(calls) != 2 || !strings.Contains(calls[1], "heartbeat --claim-id ram --generation 7") {
		t.Fatalf("calls = %v, want heartbeat for the RAM claim", calls)
	}
	reporter := companion.Reporter{Resource: "unstructured-io", ResourceKind: "ram", Exec: exec}
	if got, ok := reporter.ActiveClaim(context.Background()); !ok || got.ClaimID != "ram" {
		t.Fatalf("Reporter selected %+v, ok=%t; want RAM claim", got, ok)
	}
}

func TestRunnerUsesCurrentMutationResponseForImmediateActivity(t *testing.T) {
	for _, mode := range []string{"claim", "resize", "heartbeat", "resize-error", "malformed-response", "release"} {
		t.Run(mode, func(t *testing.T) {
			current := map[string]any{"claim_id": "mine", "owner_id": "ollama", "owner_kind": "resource", "resource_kind": "vram", "gpu_index": 0, "generation": int64(3), "status": "granted", "amount_bytes": int64(4 << 30)}
			bytes := int64(8 << 30)
			if mode == "heartbeat" {
				bytes = 4 << 30
			}
			if mode == "release" {
				bytes = 0
			}
			activities := 0
			var actions []string
			runner, err := companion.New(companion.Config{Resource: "ollama", Observer: companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
				return companion.Footprint{Bytes: bytes, Activity: "active"}, nil
			}), Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				verb := args[1]
				actions = append(actions, verb)
				if verb == "list" {
					if mode == "claim" {
						return []byte(noClaims), nil
					}
					return json.Marshal(map[string]any{"claims": []any{current}})
				}
				flag := func(name string) string {
					for i, a := range args {
						if a == name && i+1 < len(args) {
							return args[i+1]
						}
					}
					return ""
				}
				if verb == "activity" {
					activities++
					gen, _ := strconv.ParseInt(flag("--generation"), 10, 64)
					if gen != current["generation"].(int64) {
						t.Fatalf("stale activity gen=%d current=%v", gen, current)
					}
					return json.Marshal(current)
				}
				if verb == "resize" {
					if mode == "resize-error" {
						return nil, errors.New("resize refused")
					}
					current["generation"] = int64(4)
				}
				if verb == "release" {
					current["status"] = "released"
				}
				if mode == "malformed-response" {
					return []byte(`{}`), nil
				}
				if verb == "claim" {
					current["generation"] = int64(1)
					return json.Marshal(map[string]any{"claim": current})
				}
				return json.Marshal(current)
			}})
			if err != nil {
				t.Fatal(err)
			}
			runner.SyncOnce(context.Background())
			want := 1
			if mode == "resize-error" || mode == "malformed-response" || mode == "release" {
				want = 0
			}
			if activities != want {
				t.Fatalf("activities=%d want=%d actions=%v", activities, want, actions)
			}
		})
	}
}
