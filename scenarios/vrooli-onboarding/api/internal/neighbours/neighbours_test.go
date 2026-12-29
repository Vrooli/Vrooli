package neighbours

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	destinationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations"
	destinationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations/destinations_v1connect"
	drillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/drills"
	drillsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/drills/drills_v1connect"
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans"
	plansconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans/plans_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs/runs_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func served(t *testing.T, handler http.Handler) App {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return App{ID: "x", Address: func(context.Context, string) (string, error) { return server.URL + "/", nil }}
}

func TestAnAppThatIsNotThereIsNotWokenByAQuestion(t *testing.T) {
	asleep := App{ID: "x", Address: func(context.Context, string) (string, error) { return "", errors.New("no port") }}
	ctx := context.Background()
	for name, ask := range map[string]func() error{
		"plans":     func() error { _, err := Copies{asleep}.Plans(ctx); return err },
		"health":    func() error { _, err := Copies{asleep}.Health(ctx); return err },
		"practices": func() error { _, err := Copies{asleep}.Practices(ctx); return err },
		"quiet":     func() error { _, err := Bell{asleep}.QuietTimes(ctx); return err },
		"role":      func() error { _, err := Agents{App: asleep}.Role(ctx, "p"); return err },
		"agents":    func() error { return Agents{App: asleep}.Ready(ctx) },
		"boxes":     func() error { return Boxes{asleep}.Ready(ctx) },
	} {
		if err := ask(); !errors.Is(err, ErrSilent) {
			t.Errorf("%s says %v", name, err)
		}
	}
}

func TestWorkWakesWhatSleeps(t *testing.T) {
	awake := served(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"canUndo":true}`) }))
	woken := 0
	app := App{ID: "x", Rests: func(context.Context, string) bool { return true }, Address: func(ctx context.Context, id string) (string, error) {
		if woken == 0 {
			return "", errors.New("asleep")
		}
		return awake.Address(ctx, id)
	}}
	app.Wake = func(context.Context, string) error { woken++; return nil }
	if err := (Boxes{app}).Ready(context.Background()); err != nil || woken != 0 {
		t.Errorf("a question gives %v and wakes it %d times", err, woken)
	}
	if can, err := (Boxes{app}).CanUndo(context.Background(), "a"); err != nil || !can || woken != 1 {
		t.Errorf("work gives %v, %v and wakes it %d times", can, err, woken)
	}
}

// manager is an agent manager with one profile and one run.
type manager struct {
	apiconnect.UnimplementedAgentManagerServiceHandler
	startErr      error
	recorded      *domainv1.Run
	lookups       int
	changeStatus  string
	ready         bool
	diff          *domainv1.RunDiff
	profile       *domainv1.AgentProfile
	asked         *apiv1.CreateRunRequest
	status        domainv1.RunStatus
	refuse        bool
	approval      domainv1.ApprovalState
	trouble       error
	approvedPatch string
	rejectedPatch string
	legacyCalls   int
}

func (m *manager) ListProfiles(context.Context, *connect.Request[apiv1.ListProfilesRequest]) (*connect.Response[apiv1.ListProfilesResponse], error) {
	return connect.NewResponse(&apiv1.ListProfilesResponse{Profiles: []*domainv1.AgentProfile{{Id: "0", ProfileKey: "other"}, m.profile}}), nil
}

func (m *manager) Health(context.Context, *connect.Request[apiv1.HealthRequest]) (*connect.Response[apiv1.HealthResponse], error) {
	return connect.NewResponse(&apiv1.HealthResponse{Readiness: m.ready}), nil
}

func (m *manager) GetRunDiff(context.Context, *connect.Request[apiv1.GetRunDiffRequest]) (*connect.Response[apiv1.GetRunDiffResponse], error) {
	return connect.NewResponse(&apiv1.GetRunDiffResponse{Diff: m.diff}), nil
}

func (m *manager) CreateTask(_ context.Context, r *connect.Request[apiv1.CreateTaskRequest]) (*connect.Response[apiv1.CreateTaskResponse], error) {
	task := r.Msg.GetTask()
	task.Id = "task"
	return connect.NewResponse(&apiv1.CreateTaskResponse{Task: task}), nil
}

func (m *manager) CreateRun(_ context.Context, r *connect.Request[apiv1.CreateRunRequest]) (*connect.Response[apiv1.CreateRunResponse], error) {
	m.asked = r.Msg
	if m.startErr != nil {
		return nil, m.startErr
	}
	return connect.NewResponse(&apiv1.CreateRunResponse{Run: &domainv1.Run{Id: "run", TaskId: r.Msg.GetTaskId(), IdempotencyKey: r.Msg.GetIdempotencyKey(), RunMode: r.Msg.GetRunMode()}}), nil
}

func (m *manager) GetRunByTag(context.Context, *connect.Request[apiv1.GetRunByTagRequest]) (*connect.Response[apiv1.GetRunByTagResponse], error) {
	m.lookups++
	return connect.NewResponse(&apiv1.GetRunByTagResponse{Run: m.recorded}), nil
}

func (m *manager) StopRun(context.Context, *connect.Request[apiv1.StopRunRequest]) (*connect.Response[apiv1.StopRunResponse], error) {
	return connect.NewResponse(&apiv1.StopRunResponse{Status: m.changeStatus, Run: &domainv1.Run{Id: "run"}}), nil
}

func (m *manager) RejectRun(context.Context, *connect.Request[apiv1.RejectRunRequest]) (*connect.Response[apiv1.RejectRunResponse], error) {
	m.legacyCalls++
	return connect.NewResponse(&apiv1.RejectRunResponse{Status: m.changeStatus}), nil
}
func (m *manager) RejectReviewedRun(_ context.Context, req *connect.Request[apiv1.RejectReviewedRunRequest]) (*connect.Response[apiv1.RejectRunResponse], error) {
	if m.trouble != nil {
		return nil, m.trouble
	}
	m.rejectedPatch = req.Msg.GetExpectedPatchSha256()
	return connect.NewResponse(&apiv1.RejectRunResponse{Status: m.changeStatus}), nil
}

func (m *manager) GetRun(context.Context, *connect.Request[apiv1.GetRunRequest]) (*connect.Response[apiv1.GetRunResponse], error) {
	box := "box"
	return connect.NewResponse(&apiv1.GetRunResponse{Run: &domainv1.Run{Id: "run", SandboxId: &box, Status: m.status, ApprovalState: m.approval}}), nil
}

func (m *manager) GetRunEvents(_ context.Context, r *connect.Request[apiv1.GetRunEventsRequest]) (*connect.Response[apiv1.GetRunEventsResponse], error) {
	call := func(at int64, tool string, input map[string]any) *domainv1.RunEvent {
		fields, _ := structpb.NewStruct(input)
		return &domainv1.RunEvent{Sequence: at, Timestamp: timestamppb.Now(), Data: &domainv1.RunEvent_ToolCall{ToolCall: &domainv1.ToolCallEventData{ToolName: tool, Input: fields}}}
	}
	all := []*domainv1.RunEvent{
		call(1, "Read", map[string]any{"file_path": "/p/a.go"}), call(2, "Bash", map[string]any{"command": "go test ./..."}), call(3, "TodoWrite", map[string]any{"path": "x"}),
		call(4, "file_change", map[string]any{"changes": []any{map[string]any{"path": "b.go"}, map[string]any{"path": "c.go"}}}),
	}
	answer := &apiv1.GetRunEventsResponse{}
	for _, event := range all {
		if event.GetSequence() > r.Msg.GetAfterSequence() && len(answer.Events) < 3 {
			answer.Events = append(answer.Events, event)
		}
	}
	answer.HasMore = len(answer.Events) == 3
	return connect.NewResponse(answer), nil
}

func (m *manager) ApproveRun(context.Context, *connect.Request[apiv1.ApproveRunRequest]) (*connect.Response[apiv1.ApproveRunResponse], error) {
	m.legacyCalls++
	return connect.NewResponse(&apiv1.ApproveRunResponse{Result: &domainv1.ApproveResult{Success: true}}), nil
}
func (m *manager) ApproveReviewedRun(_ context.Context, req *connect.Request[apiv1.ApproveReviewedRunRequest]) (*connect.Response[apiv1.ApproveRunResponse], error) {
	m.approvedPatch = req.Msg.GetExpectedPatchSha256()
	if m.trouble != nil {
		return nil, m.trouble
	}
	return connect.NewResponse(&apiv1.ApproveRunResponse{Result: &domainv1.ApproveResult{Success: !m.refuse}}), nil
}

func newManager(t *testing.T) (*manager, Agents) {
	m := &manager{profile: &domainv1.AgentProfile{Id: "1", ProfileKey: "me/first-job", Description: "mine", MaxTurns: 9, RoleRef: "code.default"}}
	mux := http.NewServeMux()
	mux.Handle(apiconnect.NewAgentManagerServiceHandler(m))
	return m, Agents{App: served(t, mux), Profile: "me/first-job", Defaults: func() (*domainv1.AgentProfile, error) {
		return ReadProfile("../../../.vrooli/agent-manager/first-job.json")
	}}
}

func TestTheRoleOfAProfileIsRead(t *testing.T) {
	_, agents := newManager(t)
	if role, err := agents.Role(context.Background(), "me/first-job"); err != nil || role != "code.default" {
		t.Errorf("the role is %q, %v", role, err)
	}
	if _, err := agents.Role(context.Background(), "unknown"); err == nil {
		t.Error("an unknown profile has a role")
	}
}

// The app takes a yes only from a person it can verify, and we never say it for them.
func TestARefusedYesIsToldApart(t *testing.T) {
	m, agents := newManager(t)
	for code, there := range map[connect.Code]bool{connect.CodeUnauthenticated: true, connect.CodePermissionDenied: true, connect.CodeInternal: false} {
		m.trouble = connect.NewError(code, errors.New("no"))
		if err := agents.Keep(context.Background(), "run", strings.Repeat("1", 64)); err == nil || errors.Is(err, firstjob.ErrAskThere) != there {
			t.Errorf("%s gives %v", code, err)
		}
	}
}

func TestAnAnswerInTheAppItselfIsRead(t *testing.T) {
	m, agents := newManager(t)
	for state, want := range map[domainv1.ApprovalState]firstjob.Decision{domainv1.ApprovalState_APPROVAL_STATE_PENDING: firstjob.Undecided, domainv1.ApprovalState_APPROVAL_STATE_APPROVED: firstjob.SaidYes, domainv1.ApprovalState_APPROVAL_STATE_REJECTED: firstjob.SaidNo} {
		m.approval = state
		if said, err := agents.Decided(context.Background(), "run"); err != nil || said != want {
			t.Errorf("%s is %v, %v", state, said, err)
		}
	}
}

func TestAnAgentWorksOnACopyAndSavesNothingItself(t *testing.T) {
	m, agents := newManager(t)
	ctx := context.Background()
	task := firstjob.Task{Key: "k", Title: "Fix", Prompt: "do it", Folder: "/home/me/p", Role: "code.default.claude"}
	registered, err := agents.Register(ctx, task)
	if err != nil || registered != "task" || m.asked != nil {
		t.Fatalf("register %q, %v", registered, err)
	}
	task.ID = registered
	id, err := agents.Start(ctx, task)
	if err != nil || id != "run" {
		t.Fatalf("%q, %v", id, err)
	}
	if m.asked.GetRunMode() != domainv1.RunMode_RUN_MODE_SANDBOXED || m.asked.GetInlineConfig().GetRoleRef() != "code.default.claude" || m.asked.GetProfileRef().GetProfileKey() != "me/first-job" || !strings.HasSuffix(m.asked.GetIdempotencyKey(), "k") {
		t.Errorf("it asks for %v", m.asked)
	}
	if box := m.asked.GetInlineConfig().GetSandboxConfig(); box.GetMode() != domainv1.SandboxMode_SANDBOX_MODE_PROTECTED || !box.GetManualReview() || box.AutoApply == nil || box.GetAutoApply() || box.ApplyOnFailure == nil || box.GetApplyOnFailure() {
		t.Errorf("the run can inherit an unsafe profile: %v", box)
	}
	// An app that does not know our way of working yet learns it with the first job.
	way := m.asked.GetProfileRef().GetDefaults()
	if box := way.GetSandboxConfig(); way.GetRoleRef() == "" || way.GetTimeout().AsDuration() != time.Hour || box.GetMode() != domainv1.SandboxMode_SANDBOX_MODE_PROTECTED || !box.GetManualReview() || box.GetAutoApply() {
		t.Errorf("the way of working is %v", way)
	}
	m.status = domainv1.RunStatus_RUN_STATUS_RUNNING
	now, err := agents.Progress(ctx, id, 0)
	if err != nil || now.Ended || now.Copy != "box" || now.Next != 4 {
		t.Fatalf("%+v, %v", now, err)
	}
	var acts []string
	for _, act := range now.Acts {
		acts = append(acts, string(act.Kind)+" "+act.Subject)
	}
	if want := []string{"reads /p/a.go", "runs go test ./...", "writes b.go", "writes c.go"}; !slices.Equal(acts, want) {
		t.Errorf("it did %q", acts)
	}
	if later, _ := agents.Progress(ctx, id, now.Next); len(later.Acts) != 0 {
		t.Errorf("the same is told twice: %+v", later.Acts)
	}
	for status, failed := range map[domainv1.RunStatus]bool{domainv1.RunStatus_RUN_STATUS_NEEDS_REVIEW: false, domainv1.RunStatus_RUN_STATUS_FAILED: true, domainv1.RunStatus_RUN_STATUS_CANCELLED: true} {
		m.status = status
		if now, _ := agents.Progress(ctx, id, 9); !now.Ended || now.Failed != failed {
			t.Errorf("%s is %+v", status, now)
		}
	}
	if m.refuse = true; agents.Keep(ctx, id, strings.Repeat("a", 64)) == nil {
		t.Error("changes that were not saved count as saved")
	}
}

func TestLostDispatchResponseOnlyRecoversTheConfirmedRun(t *testing.T) {
	m, a := newManager(t)
	task := firstjob.Task{ID: "task", Key: "key", Role: "chosen"}
	m.startErr = connect.NewError(connect.CodeUnavailable, errors.New("lost response"))
	m.recorded = &domainv1.Run{Id: "run", TaskId: "task", IdempotencyKey: "first-job-key", RunMode: domainv1.RunMode_RUN_MODE_SANDBOXED}
	if id, err := a.Start(t.Context(), task); err != nil || id != "run" {
		t.Fatalf("missing accepted run %q %v", id, err)
	}
	m.recorded.TaskId = "other"
	if id, err := a.Start(t.Context(), task); err == nil || id != "" {
		t.Fatalf("a different task was used %q %v", id, err)
	}
	m.startErr = connect.NewError(connect.CodePermissionDenied, errors.New("denied"))
	if _, err := a.Start(t.Context(), task); !errors.Is(err, firstjob.ErrAskThere) || m.lookups != 2 {
		t.Errorf("authority refusal led to a lookup: %v", err)
	}
}

func TestOnlyConfirmedStopsAndRejectionsCount(t *testing.T) {
	m, a := newManager(t)
	if a.Stop(t.Context(), "run") == nil || a.Discard(t.Context(), "run", strings.Repeat("b", 64)) == nil {
		t.Fatal("an empty response counted as a decision")
	}
	m.changeStatus = "stopped"
	if err := a.Stop(t.Context(), "run"); err != nil {
		t.Error(err)
	}
	if a.Stop(t.Context(), "other") == nil {
		t.Fatal("another run was stopped")
	}
	m.changeStatus = "rejected"
	if err := a.Discard(t.Context(), "run", strings.Repeat("b", 64)); err != nil {
		t.Error(err)
	}
	m.approval = domainv1.ApprovalState_APPROVAL_STATE_APPROVED
	if got, err := a.Decided(t.Context(), "other"); err == nil || got != firstjob.Undecided {
		t.Fatalf("approval for another run: %v, %v", got, err)
	}
	if _, err := a.Progress(t.Context(), "other", 0); err == nil {
		t.Fatal("followed another run")
	}
}

// box is a copy of a folder: what the agent changed, and what a test run leaves.
type sandbox struct {
	files  map[string]string
	leaves map[string]string
	exit   int
	calls  []string
	undo   string
}

func (s *sandbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	call := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1")
	s.calls = append(s.calls, call)
	switch call {
	case "POST /sandboxes":
		_, _ = io.WriteString(w, `{"id":"box"}`)
	case "POST /sandboxes/box/exec":
		var input map[string]any
		if json.NewDecoder(r.Body).Decode(&input) != nil || input["executionMode"] != "protected" || input["isolationLevel"] != "full" || input["allowNetwork"] != false || input["disableHostHome"] != true {
			http.Error(w, "tests need a protected copy without network or host home", http.StatusBadRequest)
			return
		}
		for path, kind := range s.leaves {
			s.files[path] = kind
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"exitCode": s.exit, "stdout": "8 passed", "stderr": "warned"})
	case "GET /sandboxes/box/diff":
		var files []map[string]string
		for path, kind := range s.files {
			files = append(files, map[string]string{"filePath": path, "changeType": kind})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
	case "DELETE /sandboxes/box/files/content":
		delete(s.files, r.URL.Query().Get("path"))
	case "POST /sandboxes/box/undo":
		if s.undo != "" {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, s.undo)
		} else {
			_, _ = io.WriteString(w, `{"sandboxId":"box","undoneAt":"2026-12-27T04:00:00Z"}`)
		}
	}
}

func TestATryIsThrownAway(t *testing.T) {
	s := &sandbox{files: map[string]string{}, exit: 1}
	said, err := Boxes{served(t, s)}.Try(context.Background(), "/p", []string{"python3", "-m", "pytest"}, nil)
	if err != nil || said.ExitCode != 1 || !strings.Contains(said.Output, "8 passed") || !strings.Contains(said.Output, "warned") {
		t.Errorf("%+v, %v", said, err)
	}
	if s.calls[len(s.calls)-1] != "DELETE /sandboxes/box" {
		t.Errorf("the copy stays: %v", s.calls)
	}
	s.exit = 127
	if _, err := (Boxes{served(t, s)}).Try(context.Background(), "/p", []string{"python3"}, nil); err == nil || s.calls[len(s.calls)-1] != "DELETE /sandboxes/box" {
		t.Errorf("a program that is not there gives %v, %v", err, s.calls)
	}
}

func TestWhatTheTestsLeaveIsNotTheAgentsWork(t *testing.T) {
	s := &sandbox{files: map[string]string{"a.py": "modified"}, leaves: map[string]string{"report 1.xml": "added"}}
	if _, err := (Boxes{served(t, s)}).Again(context.Background(), "box", "/p", []string{"x"}, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.files) != 1 || s.files["a.py"] == "" {
		t.Errorf("the copy has %v", s.files)
	}
	s.leaves = map[string]string{"b.py": "modified"}
	if _, err := (Boxes{served(t, s)}).Again(context.Background(), "box", "/p", []string{"x"}, nil); err == nil {
		t.Error("tests that change the project's own files are not noticed")
	}
}

func TestARefusedUndoNamesTheFiles(t *testing.T) {
	s := &sandbox{undo: `{"error":"changed","code":409,"success":false,"details":{"changedFiles":["a.py"]}}`}
	err := Boxes{served(t, s)}.Undo(context.Background(), "box")
	var changed *firstjob.ChangedSince
	if !errors.As(err, &changed) || !slices.Equal(changed.Files, []string{"a.py"}) {
		t.Errorf("it says %v", err)
	}
	s.undo = ""
	if err := (Boxes{served(t, s)}).Undo(context.Background(), "box"); err != nil {
		t.Error(err)
	}
}

type backups struct {
	destinationsconnect.UnimplementedDestinationsServiceHandler
	plansconnect.UnimplementedPlansServiceHandler
	drillsconnect.UnimplementedRecoveryDrillsServiceHandler
	runsconnect.UnimplementedRunsServiceHandler
	eligible bool
	ran      string
}

func (*backups) ListTargetStatus(context.Context, *connect.Request[runsv1.ListTargetStatusRequest]) (*connect.Response[runsv1.ListTargetStatusResponse], error) {
	return connect.NewResponse(&runsv1.ListTargetStatusResponse{Statuses: []*runsv1.TargetStatus{
		{LastRunStatus: runsv1.RunStatus_RUN_STATUS_PARTIAL_FAILED, LastSuccessAt: timestamppb.New(time.Unix(100, 0))},
		{LastRunStatus: runsv1.RunStatus_RUN_STATUS_COMPLETED, LastSuccessAt: timestamppb.New(time.Unix(200, 0))},
	}}), nil
}

func (*backups) ListDestinations(context.Context, *connect.Request[destinationsv1.ListDestinationsRequest]) (*connect.Response[destinationsv1.ListDestinationsResponse], error) {
	return connect.NewResponse(&destinationsv1.ListDestinationsResponse{Destinations: []*destinationsv1.Destination{{Id: "d1", Name: "USB disk"}}}), nil
}

func (*backups) ListPlans(context.Context, *connect.Request[plansv1.ListPlansRequest]) (*connect.Response[plansv1.ListPlansResponse], error) {
	return connect.NewResponse(&plansv1.ListPlansResponse{Plans: []*plansv1.Plan{
		{Id: "nightly", Enabled: true, Schedule: "0 3 * * *", DestinationIds: []string{"d1", "gone"}}, {Id: "by-hand", Enabled: true, DestinationIds: []string{"d1"}},
	}}), nil
}

func (b *backups) PreviewDrill(context.Context, *connect.Request[drillsv1.PreviewDrillRequest]) (*connect.Response[drillsv1.PreviewDrillResponse], error) {
	return connect.NewResponse(&drillsv1.PreviewDrillResponse{Eligible: b.eligible, Reason: "no copy yet"}), nil
}

func (b *backups) RunDrill(_ context.Context, r *connect.Request[drillsv1.RunDrillRequest]) (*connect.Response[drillsv1.RunDrillResponse], error) {
	b.ran = r.Msg.GetPlanId()
	return connect.NewResponse(&drillsv1.RunDrillResponse{}), nil
}

func (*backups) ListDrills(context.Context, *connect.Request[drillsv1.ListDrillsRequest]) (*connect.Response[drillsv1.ListDrillsResponse], error) {
	at := timestamppb.Now()
	return connect.NewResponse(&drillsv1.ListDrillsResponse{Drills: []*drillsv1.RecoveryDrill{
		{RequestedAt: at, Status: drillsv1.DrillStatus_DRILL_STATUS_RUNNING}, {RequestedAt: at, FinishedAt: at, Status: drillsv1.DrillStatus_DRILL_STATUS_VERIFIED}, {RequestedAt: at, FinishedAt: at, Status: drillsv1.DrillStatus_DRILL_STATUS_FAILED},
		{RequestedAt: at, FinishedAt: at, Status: drillsv1.DrillStatus_DRILL_STATUS_NOT_TESTED},
	}}), nil
}

func TestCopiesAreReadAndPractised(t *testing.T) {
	b := &backups{}
	mux := http.NewServeMux()
	mux.Handle(destinationsconnect.NewDestinationsServiceHandler(b))
	mux.Handle(plansconnect.NewPlansServiceHandler(b))
	mux.Handle(drillsconnect.NewRecoveryDrillsServiceHandler(b))
	mux.Handle(runsconnect.NewRunsServiceHandler(b))
	copies, ctx := Copies{served(t, mux)}, context.Background()
	if health, err := copies.Health(ctx); err != nil || !health.Failed || health.LastAt.Unix() != 200 {
		t.Fatalf("one recent success cannot hide a partial backup: %+v, %v", health, err)
	}
	plans, err := copies.Plans(ctx)
	if err != nil || len(plans) != 2 || !plans[0].On || !slices.Equal(plans[0].Places, []string{"USB disk"}) || plans[1].On {
		t.Errorf("the plans are %+v, %v", plans, err)
	}
	practices, err := copies.Practices(ctx)
	if err != nil || len(practices) != 3 || !practices[0].Running || !practices[1].Worked || practices[2].Worked || practices[2].Running {
		t.Errorf("the practices are %+v, %v", practices, err)
	}
	if err := copies.Practise(ctx, "nightly", "k"); err == nil || b.ran != "" {
		t.Errorf("without a copy it practises %q, %v", b.ran, err)
	}
	b.eligible = true
	if err := copies.Practise(ctx, "nightly", "k"); err != nil || b.ran != "nightly" {
		t.Errorf("it practises %q, %v", b.ran, err)
	}
}

func TestFirstJobUsesTheSelectedDriversExecutionCheck(t *testing.T) {
	for _, tc := range []struct {
		answer string
		want   error
	}{
		{`{"available":true,"protectedExecution":true}`, nil},
		{`{"available":false,"protectedExecution":true}`, firstjob.ErrNoDriver},
		{`{"available":true,"protectedExecution":false}`, firstjob.ErrNoDriver},
		{`{"available":true,"protectedExecution":null}`, firstjob.ErrNoDriver},
		{`{"available":true,"protectedExecution":"true"}`, firstjob.ErrNoDriver},
	} {
		app := served(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/v1/driver/info" {
				t.Errorf("a direct answer must not trigger other probes: %s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, tc.answer)
		}))
		if err := (Boxes{app}).Ready(t.Context()); !errors.Is(err, tc.want) {
			t.Errorf("readiness %s = %v, want %v", tc.answer, err, tc.want)
		}
	}
}

func TestFirstJobChecksAvailabilityInsideSuccessfulResponses(t *testing.T) {
	// Older Workspace Sandbox versions expose containment through options.
	const options = `{"currentDriver":"safe","options":[{"id":"safe","capabilities":{"filesystemIsolation":true,"processIsolation":true,"networkIsolation":true}}]}`
	for _, raw := range []string{`{"available":false}`, `{}`, `{"available":true}`} {
		app := served(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/driver/options" {
				_, _ = io.WriteString(w, options)
				return
			}
			if r.URL.Path != "/api/v1/driver/info" {
				t.Errorf("unexpected request %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, raw)
		}))
		if err := (Boxes{app}).Ready(t.Context()); (err == nil) != (raw == `{"available":true}`) {
			t.Errorf("driver %q: %v", raw, err)
		}
	}
	tracking := served(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			_, _ = io.WriteString(w, `{"available":true}`)
			return
		}
		_, _ = io.WriteString(w, strings.Replace(options, `"processIsolation":true`, `"processIsolation":false`, 1))
	}))
	if err := (Boxes{tracking}).Ready(t.Context()); !errors.Is(err, firstjob.ErrNoDriver) {
		t.Errorf("tracking-only driver: %v", err)
	}
	if err := (Boxes{tracking}).Undo(t.Context(), "box"); err == nil {
		t.Error("undo without confirmation")
	}
	m, agents := newManager(t)
	if agents.Ready(t.Context()) == nil {
		t.Fatal("initializing service accepted jobs")
	}
	m.ready = true
	if err := agents.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestFirstJobNeedsTheReviewPolicyAndVerifiedDiff(t *testing.T) {
	m, agents := newManager(t)
	if _, err := agents.Start(t.Context(), firstjob.Task{Key: "one"}); err == nil || m.asked != nil {
		t.Fatal("no agent selected")
	}
	agents.Defaults = func() (*domainv1.AgentProfile, error) { return &domainv1.AgentProfile{}, nil }
	if _, err := agents.Start(t.Context(), firstjob.Task{Key: "one", ID: "task", Role: "chosen"}); err == nil || m.asked != nil {
		t.Fatal("missing protected sandbox")
	}
	m.diff = &domainv1.RunDiff{RunId: "run", Files: []*domainv1.FileDiff{{Path: "z", Patch: "-z\n+changed"}, {Path: "a", Patch: "-a\n+fixed"}}}
	if _, err := agents.Review(t.Context(), "run"); err == nil {
		t.Error("unverified changes accepted")
	}
	m.diff.FileCountVerified = true
	if _, err := agents.Review(t.Context(), "run"); err == nil {
		t.Fatal("accepted file summaries without the complete patch")
	}
	m.diff.Content = "-z\n+changed\n-a\n+fixed"
	if files, err := agents.Review(t.Context(), "run"); err != nil || len(files.Files) != 2 || files.Files[0].Path != "a" {
		t.Fatalf("changes %v, %v", files, err)
	}
	m.diff.Files[0].Patch = ""
	if _, err := agents.Review(t.Context(), "run"); err == nil {
		t.Error("missing patch accepted")
	}
}

func TestAnEmptyCommandResponseIsNotASuccess(t *testing.T) {
	app := served(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"stdout":"10 passed"}`)
	}))
	b := Boxes{app}
	if _, err := b.Try(t.Context(), "/p", []string{"test"}, nil); err == nil {
		t.Fatal("missing copy id")
	}
	if _, err := b.exec(t.Context(), "box", []string{"test"}, nil); err == nil {
		t.Fatal("missing exit status")
	}
}

func TestReviewedDecisionsCarryTheOriginalPatchAndNeverFallBack(t *testing.T) {
	m, a := newManager(t)
	ctx := t.Context()
	const content = "diff --git a/beta b/beta\n-old\n+fixed\ndiff --git a/alpha b/alpha\n-first\n+last\n"
	m.diff = &domainv1.RunDiff{RunId: "run", Content: content, FileCountVerified: true, Files: []*domainv1.FileDiff{{Path: "beta", Patch: "diff --git a/beta b/beta\n-old\n+fixed"}, {Path: "alpha", Patch: "diff --git a/alpha b/alpha\n-first\n+last\n"}}}
	r, err := a.Review(ctx, "run")
	if err != nil || len(r.Files) != 2 || r.Files[0].Path != "alpha" {
		t.Fatalf("review=%+v, error=%v", r, err)
	}
	const expected = "d4366dd4c6a5d77587ef96e2fda70a69acbcfc9d07447c9b9d33adf95f66a9b4"
	if r.PatchSHA256 != expected {
		t.Fatal("hashed the sorted summaries instead of complete bytes")
	}
	for _, bad := range []string{"", expected[1:], strings.ToUpper(expected), strings.Repeat("z", 64)} {
		if a.Keep(ctx, "run", bad) == nil || a.Discard(ctx, "run", bad) == nil {
			t.Fatal("invalid patch digest reached manager")
		}
	}
	if m.approvedPatch != "" || m.rejectedPatch != "" {
		t.Fatal("invalid decisions reached manager")
	}
	m.changeStatus = "rejected"
	if err := a.Keep(ctx, "run", expected); err != nil || m.approvedPatch != expected {
		t.Fatalf("approval lost review: %v", err)
	}
	if err := a.Discard(ctx, "run", expected); err != nil || m.rejectedPatch != expected {
		t.Fatalf("rejection lost review: %v", err)
	}
	m.trouble = connect.NewError(connect.CodeUnimplemented, errors.New("older manager"))
	if !errors.Is(a.Keep(ctx, "run", expected), firstjob.ErrReviewUnavailable) || !errors.Is(a.Discard(ctx, "run", expected), firstjob.ErrReviewUnavailable) || m.legacyCalls != 0 {
		t.Fatal("unavailable reviewed decision fell back to unchecked legacy request")
	}
	m.diff.Content += "+not shown in preview\n"
	if _, err := a.Review(ctx, "run"); err == nil {
		t.Fatal("approval could include invisible changes")
	}
	m.diff.Content = content
	m.diff.Files[1].Path = "beta"
	if _, err := a.Review(ctx, "run"); err == nil {
		t.Fatal("duplicate filename in review")
	}
}
