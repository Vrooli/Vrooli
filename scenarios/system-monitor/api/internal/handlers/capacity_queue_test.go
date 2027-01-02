package handlers

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
)

func ownQueue(t *testing.T) *CapacityHandler {
	t.Helper()
	return NewCapacityHandler(&fakeCapacityProvider{}, slog.Default()).WithQueue(capacityapp.Service{}, t.TempDir())
}

func jobRequest(id string) *capacitypb.QueueJobRequest {
	return &capacitypb.QueueJobRequest{
		Id: id, Owner: "tasks", Command: []string{"true"}, Demand: &capacitypb.DeferredDemand{RamBytes: 64 << 20}, RunSeconds: 60,
		Start: "at", NotBefore: time.Now().Add(24 * time.Hour).Format(time.RFC3339), AskedByKind: "person",
	}
}

func control(t *testing.T, h *CapacityHandler, req *capacitypb.ControlJobRequest) *capacitypb.QueuedJob {
	t.Helper()
	res, err := h.ControlJob(context.Background(), connect.NewRequest(req))
	if err != nil {
		t.Fatalf("%s: %v", req.Action, err)
	}
	return res.Msg.Job
}

// A sender that loses the answer sends again. Whatever happened meanwhile, the
// work is queued once and the answer is the first record.
func TestQueueJobSentTwiceIsOneJob(t *testing.T) {
	h := ownQueue(t)
	send := func() *capacitypb.QueuedJob {
		t.Helper()
		res, err := h.QueueJob(context.Background(), connect.NewRequest(jobRequest("task-1")))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.Job
	}
	if first := send(); !first.Created || first.State != "queued" {
		t.Fatalf("first = %v", first)
	}
	if again := send(); again.Created || again.State != "queued" {
		t.Fatalf("again = %v", again)
	}
	control(t, h, &capacitypb.ControlJobRequest{Id: "task-1", Action: "cancel"})
	if after := send(); after.Created || after.State != "canceled" {
		t.Fatalf("after the cancel = %v; want the first record and its outcome", after)
	}
	res, err := h.GetCapacityQueue(context.Background(), connect.NewRequest(&capacitypb.GetCapacityQueueRequest{Ids: []string{"task-1", "never-sent"}}))
	if err != nil || len(res.Msg.Jobs) != 1 || res.Msg.Jobs[0].State != "canceled" {
		t.Fatalf("read by id = %v, %v; want only the job this computer knows", res, err)
	}
}

func TestControlJobRepeatsSafely(t *testing.T) {
	h := ownQueue(t)
	req := jobRequest("long")
	req.LimitSeconds = 3600
	if _, err := h.QueueJob(context.Background(), connect.NewRequest(req)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if job := control(t, h, &capacitypb.ControlJobRequest{Id: "long", Action: "extend", LimitSeconds: 7200}); job.LimitSeconds != 7200 {
			t.Fatalf("extended = %v", job)
		}
	}
	first := control(t, h, &capacitypb.ControlJobRequest{Id: "long", Action: "start_now"})
	if again := control(t, h, &capacitypb.ControlJobRequest{Id: "long", Action: "start_now"}); again.Due != first.Due {
		t.Fatalf("start now moved its place in the queue: %s then %s", first.Due, again.Due)
	}
	if due, err := time.Parse(time.RFC3339, first.Due); err != nil || time.Since(due) > time.Minute || time.Until(due) > 0 {
		t.Fatalf("due = %s, want now", first.Due)
	}
	_, err := h.ControlJob(context.Background(), connect.NewRequest(&capacitypb.ControlJobRequest{Id: "gone", Action: "get"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown job = %v", err)
	}
}

func TestQueueRefusesWhatItCannotStandBehind(t *testing.T) {
	h := ownQueue(t)
	for name, tc := range map[string]struct {
		change func(*capacitypb.QueueJobRequest)
		code   connect.Code
	}{
		"no id":                {func(r *capacitypb.QueueJobRequest) { r.Id = "" }, connect.CodeInvalidArgument},
		"no size":              {func(r *capacitypb.QueueJobRequest) { r.Demand = nil }, connect.CodeInvalidArgument},
		"nobody asked":         {func(r *capacitypb.QueueJobRequest) { r.AskedByKind = "" }, connect.CodeInvalidArgument},
		"at, without a time":   {func(r *capacitypb.QueueJobRequest) { r.NotBefore = "" }, connect.CodeInvalidArgument},
		"an agent, not let in": {func(r *capacitypb.QueueJobRequest) { r.AskedByKind = "agent" }, connect.CodePermissionDenied},
	} {
		req := jobRequest("refused")
		tc.change(req)
		if _, err := h.QueueJob(context.Background(), connect.NewRequest(req)); connect.CodeOf(err) != tc.code {
			t.Errorf("%s: %v, want %s", name, err, tc.code)
		}
	}
	// An agent that calls itself a person is still an agent.
	req := connect.NewRequest(jobRequest("refused"))
	req.Header().Set("X-Agent-Identity-Token", "agent")
	if _, err := h.QueueJob(context.Background(), req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("agent posing as a person: %v", err)
	}
}

// Sending a ready-made kind takes less trust than sending a command, so the
// call must not carry one.
func TestQueueKindJobMakesTheCommandHere(t *testing.T) {
	h := ownQueue(t)
	folder := t.TempDir()
	job := jobRequest("build-1")
	job.Command = nil
	res, err := h.QueueKindJob(context.Background(), connect.NewRequest(&capacitypb.QueueKindJobRequest{Job: job, KindId: "build", Inputs: map[string]string{"folder": folder}}))
	if err != nil || !res.Msg.Job.Created {
		t.Fatalf("build = %v, %v", res, err)
	}
	for name, req := range map[string]*capacitypb.QueueKindJobRequest{
		"with a command": {Job: jobRequest("x"), KindId: "build", Inputs: map[string]string{"folder": folder}},
		"typed kind":     {Job: job, KindId: "other"},
	} {
		if _, err := h.QueueKindJob(context.Background(), connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}
