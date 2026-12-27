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
	profile  *domainv1.AgentProfile
	asked    *apiv1.CreateRunRequest
	status   domainv1.RunStatus
	refuse   bool
	approval domainv1.ApprovalState
	trouble  error
}

func (m *manager) ListProfiles(context.Context, *connect.Request[apiv1.ListProfilesRequest]) (*connect.Response[apiv1.ListProfilesResponse], error) {
	return connect.NewResponse(&apiv1.ListProfilesResponse{Profiles: []*domainv1.AgentProfile{{Id: "0", ProfileKey: "other"}, m.profile}}), nil
}

func (m *manager) Health(context.Context, *connect.Request[apiv1.HealthRequest]) (*connect.Response[apiv1.HealthResponse], error) {
	return connect.NewResponse(&apiv1.HealthResponse{}), nil
}

func (m *manager) CreateTask(_ context.Context, r *connect.Request[apiv1.CreateTaskRequest]) (*connect.Response[apiv1.CreateTaskResponse], error) {
	task := r.Msg.GetTask()
	task.Id = "task"
	return connect.NewResponse(&apiv1.CreateTaskResponse{Task: task}), nil
}

func (m *manager) CreateRun(_ context.Context, r *connect.Request[apiv1.CreateRunRequest]) (*connect.Response[apiv1.CreateRunResponse], error) {
	m.asked = r.Msg
	return connect.NewResponse(&apiv1.CreateRunResponse{Run: &domainv1.Run{Id: "run"}}), nil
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
		if err := agents.Keep(context.Background(), "run"); err == nil || errors.Is(err, firstjob.ErrAskThere) != there {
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
	id, err := agents.Start(ctx, firstjob.Task{Key: "k", Title: "Fix", Prompt: "do it", Folder: "/home/me/p", Role: "code.default.claude"})
	if err != nil || id != "run" {
		t.Fatalf("%q, %v", id, err)
	}
	if m.asked.GetRunMode() != domainv1.RunMode_RUN_MODE_SANDBOXED || m.asked.GetInlineConfig().GetRoleRef() != "code.default.claude" || m.asked.GetProfileRef().GetProfileKey() != "me/first-job" || !strings.HasSuffix(m.asked.GetIdempotencyKey(), "k") {
		t.Errorf("it asks for %v", m.asked)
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
	if m.refuse = true; agents.Keep(ctx, id) == nil {
		t.Error("changes that were not saved count as saved")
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
	eligible bool
	ran      string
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
	copies, ctx := Copies{served(t, mux)}, context.Background()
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
