package launchapi

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/schedule"

	"research-desk/internal/home"
	"research-desk/internal/launch"
	"research-desk/internal/peer"
	"research-desk/internal/skillscripts"
	"research-desk/internal/testutil"
	"research-desk/internal/wire"
	"research-desk/internal/writer"

	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity"
	launchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/launch"
	launchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/launch/launch_v1connect"
)

// Handlers run over the testutil archive of real research-home excerpts; packet.py and Web
// Console sit behind seams the internal/launch tests cover. These tests pin
// the wire contract: codes, the messages read, and the automatic switch.

const prepared = "local-models-w1-20261111"

type packets struct{}

func (packets) Preview(context.Context, []byte) (*skillscripts.PacketResult, error) {
	return &skillscripts.PacketResult{OK: true}, nil
}

func (packets) Build(context.Context, []byte) (*skillscripts.PacketResult, error) {
	return nil, errors.New("packet.py: no python3 on PATH")
}

func (packets) Check(_ context.Context, id string) (*skillscripts.PacketResult, error) {
	return &skillscripts.PacketResult{OK: true, CommissionID: id}, nil
}

func newHandler(t *testing.T, automatic error) (*handler, string) {
	t.Helper()
	h := testutil.NewHome(t)
	research := h.Research
	clock := schedule.NewFake(time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC))
	reader := home.NewReader(home.Config{ResearchDir: research, CodexDir: h.Codex}, home.Deps{Clock: clock, Procs: home.FixedProcs{}})
	w := writer.New(research, h.State, testutil.EntryChars)
	t.Cleanup(func() { w.Close() })
	limits := &skillscripts.Limits{Path: "limits.json"}
	limits.Defaults.SupervisorModel = "gpt-5.5"
	limits.Models.SupervisorModel = []string{"gpt-5.5", "gpt-5.4"}
	limits.Packet.TopicsMax, limits.Packet.AllowanceHoursMin, limits.Packet.AllowanceHoursMax = 6, 1, 72
	limits.Packet.AllowanceHoursDefault, limits.Packet.OrderedWorkstreamsMax = 24, 4
	service := &launch.Service{
		Reader: reader, Writer: w, Packets: packets{}, Launcher: &launch.Launcher{}, Clock: clock, Logger: log.New(io.Discard, "", 0),
		Limits: func() (*skillscripts.Limits, error) { return limits, nil },
	}
	return NewHandler(Deps{ResearchDir: research, Service: service, Automatic: func(context.Context) (string, error) { return peer.AccessAvailability, automatic }, Logger: log.New(io.Discard, "", 0)}), research
}

// The access used is shown, and a refusal turns automatic launch off
// with the reason.
func TestOptionsShowTheWebConsoleAccessAndARefusal(t *testing.T) {
	h, _ := newHandler(t, nil)
	resp, err := h.GetLaunchOptions(context.Background(), connect.NewRequest(&launchv1.GetLaunchOptionsRequest{}))
	if err != nil || !resp.Msg.AutomaticAvailable || resp.Msg.WebConsoleAccess != "local availability policy (no desk credential)" ||
		resp.Msg.WebConsoleAccessKind != activityv1.WebConsoleAccess_WEB_CONSOLE_ACCESS_AVAILABILITY_POLICY {
		t.Fatalf("options = %+v %v", resp, err)
	}

	h, _ = newHandler(t, errors.New("web-console refused /web_console.v1.sessions.SessionsService/CreateSession: missing web-console:write"))
	resp, err = h.GetLaunchOptions(context.Background(), connect.NewRequest(&launchv1.GetLaunchOptionsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	m := resp.Msg
	if m.AutomaticAvailable || !strings.HasPrefix(m.AutomaticReason, "web-console refused") || !strings.HasSuffix(m.AutomaticReason, "launch by hand with the two messages") || m.DefaultSupervisorModel != "gpt-5.5" || len(m.SupervisorModels) != 2 {
		t.Fatalf("options = %+v", m)
	}
	if p := m.PacketLimits; p.GetTopicsMax() != 6 || p.GetAllowanceHoursMin() != 1 || p.GetAllowanceHoursMax() != 72 ||
		p.GetAllowanceHoursDefault() != 24 || p.GetOrderedWorkstreamsMax() != 4 {
		t.Errorf("the packet limits come from limits.json, so the form holds no copy: %+v", p)
	}
}

// [REQ:RD-P0-001]
func TestTheTwoLaunchMessagesAreARead(t *testing.T) {
	h, research := newHandler(t, nil)
	resp, err := h.GetLaunchMessages(context.Background(), connect.NewRequest(&launchv1.GetLaunchMessagesRequest{CommissionId: prepared}))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(research, "cohorts", prepared)
	stance, _ := os.ReadFile(filepath.Join(dir, home.StanceFile))
	if resp.Msg.Stance != string(stance) || resp.Msg.Kernel == "" || strings.ContainsAny(resp.Msg.Kernel, "\n") || resp.Msg.CharterPath != filepath.Join(dir, home.CharterFile) {
		t.Fatalf("messages = %+v", resp.Msg)
	}
	if _, err := os.Stat(filepath.Join(dir, home.LaunchFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading the messages wrote LAUNCH.json: %v", err)
	}
	if slices.Contains(OperatorProcedures, launchconnect.LaunchServiceGetLaunchMessagesProcedure) {
		t.Fatal("reading the messages is a read, open to every verified caller")
	}
}

func TestErrorsCarryCodesAClientCanActOn(t *testing.T) {
	h, _ := newHandler(t, nil)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		call func() error
		want connect.Code
	}{
		"preflight without a target": {func() error {
			_, err := h.Preflight(ctx, connect.NewRequest(&launchv1.PreflightRequest{}))
			return err
		}, connect.CodeInvalidArgument},
		"unknown commission": {func() error {
			_, err := h.GetLaunch(ctx, connect.NewRequest(&launchv1.GetLaunchRequest{CommissionId: "no-such-20261112"}))
			return err
		}, connect.CodeNotFound},
		"unspecified control": {func() error {
			_, err := h.Control(ctx, connect.NewRequest(&launchv1.ControlRequest{CommissionId: prepared}))
			return err
		}, connect.CodeInvalidArgument},
		"discard without a reason": {func() error {
			_, err := h.Control(ctx, connect.NewRequest(&launchv1.ControlRequest{CommissionId: prepared, Action: launchv1.ControlAction_CONTROL_ACTION_DISCARD}))
			return err
		}, connect.CodeFailedPrecondition},
		"pause a prepared commission": {func() error {
			_, err := h.Control(ctx, connect.NewRequest(&launchv1.ControlRequest{CommissionId: prepared, Action: launchv1.ControlAction_CONTROL_ACTION_PAUSE}))
			return err
		}, connect.CodeFailedPrecondition},
		"packet.py unavailable": {func() error {
			_, err := h.Build(ctx, connect.NewRequest(&launchv1.BuildRequest{Source: &launchv1.BuildRequest_SpecJson{SpecJson: `{"topics":["x"]}`}}))
			return err
		}, connect.CodeUnavailable},
	} {
		if got := connect.CodeOf(tc.call()); got != tc.want {
			t.Errorf("%s: code %v, want %v", name, got, tc.want)
		}
	}
}

func TestGetLaunchPublishesRetainedFailureEvidence(t *testing.T) {
	h, _ := newHandler(t, nil)
	target := "research-desk:commission/" + prepared
	if _, err := h.deps.Service.Writer.WriteLaunch(prepared, &home.LaunchRecord{
		Schema: home.LaunchSchema, CommissionID: prepared, LaunchedBy: "desk",
		Failed: &home.LaunchFailure{
			Step: launch.StepCreated, Reason: "Web Console unavailable",
			Cause: string(wire.InfrastructureFailure), Operation: "research.launch", Target: target,
		},
	}); err != nil {
		t.Fatal(err)
	}
	resp, err := h.GetLaunch(context.Background(), connect.NewRequest(&launchv1.GetLaunchRequest{CommissionId: prepared}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header().Get(wire.FailureCauseHeader) != string(wire.InfrastructureFailure) ||
		resp.Header().Get(wire.OperationHeader) != "research.launch" ||
		resp.Header().Get(wire.TargetHeader) != target {
		t.Fatalf("GetLaunch failure metadata = %v", resp.Header())
	}
}

func TestGetLaunchPublishesOnlyRetainedEffectAuthority(t *testing.T) {
	h, _ := newHandler(t, nil)
	at := h.deps.Service.Clock.Now()
	target := "research-desk:commission/" + prepared
	launch := &home.EffectAuthority{Source: "agent_provenance", ActorKind: "agent", ActorID: "run-launch",
		Operation: "research.launch", Target: target, GrantID: "launch-grant", CheckedAt: at}
	if _, err := h.deps.Service.Writer.WriteLaunch(prepared, &home.LaunchRecord{
		Schema: home.LaunchSchema, CommissionID: prepared, LaunchedBy: "desk", Authority: launch,
		Controls: []home.ControlEntry{
			{Action: "pause", At: at},
			{Action: "auto-pause", At: at, Authority: &home.EffectAuthority{Source: "desk_policy", Target: target, CheckedAt: at}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	resp, err := h.GetLaunch(context.Background(), connect.NewRequest(&launchv1.GetLaunchRequest{CommissionId: prepared}))
	if err != nil {
		t.Fatal(err)
	}
	got := resp.Msg.GetLaunch()
	a := got.GetAuthority()
	if a.GetSource() != launch.Source || a.GetActorKind() != launch.ActorKind || a.GetActorId() != launch.ActorID ||
		a.GetOperation() != launch.Operation || a.GetTarget() != target || a.GetGrantId() != launch.GrantID ||
		!a.GetCheckedAt().AsTime().Equal(at) {
		t.Fatalf("launch authority = %+v", a)
	}
	if got.Controls[0].GetAuthority() != nil || got.Controls[1].GetAuthority().GetSource() != "desk_policy" ||
		got.Controls[1].GetAuthority().GetActorId() != "" || got.Controls[1].GetAuthority().GetGrantId() != "" {
		t.Fatalf("control receipts = %+v", got.Controls)
	}
}

func TestPreflightKeepsPacketReadinessSeparateFromExactCallerAuthority(t *testing.T) {
	target := "research-desk:commission/" + prepared
	for _, tc := range []struct {
		name   string
		grant  string
		status string
		state  launchv1.LaunchAuthorityState
		cause  wire.FailureCause
	}{
		{"matching grant", target, provenance.VerificationVerified, launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_ADMITTED, ""},
		{"another target", "research-desk:commission/other", provenance.VerificationVerified, launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_DENIED, wire.OutsideScope},
		{"missing grant", "", provenance.VerificationVerified, launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_DENIED, wire.GrantRequired},
		{"unavailable verifier", target, provenance.VerificationUnavailable, launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_UNAVAILABLE, wire.AuthorityUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, research := newHandler(t, nil)
			p := identity.Principal{Kind: identity.ActorAgent, Subject: "run-7", Verified: true, Scopes: []string{"research-desk:write"}}
			if tc.grant != "" {
				p.Grant = &identity.OperationGrant{ID: "test", Approver: "operator", Operations: []string{"research.launch"}, Targets: []string{tc.grant}, ExpiresAt: time.Now().Add(time.Hour)}
			}
			ctx := identity.WithPrincipal(provenance.NewContext(context.Background(), provenance.Provenance{
				Actor: provenance.ActorAgent, RunID: "run-7", VerificationStatus: tc.status,
			}), p)
			effectChecks := 0
			h.deps.Service.Access = func(context.Context) (string, error) {
				effectChecks++
				return "", errors.New("planted Web Console failure before launch")
			}
			resp, err := h.Preflight(ctx, connect.NewRequest(&launchv1.PreflightRequest{
				Target: &launchv1.PreflightRequest_CommissionId{CommissionId: prepared},
			}))
			if err != nil {
				t.Fatal(err)
			}
			a := resp.Msg.GetLaunchAuthority()
			if !resp.Msg.GetLaunchable() || effectChecks != 0 || a.GetState() != tc.state ||
				a.GetOperation() != "research.launch" || a.GetTarget() != target ||
				a.GetCause() != string(tc.cause) || a.GetCheckedAt() == nil {
				t.Fatalf("preflight = %+v; effect checks = %d", resp.Msg, effectChecks)
			}
			_, err = h.Launch(ctx, connect.NewRequest(&launchv1.LaunchRequest{CommissionId: prepared}))
			var failure *connect.Error
			if !errors.As(err, &failure) {
				t.Fatalf("launch = %v, want refusal before any launch", err)
			}
			wantCause := tc.cause
			wantEffectChecks := 0
			if wantCause == "" {
				wantCause = wire.InfrastructureFailure
				wantEffectChecks = 1
			}
			if failure.Meta().Get(wire.FailureCauseHeader) != string(wantCause) || effectChecks != wantEffectChecks {
				t.Fatalf("launch = %v, effect checks = %d, want %q and %d", err, effectChecks, wantCause, wantEffectChecks)
			}
			if tc.cause == "" {
				p.Grant = nil
				ctx = identity.WithPrincipal(ctx, p)
				_, err = h.Launch(ctx, connect.NewRequest(&launchv1.LaunchRequest{CommissionId: prepared}))
				if !errors.As(err, &failure) || failure.Meta().Get(wire.FailureCauseHeader) != string(wire.GrantRequired) ||
					effectChecks != wantEffectChecks {
					t.Fatalf("launch reused stale authority: %v, effect checks = %d", err, effectChecks)
				}
			}
			if _, err := os.Stat(filepath.Join(research, "cohorts", prepared, home.LaunchFile)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("launch record unexpectedly exists: %v", err)
			}
		})
	}
}

func TestDraftPreflightHasNoExactTarget(t *testing.T) {
	h, _ := newHandler(t, nil)
	resp, err := h.Preflight(context.Background(), connect.NewRequest(&launchv1.PreflightRequest{
		Target: &launchv1.PreflightRequest_SpecJson{SpecJson: "{}"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if a := resp.Msg.GetLaunchAuthority(); a.GetState() != launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_NO_TARGET ||
		a.GetOperation() != "" || a.GetTarget() != "" || a.GetCheckedAt() != nil {
		t.Fatalf("draft authority = %+v", a)
	}
}

func TestManagedComparisonRegistrationRequiresExactLaunchAuthority(t *testing.T) {
	h, research := newHandler(t, nil)
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run-without-grant", Verified: true, Scopes: []string{"research-desk:write"}}
	ctx := identity.WithPrincipal(context.Background(), agent)
	_, err := h.RegisterManagedComparison(ctx, connect.NewRequest(&launchv1.RegisterManagedComparisonRequest{
		CommissionId: prepared, SpecJson: `{"windows":["` + prepared + `"]}`,
	}))
	if connect.CodeOf(err) != connect.CodePermissionDenied ||
		!strings.Contains(err.Error(), "--policy research-management --target research-desk:commission/"+prepared) {
		t.Fatalf("registration refusal = %v", err)
	}
	if _, err := os.Stat(filepath.Join(research, "cohorts", prepared, "MANAGED-PLAN.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unauthorized registration wrote a plan: %v", err)
	}
}

func TestNoLaunchTestHasRunYet(t *testing.T) {
	h, _ := newHandler(t, nil)
	resp, err := h.GetLaunchTest(context.Background(), connect.NewRequest(&launchv1.GetLaunchTestRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Msg.ReportPath != "" || resp.Msg.Running {
		t.Fatalf("report = %+v", resp.Msg)
	}
}

// The two choice lists carry the spec's and LAUNCH.json's names; a
// commission named in both is refused with a code before anything is read,
// built or launched.
func TestAChoiceInBothListsIsRefusedBeforeAnyEffect(t *testing.T) {
	ch, err := choices([]string{"programme-four-20261110"}, []string{"programme-three-20261111"}, true)
	if err != nil || ch.Resolutions["programme-four-20261110"] != launch.Supersede || ch.Resolutions["programme-three-20261111"] != launch.RunAlongside || !ch.AssertNeverStarted {
		t.Fatalf("choices = %+v %v", ch, err)
	}
	h, research := newHandler(t, nil)
	ctx := context.Background()
	both := []string{"programme-four-20261110"}
	for name, call := range map[string]func() error{
		"preflight": func() error {
			_, err := h.Preflight(ctx, connect.NewRequest(&launchv1.PreflightRequest{Target: &launchv1.PreflightRequest_CommissionId{CommissionId: prepared}, Supersedes: both, RunAlongside: both}))
			return err
		},
		"build": func() error {
			// packet.py is unavailable here, so reaching it would say Unavailable.
			_, err := h.Build(ctx, connect.NewRequest(&launchv1.BuildRequest{Source: &launchv1.BuildRequest_SpecJson{SpecJson: `{"topics":["x"]}`}, Supersedes: both, RunAlongside: both}))
			return err
		},
		"launch": func() error {
			_, err := h.Launch(ctx, connect.NewRequest(&launchv1.LaunchRequest{CommissionId: prepared, Supersedes: both, RunAlongside: both}))
			return err
		},
	} {
		err := call()
		if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "named in both supersedes and run_alongside") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(research, "cohorts", prepared, home.LaunchFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused launch wrote LAUNCH.json: %v", err)
	}
}

func TestPacketWarningsStaySeparateFromErrors(t *testing.T) {
	result := packet(launch.Preflight{ManagerRuntime: "agent-manager", ManagerRunner: "opencode", Packet: &skillscripts.PacketResult{OK: true, Warnings: []skillscripts.PacketError{{Code: "collector_failed", Message: "unavailable"}}}})
	if !result.Ok || len(result.Errors) != 0 || len(result.Warnings) != 1 || result.Warnings[0].Message != "unavailable" || result.Warnings[0].Code != "collector_failed" {
		t.Fatalf("lost nonblocking observation: %v", result)
	}
}

func TestManagerRouteFollowsPacketAndReceipt(t *testing.T) {
	h, _ := newHandler(t, nil)
	for _, tc := range []struct {
		runtime, runner string
		route           launchv1.ManagerRoute
	}{
		{"", "", launchv1.ManagerRoute_MANAGER_ROUTE_WEB_CONSOLE},
		{"agent-manager", "", launchv1.ManagerRoute_MANAGER_ROUTE_MANAGED_CODEX},
		{"agent-manager", "opencode", launchv1.ManagerRoute_MANAGER_ROUTE_MANAGED_OPENCODE},
		{"agent-manager", "other", launchv1.ManagerRoute_MANAGER_ROUTE_UNSPECIFIED},
	} {
		p := packet(launch.Preflight{ManagerRuntime: tc.runtime, ManagerRunner: tc.runner, Packet: &skillscripts.PacketResult{OK: true}})
		record := h.record(prepared, &home.LaunchRecord{ManagerRuntime: tc.runtime, ManagerRunner: tc.runner, ManagedRunID: "run", ManagedSessionID: "session", GoalDelivery: "prompt_carried"}, false)
		if p.ManagerRoute != tc.route || record.ManagerRoute != tc.route || record.ManagedRunId != "run" || record.ManagedSessionId != "session" || record.GoalDelivery != "prompt_carried" {
			t.Fatalf("%+v %v", tc, record)
		}
	}
}
