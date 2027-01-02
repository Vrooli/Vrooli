package tasks

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type server struct {
	tasksconnect.TaskServiceClient
	planned []*tasksv1.PlanTaskRequest
	updated []*tasksv1.UpdateTaskRequest
	fails   error
}

func (s *server) PlanTask(_ context.Context, r *connect.Request[tasksv1.PlanTaskRequest]) (*connect.Response[tasksv1.PlanTaskResponse], error) {
	s.planned = append(s.planned, r.Msg)
	return connect.NewResponse(&tasksv1.PlanTaskResponse{Task: &tasksv1.Task{Id: "t1", Spec: r.Msg.Spec, State: tasksv1.TaskState_TASK_STATE_WAITING_FOR_COMPUTER, HoldDetail: "Waiting for Mac"}}), s.fails
}

func (s *server) UpdateTask(_ context.Context, r *connect.Request[tasksv1.UpdateTaskRequest]) (*connect.Response[tasksv1.UpdateTaskResponse], error) {
	s.updated = append(s.updated, r.Msg)
	return connect.NewResponse(&tasksv1.UpdateTaskResponse{Task: &tasksv1.Task{Id: r.Msg.Id}}), s.fails
}

func (s *server) ListTasks(context.Context, *connect.Request[tasksv1.ListTasksRequest]) (*connect.Response[tasksv1.ListTasksResponse], error) {
	return connect.NewResponse(&tasksv1.ListTasksResponse{UnreadComputerIds: []string{"node:mac"}, UnreadApps: []string{"agent-manager"}}), nil
}

func run(t *testing.T, s *server, args ...string) (string, error) {
	t.Helper()
	for _, c := range group(s).Subcommands {
		if c.Name != args[0] {
			continue
		}
		if err := c.Args.Validate(); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		ctx, err := cliapp.NewTestRunContextFromArgs(c.Args, args[1:], nil, &out, &out)
		if err == nil {
			err = c.RunCtx(ctx)
		}
		return out.String(), err
	}
	t.Fatalf("no command %s", args[0])
	return "", nil
}

func TestPlanSaysWhatWasTyped(t *testing.T) {
	s := &server{}
	out, err := run(t, s, "plan", "--computer", "node:mac", "--title", "Nightly", "--memory", "8GB", "--takes", "90m", "--when", "2027-01-31T22:00:00Z", "--every", "weekday", "--time-zone", "Europe/Paris", "--", "make", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Waiting for Mac") {
		t.Errorf("output = %s", out)
	}
	req := s.planned[0]
	spec := req.Spec
	if strings.Join(spec.Command.Argv, " ") != "make --all" || spec.Need.MemoryBytes != 8<<30 || spec.Need.Expected.AsDuration() != 90*time.Minute ||
		spec.When.GetAt().AsTime().Hour() != 22 || spec.Repeat.Rule != tasksv1.RepeatRule_REPEAT_RULE_WEEKDAYS || spec.Repeat.TimeZone != "Europe/Paris" || req.IdempotencyKey == "" {
		t.Errorf("request = %v", req)
	}
}

func TestMistakesAreCaughtBeforeAnythingIsSent(t *testing.T) {
	s := &server{}
	for _, args := range [][]string{
		{"plan"}, {"plan", "--kind", "render", "--", "ls"}, {"plan", "--memory", "8", "--", "ls"}, {"plan", "--memory", "NaNGB", "--", "ls"},
		{"plan", "--cores", "NaN", "--", "ls"}, {"plan", "--when", "tomorrow", "--", "ls"}, {"plan", "--kind", "render", "--input", "scene"},
		{"keep-going", "t1", "-1h"}, {"restore", "t1", "soon"}, {"reschedule", "t1"},
	} {
		if _, err := run(t, s, args...); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	if len(s.planned)+len(s.updated) != 0 {
		t.Error("a mistake reached the server")
	}
}

func TestALostAnswerSaysHowToAskAgain(t *testing.T) {
	s := &server{fails: connect.NewError(connect.CodeUnavailable, errors.New("gone"))}
	_, err := run(t, s, "stop", "t1")
	if err == nil || !strings.Contains(err.Error(), "--key "+s.updated[0].IdempotencyKey) {
		t.Fatalf("err = %v", err)
	}
	s.fails = nil
	if _, err := run(t, s, "stop", "t1", "--key", s.updated[0].IdempotencyKey); err != nil || s.updated[1].IdempotencyKey != s.updated[0].IdempotencyKey {
		t.Fatalf("the second try is another request: %v", err)
	}
}

func TestTheListNamesWhatItCouldNotRead(t *testing.T) {
	out, err := run(t, &server{}, "list")
	if err != nil || !strings.Contains(out, "node:mac") || !strings.Contains(out, "agent-manager") {
		t.Fatalf("list = %s, %v", out, err)
	}
	out, err = run(t, &server{}, "list", "--json")
	if err != nil || !strings.Contains(out, "node:mac") || !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatalf("json = %s, %v", out, err)
	}
}

func TestATaskWeLostTrackOfIsNotCalledFailed(t *testing.T) {
	const detail = "It may have finished, or may still be running. Running it again may do the work twice."
	task := &tasksv1.Task{Id: "t1", ComputerName: "Mac", State: tasksv1.TaskState_TASK_STATE_FAILED, Spec: &tasksv1.TaskSpec{Title: "Long"}, FinishedAt: timestamppb.Now(), Failure: &tasksv1.Failure{Kind: "computer_lost", Detail: detail}}
	shown := taskLine(task) + "\n" + strings.Join(details(task), "\n")
	if strings.Contains(strings.ToLower(shown), "failed") || strings.Contains(shown, "Finished") || !strings.Contains(shown, "lost track of on Mac") || !strings.Contains(shown, "We lost track of it. "+detail) {
		t.Errorf("shown = %s", shown)
	}
	task.Failure = &tasksv1.Failure{Kind: "command_failed", Detail: "exit status 3"}
	if shown := taskLine(task) + strings.Join(details(task), "\n"); !strings.Contains(shown, "failed on Mac") || !strings.Contains(shown, "Failed: command failed exit status 3") {
		t.Errorf("shown = %s", shown)
	}
}

func TestARunningTaskSaysWhenItsLimitIsNotKept(t *testing.T) {
	const notKept = "time limit is not kept"
	task := &tasksv1.Task{State: tasksv1.TaskState_TASK_STATE_RUNNING, Spec: &tasksv1.TaskSpec{TimeLimit: durationpb.New(time.Hour)}}
	if shown := strings.Join(details(task), "\n"); !strings.Contains(shown, notKept) {
		t.Errorf("shown = %s", shown)
	}
	task.StartedAt = timestamppb.Now()
	if shown := strings.Join(details(task), "\n"); strings.Contains(shown, notKept) {
		t.Errorf("a computer that keeps limits: %s", shown)
	}
}
