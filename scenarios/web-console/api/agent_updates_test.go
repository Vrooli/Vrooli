package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/targetmodel"
	"github.com/vrooli/cli-core/upstreamcheck"
	"github.com/vrooli/repo-contract-go/cliinvoke"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	relayv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay"
	relayconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay/relayv1connect"
)

func TestAgentUpdateRequiresMatchingFreshTargetEvidence(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	base := failedAgentUpdate("bridge-node:one", "codex", "codex", "")
	rep := harnessUpdateReport{Name: "codex", State: agentStateUpdateReady, PrimaryAction: "update", Installed: "0.165.0", Latest: "0.166.0", Pinned: "0.165.0", CommandPath: "/bin/codex", OS: "linux", Arch: "amd64", CheckedAt: now}
	probe := capabilityprobe.Observation{ID: "codex", State: capabilityprobe.Ready, Path: "/bin/codex", Version: "codex-cli 0.165.0", ProbedAt: now}
	cases := []struct {
		name   string
		change func(*harnessUpdateReport, *capabilityprobe.Observation)
		want   string
	}{
		{"matching", func(*harnessUpdateReport, *capabilityprobe.Observation) {}, agentStateUpdateReady},
		{"found copy remains available without a managed action", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) {
			r.State, r.PrimaryAction, r.InstallState, r.SignInState, r.UpdateState = agentStateFound, "", "found", "unknown", "blocked(found_copy)"
		}, agentStateFound},
		{"different executable", func(_ *harnessUpdateReport, p *capabilityprobe.Observation) { p.Path = "/other/codex" }, agentStateCheckFailed},
		{"different installed version", func(_ *harnessUpdateReport, p *capabilityprobe.Observation) { p.Version = "0.164.0" }, agentStateCheckFailed},
		{"stale capability", func(_ *harnessUpdateReport, p *capabilityprobe.Observation) { p.ProbedAt = now.Add(-3 * time.Minute) }, agentStateCheckFailed},
		{"future observation", func(_ *harnessUpdateReport, p *capabilityprobe.Observation) { p.ProbedAt = now.Add(time.Second) }, agentStateCheckFailed},
		{"old resource check", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) { r.CheckedAt = time.Time{} }, agentStateCheckFailed},
		{"different platform", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) { r.Arch = "arm64" }, agentStateCheckFailed},
		{"prerelease", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) { r.Latest = "0.166.0-rc.1" }, agentStateCheckFailed},
		{"missing upstream", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) { r.Latest = "" }, agentStateCheckFailed},
		{"ready but not behind", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) { r.Latest = "0.165.0" }, agentStateCheckFailed},
		{"unknown state", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) { r.State = "maybe" }, agentStateCheckFailed},
		{"current", func(r *harnessUpdateReport, _ *capabilityprobe.Observation) {
			r.State, r.PrimaryAction, r.Latest = agentStateUpToDate, "", "0.165.0"
		}, agentStateUpToDate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, p := rep, probe
			tc.change(&r, &p)
			got := projectAgentUpdate(base, r, p, "linux", "amd64", now)
			if got.State != tc.want {
				t.Fatalf("state %q, want %q: %+v", got.State, tc.want, got)
			}
			if tc.want == agentStateFound && (got.InstallState != "found" || got.SignInState != "unknown" || got.UpdateState != "blocked(found_copy)") {
				t.Fatalf("three-fact state lost in API projection: %+v", got)
			}
			if tc.want == agentStateCheckFailed && (got.PrimaryAction != agentActionRetry || got.Status != upstreamcheck.StatusUnknown) {
				t.Fatalf("a failed check offers retry and no update indicator: %+v", got)
			}
			if tc.want == agentStateUpdateReady && !got.ProbeVerified {
				t.Fatal("matching installed tool must be verified")
			}
		})
	}
}

func TestDecodeAgentUpdateCheckPreservesOnlyTypedFailedChecks(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	checkEnvelope := func(success bool, action, state, name string) []byte {
		envelope := harnessUpdateEnvelope{Success: success}
		envelope.Update.Action, envelope.Update.Success = action, success
		envelope.Update.Report = harnessUpdateReport{
			Name: name, State: state, Installed: "1.0.0", Latest: "1.1.0", CommandPath: "/bin/codex",
			OS: "linux", Arch: "amd64", CheckedAt: now,
			Reason: "the owner could not verify the update source",
			Checks: []harnessUpdateCheck{{ID: "source", Passed: false, Message: "source denied"}},
		}
		data, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	commandFailure := &agentUpdateCommandError{class: cliinvoke.Lifecycle, exitCode: 1, cause: errors.New("exit status 1")}
	cases := []struct {
		name       string
		data       []byte
		commandErr error
		wantValid  bool
		wantState  string
	}{
		{name: "typed failed check", data: checkEnvelope(false, "check", agentStateCheckFailed, "codex"), commandErr: commandFailure, wantValid: true, wantState: agentStateCheckFailed},
		{name: "successful check", data: checkEnvelope(true, "check", agentStateUpdateReady, "codex"), wantValid: true, wantState: agentStateUpdateReady},
		{name: "malformed output", data: []byte(`{"success":false`), commandErr: commandFailure},
		{name: "missing envelope success", data: []byte(`{"harness_update":{"action":"check","success":false,"report":{"name":"codex","state":"check_failed"}}}`), commandErr: commandFailure},
		{name: "wrong action", data: checkEnvelope(false, "rollback", agentStateCheckFailed, "codex"), commandErr: commandFailure},
		{name: "wrong resource", data: checkEnvelope(false, "check", agentStateCheckFailed, "opencode"), commandErr: commandFailure},
		{name: "missing report state", data: checkEnvelope(true, "check", "", "codex")},
		{name: "nonzero without failed-check state", data: checkEnvelope(false, "check", agentStateUpdateReady, "codex"), commandErr: commandFailure},
		{name: "signaled process with buffered failed-check output", data: checkEnvelope(false, "check", agentStateCheckFailed, "codex"), commandErr: &agentUpdateCommandError{class: cliinvoke.Lifecycle, exitCode: -1, cause: errors.New("signal: killed")}},
		{name: "timed out process with buffered failed-check output", data: checkEnvelope(false, "check", agentStateCheckFailed, "codex"), commandErr: &agentUpdateCommandError{class: cliinvoke.Timeout, exitCode: 1, cause: context.DeadlineExceeded}},
		{name: "unexpected exit code with buffered failed-check output", data: checkEnvelope(false, "check", agentStateCheckFailed, "codex"), commandErr: &agentUpdateCommandError{class: cliinvoke.Lifecycle, exitCode: 2, cause: errors.New("exit status 2")}},
		{name: "desktop owner failed-check report with successful wrapper", data: checkEnvelope(true, "check", agentStateCheckFailed, "codex"), wantValid: true, wantState: agentStateCheckFailed},
	}
	observation := capabilityprobe.Observation{ID: "codex", State: capabilityprobe.Ready, Path: "/bin/codex", Version: "1.0.0", ProbedAt: now}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, ok := decodeAgentUpdateCheck(tc.data, "codex", tc.commandErr, nil)
			if ok != tc.wantValid {
				t.Fatalf("valid = %v, want %v; report=%+v", ok, tc.wantValid, report)
			}
			if !ok {
				return
			}
			if report.State != tc.wantState {
				t.Fatalf("state = %q, want %q", report.State, tc.wantState)
			}
			projected := projectAgentUpdate(failedAgentUpdate("local", "codex", "codex", ""), report, observation, "linux", "amd64", now)
			if projected.State != tc.wantState {
				t.Fatalf("projected state = %q, want %q: %+v", projected.State, tc.wantState, projected)
			}
			if tc.wantState == agentStateCheckFailed {
				if projected.Reason != report.Reason || len(projected.Checks) != 1 || projected.Checks[0].ID != "source" {
					t.Fatalf("owner diagnostics were lost: %+v", projected)
				}
				if projected.ProbeVerified || projected.Status != upstreamcheck.StatusUnknown || projected.PrimaryAction != agentActionRetry {
					t.Fatalf("failed check must remain unverified and retryable: %+v", projected)
				}
			} else if !projected.ProbeVerified || projected.Status != upstreamcheck.StatusBehind {
				t.Fatalf("successful check did not preserve matching update evidence: %+v", projected)
			}
		})
	}
	if _, ok := decodeAgentUpdateCheck(checkEnvelope(false, "check", agentStateCheckFailed, "codex"), "codex", commandFailure, context.DeadlineExceeded); ok {
		t.Fatal("a typed check result must not survive a cancelled or expired context")
	}
}

func TestCanceledAgentUpdateCheckIsNotCached(t *testing.T) {
	now := time.Now().UTC()
	envelope := harnessUpdateEnvelope{Success: true}
	envelope.Update.Action, envelope.Update.Success = "check", true
	envelope.Update.Report = harnessUpdateReport{
		Name: "claude-code", State: agentStateFound, InstallState: "found", UpdateState: "blocked(found_copy)",
		Installed: "2.1.319", Latest: "2.1.330", CommandPath: "/home/test/found/claude",
		OS: runtime.GOOS, Arch: runtime.GOARCH, CheckedAt: now,
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	target := targetConnection{Target: targetmodel.Target{ID: "local", Available: true, OS: runtime.GOOS, Architecture: runtime.GOARCH}}
	observation := capabilityprobe.Observation{ID: "claude", State: capabilityprobe.Ready, Path: "/home/test/found/claude", Version: "2.1.319", ProbedAt: now}
	var cache agentUpdateCache
	var calls atomic.Int32
	load := func(ctx context.Context) (agentUpdate, error) {
		calls.Add(1)
		result, _, err := decodeAndProjectAgentUpdate(ctx, data, "claude-code", "local", "claude", nil, target, observation, now)
		return result, err
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cache.read(canceled, "local\x00claude\x00linux\x00found", load); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check error = %v, want context canceled", err)
	}
	got, err := cache.read(context.Background(), "local\x00claude\x00linux\x00found", load)
	if err != nil || got.State != agentStateFound || calls.Load() != 2 {
		t.Fatalf("fresh check did not retry after cancellation: result=%+v calls=%d err=%v", got, calls.Load(), err)
	}
}

func TestDecodeGrokSignInStateRequiresTheResourceOwnedContract(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"signed out", `{"success":true,"sign_in_state":"signed_out"}`, "signed_out"},
		{"signed in", `{"success":true,"sign_in_state":"signed_in"}`, "signed_in"},
		{"resource unknown", `{"success":true,"sign_in_state":"unknown"}`, "unknown"},
		{"invalid state", `{"success":true,"sign_in_state":"expired"}`, "unknown"},
		{"failed status", `{"success":false,"sign_in_state":"signed_out"}`, "unknown"},
		{"unrecognized fields", `{"success":true,"sign_in_state":"signed_out","token":"secret"}`, "unknown"},
		{"trailing data", `{"success":true,"sign_in_state":"signed_out"}{"token":"secret"}`, "unknown"},
		{"invalid JSON", `not-json`, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeGrokSignInState([]byte(tc.data)); got != tc.want {
				t.Fatalf("state = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRemoteGrokSignInStateDoesNotTrustUpdateReportFields(t *testing.T) {
	for _, claimed := range []string{"signed_in", "signed_out", "expired", "unknown"} {
		if got := remoteGrokSignInState(claimed); got != "unknown" {
			t.Errorf("remote report claim %q produced sign-in state %q, want unknown without an owner probe", claimed, got)
		}
	}
}

func TestReadGrokSignInStateUsesSafeUnknownFallbacks(t *testing.T) {
	if got := readGrokSignInState(context.Background(), func(context.Context) ([]byte, error) {
		return []byte(`{"success":true,"sign_in_state":"signed_out"}`), nil
	}); got != "signed_out" {
		t.Fatalf("resource signed-out state = %q", got)
	}
	if got := readGrokSignInState(context.Background(), func(context.Context) ([]byte, error) {
		return nil, errors.New("resource command unavailable")
	}); got != "unknown" {
		t.Fatalf("resource command failure state = %q, want unknown", got)
	}
}

// The API's PATH can select the managed link while a session's shell selects an
// upstream copy. The report names both, and either one is the same install.
func TestProbeOfTheManagedCopyConfirmsAShadowedReport(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	rep := harnessUpdateReport{Name: "opencode", State: agentStateShadowed, PrimaryAction: "use_managed_copy", Installed: "1.18.35", ManagedVersion: "1.19.4", ManagedPath: "/home/o/.local/bin/opencode", Latest: "1.19.5", CommandPath: "/home/o/.opencode/bin/opencode", OS: "linux", Arch: "amd64", CheckedAt: now}
	probe := capabilityprobe.Observation{State: capabilityprobe.Ready, Path: "/home/o/.local/bin/opencode", Version: "1.19.4", ProbedAt: now}
	got := projectAgentUpdate(failedAgentUpdate("local", "opencode", "opencode", ""), rep, probe, "linux", "amd64", now)
	if got.State != agentStateShadowed || got.PrimaryAction != "use_managed_copy" || !got.ProbeVerified || got.Installed != "1.18.35" {
		t.Fatalf("got %+v", got)
	}
}

// The API's PATH puts the operator shims first. A shim runs the install it
// fronts, so its version confirms the report; another version does not.
func TestProbeThroughTheOperatorShimConfirmsTheReport(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	rep := harnessUpdateReport{Name: "claude-code", State: agentStateUpToDate, Installed: "2.1.316", ManagedVersion: "2.1.316", ManagedPath: "/home/o/.local/bin/claude", Latest: "2.1.316", CommandPath: "/home/o/.local/bin/claude", OS: "linux", Arch: "amd64", CheckedAt: now}
	probe := capabilityprobe.Observation{State: capabilityprobe.Ready, Path: "/home/o/.vrooli/shims/claude", Version: "2.1.316 (Claude Code)", ProbedAt: now}
	got := projectAgentUpdate(failedAgentUpdate("local", "claude", "claude-code", ""), rep, probe, "linux", "amd64", now)
	if got.State != agentStateUpToDate || !got.ProbeVerified {
		t.Fatalf("shim probe should confirm: %+v", got)
	}
	probe.Version = "2.1.300 (Claude Code)"
	got = projectAgentUpdate(failedAgentUpdate("local", "claude", "claude-code", ""), rep, probe, "linux", "amd64", now)
	if got.State != agentStateCheckFailed || got.ProbeVerified {
		t.Fatalf("a different version through the shim must not confirm: %+v", got)
	}
	probe.Version, probe.Path = "2.1.316 (Claude Code)", "/opt/elsewhere/shims/claude"
	got = projectAgentUpdate(failedAgentUpdate("local", "claude", "claude-code", ""), rep, probe, "linux", "amd64", now)
	if got.State != agentStateCheckFailed {
		t.Fatalf("a path outside the operator shims must not confirm: %+v", got)
	}
}

// A repair state is file evidence on the target, so it survives a probe that has
// not caught up. A version claim does not.
func TestRepairStatesDoNotDependOnAFreshProbe(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	for _, state := range []string{agentStateMissing, agentStateShadowed, agentStateUnlinked, agentStateNeedsSetup} {
		rep := harnessUpdateReport{Name: "agy", State: state, OperatorCommand: "cmd", Reason: "why", OS: "linux", Arch: "amd64", CheckedAt: now, RollbackVersion: "1.0.0", NewerThanReviewed: true, Checks: []harnessUpdateCheck{{ID: "ownership"}}}
		got := projectAgentUpdate(failedAgentUpdate("local", "agy", "antigravity", ""), rep, capabilityprobe.Observation{}, "linux", "amd64", now)
		if got.State != state || got.OperatorCommand != "cmd" || got.Reason != "why" || got.RollbackVersion != "1.0.0" || !got.NewerThanReviewed || len(got.Checks) != 1 {
			t.Fatalf("%s: got %+v", state, got)
		}
	}
}

type agentUpdateRelayFake struct {
	request  *relayv1.RelayCallRequest
	token    string
	fail     bool
	response *relayv1.RelayCallResponse
}

func (f *agentUpdateRelayFake) Call(_ context.Context, req *connect.Request[relayv1.RelayCallRequest]) (*connect.Response[relayv1.RelayCallResponse], error) {
	f.request, f.token = req.Msg, req.Header().Get("Authorization")
	if f.fail {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("not permitted"))
	}
	if f.response != nil {
		return connect.NewResponse(f.response), nil
	}
	return connect.NewResponse(&relayv1.RelayCallResponse{Outcome: relayv1.RelayCallOutcome_RELAY_CALL_OUTCOME_COMPLETED, Data: []byte(`{"success":true}`)}), nil
}

func (*agentUpdateRelayFake) Reconcile(context.Context, *connect.Request[relayv1.RelayReconcileRequest]) (*connect.Response[relayv1.RelayReconcileResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("not implemented"))
}

func TestRemoteAgentUpdateUsesReadOnlyRelayOnSelectedNode(t *testing.T) {
	fake := &agentUpdateRelayFake{}
	_, handler := relayconnect.NewRelayServiceHandler(fake)
	server := httptest.NewServer(handler)
	defer server.Close()
	target := targetConnection{Target: targetmodel.Target{NodeID: "node-one"}, BaseURL: server.URL, OwnerToken: "Bearer test"}
	data, err := (&Server{}).remoteAgentUpdate(context.Background(), target, "codex")
	if err != nil || string(data) != `{"success":true}` {
		t.Fatalf("data=%s err=%v", data, err)
	}
	if fake.request.GetNodeId() != "node-one" || fake.request.GetCommand() != "resource update-check" || fake.request.GetScenario() != "vrooli" || len(fake.request.GetArgs()) != 2 || fake.request.GetArgs()[0] != "codex" || fake.token != "Bearer test" {
		t.Fatalf("wrong relay request: %+v, token %q", fake.request, fake.token)
	}
	fake.fail = true
	if _, err := (&Server{}).remoteAgentUpdate(context.Background(), target, "codex"); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("permission failure not preserved: %v", err)
	}
}

func TestRemoteAgentUpdateRetainsCompletedNonzeroTypedCheck(t *testing.T) {
	data := []byte(`{"success":false,"harness_update":{"action":"check","success":false,"report":{"name":"codex","state":"check_failed","reason":"source denied"}}}`)
	fake := &agentUpdateRelayFake{response: &relayv1.RelayCallResponse{
		Outcome:  relayv1.RelayCallOutcome_RELAY_CALL_OUTCOME_COMPLETED,
		ExitCode: 1,
		Data:     data,
	}}
	_, handler := relayconnect.NewRelayServiceHandler(fake)
	server := httptest.NewServer(handler)
	defer server.Close()
	target := targetConnection{Target: targetmodel.Target{NodeID: "node-one"}, BaseURL: server.URL, OwnerToken: "Bearer test"}
	returned, err := (&Server{}).remoteAgentUpdate(context.Background(), target, "codex")
	if err == nil || string(returned) != string(data) {
		t.Fatalf("returned=%s err=%v; a completed command's nonzero status must retain its owner payload", returned, err)
	}
	report, ok := decodeAgentUpdateCheck(returned, "codex", err, nil)
	if !ok || report.State != agentStateCheckFailed || report.Reason != "source denied" {
		t.Fatalf("typed remote check failure was not preserved: report=%+v valid=%v", report, ok)
	}
}

func TestAgentUpdateCacheCoalescesPerTarget(t *testing.T) {
	var c agentUpdateCache
	var calls atomic.Int32
	start := make(chan struct{})
	load := func(context.Context) (agentUpdate, error) {
		calls.Add(1)
		<-start
		return agentUpdate{Status: upstreamcheck.StatusBehind}, nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.read(context.Background(), "one\x00codex", load); err != nil {
				t.Error(err)
			}
		}()
	}
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	close(start)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("coalesced calls = %d, want 1", calls.Load())
	}
	_, err := c.read(context.Background(), "two\x00codex", func(context.Context) (agentUpdate, error) {
		calls.Add(1)
		return agentUpdate{Status: upstreamcheck.StatusUnknown}, nil
	})
	if err != nil || calls.Load() != 2 {
		t.Fatalf("distinct target must load independently, calls=%d err=%v", calls.Load(), err)
	}
}

func TestInvalidateDropsOneAgentAndARunningCheckIsNotStored(t *testing.T) {
	var c agentUpdateCache
	load := func(state string) func(context.Context) (agentUpdate, error) {
		return func(context.Context) (agentUpdate, error) { return agentUpdate{State: state}, nil }
	}
	key := "local\x00codex\x00linux"
	other := "local\x00grok\x00linux"
	if _, err := c.read(context.Background(), key, load("old")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.read(context.Background(), other, load("other")); err != nil {
		t.Fatal(err)
	}
	started, finish := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	c.invalidate("local", "codex")
	go func() {
		defer close(done)
		_, _ = c.read(context.Background(), key, func(context.Context) (agentUpdate, error) {
			close(started)
			<-finish
			return agentUpdate{State: "before-the-action"}, nil
		})
	}()
	<-started
	c.invalidate("local", "codex")
	close(finish)
	<-done
	got, err := c.read(context.Background(), key, load("after-the-action"))
	if err != nil || got.State != "after-the-action" {
		t.Fatalf("got %+v, %v: a check begun before the action must not be cached", got, err)
	}
	if got, _ := c.read(context.Background(), other, load("reloaded")); got.State != "other" {
		t.Fatalf("another agent was invalidated: %+v", got)
	}
}

func TestAgentResourceUsesCanonicalAliases(t *testing.T) {
	for id, want := range map[string]string{"claude": "claude-code", "agy": "antigravity", "codex": "codex"} {
		if got, ok := agentResource(id); !ok || got != want {
			t.Fatalf("%s maps to %s, %v", id, got, ok)
		}
	}
	if _, ok := agentResource("unknown"); ok {
		t.Fatal("unknown agent accepted")
	}
}

func TestAgentInstallRequiresObservationAndPreservesFailure(t *testing.T) {
	ok := agentUpdateCommandOutcome{Success: true, OperationID: "op", Message: "installed"}
	for _, state := range []string{"", "unknown", agentStateCheckFailed, agentStateMissing} {
		got := confirmAgentInstall(ok, agentUpdate{State: state})
		if got.Success || got.Message == ok.Message || got.OperationID != ok.OperationID {
			t.Fatalf("%q unconfirmed: %+v", state, got)
		}
	}
	for _, state := range []string{agentStateNeedsSetup, agentStateUpToDate} {
		got := confirmAgentInstall(ok, agentUpdate{State: state})
		if !got.Success || got.Message != ok.Message {
			t.Fatalf("%q confirmed: %+v", state, got)
		}
	}
	failure := agentUpdateCommandOutcome{Message: "install refused"}
	if got := confirmAgentInstall(failure, agentUpdate{State: agentStateUpToDate}); got.Success || got.Message != failure.Message {
		t.Fatal(got)
	}
}

func TestOtherAgentInstallDoesNotDiscardPendingRead(t *testing.T) {
	var cache agentUpdateCache
	key := "local\x00codex\x00linux"
	load := func(context.Context) (agentUpdate, error) {
		cache.invalidate("local", "grok")
		return agentUpdate{State: agentStateFound}, nil
	}
	ctx := context.Background()
	if _, err := cache.read(ctx, key, load); err != nil {
		t.Fatal(err)
	}
	got, err := cache.read(ctx, key, func(context.Context) (agentUpdate, error) {
		return agentUpdate{}, errors.New("unrelated probe repeated")
	})
	if err != nil || got.State != agentStateFound {
		t.Fatal(got, err)
	}
}
