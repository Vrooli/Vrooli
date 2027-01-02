package launch

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"

	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity"
	launchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/launch"
	launchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/launch/launch_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/shared"
)

func TestManifestCoversLaunchService(t *testing.T) {
	cliapp.RequireProtoServiceCoverage(t, cliapptest.ReadManifest(t), launchv1.File_research_desk_v1_launch_launch_proto, "LaunchService")
}

type service struct {
	launchconnect.UnimplementedLaunchServiceHandler
	preflight *launchv1.PreflightRequest
	build     *launchv1.BuildRequest
	managed   *launchv1.RegisterManagedComparisonRequest
	control   *launchv1.ControlRequest
	launch    *launchv1.LaunchRequest
	err       error
}

func (s *service) Launch(_ context.Context, req *connect.Request[launchv1.LaunchRequest]) (*connect.Response[launchv1.LaunchResponse], error) {
	s.launch = req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&launchv1.LaunchResponse{Launch: &launchv1.LaunchRecord{CommissionId: req.Msg.CommissionId, Supersedes: []string{"programme-three-20261111"}}}), nil
}

func (s *service) Preflight(_ context.Context, req *connect.Request[launchv1.PreflightRequest]) (*connect.Response[launchv1.PreflightResponse], error) {
	s.preflight = req.Msg
	return connect.NewResponse(&launchv1.PreflightResponse{
		Blockers: []string{"niche-book-production: programme-three-20261111 live; the launch is refused unless this commission is in run_alongside"},
		Topics: []*launchv1.TopicVerdict{{
			Topic: "niche-book-production", CommissionId: "programme-three-20261111", State: "live", Blocks: true, Message: "live",
			Choices: []launchv1.Resolution{launchv1.Resolution_RESOLUTION_SUPERSEDE, launchv1.Resolution_RESOLUTION_RUN_ALONGSIDE}, RecommendedReason: "it is live: the operator chooses",
		}},
	}), nil
}

func (s *service) Build(_ context.Context, req *connect.Request[launchv1.BuildRequest]) (*connect.Response[launchv1.BuildResponse], error) {
	s.build = req.Msg
	return connect.NewResponse(&launchv1.BuildResponse{Packet: &launchv1.PacketResult{Ok: true, Written: true, CommissionId: "programme-five-20261112", Folder: "/r/cohorts/programme-five-20261112"}}), nil
}

func (s *service) RegisterManagedComparison(_ context.Context, req *connect.Request[launchv1.RegisterManagedComparisonRequest]) (*connect.Response[launchv1.RegisterManagedComparisonResponse], error) {
	s.managed = req.Msg
	return connect.NewResponse(&launchv1.RegisterManagedComparisonResponse{
		CommissionId: req.Msg.CommissionId, PlanPath: "/r/cohorts/managed-window/MANAGED-PLAN.json",
		RegisteredAt: "2026-12-07T12:00:00Z", RegistrationSha256: strings.Repeat("a", 64),
		Authority: &launchv1.EffectAuthority{Operation: "research.launch", Target: "research-desk:commission/managed-window", GrantId: "launch-grant"},
	}), nil
}

func (s *service) Control(_ context.Context, req *connect.Request[launchv1.ControlRequest]) (*connect.Response[launchv1.ControlResponse], error) {
	s.control = req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&launchv1.ControlResponse{GoalStatus: "paused", Message: "pause done; goal paused", Launch: &launchv1.LaunchRecord{Path: "/r/LAUNCH.json"}}), nil
}

func TestLaunchAndControlReturnOwnerFailureEvidenceInJSON(t *testing.T) {
	refusal := connect.NewError(connect.CodeUnavailable, errors.New("authority verifier unavailable"))
	refusal.Meta().Set("Research-Desk-Failure-Cause", "authority_unavailable")
	refusal.Meta().Set("Research-Desk-Operation", "research.control")
	refusal.Meta().Set("Research-Desk-Target", "research-desk:commission/one")
	for _, args := range [][]string{{"launch", "one"}, {"control", "one", "retry-goal"}} {
		t.Run(args[0], func(t *testing.T) {
			cmd, core := command(t, &service{err: refusal}, args[0])
			out, err := cliapptest.RunCommand(t, cmd, core, append(args[1:], "--json")...)
			require.ErrorContains(t, err, "authority verifier unavailable")
			require.JSONEq(t, `{"operation_failure":{"cause":"authority_unavailable","operation":"research.control","target":"research-desk:commission/one"}}`, out)
			out, err = cliapptest.RunCommand(t, cmd, core, args[1:]...)
			require.ErrorContains(t, err, "authority verifier unavailable")
			require.Empty(t, out)
		})
	}
}

func command(t *testing.T, svc *service, name string) (cliapp.Command, *cliapp.ScenarioApp) {
	t.Helper()
	path, handler := launchconnect.NewLaunchServiceHandler(svc)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	for _, cmd := range group.Commands {
		if cmd.Name == name {
			return cmd, core
		}
	}
	t.Fatalf("no command %q", name)
	return cliapp.Command{}, nil
}

func TestPreflightSendsAFileAsASpecAndAWordAsACommission(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "preflight")
	spec := filepath.Join(t.TempDir(), "spec.json")
	require.NoError(t, os.WriteFile(spec, []byte(`{"topics":["niche-book-production"]}`), 0o644))
	out, err := cliapptest.RunCommand(t, cmd, core, spec)
	require.NoError(t, err)
	require.Equal(t, `{"topics":["niche-book-production"]}`, svc.preflight.GetSpecJson())
	require.Contains(t, out, "Packet blocked (1 blocker(s))")
	require.Contains(t, out, "BLOCK niche-book-production · programme-three-20261111 (live)")

	require.Contains(t, out, "choose --supersede programme-three-20261111 or --alongside programme-three-20261111; recommended: none: it is live: the operator chooses")

	_, err = cliapptest.RunCommand(t, cmd, core, "local-models-w1-20261111", "--alongside", "programme-three-20261111", "--assert-never-started")
	require.NoError(t, err)
	require.Equal(t, "local-models-w1-20261111", svc.preflight.GetCommissionId())
	require.True(t, svc.preflight.AssertNeverStarted)
	require.Equal(t, []string{"programme-three-20261111"}, svc.preflight.RunAlongside)
	require.Empty(t, svc.preflight.Supersedes)

	// --spec-file is the named form of a spec, as program callers send it.
	_, err = cliapptest.RunCommand(t, cmd, core, "--spec-file", spec)
	require.NoError(t, err)
	require.Equal(t, `{"topics":["niche-book-production"]}`, svc.preflight.GetSpecJson())
	_, err = cliapptest.RunCommand(t, cmd, core, "local-models-w1-20261111", "--spec-file", spec)
	require.ErrorContains(t, err, "not both")
	_, err = cliapptest.RunCommand(t, cmd, core)
	require.ErrorContains(t, err, "give a prepared commission")
}

// The launch request carries each blocker's choice and the
// operator's assertion.
func TestLaunchCarriesChoicesAndTheAssertion(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "launch")
	out, err := cliapptest.RunCommand(t, cmd, core, "local-models-w1-20261111", "--supersede", "programme-three-20261111, programme-four-20261110")
	require.NoError(t, err)
	require.Equal(t, []string{"programme-three-20261111", "programme-four-20261110"}, svc.launch.Supersedes)
	require.Empty(t, svc.launch.RunAlongside)
	require.False(t, svc.launch.AssertNeverStarted)
	require.Contains(t, out, "It supersedes programme-three-20261111")

	// Both lists go as given; the API refuses a commission named in both.
	_, err = cliapptest.RunCommand(t, cmd, core, "x", "--supersede", "a", "--alongside", "a")
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, svc.launch.Supersedes)
	require.Equal(t, []string{"a"}, svc.launch.RunAlongside)
}

func TestRelaunchAndBuildUseTheirSources(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "build")
	out, err := cliapptest.RunCommand(t, cmd, core, "--relaunch-of", "programme-four-20261110")
	require.NoError(t, err)
	require.Equal(t, "programme-four-20261110", svc.build.GetRelaunchOf())
	require.Contains(t, out, "Wrote /r/cohorts/programme-five-20261112.")

	_, err = cliapptest.RunCommand(t, cmd, core, filepath.Join(t.TempDir(), "missing.json"))
	require.ErrorContains(t, err, "FILE-CONTRACT.md §2")
}

func TestManagedComparisonRegistrationUsesTheAuthorizedServiceOperation(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "register-managed-comparison")
	spec := filepath.Join(t.TempDir(), "comparison.json")
	contents := `{"windows":["managed-window"],"pairs":[]}`
	require.NoError(t, os.WriteFile(spec, []byte(contents), 0o600))
	out, err := cliapptest.RunCommand(t, cmd, core, "managed-window", spec)
	require.NoError(t, err)
	require.Equal(t, "managed-window", svc.managed.GetCommissionId())
	require.Equal(t, contents, svc.managed.GetSpecJson())
	require.Contains(t, out, "Managed comparison plan locked for managed-window")
	require.Contains(t, out, "research.launch on research-desk:commission/managed-window")
	require.Contains(t, out, strings.Repeat("a", 64))
}

// [REQ:RD-P0-012]
func TestControlWordsAndWindDown(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "control")
	out, err := cliapptest.RunCommand(t, cmd, core, "programme-four-20261110", "pause")
	require.NoError(t, err)
	require.Equal(t, launchv1.ControlAction_CONTROL_ACTION_PAUSE, svc.control.Action)
	require.Contains(t, out, "pause done; goal paused.")

	_, err = cliapptest.RunCommand(t, cmd, core, "programme-four-20261110", "discard", "--reason", " Bad start. ")
	require.NoError(t, err)
	require.Equal(t, "Bad start.", svc.control.Reason)

	_, err = cliapptest.RunCommand(t, cmd, core, "programme-four-20261110", "wind-down")
	require.ErrorContains(t, err, "say <commission-id> wind-down")
}

func TestAutomaticLaunchLineFollowsTheAccessKind(t *testing.T) {
	line := func(kind activityv1.WebConsoleAccess) string {
		r := optionsReport(nil, &launchv1.GetLaunchOptionsResponse{AutomaticAvailable: true, WebConsoleAccessKind: kind})
		return r.Summary[0]
	}
	require.Contains(t, line(activityv1.WebConsoleAccess_WEB_CONSOLE_ACCESS_SERVICE_CREDENTIAL), "service credential")
	policy := line(activityv1.WebConsoleAccess_WEB_CONSOLE_ACCESS_AVAILABILITY_POLICY)
	require.Contains(t, policy, "having no credential")
	require.NotContains(t, policy, "with a credential")
	off := optionsReport(nil, &launchv1.GetLaunchOptionsResponse{AutomaticReason: "Web Console is not running"})
	require.Equal(t, "Automatic launch unavailable: Web Console is not running.", off.Summary[0])
}

func TestPreflightPrintsOwnerReadingAndThePacketsOwnState(t *testing.T) {
	r := preflightReport(nil, &launchv1.PreflightResponse{
		Launchable:   true,
		OwnerReading: []*sharedv1.ReadSet{{Role: "owner-start:ai-video", Bytes: 92000, EstimatedTokens: 23000, Flags: []string{"the ai-video mission is 71041 bytes; the next architect pass tidies the mission"}}},
		PacketState:  &launchv1.StateExcerpt{Path: "/r/cohorts/x/STATE.md", Text: "# State\nDo not start yet.\n", Truncated: true},
	})
	out := strings.Join(r.Results, "\n")
	for _, want := range []string{"owner-start:ai-video reads 92000 bytes", "flag: the ai-video mission", "/r/cohorts/x/STATE.md (start only), verbatim:", "    | Do not start yet."} {
		require.Contains(t, out, want)
	}
}

func TestPreflightPrintsPacketReadinessWithDeniedAuthority(t *testing.T) {
	r := preflightReport(nil, &launchv1.PreflightResponse{
		Launchable: true, Packet: &launchv1.PacketResult{Ok: true, CommissionId: "one"},
		LaunchAuthority: &launchv1.LaunchAuthority{
			State: launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_DENIED, Operation: "research.control",
			Target: "research-desk:commission/old", Cause: "outside_scope",
		},
	})
	require.Contains(t, r.Summary[0], "Packet ready")
	require.Contains(t, r.Summary[1], "authority denied: research.control on research-desk:commission/old (outside_scope)")
}

func TestLaunchStatusAndControlPrintRetainedAuthority(t *testing.T) {
	r := &launchv1.LaunchRecord{Path: "/r/LAUNCH.json", Authority: &launchv1.EffectAuthority{
		Source: "agent_provenance", ActorKind: "agent", ActorId: "run-launch", GrantId: "launch-grant",
		Operation: "research.launch", Target: "research-desk:commission/one",
	}, Controls: []*launchv1.ControlRecord{{Action: "pause", Authority: &launchv1.EffectAuthority{
		Source: "agent_provenance", ActorKind: "agent", ActorId: "run-control", GrantId: "control-grant",
		Operation: "research.control", Target: "research-desk:commission/one",
	}}}}
	status := statusReport(nil, &launchv1.GetLaunchResponse{Launch: r})
	require.Contains(t, strings.Join(status.Results, "\n"), "run-launch · grant launch-grant · research.launch on research-desk:commission/one")
	control := controlReport(nil, &launchv1.ControlResponse{Launch: r})
	require.Contains(t, strings.Join(control.Summary, "\n"), "run-control · grant control-grant · research.control on research-desk:commission/one")
}

func TestPacketReportsWarnings(t *testing.T) {
	lines := packetLines(&launchv1.PacketResult{Ok: true, Warnings: []*launchv1.PacketError{{Code: "collector_failed", Message: "unavailable"}}})
	require.Contains(t, lines, "Warning [collector_failed] unavailable")
}

func TestPreflightHintsRequireBothPacketAndCaller(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ready  bool
		target string
		state  launchv1.LaunchAuthorityState
		offer  bool
	}{
		{"blocked runtime", false, "one", launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_ADMITTED, false},
		{"missing grant", true, "one", launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_DENIED, false},
		{"different commission", true, "other", launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_ADMITTED, false},
		{"ready", true, "one", launchv1.LaunchAuthorityState_LAUNCH_AUTHORITY_STATE_ADMITTED, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := &launchv1.PreflightResponse{Launchable: tc.ready, Packet: &launchv1.PacketResult{Ok: true, CommissionId: "one"},
				LaunchAuthority: &launchv1.LaunchAuthority{State: tc.state, Operation: "research.launch", Target: "research-desk:commission/" + tc.target}}
			if !tc.ready {
				msg.Blockers = []string{"runtime unavailable"}
			}
			report := preflightReport(nil, msg)
			hints := strings.Join(report.RetrievalHints, " ")
			require.Equal(t, tc.offer, strings.Contains(hints, "`launch "), hints)
			require.NotContains(t, hints, "`build ")
			if !tc.offer {
				require.Contains(t, hints, "`preflight one`")
			}
		})
	}
}

func TestManagedLaunchShowsEngineIdentityWithoutManualGoal(t *testing.T) {
	route := launchv1.ManagerRoute_MANAGER_ROUTE_MANAGED_OPENCODE
	msg := messagesReport(nil, &launchv1.GetLaunchMessagesResponse{ManagerRoute: route, Kernel: "finish the plan"})
	body := strings.Join(append(msg.Summary, msg.Results...), " ")
	require.Contains(t, body, "OpenCode")
	require.NotContains(t, body, "/goal")
	status := statusReport(nil, &launchv1.GetLaunchResponse{Launch: &launchv1.LaunchRecord{Path: "LAUNCH.json", ManagerRoute: route, ManagedRunId: "exact-run", ManagedSessionId: "exact-session", GoalDelivery: "prompt_carried"}})
	for _, word := range []string{"OpenCode", "exact-run", "exact-session", "prompt_carried"} {
		require.Contains(t, status.Summary[0], word)
	}
}
