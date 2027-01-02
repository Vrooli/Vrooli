package launch

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"research-desk/internal/home"
	"research-desk/internal/skillscripts"
)

// Exercise the Python reader against the actual records written by the Desk,
// including the original authority retained after a lost reply.
func checkManagedGoalReader(t *testing.T, dir string, now time.Time, want bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const read = `
from pathlib import Path
import sys
sys.path.insert(0, str(Path("../../../skills/research-coordination/scripts").resolve()))
import closeout
folder = Path(sys.argv[1])
packet, _ = closeout.read_record(folder / "PACKET.json")
record, _ = closeout.read_record(folder / "LAUNCH.json")
step = closeout.managed_goal_step(record, folder.name, packet["spec"].get("manager_runner", ""),
                                  now=closeout.stamp(sys.argv[2]))
print("verified" if step else "unverified")
`
	out, err := exec.CommandContext(ctx, "python3", "-I", "-c", read, dir, now.UTC().Format(time.RFC3339Nano)).CombinedOutput()
	expected := "unverified"
	if want {
		expected = "verified"
	}
	if err != nil || strings.TrimSpace(string(out)) != expected {
		t.Fatalf("managed goal reader expected %s, got %s (%v)", expected, out, err)
	}
}

func TestManagedLaunchRecoversLostReplyFromOriginalOwnerCheck(t *testing.T) {
	r := newRig(t)
	clock := r.service.Clock.(*schedule.Fake)
	dir := filepath.Join(r.research, "cohorts", prepared)
	packet := managedTestPacket(prepared)
	if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", Verified: true,
		Source: identity.SourceScenarioAuthenticator, ExpiresAt: clock.Now().Add(time.Hour),
	})
	var original ManagedReceipt
	nativeLaunches := 0
	r.service.ManagedLauncher = testManagedLauncher(func(ctx context.Context, req ManagedRequest, check func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
		peer := identity.Principal{Kind: identity.ActorService, Subject: "agent-manager-research-desk",
			Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:research-desk",
			Verified: true, Scopes: []string{"research-desk:read"}, ExpiresAt: clock.Now().Add(time.Hour)}
		proof, err := check(identity.WithPrincipal(ctx, peer), req)
		if err != nil {
			return ManagedReceipt{}, err
		}
		if nativeLaunches == 0 {
			nativeLaunches++
			original = ManagedReceipt{ManagedRequest: req, RunID: "manager-run", SessionID: "native-session",
				ThreadID: "native-thread", AcceptedAt: proof.CheckedAt, GoalVerifiedAt: proof.CheckedAt}
			return ManagedReceipt{}, errors.New("simulated loss of accepted native receipt")
		}
		return original, nil
	})
	if _, err := r.service.Launch(ctx, prepared, Choices{}); err != nil {
		t.Fatal(err)
	}
	r.wait(t, prepared)
	before := r.launchFile(t, prepared)
	checkManagedGoalReader(t, dir, r.service.Clock.Now(), false)
	if before.Failed == nil || len(before.ManagedChecks) != 1 || before.Authority != nil || before.ManagedRunID != "" {
		t.Fatalf("lost-reply record = %+v", before)
	}
	clock.Advance(time.Second)
	other := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "another-operator", Verified: true,
		Source: identity.SourceScenarioAuthenticator, ExpiresAt: clock.Now().Add(time.Hour),
	})
	if _, err := r.service.Control(other, prepared, ActRetryGoal, ""); !errors.Is(err, home.ErrUnavailable) {
		t.Fatalf("a different actor recovered the original receipt: %v", err)
	}
	clock.Advance(time.Second)
	out, err := r.service.Control(ctx, prepared, ActRetryGoal, "")
	if err != nil {
		t.Fatal(err)
	}
	got := r.launchFile(t, prepared)
	checkManagedGoalReader(t, dir, r.service.Clock.Now(), true)
	if nativeLaunches != 1 || got.Failed != nil || len(got.Steps) != 2 || got.Steps[0].Step != StepGoalSent || !got.Steps[0].At.Equal(original.AcceptedAt) || got.ManagedRunID != original.RunID || out.Record.ThreadID != original.ThreadID ||
		got.Authority == nil || !got.Authority.CheckedAt.Equal(original.AcceptedAt) || len(got.ManagedChecks) != 3 ||
		len(got.Controls) != 1 || got.Controls[0].Action != ActRetryGoal {
		t.Fatalf("recovered launch = %+v, native launches = %d", got, nativeLaunches)
	}
	if len(r.codex.created) != 0 || len(r.codex.typed()) != 0 {
		t.Fatal("managed recovery reached the attached terminal")
	}
}

type testManagedLauncher func(context.Context, ManagedRequest, func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error)

func (testManagedLauncher) ReadyFor(context.Context, string, string) error { return nil }

func (f testManagedLauncher) Run(ctx context.Context, req ManagedRequest, check func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
	return f(ctx, req, check)
}

func TestManagedLaunchRechecksOwnerAndRecordsOnlyExactGoal(t *testing.T) {
	for _, tc := range []string{"exact", "opencode", "opencode-native-receipt", "foreign-peer", "expired-peer", "wrong-revision", "changed-packet", "revoked", "wrong-receipt"} {
		t.Run(tc, func(t *testing.T) {
			r := newRig(t)
			dir := filepath.Join(r.research, "cohorts", prepared)
			packet := managedTestPacket(prepared)
			if strings.HasPrefix(tc, "opencode") {
				packet = strings.Replace(packet, `"manager_runtime"`, `"manager_runner":"opencode","allowance_hours":12,"manager_runtime"`, 1)
			}
			if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet), 0o600); err != nil {
				t.Fatal(err)
			}
			now := r.service.Clock.Now().UTC()
			ctx := identity.WithPrincipal(context.Background(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "operator", Verified: true,
				Source: identity.SourceScenarioAuthenticator, ExpiresAt: now.Add(time.Hour),
			})
			if tc == "revoked" {
				ctx = identity.WithPrincipal(context.Background(), identity.Principal{
					Kind: identity.ActorAgent, Subject: "acting-agent", Verified: true, Source: identity.SourceAgentProvenance,
					Scopes: []string{"research-desk:write"}, ExpiresAt: now.Add(time.Hour),
					Grant: &identity.OperationGrant{
						ID: "launch-grant", Approver: "operator", Operations: []string{"research.launch"},
						Targets: []string{"research-desk:commission/" + prepared}, ExpiresAt: now.Add(time.Hour),
					},
				})
				checks := 0
				ctx = authn.WithRequestOperationAuthority(ctx, operationAuthorityFunc(func(context.Context, identity.Principal, string, string, string) error {
					checks++
					if checks > 2 {
						return authn.ErrOperation
					}
					return nil
				}))
			}
			r.service.ManagedLauncher = testManagedLauncher(func(ctx context.Context, req ManagedRequest, check func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
				peer := identity.Principal{Kind: identity.ActorService, Subject: "agent-manager-research-desk",
					Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:research-desk",
					Verified: true, Scopes: []string{"research-desk:read"}, ExpiresAt: now.Add(time.Hour)}
				switch tc {
				case "foreign-peer":
					peer.Subject = "foreign"
				case "expired-peer":
					peer.ExpiresAt = now
				case "wrong-revision":
					req.Revision = strings.Repeat("0", 64)
				case "changed-packet":
					if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet+"\n"), 0o600); err != nil {
						return ManagedReceipt{}, err
					}
				}
				proof, err := check(identity.WithPrincipal(ctx, peer), req)
				if err != nil {
					return ManagedReceipt{}, err
				}
				if proof.ManagedRequest != req || proof.OwnerSubject != "operator" || proof.Target != "research-desk:commission/"+prepared ||
					proof.Stance == "" || proof.Kernel == "" || proof.ManagerRuntime != agentManagerRuntime || !proof.ExpiresAt.After(now) {
					return ManagedReceipt{}, fmt.Errorf("unexpected approval: %+v", proof)
				}
				if req.Runner == "opencode" && proof.AllowanceHours != 12 {
					t.Fatalf("lost Desk allowance: %d", proof.AllowanceHours)
				}
				if len(proof.AdmissionContracts) != 1 {
					return ManagedReceipt{}, fmt.Errorf("unexpected admission contracts: %+v", proof.AdmissionContracts)
				}
				snapshot, decodeErr := base64.StdEncoding.DecodeString(proof.AdmissionContracts[0].JSONSnapshotBase64)
				if decodeErr != nil || proof.AdmissionContracts[0].ContractID != "research:research-supervision:RS1" ||
					string(snapshot) != `{"sample":"frozen"}` {
					return ManagedReceipt{}, fmt.Errorf("unexpected admission contracts: %+v", proof.AdmissionContracts)
				}
				if tc == "opencode" {
					return ManagedReceipt{ManagedRequest: req, RunID: "managed-run", GoalDelivery: "prompt_carried", SessionID: "ses_codec", GoalVerifiedAt: now, AcceptedAt: proof.CheckedAt}, nil
				}
				if tc == "wrong-receipt" {
					req.CommissionID = "another-commission"
				}
				return ManagedReceipt{ManagedRequest: req, RunID: "managed-run", SessionID: "native-session", ThreadID: "native-thread", GoalVerifiedAt: now, AcceptedAt: proof.CheckedAt}, nil
			})
			if tc == "opencode" {
				pre, err := r.service.PreflightCommission(ctx, prepared, Choices{})
				if err != nil || pre.ManagerRuntime != agentManagerRuntime || pre.ManagerRunner != "opencode" {
					t.Fatalf("preflight route %q/%q: %v", pre.ManagerRuntime, pre.ManagerRunner, err)
				}
				msg, err := r.service.Messages(ctx, prepared)
				if err != nil || msg.ManagerRuntime != pre.ManagerRuntime || msg.ManagerRunner != pre.ManagerRunner {
					t.Fatalf("message route %q/%q: %v", msg.ManagerRuntime, msg.ManagerRunner, err)
				}
			}
			if _, err := r.service.Launch(ctx, prepared, Choices{}); err != nil {
				t.Fatal(err)
			}
			r.wait(t, prepared)
			record := r.launchFile(t, prepared)
			checkManagedGoalReader(t, dir, r.service.Clock.Now(), tc == "opencode" || tc == "exact")
			if tc == "opencode" {
				if record.Failed != nil || record.ManagerRunner != "opencode" || record.ManagedRunID != "managed-run" || record.GoalDelivery != "prompt_carried" || record.ManagedSessionID != "ses_codec" || record.WebConsoleSessionID != "" || record.ThreadID != "" || record.Authority == nil || !hasLaunchStep(record.Steps, StepGoalVerified) {
					t.Fatalf("engine launch = %+v", record)
				}
			} else if tc == "exact" {
				if record.Failed != nil || record.ManagedRunID != "managed-run" || record.ThreadID != "native-thread" ||
					record.Authority == nil || !hasLaunchStep(record.Steps, StepGoalVerified) {
					t.Fatalf("bound record = %+v", record)
				}
			} else {
				if record.Failed == nil || record.ManagedRunID != "" || hasLaunchStep(record.Steps, StepGoalVerified) {
					t.Fatalf("invalid callback or receipt produced a bound launch: %+v", record)
				}
				if tc == "revoked" && record.Failed.Cause != "outside_scope" {
					t.Fatalf("revocation was not reported as a scope refusal: %+v", record.Failed)
				}
			}
			if len(r.codex.created) != 0 || len(r.codex.typed()) != 0 {
				t.Fatal("managed launch reached the attached terminal")
			}
		})
	}
}

func TestManagedPacketDoesNotFallBackToAttachedLaunch(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	dir := filepath.Join(r.research, "cohorts", prepared)
	packet := managedTestPacket(prepared)
	if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	view, err := r.service.PreflightCommission(ctx, prepared, Choices{})
	if err != nil || view.Launchable() || len(view.Blockers) == 0 ||
		!strings.Contains(strings.Join(view.Blockers, "\n"), "manager runtime \"agent-manager\" is unavailable") {
		t.Fatalf("preflight = %+v, %v", view, err)
	}
	if _, err := r.service.Launch(ctx, prepared, Choices{}); !errors.Is(err, home.ErrUnavailable) {
		t.Fatalf("launch error = %v, want unavailable", err)
	}
	if _, err := os.Stat(filepath.Join(dir, home.LaunchFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unavailable managed launch left a receipt: %v", err)
	}
	if len(r.codex.created) != 0 || len(r.codex.typed()) != 0 {
		t.Fatal("managed launch reached the attached terminal")
	}
}

func TestManagedLaunchRefusesPacketWithoutResultContractsBeforeDispatch(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.research, "cohorts", prepared)
	packet := fmt.Sprintf(`{"schema":%q,"commission_id":%q,"spec":{"manager_runtime":"agent-manager"}}`, home.PacketSchema, prepared)
	if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	now := r.service.Clock.Now().UTC()
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", Verified: true,
		Source: identity.SourceScenarioAuthenticator, ExpiresAt: now.Add(time.Hour),
	})
	dispatches := 0
	r.service.ManagedLauncher = testManagedLauncher(func(context.Context, ManagedRequest, func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
		dispatches++
		return ManagedReceipt{}, nil
	})
	if _, err := r.service.Launch(ctx, prepared, Choices{}); err != nil {
		t.Fatal(err)
	}
	r.wait(t, prepared)
	record := r.launchFile(t, prepared)
	if dispatches != 0 || record.Failed == nil || record.ManagedRunID != "" || hasLaunchStep(record.Steps, StepGoalVerified) {
		t.Fatalf("managed launch without contracts was dispatched or bound: dispatches=%d record=%+v", dispatches, record)
	}
}

func managedTestPacket(commissionID string) string {
	return fmt.Sprintf(`{"schema":%q,"commission_id":%q,"spec":{"manager_runtime":"agent-manager"},"plan":{"rows":[{"topic":"research-supervision","ws":"RS1","result_contract":{"sample":"frozen"}}],"carried":[]}}`, home.PacketSchema, commissionID)
}

type testManagedComparisonVerifier struct {
	calls int
	plan  *skillscripts.ManagedComparisonVerification
	err   error
}

func (v *testManagedComparisonVerifier) Verify(_ context.Context, id string) (*skillscripts.ManagedComparisonVerification, error) {
	v.calls++
	if v.plan != nil && v.plan.CommissionID != id {
		return nil, errors.New("wrong commission")
	}
	return v.plan, v.err
}

func TestManagedPilotAdmissionVerifiesOnlyExplicitlyRegisteredPlan(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.research, "cohorts", prepared)
	packet := managedTestPacket(prepared)
	if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	now := r.service.Clock.Now().UTC()
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", Verified: true,
		Source: identity.SourceScenarioAuthenticator, ExpiresAt: now.Add(time.Hour),
	})
	verifier := &testManagedComparisonVerifier{plan: &skillscripts.ManagedComparisonVerification{
		CommissionID: prepared, RegisteredAt: now.Format(time.RFC3339),
		RegistrationSHA256: strings.Repeat("a", 64), PacketSHA256: strings.Repeat("b", 64),
		ProtocolSHA256: strings.Repeat("c", 64),
	}}
	r.service.ManagedComparisonVerifier = verifier
	// An ordinary managed launch has no retained plan and remains on its old path.
	if optedIn, err := r.service.verifyManagedPilot(ctx, prepared, dir, agentManagerRuntime); err != nil || optedIn || verifier.calls != 0 {
		t.Fatalf("unregistered commission opted in: optedIn=%v calls=%d err=%v", optedIn, verifier.calls, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MANAGED-PLAN.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if optedIn, err := r.service.verifyManagedPilot(ctx, prepared, dir, ""); !errors.Is(err, home.ErrRefused) || optedIn {
		t.Fatalf("pilot plan bypassed managed admission: optedIn=%v err=%v", optedIn, err)
	}
	if optedIn, err := r.service.verifyManagedPilot(ctx, prepared, dir, agentManagerRuntime); err != nil || !optedIn || verifier.calls != 1 {
		t.Fatalf("verified pilot admission: optedIn=%v calls=%d err=%v", optedIn, verifier.calls, err)
	}
	verifier.err = errors.New("retained hash mismatch")
	if optedIn, err := r.service.verifyManagedPilot(ctx, prepared, dir, agentManagerRuntime); !errors.Is(err, home.ErrRefused) || optedIn {
		t.Fatalf("changed plan was admitted: optedIn=%v err=%v", optedIn, err)
	}
}

func TestManagedPilotHashFailureStopsLaunchAdmissionBeforeLaunchRecord(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.research, "cohorts", prepared)
	packet := managedTestPacket(prepared)
	if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MANAGED-PLAN.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.service.ManagedLauncher = testManagedLauncher(func(context.Context, ManagedRequest, func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
		return ManagedReceipt{}, errors.New("must not dispatch before plan verification")
	})
	r.service.ManagedComparisonVerifier = &testManagedComparisonVerifier{err: errors.New("retained hash mismatch")}
	now := r.service.Clock.Now()
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", Verified: true,
		Source: identity.SourceScenarioAuthenticator, ExpiresAt: now.Add(time.Hour),
	})
	if _, err := r.service.Launch(ctx, prepared, Choices{}); !errors.Is(err, home.ErrRefused) || !strings.Contains(err.Error(), "plan verification failed") {
		t.Fatalf("launch with changed registered plan = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, home.LaunchFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plan verification failure left a launch record: %v", err)
	}
}

func TestUnconfirmedEngineSessionCannotGoQuietOrBeSuperseded(t *testing.T) {
	now := time.Now()
	c := &home.Commission{ID: "previous", State: home.StateUnknown, Launch: &home.LaunchRecord{ManagerRunner: "opencode", ManagerRuntime: agentManagerRuntime, ManagedRunID: "exact"}}
	c.LastWrite.Value = now.Add(-365 * 24 * time.Hour)
	c.LastWrite.Known = true
	v := Verdict{}
	v.judgeOpen(c, now, "")
	if !v.Blocks || v.Quiet || v.Recommended == Supersede {
		t.Fatalf("unconfirmed manager silently cleared: %+v", v)
	}
	s := &Service{}
	if _, err := s.supersessions(context.Background(), &home.Snapshot{Commissions: []*home.Commission{c}, Now: now}, []string{c.ID}); !errors.Is(err, home.ErrUnavailable) {
		t.Fatalf("supersede = %v", err)
	}
}

func TestManagedRetryRequiresCompletedSupersessions(t *testing.T) {
	r := newRig(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: identity.SourceScenarioAuthenticator, ExpiresAt: r.service.Clock.Now().Add(time.Hour),
	})
	dir := filepath.Join(r.research, "cohorts", prepared)
	if err := os.WriteFile(filepath.Join(dir, home.PacketFile), []byte(managedTestPacket(prepared)), 0600); err != nil {
		t.Fatal(err)
	}
	inputs, err := readLaunchInputs(dir)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	reached := errors.New("dispatcher reached")
	r.service.ManagedLauncher = testManagedLauncher(func(context.Context, ManagedRequest, func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
		calls++
		return ManagedReceipt{}, reached
	})
	step := StepSupersede
	prior := handRun
	r.reader.tweaks[prepared] = func(c *home.Commission) {
		c.Launch = &home.LaunchRecord{Schema: home.LaunchSchema, CommissionID: prepared, LaunchedBy: "desk", ManagerRuntime: agentManagerRuntime, InputRevision: inputs.revision, Failed: &home.LaunchFailure{Step: step, Reason: "interrupted"}, Supersedes: []string{prior}}
	}
	old := &home.LaunchRecord{CommissionID: handRun}
	r.reader.tweaks[handRun] = func(c *home.Commission) { c.Launch = old }
	refuse := func() {
		t.Helper()
		if _, err := r.service.Control(ctx, prepared, ActRetryGoal, ""); !errors.Is(err, home.ErrRefused) || calls != 0 {
			t.Fatalf("unsafe dispatch at %s with predecessor %+v: calls=%d err=%v", step, old, calls, err)
		}
	}
	refuse()
	// Restart can only infer the managed verification step from an empty step list.
	step = StepGoalVerified
	refuse()
	old.Discarded = &home.Discard{At: r.service.Clock.Now()}
	old.SupersededBy = "different"
	refuse()
	old.SupersededBy = prepared
	prior = "missing"
	refuse()
	prior = handRun
	if _, err := r.service.Control(ctx, prepared, ActRetryGoal, ""); !errors.Is(err, reached) || calls != 1 {
		t.Fatalf("completed replacement: calls=%d err=%v", calls, err)
	}
}

func TestManagedRestartDistinguishesReplacementFromLostReceipt(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(fmt.Sprintf("complete=%t", complete), func(t *testing.T) {
			r := newRig(t)
			r.reader.tweaks[prepared] = func(c *home.Commission) {
				c.Launch = &home.LaunchRecord{Schema: home.LaunchSchema, CommissionID: prepared, LaunchedBy: "desk", ManagerRuntime: agentManagerRuntime, ManagerRunner: "opencode", Supersedes: []string{handRun}}
			}
			if complete {
				r.reader.tweaks[handRun] = func(c *home.Commission) {
					c.Launch = &home.LaunchRecord{CommissionID: handRun, SupersededBy: prepared, Discarded: &home.Discard{At: r.service.Clock.Now()}}
				}
			}
			if err := r.service.MarkInterrupted(context.Background()); err != nil {
				t.Fatal(err)
			}
			failure := r.launchFile(t, prepared).Failed
			if failure == nil || (complete && failure.Step != StepGoalVerified) || (!complete && (failure.Step != StepSupersede || !strings.Contains(failure.Reason, handRun))) {
				t.Fatalf("wrong restart classification: %+v", failure)
			}
		})
	}
}
