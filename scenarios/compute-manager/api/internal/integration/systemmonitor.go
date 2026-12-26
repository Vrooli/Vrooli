package integration

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/naming"
	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
)

// Resolve finds another app on this computer.
type Resolve func(ctx context.Context, scenario string) (string, error)

// quick bounds a question to another app, so that a silent one never holds up
// an end time.
const quick = 5 * time.Second

// looking is longer than System Monitor itself waits for the other computers.
const looking = 10 * time.Second

func (resolve Resolve) address(ctx context.Context, scenario string) (string, error) {
	base, err := resolve(ctx, scenario)
	if err != nil {
		return "", away(scenario, err)
	}
	return strings.TrimRight(base, "/"), nil
}

// Away is another app that cannot be reached. Its text ends up in front of a
// person, so the cause goes to the log.
type Away struct {
	App   string
	Cause error
}

func (a *Away) Error() string { return a.App + " is not running" }
func (a *Away) Plain() string { return a.Error() }
func (a *Away) Unwrap() error { return a.Cause }

var appNames = map[string]string{"system-monitor": "System Monitor", "treasury": "Treasury", "vrooli-bridge": "Bridge",
	"scenario-to-cloud": "Scenario to Cloud", "agent-manager": "Agent Manager", "device-control": "Device Control"}

func nameOf(scenario string) string {
	if name := appNames[scenario]; name != "" {
		return name
	}
	return scenario
}

func away(scenario string, cause error) error {
	slog.Warn("another app cannot be reached", "app", scenario, "error", cause)
	return &Away{App: nameOf(scenario), Cause: cause}
}

// SystemMonitor reads task records for the rental engine.
type SystemMonitor struct {
	Resolve Resolve
	Client  *http.Client
}

var _ rental.Tasks = (*SystemMonitor)(nil)

func (s *SystemMonitor) service(ctx context.Context) (tasksconnect.TaskServiceClient, error) {
	base, err := s.Resolve.address(ctx, "system-monitor")
	if err != nil {
		return nil, err
	}
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	return tasksconnect.NewTaskServiceClient(client, base), nil
}

// Get leaves out a task System Monitor does not have.
func (s *SystemMonitor) Get(ctx context.Context, ids []string) ([]rental.Task, error) {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := s.service(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]rental.Task, 0, len(ids))
	for _, id := range ids {
		found, err := service.GetTask(ctx, connect.NewRequest(&tasksv1.GetTaskRequest{Id: id}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read task: %w", err)
		}
		out = append(out, taskOf(found.Msg.GetTask()))
	}
	return out, nil
}

// On lists what a computer has to do. A queue that could not be read is an
// error beside what is known, because a short answer would let the computer go.
func (s *SystemMonitor) On(ctx context.Context, computerID string, joined bool) ([]rental.Task, error) {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := s.service(ctx)
	if err != nil {
		return nil, err
	}
	list, err := service.ListTasks(ctx, connect.NewRequest(&tasksv1.ListTasksRequest{ComputerId: computerID}))
	if err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}
	var out []rental.Task
	for _, t := range list.Msg.GetTasks() {
		if t.GetComputerId() == computerID {
			out = append(out, taskOf(t))
		}
	}
	if unread := list.Msg.GetUnreadApps(); len(unread) > 0 {
		var names []string
		for _, app := range unread {
			names = append(names, nameOf(app))
		}
		return out, plain.New("Work started by " + strings.Join(names, " or ") + " could not be read")
	}
	// When Bridge is silent, System Monitor names a computer in neither list.
	if slices.Contains(list.Msg.GetUnreadComputerIds(), computerID) || joined && !slices.Contains(list.Msg.GetReadComputerIds(), computerID) {
		return out, rental.ErrNotHeard
	}
	return out, nil
}

// NextPlace is what System Monitor will do with a planned task once its computer
// is gone: it takes the suggested place when that costs nothing.
func (s *SystemMonitor) NextPlace(ctx context.Context, taskID, leaving string) (rental.Spot, error) {
	ctx, cancel := context.WithTimeout(ctx, looking)
	defer cancel()
	service, err := s.service(ctx)
	if err != nil {
		return rental.Spot{}, err
	}
	task, err := service.GetTask(ctx, connect.NewRequest(&tasksv1.GetTaskRequest{Id: taskID}))
	if err != nil {
		return rental.Spot{}, fmt.Errorf("read a planned task: %w", err)
	}
	found, err := service.FindPlaces(ctx, connect.NewRequest(&tasksv1.FindPlacesRequest{TaskId: taskID, Spec: task.Msg.GetTask().GetSpec(), LeavingComputerId: leaving}))
	if err != nil {
		return rental.Spot{}, fmt.Errorf("look for another place: %w", err)
	}
	for _, p := range found.Msg.GetPlacements() {
		// A System Monitor that doesn't know the field may still suggest the
		// computer that goes. No other one is named then.
		if !p.GetSuggested() || p.GetOffer() != nil || p.GetRentalChange() != nil || p.GetId() == leaving {
			continue
		}
		spot := rental.Spot{Name: p.GetComputerName()}
		if at := p.GetStartsAt(); at.IsValid() {
			spot.At = at.AsTime()
		}
		return spot, nil
	}
	return rental.Spot{}, nil
}

// GoOn asks what a repeating task would rent next month.
func (s *SystemMonitor) GoOn(ctx context.Context, taskID string) (*rentalv1.Change, error) {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := s.service(ctx)
	if err != nil {
		return nil, err
	}
	found, err := service.FindRentalChange(ctx, connect.NewRequest(&tasksv1.FindRentalChangeRequest{TaskId: taskID, Wish: &tasksv1.FindRentalChangeRequest_GoOn{GoOn: true}}))
	switch connect.CodeOf(err) {
	case connect.CodeNotFound, connect.CodeFailedPrecondition:
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read a task's next rounds: %w", err)
	}
	return found.Msg.GetRentalChange(), nil
}

// resting is longer than System Monitor itself waits for the computer.
const resting = 20 * time.Second

// Rest has a computer's tasks taken out of its queue before it is parked.
func (s *SystemMonitor) Rest(ctx context.Context, computerID string) ([]rental.Task, error) {
	ctx, cancel := context.WithTimeout(ctx, resting)
	defer cancel()
	service, err := s.service(ctx)
	if err != nil {
		return nil, err
	}
	got, err := service.RestTasks(ctx, connect.NewRequest(&tasksv1.RestTasksRequest{ComputerId: computerID}))
	if connect.CodeOf(err) == connect.CodeUnavailable {
		slog.Warn("tasks were not taken off a computer", "computer", computerID, "error", err)
		return nil, plain.New("System Monitor or that computer does not answer")
	}
	if err != nil {
		return nil, fmt.Errorf("take tasks off a computer: %w", err)
	}
	var out []rental.Task
	for _, t := range got.Msg.GetEnding() {
		// Nothing here says whether its title was typed as a command.
		out = append(out, rental.Task{ID: t.GetId(), Title: naming.UnnamedTask})
	}
	if len(out) == 0 && !got.Msg.GetResting() {
		return nil, plain.New("System Monitor did not confirm it")
	}
	return out, nil
}

func taskOf(t *tasksv1.Task) rental.Task {
	// System Monitor names work it did not send itself after the queue it is in.
	queued := strings.HasPrefix(t.GetId(), "queue:")
	title, command := naming.Task(t.GetSpec())
	out := rental.Task{Command: command, Itself: queued, Outside: !queued && t.GetOwnerApp() != "", DoneOn: t.GetDoneOnComputerId(), ID: t.GetId(), Title: title, AlwaysOn: t.GetState() == tasksv1.TaskState_TASK_STATE_ALWAYS_ON || t.GetSpec().GetAlwaysOn()}
	switch t.GetState() {
	case tasksv1.TaskState_TASK_STATE_DONE, tasksv1.TaskState_TASK_STATE_FAILED, tasksv1.TaskState_TASK_STATE_STOPPED:
		out.Finished = true
	case tasksv1.TaskState_TASK_STATE_RUNNING, tasksv1.TaskState_TASK_STATE_ALWAYS_ON:
		out.Running = true
	}
	if at := t.GetEndsAt(); at.IsValid() {
		out.EndsAt = at.AsTime()
	}
	if at := t.GetSpec().GetWhen().GetAt(); at.IsValid() {
		out.At = at.AsTime()
	}
	if next := t.GetNextRounds(); len(next) > 0 {
		out.At = next[0].AsTime()
	}
	switch files := t.GetSpec().GetFiles(); {
	case files.GetReturnPath() == "", files.GetState() == "none":
		out.FilesState, out.FilesHome = "none", true
	case files.GetState() == "home":
		out.FilesState, out.FilesHome = "copied", true
	default:
		out.FilesState, out.FilesPlace = "waiting", files.GetPlace()
	}
	return out
}
