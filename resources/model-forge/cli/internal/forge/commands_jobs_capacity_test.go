package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission/admissiontest"
)

var testNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// capacityTestDeps is a forge with one planned job, a host ledger of its own,
// and a host queue in a temporary home. Nothing here can reach the live ones.
func capacityTestDeps(t *testing.T, occupiedVRAM int64) (Deps, string, *admissiontest.Host, *bytes.Buffer) {
	t.Helper()
	return capacityTestDepsAt(t, occupiedVRAM, time.Time{})
}

// capacityTestDepsAt is capacityTestDeps with a host whose start rule reads the
// clock at the given instant, for tests of what the queue would do. The zero
// time is an ordinary host.
func capacityTestDepsAt(t *testing.T, occupiedVRAM int64, at time.Time) (Deps, string, *admissiontest.Host, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))
	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return testNow }
	host := admissiontest.NewHost(t, occupiedVRAM)
	if !at.IsZero() {
		host = admissiontest.NewHostAt(t, occupiedVRAM, at)
	}
	deps.Admission = host.Broker
	deps.QueueHome = filepath.Join(dir, "queue-home")
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v", err)
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create: %v", err)
	}
	out.Reset()
	return deps, root, host, &out
}

// queuedJob reads a job back from the host queue.
func queuedJob(t *testing.T, deps Deps, id string) (schedule.Job, error) {
	t.Helper()
	store, err := schedule.NewStore(context.Background(), schedule.Config{HomeDir: deps.QueueHome})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	return store.Get(context.Background(), id)
}

func TestQueueRequestFromPlan(t *testing.T) {
	plan := func(cpu int64) modelvariant.Plan {
		return modelvariant.Plan{JobID: "job-7", Capacity: modelvariant.Capacity{RAMPeakBytes: 8 << 30, VRAMPeakBytes: 12 << 30, CPUMilli: cpu}}
	}
	by, after := testNow.Add(10*time.Hour), testNow.Add(2*time.Hour)
	command := []string{"resource-model-forge", "jobs", "run", "--id", "job-7", "--admit", "--allow-reclaim", "--deferred"}
	cases := []struct {
		name    string
		request deferRequest
		cpu     int64
		argv    []string
	}{
		{"cpu in the plan", deferRequest{Plan: plan(6000), RunEstimate: 45 * time.Minute}, 6000, command},
		{"no cpu in the plan uses the two-core default", deferRequest{Plan: plan(0), RunEstimate: 45 * time.Minute}, 2000, command},
		{"root, timeout, digests pass through", deferRequest{Plan: plan(6000), RunEstimate: 45 * time.Minute, Root: "/data/forge", Timeout: 2 * time.Hour, VerifyDigests: true}, 6000,
			append(append([]string(nil), command...), "--root", "/data/forge", "--timeout", "2h0m0s", "--verify-digests")},
	}
	for _, c := range cases {
		got := queueRequest(c.request, "")
		if got.ID != "model-forge:job-7" || got.Owner != "model-forge" || got.Tier != "batch" || !got.SelfAdmits || got.Run != 45*time.Minute {
			t.Errorf("%s: request = %+v", c.name, got)
		}
		if got.Demand.VRAMBytes != 12<<30 || got.Demand.RAMBytes != 8<<30 || got.Demand.CPUMilli != c.cpu {
			t.Errorf("%s: demand = %+v, want cpu %d", c.name, got.Demand, c.cpu)
		}
		if strings.Join(got.Argv, " ") != strings.Join(c.argv, " ") {
			t.Errorf("%s: command\n got %v\nwant %v", c.name, got.Argv, c.argv)
		}
	}
	timed := queueRequest(deferRequest{Plan: plan(0), RunEstimate: time.Hour, By: by, After: after}, "")
	if !timed.By.Equal(by) || !timed.After.Equal(after) {
		t.Errorf("by/after = %v / %v", timed.By, timed.After)
	}
}

func TestJobsRunDeferQueuesTheJobOnTheHostQueue(t *testing.T) {
	deps, root, host, out := capacityTestDeps(t, 0)
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer", "--run-estimate", "30m", "--by", "6h", "--after", "1h", "--root", root}); err != nil {
		t.Fatalf("jobs run --defer: %v", err)
	}
	id := "model-forge:" + testPlanJobID
	if first, _, _ := strings.Cut(out.String(), "\n"); first != id {
		t.Fatalf("stdout = %q, want the queue job id first", out.String())
	}
	if !strings.Contains(out.String(), "waits for:") {
		t.Fatalf("stdout does not say what the job waits for: %q", out.String())
	}
	job, err := queuedJob(t, deps, id)
	if err != nil {
		t.Fatalf("job is not in the host queue: %v", err)
	}
	if job.Owner != "model-forge" || job.Tier != "batch" || !job.SelfAdmits || job.NoReclaim || job.Estimate.Seconds != 1800 ||
		job.Demand.VRAMBytes != 12<<30 || job.Demand.RAMBytes != 8<<30 || job.Demand.CPUMilli != 2000 {
		t.Fatalf("queued job = %+v", job)
	}
	if job.State != schedule.StateQueued {
		t.Fatalf("queued job state = %s", job.State)
	}
	if job.Command == nil || strings.Join(job.Command.Argv, " ") != "resource-model-forge jobs run --id "+testPlanJobID+" --admit --allow-reclaim --deferred --root "+root {
		t.Fatalf("queued command = %+v", job.Command)
	}
	if job.Deadline == nil || job.Deadline.Before(testNow.Add(5*time.Hour)) || job.NotBefore.Before(testNow.Add(time.Hour)) {
		t.Fatalf("queued timing: not before %v, deadline %v", job.NotBefore, job.Deadline)
	}
	// Queueing is not admitting: nothing is claimed until the queue starts it.
	if live := host.Live(id); len(live) != 0 {
		t.Fatalf("--defer claimed capacity: %+v", live)
	}
	store, err := openStore(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	if record, err := store.Get(context.Background(), testPlanJobID); err != nil || record.State != modelvariant.StatePlanned {
		t.Fatalf("job = %s, %v; want planned", record.State, err)
	}
	// A job that is already waiting is not queued twice.
	out.Reset()
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer", "--run-estimate", "5m"}); err != nil || !strings.Contains(out.String(), "already in the queue") {
		t.Fatalf("second defer = %q, %v", out.String(), err)
	}
	if job, err = queuedJob(t, deps, id); err != nil || job.Estimate.Seconds != 1800 {
		t.Fatalf("the waiting job changed: %+v, %v", job, err)
	}
}

func TestJobsRunDeferRefusesWithoutARunEstimate(t *testing.T) {
	deps, root, _, _ := capacityTestDeps(t, 0)
	err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer"})
	if err == nil || !strings.Contains(err.Error(), "--run-estimate") {
		t.Fatalf("error = %v, want a message that says to pass --run-estimate", err)
	}
	if _, err := queuedJob(t, deps, "model-forge:"+testPlanJobID); err == nil {
		t.Fatal("queued without an estimate")
	}

	// A previous attempt's run receipt supplies the estimate.
	receiptDir := filepath.Join(root, "artifacts", testPlanJobID)
	if err := os.MkdirAll(receiptDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestJSON(t, filepath.Join(receiptDir, "run-receipt.json"), runReceipt{
		JobID: testPlanJobID, StartedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC), StoppedAt: time.Date(2026, 12, 8, 1, 20, 30, 0, time.UTC),
	})
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer"}); err != nil {
		t.Fatalf("jobs run --defer with a previous attempt: %v", err)
	}
	job, err := queuedJob(t, deps, "model-forge:"+testPlanJobID)
	if err != nil || job.Estimate.Seconds != 20*60+30 {
		t.Fatalf("queued job = %+v, %v; want the previous attempt's 20m30s", job, err)
	}
}

func TestJobsRunDeferRefusesJobsThatCannotStart(t *testing.T) {
	deps, _, _, _ := capacityTestDeps(t, 0)
	if err := runJobsTransition(deps, []string{"--id", testPlanJobID, "--to", "admitted", "--reason", "test"}); err != nil {
		t.Fatal(err)
	}
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer", "--run-estimate", "1m"}); err == nil || !strings.Contains(err.Error(), "planned or resumable interrupted") {
		t.Fatalf("admitted job error = %v", err)
	}
	if err := runJobsTransition(deps, []string{"--id", testPlanJobID, "--to", "cancelled", "--reason", "test"}); err != nil {
		t.Fatal(err)
	}
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer", "--run-estimate", "1m"}); err == nil || !strings.Contains(err.Error(), "run requires planned, admitted, or resumable interrupted state") {
		t.Fatalf("cancelled job error = %v, want run's wording", err)
	}
	if _, err := queuedJob(t, deps, "model-forge:"+testPlanJobID); err == nil {
		t.Fatal("queued an unrunnable job")
	}
}

func TestJobsRunDeferredOnABusyHostExits75AndHoldsNothing(t *testing.T) {
	deps, root, host, _ := capacityTestDeps(t, admissiontest.GiB(20)) // 4 GiB of the GPU is free; the job needs 12
	trainer := filepath.Join(t.TempDir(), "never-runs")
	if err := os.WriteFile(trainer, []byte("#!/usr/bin/env bash\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", trainer)

	err := runJobsRun(deps, []string{"--id", testPlanJobID, "--admit", "--deferred"})
	var unavailable *admission.UnavailableError
	if !errors.As(err, &unavailable) || unavailable.Reason == "" {
		t.Fatalf("error = %v, want the host's reason for refusing", err)
	}
	if code := ExitCode(err); code != 75 {
		t.Fatalf("deferred exit code = %d, want 75", code)
	}
	if live := host.Live("model-forge:" + testPlanJobID); len(live) != 0 {
		t.Fatalf("a refused admission holds claims: %+v", live)
	}
	store, openErr := openStore(deps, root)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if record, getErr := store.Get(context.Background(), testPlanJobID); getErr != nil || record.State != modelvariant.StatePlanned {
		t.Fatalf("record = %s, %v; a refused admission must leave the job planned", record.State, getErr)
	}

	// Without --deferred the same refusal is an ordinary failure.
	err = runJobsRun(deps, []string{"--id", testPlanJobID, "--admit"})
	if !errors.As(err, &unavailable) || ExitCode(err) != 1 {
		t.Fatalf("non-deferred refusal exit = %d (%v), want 1", ExitCode(err), err)
	}
	// Every other failure under --deferred keeps status 1.
	err = runJobsRun(deps, []string{"--id", "no-such-job", "--admit", "--deferred"})
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("unknown job under --deferred exit = %d (%v), want 1", ExitCode(err), err)
	}
}

func TestJobsRunFailsWhenTheLeaseIsLostAndReleasesTheRest(t *testing.T) {
	deps, root, host, _ := capacityTestDeps(t, 0)
	deps.AdmissionHeartbeat = 10 * time.Millisecond
	started := filepath.Join(t.TempDir(), "started")
	trainer := filepath.Join(t.TempDir(), "slow-trainer")
	if err := os.WriteFile(trainer, []byte("#!/usr/bin/env bash\ntouch '"+started+"'\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", trainer)

	owner := "model-forge:" + testPlanJobID
	go func() {
		// Once the trainer is running, the host takes one claim away.
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(started); err == nil {
				break
			}
		}
		if live := host.Live(owner); len(live) > 0 {
			host.Release(live[0].ClaimID)
		}
	}()
	begun := time.Now()
	err := runJobsRun(deps, []string{"--id", testPlanJobID, "--admit"})
	if err == nil || !strings.Contains(err.Error(), "capacity lease lost") {
		t.Fatalf("error = %v, want the run to fail because the lease was lost", err)
	}
	if time.Since(begun) > 45*time.Second {
		t.Fatal("the trainer was not stopped when the lease was lost")
	}
	store, openErr := openStore(deps, root)
	if openErr != nil {
		t.Fatal(openErr)
	}
	record, getErr := store.Get(context.Background(), testPlanJobID)
	if getErr != nil || record.State != modelvariant.StateInterrupted {
		t.Fatalf("record = %s, %v; a lost lease interrupts the job so it can resume", record.State, getErr)
	}
	if live := host.Live(owner); len(live) != 0 {
		t.Fatalf("claims still held after the run ended: %+v", live)
	}
	body, readErr := os.ReadFile(filepath.Join(root, "artifacts", testPlanJobID, "run-receipt.json"))
	if readErr != nil || !strings.Contains(string(body), "admission_error") {
		t.Fatalf("run receipt does not record the lost lease: %s, %v", body, readErr)
	}
}

func TestJobsAdmitCheckSaysWhatTheHostWouldDo(t *testing.T) {
	type report struct {
		Decision *struct {
			Run    bool   `json:"run"`
			Hold   string `json:"hold"`
			Reason string `json:"reason"`
		} `json:"decision"`
		Notes []string `json:"notes"`
	}
	check := func(deps Deps, out *bytes.Buffer, args ...string) report {
		t.Helper()
		out.Reset()
		if err := runJobsAdmitCheck(deps, append([]string{"--id", testPlanJobID, "--json"}, args...)); err != nil {
			t.Fatalf("admit-check: %v", err)
		}
		var got report
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("admit-check output: %v\n%s", err, out.String())
		}
		return got
	}

	busy, _, busyHost, out := capacityTestDepsAt(t, admissiontest.GiB(20), admissiontest.QuietAt)
	held := check(busy, out, "--run-estimate", "45m")
	if held.Decision == nil || held.Decision.Run || held.Decision.Hold != "noRoom" || held.Decision.Reason == "" {
		t.Fatalf("busy host decision = %+v, want noRoom with the host's reason", held.Decision)
	}
	if live := busyHost.Live("model-forge:" + testPlanJobID); len(live) != 0 {
		t.Fatalf("admit-check claimed capacity: %+v", live)
	}
	if text := runAdmitCheckText(t, busy, out); !strings.Contains(text, "would hold it (noRoom)") || !strings.Contains(text, held.Decision.Reason) {
		t.Fatalf("text output does not give the hold and its reason:\n%s", text)
	}

	idle, _, idleHost, out := capacityTestDepsAt(t, 0, admissiontest.QuietAt)
	open := check(idle, out, "--run-estimate", "45m")
	if open.Decision == nil || !open.Decision.Run || open.Decision.Hold != "" {
		t.Fatalf("idle host in quiet hours decision = %+v, want it to start", open.Decision)
	}
	if live := idleHost.Live("model-forge:" + testPlanJobID); len(live) != 0 {
		t.Fatalf("admit-check claimed capacity on a host that would start the job: %+v", live)
	}
	if unknown := check(idle, out); unknown.Decision != nil || len(unknown.Notes) == 0 {
		t.Fatalf("unknown run time decided anyway: %+v", unknown)
	}

	day, _, _, out := capacityTestDepsAt(t, 0, admissiontest.BusyAt)
	if waits := check(day, out, "--run-estimate", "45m"); waits.Decision == nil || waits.Decision.Run || waits.Decision.Hold != "busyAhead" {
		t.Fatalf("busy hours decision = %+v, want busyAhead", waits.Decision)
	}
}

func runAdmitCheckText(t *testing.T, deps Deps, out *bytes.Buffer) string {
	t.Helper()
	out.Reset()
	if err := runJobsAdmitCheck(deps, []string{"--id", testPlanJobID, "--run-estimate", "45m"}); err != nil {
		t.Fatalf("admit-check: %v", err)
	}
	return out.String()
}

func TestExitCodeUnwrapsThroughWrapping(t *testing.T) {
	base := errors.New("boom")
	if ExitCode(base) != 1 {
		t.Fatal("plain error must exit 1")
	}
	wrapped := errors.Join(errors.New("context"), &ExitError{Code: ExitTempFail, Err: base})
	if ExitCode(wrapped) != 75 {
		t.Fatal("a wrapped ExitError must keep its code")
	}
}

// A test that forgets Deps.QueueHome must not reach the live queue: the
// scheduler store refuses an implicit database under `go test`.
func TestJobsRunDeferRefusesTheLiveQueueUnderTest(t *testing.T) {
	deps, _, _, _ := capacityTestDeps(t, 0)
	deps.QueueHome = ""
	err := runJobsRun(deps, []string{"--id", testPlanJobID, "--defer", "--run-estimate", "30m"})
	if err == nil || !strings.Contains(err.Error(), "refusing to open the live scheduler database") {
		t.Fatalf("error = %v, want the live queue refused", err)
	}
}

func TestRequestedStartUsesQueueAdmissionWithoutQuietForecast(t *testing.T) {
	deps, _, host, _ := capacityTestDeps(t, 0)
	args := []string{"--id", testPlanJobID, "--start-now"}
	if err := runJobsRun(deps, args); err == nil {
		t.Fatal("accepted timing without queue")
	}
	args = append(args, "--defer", "--run-estimate", "5m")
	if err := runJobsRun(deps, append(args, "--after", "1h")); err == nil {
		t.Fatal("accepted conflicting timing")
	}
	if err := runJobsRun(deps, args); err != nil {
		t.Fatal(err)
	}
	job, err := queuedJob(t, deps, queueJobID(testPlanJobID))
	if err != nil || job.Start != schedule.StartNow || !job.SelfAdmits || len(host.Live(job.ID)) != 0 {
		t.Fatalf("start choice lost or capacity granted before execution: %+v %v", job, err)
	}
}
