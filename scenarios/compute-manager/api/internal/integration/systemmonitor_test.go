package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type tasksFixture struct {
	tasksconnect.UnimplementedTaskServiceHandler
	list   tasksv1.ListTasksResponse
	places []*tasksv1.Placement
	asked  *tasksv1.FindPlacesRequest

	rest    *tasksv1.RestTasksResponse
	restErr error
}

func (f *tasksFixture) FindPlaces(_ context.Context, req *connect.Request[tasksv1.FindPlacesRequest]) (*connect.Response[tasksv1.FindPlacesResponse], error) {
	f.asked = req.Msg
	return connect.NewResponse(&tasksv1.FindPlacesResponse{Placements: f.places}), nil
}

func (f *tasksFixture) serve(t *testing.T) *SystemMonitor {
	mux := http.NewServeMux()
	mux.Handle(tasksconnect.NewTaskServiceHandler(f))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &SystemMonitor{Client: server.Client(), Resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
}

// It must say what System Monitor will do, and never name the computer that is
// about to go, or one that costs money.
func TestWhereAPlannedTaskGoes(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	at := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	place := func(id string, edit func(*tasksv1.Placement)) *tasksv1.Placement {
		p := &tasksv1.Placement{Id: id, ComputerName: "Tower", Fits: true, Suggested: true, StartsAt: timestamppb.New(at)}
		if edit != nil {
			edit(p)
		}
		return p
	}
	for name, c := range map[string]struct {
		place *tasksv1.Placement
		want  rental.Spot
	}{
		"a free one":           {place("computer:2", nil), rental.Spot{Name: "Tower", At: at}},
		"the one that goes":    {place("rental:1", nil), rental.Spot{}},
		"another rented one":   {place("rental:2", nil), rental.Spot{Name: "Tower", At: at}},
		"one to rent":          {place("offer", func(p *tasksv1.Placement) { p.Offer = &rentalv1.Offer{} }), rental.Spot{}},
		"one to keep longer":   {place("rental:2", func(p *tasksv1.Placement) { p.RentalChange = &rentalv1.Change{} }), rental.Spot{}},
		"one nobody suggested": {place("computer:2", func(p *tasksv1.Placement) { p.Suggested = false }), rental.Spot{}},
	} {
		fixture := &tasksFixture{places: []*tasksv1.Placement{c.place}}
		fixture.list.Tasks = []*tasksv1.Task{{Id: "t1", ComputerId: "rental:1", Spec: &tasksv1.TaskSpec{Title: "Render"}}}
		got, err := fixture.serve(t).NextPlace(t.Context(), "t1", "rental:1")
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
		if fixture.asked.GetTaskId() != "t1" || fixture.asked.GetSpec().GetTitle() != "Render" || fixture.asked.GetLeavingComputerId() != "rental:1" {
			t.Errorf("%s: asked %v", name, fixture.asked)
		}
	}
}

func (f *tasksFixture) ListTasks(context.Context, *connect.Request[tasksv1.ListTasksRequest]) (*connect.Response[tasksv1.ListTasksResponse], error) {
	return connect.NewResponse(&f.list), nil
}

func (f *tasksFixture) GetTask(_ context.Context, req *connect.Request[tasksv1.GetTaskRequest]) (*connect.Response[tasksv1.GetTaskResponse], error) {
	for _, t := range f.list.Tasks {
		if t.Id == req.Msg.Id {
			return connect.NewResponse(&tasksv1.GetTaskResponse{Task: t}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, nil)
}

func TestTaskFactsDecideWhenAComputerMayGo(t *testing.T) {
	const here = "rental:1"
	fixture := &tasksFixture{}
	task := func(id string, state tasksv1.TaskState, files *tasksv1.Files) *tasksv1.Task {
		return &tasksv1.Task{Id: id, ComputerId: here, State: state, Spec: &tasksv1.TaskSpec{Title: id, Files: files}}
	}
	back := func(state string) *tasksv1.Files {
		return &tasksv1.Files{ReturnPath: "/out", State: state, Place: "Tower"}
	}
	fixture.list.Tasks = []*tasksv1.Task{
		task("running", tasksv1.TaskState_TASK_STATE_RUNNING, back("sent")),
		task("planned", tasksv1.TaskState_TASK_STATE_PLANNED, nil),
		task("done, files home", tasksv1.TaskState_TASK_STATE_DONE, back("home")),
		task("done, no files", tasksv1.TaskState_TASK_STATE_DONE, nil),
		task("failed, files returning", tasksv1.TaskState_TASK_STATE_FAILED, back("returning")),
		task("done, file state unknown", tasksv1.TaskState_TASK_STATE_DONE, back("")),
		{Id: "elsewhere", ComputerId: "rental:2", State: tasksv1.TaskState_TASK_STATE_RUNNING},
	}
	monitor := fixture.serve(t)

	if _, err := monitor.On(t.Context(), here, true); err == nil {
		t.Fatal("nobody asked its queue, and it looks empty")
	}
	if _, err := monitor.On(t.Context(), here, false); err != nil {
		t.Fatalf("a computer that has not joined has no queue to ask: %v", err)
	}
	fixture.list.ReadComputerIds = []string{here}
	got, err := monitor.On(t.Context(), here, true)
	if err != nil {
		t.Fatal(err)
	}
	mayGo := map[string]bool{}
	for _, task := range got {
		mayGo[task.ID] = task.Finished && task.FilesHome
	}
	want := map[string]bool{"running": false, "planned": false, "done, files home": true, "done, no files": true, "failed, files returning": false, "done, file state unknown": false}
	if len(mayGo) != len(want) {
		t.Fatalf("got %v", mayGo)
	}
	for id, may := range want {
		if mayGo[id] != may {
			t.Errorf("%s: may go is %v", id, mayGo[id])
		}
	}
	if known, err := monitor.Get(t.Context(), []string{"running", "forgotten"}); err != nil || len(known) != 1 || !known[0].Running {
		t.Fatalf("%v %v", known, err)
	}
	fixture.list.ReadComputerIds, fixture.list.UnreadComputerIds = nil, []string{here}
	if _, err := monitor.On(t.Context(), here, true); !errors.Is(err, rental.ErrNotHeard) {
		t.Fatalf("a queue that could not be read: %v", err)
	}
	fixture.list.ReadComputerIds, fixture.list.UnreadComputerIds, fixture.list.UnreadApps = []string{here}, nil, []string{"scenario-to-cloud"}
	if known, err := monitor.On(t.Context(), here, true); len(known) != len(want) || plain.Of(err, "") != "Work started by Scenario to Cloud could not be read" {
		t.Fatalf("another app's work could not be read. That is said, beside the tasks that are known: %v %v", known, err)
	}
}

// Work another app put into a computer's queue is in its image. A website it
// runs there isn't in any queue.
func TestOnlyWorkOutsideEveryQueueIsOutside(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	for name, c := range map[string]struct {
		task    *tasksv1.Task
		outside bool
	}{
		"a website":                    {&tasksv1.Task{Id: "scenario-to-cloud:7", OwnerApp: "scenario-to-cloud"}, true},
		"another app's job in a queue": {&tasksv1.Task{Id: "queue:7", OwnerApp: "test-genie"}, false},
		"a task of its own":            {&tasksv1.Task{Id: "7"}, false},
	} {
		if got := taskOf(c.task).Outside; got != c.outside {
			t.Errorf("%s: outside is %v", name, got)
		}
	}
}

func (f *tasksFixture) RestTasks(context.Context, *connect.Request[tasksv1.RestTasksRequest]) (*connect.Response[tasksv1.RestTasksResponse], error) {
	return connect.NewResponse(f.rest), f.restErr
}

// Only a queue that confirmed it is empty of them lets an image be saved.
func TestTasksAreOutOnlyWhenTheQueueSaysSo(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	for name, c := range map[string]struct {
		fixture *tasksFixture
		out     bool
	}{
		"out":           {&tasksFixture{rest: &tasksv1.RestTasksResponse{Resting: true}}, true},
		"still saving":  {&tasksFixture{rest: &tasksv1.RestTasksResponse{Ending: []*tasksv1.RestingTask{{Id: "t1", Title: "Render"}}}}, false},
		"not confirmed": {&tasksFixture{rest: &tasksv1.RestTasksResponse{}}, false},
		"no answer":     {&tasksFixture{restErr: connect.NewError(connect.CodeUnavailable, errors.New("away"))}, false},
	} {
		ending, err := c.fixture.serve(t).Rest(t.Context(), "rental:1")
		if out := err == nil && len(ending) == 0; out != c.out {
			t.Errorf("%s: %v %v", name, ending, err)
		}
	}
}
