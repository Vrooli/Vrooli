package worker

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testServer(t *testing.T, root string) (*Server, *httptest.Server, *Client) {
	t.Helper()
	server, err := NewServer(root, "0123456789abcdef")
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	client, err := NewClient(httpServer.URL, "0123456789abcdef")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return server, httpServer, client
}

func TestTransportRegistersSchedulesClaimsAndReleases(t *testing.T) {
	root := t.TempDir()
	_, _, client := testServer(t, root)
	ctx := context.Background()

	gpu, err := client.Register(ctx, Worker{ID: "gpu-1", Hostname: "a", Platform: "linux/amd64", GPUCount: 1, Labels: []string{"gpu", "a100"}})
	if err != nil {
		t.Fatalf("register gpu: %v", err)
	}
	if !gpu.Active(time.Now().UTC()) {
		t.Fatalf("registered worker is not active: %+v", gpu)
	}
	if _, err := client.Register(ctx, Worker{ID: "cpu-1", Hostname: "b", Platform: "linux/amd64", Labels: []string{"cpu"}}); err != nil {
		t.Fatalf("register cpu: %v", err)
	}

	assignment, err := client.Schedule(ctx, Assignment{JobID: "job-one", PlanSHA256: strings.Repeat("a", 64), Role: "code.local"}, Requirements{Labels: []string{"gpu"}, MinGPU: 1}, time.Minute)
	if err != nil {
		t.Fatalf("schedule: %v", err)
	}
	if assignment.WorkerID != "gpu-1" {
		t.Fatalf("scheduled on %s, want gpu-1", assignment.WorkerID)
	}

	if _, err := client.Claim(ctx, "job-one", "cpu-1"); err == nil {
		t.Fatal("wrong worker claimed another worker's assignment")
	}
	claimed, err := client.Claim(ctx, "job-one", "gpu-1")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.State != "claimed" {
		t.Fatalf("claim state = %s", claimed.State)
	}

	assignments, err := client.Assignments(ctx)
	if err != nil || len(assignments) != 1 {
		t.Fatalf("assignments = %+v, %v", assignments, err)
	}
	released, err := client.Release(ctx, "job-one")
	if err != nil || released.State != "released" {
		t.Fatalf("release = %+v, %v", released, err)
	}
}

func TestTransportRejectsBadToken(t *testing.T) {
	root := t.TempDir()
	_, httpServer, _ := testServer(t, root)
	bad, err := NewClient(httpServer.URL, "ffffffffffffffff")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := bad.Register(context.Background(), Worker{ID: "w", Hostname: "h", Platform: "linux/amd64"}); err == nil {
		t.Fatal("bad token was accepted")
	}
}

func TestScheduleChoosesLeastLoadedWorker(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"worker-a", "worker-b"} {
		if _, err := Register(root, Worker{ID: id, Hostname: "h", Platform: "linux/amd64", GPUCount: 1, Slots: 2}, now); err != nil {
			t.Fatalf("register %s: %v", id, err)
		}
	}
	if _, err := Dispatch(root, Assignment{JobID: "job-one", WorkerID: "worker-a", PlanSHA256: strings.Repeat("a", 64), Role: "r"}, time.Minute, false, now); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	chosen, err := Choose(root, Requirements{Labels: []string{}}, now)
	if err != nil {
		t.Fatalf("Choose: %v", err)
	}
	if chosen.ID != "worker-b" {
		t.Fatalf("chose %s, want the unloaded worker-b", chosen.ID)
	}
	pinned, err := Choose(root, Requirements{WorkerID: "worker-a"}, now)
	if err != nil || pinned.ID != "worker-a" {
		t.Fatalf("pinned choose = %+v, %v", pinned, err)
	}
	if _, err := Choose(root, Requirements{MinGPU: 2}, now); err == nil {
		t.Fatal("chose a worker that does not meet the GPU floor")
	}
	expired := now.Add(2 * time.Hour)
	if _, err := Choose(root, Requirements{}, expired); err == nil {
		t.Fatal("chose an expired worker")
	}
}

func TestAgentClaimsExecutesAndReleases(t *testing.T) {
	root := t.TempDir()
	_, _, client := testServer(t, root)
	ctx := context.Background()
	if _, err := client.Register(ctx, Worker{ID: "agent", Hostname: "h", Platform: "linux/amd64"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := client.Dispatch(ctx, Assignment{JobID: "job-1", WorkerID: "agent", PlanSHA256: strings.Repeat("b", 64), Role: "r"}, time.Minute, false); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	executed := 0
	agent := &Agent{
		Worker: Worker{ID: "agent", Hostname: "h", Platform: "linux/amd64"},
		Client: client, TTL: time.Minute,
		Executor: func(_ context.Context, assignment Assignment) error {
			if assignment.JobID != "job-1" {
				t.Errorf("executor saw job %s", assignment.JobID)
			}
			executed++
			return nil
		},
	}
	assignment, ran, err := agent.Once(ctx)
	if err != nil {
		t.Fatalf("Once: %v", err)
	}
	if !ran || assignment.JobID != "job-1" || executed != 1 {
		t.Fatalf("ran=%t assignment=%+v executed=%d", ran, assignment, executed)
	}
	released, err := client.Assignment(ctx, "job-1")
	if err != nil || released.State != "released" {
		t.Fatalf("assignment after run = %+v, %v", released, err)
	}
	if _, ran, err := agent.Once(ctx); err != nil || ran {
		t.Fatalf("second Once ran=%t err=%v", ran, err)
	}
}
