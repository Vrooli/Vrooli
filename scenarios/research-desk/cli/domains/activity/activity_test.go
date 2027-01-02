package activity

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity/activity_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/shared"
)

func TestManifestCoversActivityService(t *testing.T) {
	cliapp.RequireProtoServiceCoverage(t, cliapptest.ReadManifest(t), activityv1.File_research_desk_v1_activity_activity_proto, "ActivityService")
}

type service struct {
	activityconnect.UnimplementedActivityServiceHandler
	childReq           *activityv1.GetManagedChildResultRequest
	commission         *activityv1.GetCommissionResponse
	states             []activityv1.CommissionState
	listed             []*activityv1.CommissionSummary
	changes            *activityv1.GetChangesRequest
	overview           *activityv1.GetOverviewResponse
	runTree            *activityv1.GetCommissionRunTreeResponse
	runTreeReq         *activityv1.GetCommissionRunTreeRequest
	supervisionTree    *activityv1.GetCommissionSupervisionHierarchyResponse
	supervisionTreeReq *activityv1.GetCommissionSupervisionHierarchyRequest
	effortWindow       *activityv1.GetCommissionRunTreeEffortWindowResponse
	effortWindowReq    *activityv1.GetCommissionRunTreeEffortWindowRequest
	episodeEffort      *activityv1.GetSupervisionEpisodeManagerEffortWindowResponse
	episodeEffortReq   *activityv1.GetSupervisionEpisodeManagerEffortWindowRequest
}

func (s *service) GetOverview(context.Context, *connect.Request[activityv1.GetOverviewRequest]) (*connect.Response[activityv1.GetOverviewResponse], error) {
	return connect.NewResponse(s.overview), nil
}

func (s *service) ListCommissions(_ context.Context, req *connect.Request[activityv1.ListCommissionsRequest]) (*connect.Response[activityv1.ListCommissionsResponse], error) {
	s.states = req.Msg.States
	return connect.NewResponse(&activityv1.ListCommissionsResponse{Commissions: s.listed}), nil
}

func (s *service) GetCommission(context.Context, *connect.Request[activityv1.GetCommissionRequest]) (*connect.Response[activityv1.GetCommissionResponse], error) {
	return connect.NewResponse(s.commission), nil
}

func (s *service) GetCommissionRunTree(_ context.Context, req *connect.Request[activityv1.GetCommissionRunTreeRequest]) (*connect.Response[activityv1.GetCommissionRunTreeResponse], error) {
	s.runTreeReq = req.Msg
	return connect.NewResponse(s.runTree), nil
}

func (s *service) GetCommissionSupervisionHierarchy(_ context.Context, req *connect.Request[activityv1.GetCommissionSupervisionHierarchyRequest]) (*connect.Response[activityv1.GetCommissionSupervisionHierarchyResponse], error) {
	s.supervisionTreeReq = req.Msg
	return connect.NewResponse(s.supervisionTree), nil
}

func (s *service) GetCommissionRunTreeEffortWindow(_ context.Context, req *connect.Request[activityv1.GetCommissionRunTreeEffortWindowRequest]) (*connect.Response[activityv1.GetCommissionRunTreeEffortWindowResponse], error) {
	s.effortWindowReq = req.Msg
	return connect.NewResponse(s.effortWindow), nil
}

func (s *service) GetSupervisionEpisodeManagerEffortWindow(_ context.Context, req *connect.Request[activityv1.GetSupervisionEpisodeManagerEffortWindowRequest]) (*connect.Response[activityv1.GetSupervisionEpisodeManagerEffortWindowResponse], error) {
	s.episodeEffortReq = req.Msg
	return connect.NewResponse(s.episodeEffort), nil
}

func (s *service) GetChanges(_ context.Context, req *connect.Request[activityv1.GetChangesRequest]) (*connect.Response[activityv1.GetChangesResponse], error) {
	s.changes = req.Msg
	if req.Msg.Since == nil {
		since := timestamppb.New(time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC))
		return connect.NewResponse(&activityv1.GetChangesResponse{Since: since, BaselineKind: activityv1.Baseline_BASELINE_LAST_DAY, Baseline: "no look recorded; the last 24 hours, since 2026-11-11T09:00:00Z", NotShown: []string{"Workstream status changes need a recorded look; mark this seen to start one."}}), nil
	}
	return connect.NewResponse(&activityv1.GetChangesResponse{Since: req.Msg.Since, Baseline: "since 2026-11-11T19:00:00Z as asked"}), nil
}

func command(t *testing.T, svc *service, name string) (cliapp.Command, *cliapp.ScenarioApp) {
	t.Helper()
	path, handler := activityconnect.NewActivityServiceHandler(svc)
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

func TestCommissionsMapsStateWords(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "commissions")
	_, err := cliapptest.RunCommand(t, cmd, core, "--state", "live", "--state", "paused")
	require.NoError(t, err)
	require.Equal(t, []activityv1.CommissionState{activityv1.CommissionState_COMMISSION_STATE_LIVE, activityv1.CommissionState_COMMISSION_STATE_PAUSED}, svc.states)

	_, err = cliapptest.RunCommand(t, cmd, core, "--state", "running")
	require.Error(t, err, "a state outside the closed vocabulary is refused")
}

// The steward finds the commissions a host restart left recoverable in the list, not by opening each.
func TestCommissionsListShowsEachCommissionsFlags(t *testing.T) {
	svc := &service{listed: []*activityv1.CommissionSummary{{
		Id: "programme-three-20261111", State: activityv1.CommissionState_COMMISSION_STATE_STOPPED,
		Flags: []string{"recoverable: its Codex window is gone but nothing ended it (goal was active, folder intact)"},
	}}}
	cmd, core := command(t, svc, "commissions")
	out, err := cliapptest.RunCommand(t, cmd, core, "--state", "stopped")
	require.NoError(t, err)
	require.Contains(t, out, "FLAG recoverable: its Codex window is gone but nothing ended it")
}

func TestCommissionShowsSourcesAndUnknowns(t *testing.T) {
	at := timestamppb.New(time.Date(2026, 11, 10, 14, 50, 0, 0, time.UTC))
	svc := &service{commission: &activityv1.GetCommissionResponse{
		Commission: &activityv1.CommissionSummary{
			Id:             "programme-three-20261111",
			State:          activityv1.CommissionState_COMMISSION_STATE_PAUSED,
			StateRule:      "manager window open; goal paused",
			Flags:          []string{"STATE.md says the goal is active; the goal is paused"},
			Title:          &sharedv1.DerivedText{Value: "Programme three", Evidence: &sharedv1.Evidence{Known: true, Source: "/r/cohorts/programme-three-20261111/README.md"}},
			Started:        &sharedv1.DerivedTime{Value: at, Evidence: &sharedv1.Evidence{Known: true, Source: "/codex/b7/goals_1.sqlite"}},
			AllowanceEnd:   &sharedv1.DerivedTime{Evidence: &sharedv1.Evidence{Reason: "KERNEL.txt names no \"<N>h allowance\""}},
			TopicsEvidence: &sharedv1.Evidence{Reason: "no topic evidence"},
		},
		Ceilings: &sharedv1.Evidence{Reason: "limits.json missing"},
		ReadSets: []*sharedv1.ReadSet{{Role: "scheduler-start", Bytes: 42677, EstimatedTokens: 10669, Flags: []string{"charter 36128 bytes is over the 25000-byte gate"}}},
	}}
	cmd, core := command(t, svc, "commission")
	out, err := cliapptest.RunCommand(t, cmd, core, "programme-three-20261111")
	require.NoError(t, err)
	require.Contains(t, out, "Programme three  [/r/cohorts/programme-three-20261111/README.md]")
	require.Contains(t, out, "[/codex/b7/goals_1.sqlite]")
	require.Contains(t, out, `unknown: KERNEL.txt names no "<N>h allowance"`)
	require.Contains(t, out, "unknown: no topic evidence")
	require.Contains(t, out, "unknown: limits.json missing")
	require.Contains(t, out, "FLAG:           STATE.md says the goal is active; the goal is paused")
	require.Contains(t, out, "flag:         charter 36128 bytes is over the 25000-byte gate")
	require.Contains(t, out, "session:        none names this commission")
}

func TestRunTreeShowsExactBindingAndPerRunCoverage(t *testing.T) {
	active, wall := int64(1500), int64(2000)
	svc := &service{runTree: &activityv1.GetCommissionRunTreeResponse{
		CommissionId: "mission-window", BindingState: activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN,
		RootRunId: "root-id", TreeReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE,
		Tree: &apiv1.RunTree{NodeCount: 2, MaxChildDepth: 1, Root: &apiv1.RunTreeNode{
			RunId: "root-id", GoalId: "topic:research-supervision/RS1", GoalIdentityKnown: true,
			UsageModeId: "budget-low", UsageModeSource: "exact", UsageModeRelation: "applied",
			ActiveMs: &active, WallMs: &wall, LedgerFreshness: "fresh", MeasurementCoverage: "complete",
			Children: []*apiv1.RunTreeNode{{RunId: "worker-id", GoalIdentityKnown: false, MeasurementCoverage: "unknown", LedgerFreshness: "missing", MeasurementReason: "ledger_missing"}},
		}},
	}}
	cmd, core := command(t, svc, "run-tree")
	out, err := cliapptest.RunCommand(t, cmd, core, "mission-window")
	require.NoError(t, err)
	require.Equal(t, "mission-window", svc.runTreeReq.GetId())
	require.Contains(t, out, "root binding: exact_managed_run")
	require.Contains(t, out, "root run: root-id")
	require.Contains(t, out, "tree: 2 run(s), max child depth 1, truncated=false")
	require.Contains(t, out, "usage_mode is the model/provider usage profile")
	require.Contains(t, out, "goal_id=topic:research-supervision/RS1 usage_mode=budget-low(exact:applied) active=1.5s wall=2s ledger=fresh/complete")
	require.Contains(t, out, "worker-id goal_id=unknown usage_mode=unknown active=unknown wall=unknown ledger=missing/unknown (ledger_missing)")
}

func TestSupervisionHierarchyReportsActorParentRoleDwellAndEffortSeparately(t *testing.T) {
	active := int64(2500)
	remaining := int64(900)
	svc := &service{supervisionTree: &activityv1.GetCommissionSupervisionHierarchyResponse{
		CommissionId: "mission-window", BindingState: activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN,
		RootRunId: "manager-run", TreeReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE,
		Tree: &apiv1.RunTree{NodeCount: 2, Root: &apiv1.RunTreeNode{RunId: "manager-run"}},
		Actors: []*activityv1.SupervisionHierarchyActor{
			{ActorRunId: "manager-run", ActorHomeReadState: "available", Episodes: []*activityv1.GetSupervisionEpisodeManagerEffortWindowResponse{
				{
					ActorRunId: "manager-run", Episode: "owner-iteration-1", Role: "research-supervisor", Subject: "workstream-owner", SubjectRunId: "owner-run", Mode: "optimize", Status: "active",
					From: timestamppb.New(time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)), To: timestamppb.New(time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC)),
					SubjectBindingState: activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_EXACT_DIRECT_CHILD,
					ModeDwell:           &activityv1.SupervisionModeDwell{State: "available", ElapsedSeconds: 3600, EpisodeCount: 2, RemainingSeconds: &remaining, AllocationState: "exact"},
					Tree:                &apiv1.RunTree{Root: &apiv1.RunTreeNode{EffortActiveMs: &active, EffortCoverage: "partial", EffortFreshness: "fresh"}},
					SubjectNode:         &apiv1.RunTreeNode{RunId: "owner-run", EffortActiveMs: &active, EffortCoverage: "complete", EffortFreshness: "fresh"},
				},
			}},
			{ActorRunId: "owner-run", ParentRunId: "manager-run", ActorHomeReadState: "unknown", Reason: "actor_supervision_home_missing_or_unreadable"},
		},
	}}
	cmd, core := command(t, svc, "supervision-hierarchy")
	out, err := cliapptest.RunCommand(t, cmd, core, "mission-window")
	require.NoError(t, err)
	require.Equal(t, "mission-window", svc.supervisionTreeReq.GetId())
	require.Contains(t, out, "tree completeness: complete (2 runs, truncated=false)")
	require.Contains(t, out, "actor manager-run | parent (commission root) | actor home available | retained episode count 1")
	require.Contains(t, out, "episode owner-iteration-1 | Research Desk role research-supervisor | subject workstream-owner | subject run owner-run (exact_direct_child) | supervisor mode optimize")
	require.Contains(t, out, "episode wall interval: [2026-12-08T10:00:00Z, 2026-12-08T10:30:00Z) = 30m0s")
	require.Contains(t, out, "cumulative mode dwell: 3600 seconds across 2 episode(s) (allocation unknown, remaining 900 seconds, allocation state exact)")
	require.Contains(t, out, "Agent Manager effort: 2.5s+; coverage=partial freshness=fresh")
	require.Contains(t, out, "direct child Agent Manager effort: 2.5s; coverage=complete freshness=fresh")
	require.Contains(t, out, "actor owner-run | parent manager-run | actor home unknown | retained episode count 0 (actor_supervision_home_missing_or_unreadable)")
}

func TestRunTreeWindowSendsExplicitUTCWindowAndKeepsMissingEffortUnknown(t *testing.T) {
	svc := &service{effortWindow: &activityv1.GetCommissionRunTreeEffortWindowResponse{
		CommissionId: "commission-x", BindingState: activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN,
		TreeReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE,
		From:          timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)), To: timestamppb.New(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)),
		Tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: "run", EffortCoverage: "unknown", EffortFreshness: "missing"}, NodeCount: 1, EffortCoverage: "unknown", EffortFreshness: "missing"},
	}}
	cmd, core := command(t, svc, "run-tree-window")
	out, err := cliapptest.RunCommand(t, cmd, core, "commission-x", "--from", "2026-12-01T00:00:00Z", "--to", "2026-12-02T00:00:00Z")
	require.NoError(t, err)
	require.Equal(t, "commission-x", svc.effortWindowReq.GetId())
	require.Equal(t, "2026-12-01T00:00:00Z", svc.effortWindowReq.GetFrom().AsTime().Format(time.RFC3339))
	require.Equal(t, "2026-12-02T00:00:00Z", svc.effortWindowReq.GetTo().AsTime().Format(time.RFC3339))
	require.Contains(t, out, "window: [2026-12-01T00:00:00Z, 2026-12-02T00:00:00Z)")
	require.Contains(t, out, "active_effort=unknown")
	require.Contains(t, out, "coverage=unknown")
	require.NotContains(t, out, "active_effort=0s")

	for _, args := range [][]string{
		{"commission-x", "--from", "2026-12-01T00:00:00-05:00", "--to", "2026-12-02T00:00:00Z"},
		{"commission-x", "--from", "2026-12-02T00:00:00Z", "--to", "2026-12-01T00:00:00Z"},
	} {
		_, err := cliapptest.RunCommand(t, cmd, core, args...)
		require.Error(t, err)
	}
}

func TestSupervisionEpisodeEffortReportsManagerRootSeparately(t *testing.T) {
	active := int64(2500)
	subjectActive := int64(1700)
	allocation, remaining, overrun := int64(14400), int64(7200), int64(0)
	fallbackUsed := true
	svc := &service{episodeEffort: &activityv1.GetSupervisionEpisodeManagerEffortWindowResponse{
		CommissionId: "commission-x", Episode: "episode-a", Subject: "owner-a", Role: "research-supervisor", Mode: "optimize", Status: "exited",
		BindingState:      activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN,
		ActorBindingState: activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_COMMISSION_ROOT,
		TreeReadState:     activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE,
		SubjectRunId:      "worker-run", SubjectBindingState: activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_EXACT_DIRECT_CHILD,
		ManagerRunId: "manager-run", ActorRunId: "manager-run", From: timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
		To:          timestamppb.New(time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)),
		Tree:        &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: "manager-run", EffortActiveMs: &active, EffortCoverage: "partial", Children: []*apiv1.RunTreeNode{{RunId: "worker-run", EffortCoverage: "unknown"}}}, NodeCount: 2},
		SubjectNode: &apiv1.RunTreeNode{RunId: "worker-run", EffortActiveMs: &subjectActive, EffortCoverage: "complete", EffortFreshness: "fresh"},
		ModeDwell: &activityv1.SupervisionModeDwell{
			State: "available", Goal: "topic:research-supervision/WS1", Mode: "optimize", ElapsedSeconds: 7200,
			AllocationSeconds: &allocation, RemainingSeconds: &remaining, EpisodeCount: 3, FallbackUsed: &fallbackUsed,
			Overdue: true, OverrunSeconds: &overrun, AllocationState: "fallback",
		},
	}}
	cmd, core := command(t, svc, "supervision-episode-effort")
	out, err := cliapptest.RunCommand(t, cmd, core, "commission-x", "episode-a")
	require.NoError(t, err)
	require.Equal(t, "commission-x", svc.episodeEffortReq.GetId())
	require.Equal(t, "episode-a", svc.episodeEffortReq.GetEpisode())
	require.Empty(t, svc.episodeEffortReq.GetActorRunId(), "empty selector retains commission-root behavior")
	require.Contains(t, out, "supervisor mode: optimize")
	require.Contains(t, out, "actor home selector: commission root")
	require.Contains(t, out, "actor active effort: 2.5s+; coverage=partial")
	require.Contains(t, out, "subject run binding: exact_direct_child")
	require.Contains(t, out, "direct report active effort: 1.7s; coverage=complete freshness=fresh")
	require.Contains(t, out, "Descendant effort is shown as context; it is not attributed to the acting supervisor or the episode mode.")
	require.Contains(t, out, "worker-run")
	require.Contains(t, out, "cumulative mode dwell: state=available")
	require.Contains(t, out, "cumulative mode dwell elapsed: 2h0m0s")
	require.Contains(t, out, "cumulative mode dwell allocation: 4h0m0s")
	require.Contains(t, out, "cumulative mode dwell remaining: 2h0m0s")
	require.Contains(t, out, "cumulative mode dwell episodes: 3")
	require.Contains(t, out, "cumulative mode dwell allocation state: fallback")
	require.Contains(t, out, "cumulative mode dwell fallback: yes")
	require.Contains(t, out, "cumulative mode dwell overdue: yes")
	require.Contains(t, out, "actor active effort: 2.5s+; coverage=partial")
	require.Contains(t, out, "window: [2026-12-01T00:00:00Z, 2026-12-01T01:00:00Z)")

	out, err = cliapptest.RunCommand(t, cmd, core, "commission-x", "episode-a", "--actor-run-id", "nested-run-42")
	require.NoError(t, err)
	require.Equal(t, "nested-run-42", svc.episodeEffortReq.GetActorRunId())
	require.Contains(t, out, "actor home selector: nested-run-42")

	svc.episodeEffort.ModeDwell = &activityv1.SupervisionModeDwell{State: "unknown", Reason: "cumulative_mode_dwell_missing_or_ambiguous", AllocationState: "unallocated"}
	out, err = cliapptest.RunCommand(t, cmd, core, "commission-x", "episode-a")
	require.NoError(t, err)
	require.Empty(t, svc.episodeEffortReq.GetActorRunId(), "empty selector retains commission-root behavior")
	require.Contains(t, out, "actor home selector: commission root")
	require.Contains(t, out, "cumulative mode dwell: state=unknown")
	require.Contains(t, out, "cumulative mode dwell elapsed: unknown")
	require.Contains(t, out, "cumulative mode dwell allocation: unknown")
	require.Contains(t, out, "cumulative mode dwell remaining: unknown")
	require.Contains(t, out, "cumulative mode dwell allocation state: unallocated")
	require.Contains(t, out, "cumulative mode dwell fallback: unknown")
	require.Contains(t, out, "cumulative mode dwell overdue: unknown")
	require.Contains(t, out, "cumulative mode dwell reason: cumulative_mode_dwell_missing_or_ambiguous")
}

func TestChangesSubject(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "changes")
	out, err := cliapptest.RunCommand(t, cmd, core, "topic", "niche-book-production")
	require.NoError(t, err)
	require.Equal(t, activityv1.ChangeSubject_CHANGE_SUBJECT_TOPIC, svc.changes.Subject)
	require.Contains(t, out, "no look recorded; the last 24 hours", "with no look and no time the last day is reported and says so")
	require.Contains(t, out, "not shown: Workstream status changes need a recorded look", "what cannot be shown without a look is said")

	out, err = cliapptest.RunCommand(t, cmd, core, "commission", "programme-four-20261110", "--since", "2026-11-11T19:00:00Z")
	require.NoError(t, err)
	require.True(t, svc.changes.Since.AsTime().Equal(time.Date(2026, 11, 11, 19, 0, 0, 0, time.UTC)))
	require.Contains(t, out, "as asked")

	_, err = cliapptest.RunCommand(t, cmd, core, "commission", "x", "--since", "yesterday")
	require.ErrorContains(t, err, "--since takes a UTC time")

	_, err = cliapptest.RunCommand(t, cmd, core, "cohort", "x")
	require.ErrorContains(t, err, `"commission" or "topic"`)
}

// `now` always says how the desk reaches Web Console and how the
// courier is, available or not.
func TestNowSaysTheWebConsoleAccessAndTheCourier(t *testing.T) {
	svc := &service{overview: &activityv1.GetOverviewResponse{Lenses: []*activityv1.Lens{
		{Name: "codex sessions", Available: true, Reason: "/codex"},
		{Name: "web-console access", Available: true, Reason: "Web Console access: local availability policy (no desk credential)"},
		{Name: "courier", Available: false, Reason: "no pass yet; an ask closes when its item is answered in the desk or leaves the files"},
		{Name: "notification-hub", Available: false, Reason: "notification-hub is not running: no port", Command: "vrooli scenario start notification-hub"},
	}}}
	cmd, core := command(t, svc, "now")
	out, err := cliapptest.RunCommand(t, cmd, core)
	require.NoError(t, err)
	require.Contains(t, out, "Web Console access: local availability policy (no desk credential)")
	require.Contains(t, out, "Courier: no pass yet; an ask closes when its item is answered in the desk or leaves the files")
	require.NotContains(t, out, "codex sessions")
	// The reason names no command; the CLI prints the lens's command beside it.
	require.Contains(t, out, "lens notification-hub unavailable: notification-hub is not running: no port (next: vrooli scenario start notification-hub)")
}

func TestTopicsListResearchSkillsAndProgramsWithTheirProblems(t *testing.T) {
	report := (&handlers{}).topicsReport(nil, &activityv1.ListTopicsResponse{
		Topics: []*activityv1.TopicSummary{{Topic: "experience-engineering", WorkspaceFiles: &activityv1.TopicWorkspaceFiles{
			Capabilities: []*activityv1.ResearchCapability{
				{Id: "research/experience-engineering/present-ux-decisions", Kind: activityv1.CapabilityKind_CAPABILITY_KIND_SKILL, Path: "/r/topics/experience-engineering/skills/present-ux-decisions/SKILL.md"},
				{Id: "research/experience-engineering/pulse", Kind: activityv1.CapabilityKind_CAPABILITY_KIND_PROGRAM, Path: "/r/topics/experience-engineering/programs/pulse.json", Problems: []string{"program source pulse.py is missing"}},
			},
			CapabilitiesEvidence: &sharedv1.Evidence{Known: true},
		}}},
		HomeCapabilitiesEvidence: &sharedv1.Evidence{Reason: "cannot list /r/skills: permission denied"},
	})
	require.Contains(t, report.Results, "    skill research/experience-engineering/present-ux-decisions · /r/topics/experience-engineering/skills/present-ux-decisions/SKILL.md")
	require.Contains(t, report.Results, "    program research/experience-engineering/pulse · /r/topics/experience-engineering/programs/pulse.json")
	require.Contains(t, report.Results, "      problem: program source pulse.py is missing")
	require.Contains(t, report.Results, "research home (manager)")
	require.Contains(t, report.Results, "    skills and programs unknown: cannot list /r/skills: permission denied")
}

func (s *service) GetManagedChildResult(_ context.Context, r *connect.Request[activityv1.GetManagedChildResultRequest]) (*connect.Response[activityv1.GetManagedChildResultResponse], error) {
	s.childReq = r.Msg
	return connect.NewResponse(&activityv1.GetManagedChildResultResponse{
		GateReceiptVerifications: []*activityv1.ChildResultGateReceiptVerification{
			{CheckId: "turn-taking", Target: "live audio", State: activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED, Result: "fail"},
			{CheckId: "timing", Target: "phone", Reason: "missing receipt"},
		},
		ArtifactVerifications:          []*activityv1.ChildResultArtifactVerification{{Ref: "sample", Reason: "changed"}},
		DimensionEvidenceVerifications: []*activityv1.ChildResultDimensionEvidenceVerification{{DimensionId: "accuracy", State: activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED, LandingResult: "failed"}},
	}), nil
}

func TestChildResultSeparatesVerifiedEvidenceFromFailedLanding(t *testing.T) {
	svc := &service{}
	cmd, core := command(t, svc, "child-result")
	out, err := cliapptest.RunCommand(t, cmd, core, "window", "child-id", "research:topic:stream")
	require.NoError(t, err)
	require.Equal(t, "window", svc.childReq.GetCommissionId())
	require.Equal(t, "child-id", svc.childReq.GetChildRunId())
	require.Equal(t, "research:topic:stream", svc.childReq.GetContractId())
	require.Contains(t, out, "report_valid=unknown")
	require.Contains(t, out, "accuracy evidence=verified landing=failed")
	require.Contains(t, out, `check=turn-taking target="live audio" evidence=verified result=fail`)
	require.Contains(t, out, `check=timing target="phone" evidence=unknown result=unknown missing receipt`)
	require.Contains(t, out, "artifact=sample evidence=unknown changed")
}

func TestObservedManagerSurvivesCommissionInventory(t *testing.T) {
	row := &activityv1.CommissionSummary{Id: "original", State: activityv1.CommissionState_COMMISSION_STATE_STOPPED, ObservedManager: &activityv1.ObservedManager{RunId: "run-exact", SessionId: "ses_exact"}}
	svc := &service{listed: []*activityv1.CommissionSummary{row}, commission: &activityv1.GetCommissionResponse{Commission: row}}
	cmd, core := command(t, svc, "commissions")
	out, err := cliapptest.RunCommand(t, cmd, core, "--json")
	require.NoError(t, err)
	var response struct {
		Commissions []struct {
			Observed map[string]string `json:"observed_manager"`
		} `json:"commissions"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &response))
	require.Len(t, response.Commissions, 1)
	require.Equal(t, map[string]string{"run_id": "run-exact", "session_id": "ses_exact"}, response.Commissions[0].Observed)
	cmd, core = command(t, svc, "commission")
	out, err = cliapptest.RunCommand(t, cmd, core, "original")
	require.NoError(t, err)
	require.Contains(t, out, "run-exact")
	require.Contains(t, out, "ses_exact")
}
