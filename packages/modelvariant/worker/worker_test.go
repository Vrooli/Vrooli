package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRegisterHeartbeatAndExpiry(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	registered, err := Register(root, Worker{ID: "worker-a", Hostname: "host-a", Platform: "linux/amd64", Labels: []string{"gpu", "gpu"}, GPUCount: 1, TTLSeconds: 1}, now)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if len(registered.Labels) != 1 || registered.Labels[0] != "gpu" {
		t.Fatalf("labels = %v", registered.Labels)
	}
	if !registered.Active(now) {
		t.Fatal("new worker is not active")
	}
	if _, err := Heartbeat(root, "worker-a", 5*time.Second, now.Add(2*time.Second)); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	active, err := Get(root, "worker-a", now.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !active.Active(now.Add(3 * time.Second)) {
		t.Fatalf("heartbeat did not extend the lease: %+v", active)
	}
	expired, err := Get(root, "worker-a", now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if expired.State != "expired" {
		t.Fatalf("expired state = %q", expired.State)
	}
}

// [REQ:MS-WORKER-001]
func TestDispatchClaimRelease(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"worker-a", "worker-b"} {
		if _, err := Register(root, Worker{ID: id, Platform: "linux/amd64", TTLSeconds: 300}, now); err != nil {
			t.Fatal(err)
		}
	}
	assignment := Assignment{JobID: "job-1", WorkerID: "worker-a", PlanSHA256: "abc", Role: "code.local"}
	dispatched, err := Dispatch(root, assignment, 5*time.Minute, false, now)
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if dispatched.State != "assigned" {
		t.Fatalf("assignment = %+v", dispatched)
	}
	if _, err := Claim(root, "job-1", "worker-b", now); err == nil {
		t.Fatal("wrong worker claimed the job")
	}
	claimed, err := Claim(root, "job-1", "worker-a", now)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if claimed.State != "claimed" || claimed.ClaimedAt == nil {
		t.Fatalf("claimed = %+v", claimed)
	}
	if _, err := Dispatch(root, Assignment{JobID: "job-1", WorkerID: "worker-b", PlanSHA256: "abc", Role: "code.local"}, 5*time.Minute, false, now); err == nil {
		t.Fatal("active assignment was reassigned without force")
	}
	if _, err := Dispatch(root, Assignment{JobID: "job-1", WorkerID: "worker-b", PlanSHA256: "abc", Role: "code.local"}, 5*time.Minute, true, now); err != nil {
		t.Fatalf("forced reassignment: %v", err)
	}
	released, err := Release(root, "job-1", now)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if released.State != "released" || released.ReleasedAt == nil {
		t.Fatalf("released = %+v", released)
	}
	if _, err := Claim(root, "job-1", "worker-b", now); err == nil {
		t.Fatal("released assignment was claimable")
	}
}

func TestDispatchRefusesExpiredWorkerAndUnknownRoot(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	if _, err := Register(root, Worker{ID: "worker-a", Platform: "linux/amd64", TTLSeconds: 1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Dispatch(root, Assignment{JobID: "job-1", WorkerID: "worker-a", PlanSHA256: "abc", Role: "code.local"}, time.Minute, false, now.Add(5*time.Second)); err == nil {
		t.Fatal("expired worker accepted a dispatch")
	}
	if _, err := Register("relative/path", Worker{ID: "worker-a", Platform: "linux/amd64"}, now); err == nil {
		t.Fatal("relative root was accepted")
	}
}

func TestListPrunesExpiredAndShowsAssignments(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	if _, err := Register(root, Worker{ID: "old", Platform: "linux/amd64", TTLSeconds: 1}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Register(root, Worker{ID: "new", Platform: "linux/amd64", TTLSeconds: 300}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Dispatch(root, Assignment{JobID: "job-1", WorkerID: "new", PlanSHA256: "abc", Role: "code.local"}, time.Minute, false, now); err != nil {
		t.Fatal(err)
	}
	workers, err := List(root, now.Add(10*time.Second), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(workers) != 2 {
		t.Fatalf("workers = %+v", workers)
	}
	expiredFound := false
	for _, item := range workers {
		if item.ID == "old" && item.State == "expired" {
			expiredFound = true
		}
	}
	if !expiredFound {
		t.Fatalf("expired worker was not marked: %+v", workers)
	}
	workers, err = List(root, now.Add(10*time.Second), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(workers) != 1 || workers[0].ID != "new" {
		t.Fatalf("pruned workers = %+v", workers)
	}
	if _, err := os.Stat(filepath.Join(root, "workers", "old.json")); !os.IsNotExist(err) {
		t.Fatal("expired worker was not pruned")
	}
	assignments, err := ListAssignments(root, now.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 || assignments[0].JobID != "job-1" {
		t.Fatalf("assignments = %+v", assignments)
	}
}
