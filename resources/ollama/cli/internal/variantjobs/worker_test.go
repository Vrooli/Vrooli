package variantjobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
)

// These fixtures exercise worker mechanics only. The fake stage authority does
// not represent an accepted LM7 receipt, and the fake quantizer script is not
// model evidence or a showcase transform.
func TestRunQuantizeWithFakePinnedToolPersistsLineageAndSettlesClaims(t *testing.T) {
	fx := newWorkerFixture(t, false)
	record, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != StateVerified || len(record.Completed) != 1 || record.Completed[0].Output.Files[0].SHA256 == "" {
		t.Fatalf("worker result = state %s completed %+v", record.State, record.Completed)
	}
	if fx.admission.completed != 1 || fx.admission.released != 1 || !fx.admission.heartbeat.Load() {
		t.Fatalf("admission lifecycle = completed %d released %d heartbeated %t", fx.admission.completed, fx.admission.released, fx.admission.heartbeat.Load())
	}
	if fx.process.starts.Load() != 1 {
		t.Fatalf("fake process starts = %d", fx.process.starts.Load())
	}
	if _, err := os.Stat(fx.plan.ArtifactPath); err != nil {
		t.Fatalf("verified artifact missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(fx.plan.ArtifactPath), ".variant-jobs", fx.plan.JobID, "attempt-001", "start.json")); err != nil {
		t.Fatalf("durable start receipt missing: %v", err)
	}
}

func TestRunQuantizeMissingLM7AuthorityReturnsBeforeAnyDependencyUse(t *testing.T) {
	_, err := RunQuantize(context.Background(), "unavailable-stage", WorkerDeps{})
	if !errors.Is(err, ErrLM7StageAuthorityUnavailable) {
		t.Fatalf("run error = %v, want explicit unavailable stage authority", err)
	}
}

func TestRunQuantizeDoesNotLaunchAfterLeaseRefreshFails(t *testing.T) {
	fx := newWorkerFixture(t, false)
	fx.admission.heartbeatErr = errors.New("lease expired")
	_, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "before launch") {
		t.Fatalf("run error = %v, want stale lease refusal", err)
	}
	if fx.process.starts.Load() != 0 {
		t.Fatal("quantizer process started after a failed lease refresh")
	}
}

func TestRunQuantizeRejectsUndersizedCPUClaimBeforeLaunch(t *testing.T) {
	fx := newWorkerFixture(t, false)
	fx.admission.receipt.CPU.Amount = 1000
	_, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "fresh granted RAM and CPU claims") {
		t.Fatalf("run error = %v, want exact 4-core claim refusal", err)
	}
	if fx.process.starts.Load() != 0 {
		t.Fatal("quantizer process started with an undersized CPU claim")
	}
}

func TestRunQuantizeRevalidatesToolPinAfterAdmission(t *testing.T) {
	fx := newWorkerFixture(t, false)
	baseStage := fx.deps.Stage.(fakeStageAuthority)
	fx.deps.Stage = &mutateToolOnSecondStageRead{fakeStageAuthority: baseStage, toolPath: fx.toolPath}
	_, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "revalidate managed quantizer") {
		t.Fatalf("run error = %v, want prelaunch executable pin refusal", err)
	}
	if fx.process.starts.Load() != 0 {
		t.Fatal("process started after the executable changed between preflight and launch")
	}
}

func TestRunQuantizeSecondStageReadFailureSettlesAdmissionBeforeLaunch(t *testing.T) {
	fx := newWorkerFixture(t, false)
	base := fx.deps.Stage.(fakeStageAuthority)
	fx.deps.Stage = &failStageOnRead{fakeStageAuthority: base, failAt: 2, err: errors.New("staged source changed during admission")}
	_, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "revalidate LM7 staged input before launch") {
		t.Fatalf("run error = %v, want post-admission stage revalidation refusal", err)
	}
	record, loadErr := fx.store.Load(context.Background(), fx.plan.JobID)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if record.State != StateAdmitted || fx.process.starts.Load() != 0 || fx.admission.completed != 1 || fx.admission.released != 1 {
		t.Fatalf("post-admission refusal state=%s starts=%d completed=%d released=%d", record.State, fx.process.starts.Load(), fx.admission.completed, fx.admission.released)
	}
}

func TestRunQuantizeRetainsAdmissionWhenProcessStopIsUncertain(t *testing.T) {
	fx := newWorkerFixture(t, false)
	fx.process.verifyStoppedErr = errors.New("process incarnation still visible")
	_, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "stop could not be verified") {
		t.Fatalf("run error = %v, want stop-uncertain refusal", err)
	}
	record, loadErr := fx.store.Load(context.Background(), fx.plan.JobID)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if record.State != StateRunning || fx.process.starts.Load() != 1 || fx.admission.completed != 0 || fx.admission.released != 0 {
		t.Fatalf("uncertain stop state=%s starts=%d completed=%d released=%d", record.State, fx.process.starts.Load(), fx.admission.completed, fx.admission.released)
	}
	if _, statErr := os.Stat(fx.plan.ArtifactPath); !os.IsNotExist(statErr) {
		t.Fatalf("uncertain producer published an output: %v", statErr)
	}
}

func TestRunQuantizeLosingTheAdmissionMidRunStopsTheProducerAndSettles(t *testing.T) {
	fx := newWorkerFixture(t, false)
	fx.process.runUntilCancelled = true
	fx.admission.failHeartbeatsAfter = 1 // the pre-launch refresh succeeds; the first renewal fails
	fx.deps.HeartbeatInterval = 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	record, err := RunQuantize(ctx, fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "variant admission renewal failed") || !strings.Contains(err.Error(), "lease lost mid-run") {
		t.Fatalf("run error = %v, want the lost renewal named", err)
	}
	if record.State != StateInterrupted || fx.admission.completed != 1 || fx.admission.released != 1 {
		t.Fatalf("lost admission did not stop and settle: state=%s completed=%d released=%d", record.State, fx.admission.completed, fx.admission.released)
	}
	if _, statErr := os.Stat(fx.plan.ArtifactPath); !os.IsNotExist(statErr) {
		t.Fatalf("a producer that lost its admission published an output: %v", statErr)
	}
}

func TestRunQuantizeInterruptionPersistsStopAndLeavesRetryableRecord(t *testing.T) {
	fx := newWorkerFixture(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	record, err := RunQuantize(ctx, fx.plan.JobID, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "interrupted after verified stop") {
		t.Fatalf("run error = %v, want verified interruption", err)
	}
	if record.State != StateInterrupted || record.ProcessID <= 0 || record.ProcessStart == "" {
		t.Fatalf("interrupted record lacks producer identity: %+v", record)
	}
	if fx.admission.completed != 1 || fx.admission.released != 1 {
		t.Fatalf("interrupted admission did not settle after stop: completed=%d released=%d", fx.admission.completed, fx.admission.released)
	}
	stopPath := record.Events[len(record.Events)-1].Receipt
	if err := verifyReceiptDigest(stopPath, record.Events[len(record.Events)-1].ReceiptSHA256); err != nil {
		t.Fatalf("interruption stop receipt was not durable: %v", err)
	}
}

func TestRecoverRunningQuantizerLeavesLiveExactChildAlone(t *testing.T) {
	fx := newWorkerFixture(t, false)
	record, err := fx.store.Load(context.Background(), fx.plan.JobID)
	if err != nil {
		t.Fatal(err)
	}
	// Directly exercise the observer path with an exact start receipt and an
	// observed healthy process; no capacity is acquired and no process starts.
	work := t.TempDir()
	start := workerReceipt{Schema: WorkerReceiptSchema, JobID: fx.plan.JobID, PlanSHA256: record.PlanSHA256, PID: 4242, Incarnation: "fixture-incarnation", ExecutablePath: fx.toolPath, Argv: []string{"in", "out", "Q4_K_M"}, WorkDir: work}
	path := filepath.Join(work, "start.json")
	sha, err := persistWorkerReceipt(path, start)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := record.Advance(StateAdmitted, "fixture-admitted", path, sha, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	admitted.LeaseID = "fixture-lease"
	admitted.ProcessID, admitted.ProcessStart = start.PID, start.Incarnation
	running, err := admitted.Advance(StateRunning, "quantizer-started", path, sha, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	// Keep this as a narrow recovery unit test; complete Record validation is
	// exercised by RunQuantize's successful and interrupted flows above.
	fx.process.live = true
	fx.process.livePID, fx.process.liveIncarnation = start.PID, start.Incarnation
	_, err = recoverRunningWorker(context.Background(), running, fx.deps)
	if !errors.Is(err, ErrWorkerAlreadyRunning) {
		t.Fatalf("recovery error = %v, want exact live worker preservation", err)
	}
	if fx.process.starts.Load() != 0 || fx.admitter.reattaches != 0 {
		t.Fatal("recovery restarted or reattached a live worker")
	}
}

func TestRecoverStoppedWorkerReattachesThenRerunsOnNewAttempt(t *testing.T) {
	fx := newWorkerFixture(t, false)
	record, err := fx.store.Load(context.Background(), fx.plan.JobID)
	if err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Join(filepath.Dir(fx.plan.ArtifactPath), ".variant-jobs", fx.plan.JobID, "attempt-001")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	admissionPath := filepath.Join(workDir, "admission.json")
	admissionSHA, err := persistWorkerReceipt(admissionPath, fx.admission.Receipt())
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := record.Advance(StateAdmitted, "host-and-disk-admitted", admissionPath, admissionSHA, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	admitted.LeaseID = fx.admission.receipt.LeaseID
	if err := fx.store.CompareAndSwap(context.Background(), record.Version, admitted); err != nil {
		t.Fatal(err)
	}
	start := workerReceipt{Schema: WorkerReceiptSchema, JobID: fx.plan.JobID, PlanSHA256: admitted.PlanSHA256, StepID: "q4", Attempt: 1, Status: "running", Admission: fx.admission.Receipt(), ExecutablePath: fx.toolPath, ExecutableSHA256: fx.plan.Steps[0].Tool.BinarySHA256, Argv: []string{"input.gguf", "out.gguf", "Q4_K_M"}, WorkDir: workDir, PID: 4243, Incarnation: "fixture-dead-incarnation", StartedAt: time.Now().UTC()}
	startPath := filepath.Join(workDir, "start.json")
	startSHA, err := persistWorkerReceipt(startPath, start)
	if err != nil {
		t.Fatal(err)
	}
	admitted.ProcessID, admitted.ProcessStart = start.PID, start.Incarnation
	running, err := admitted.Advance(StateRunning, "quantizer-started", startPath, startSHA, start.StartedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.store.CompareAndSwap(context.Background(), admitted.Version, running); err != nil {
		t.Fatal(err)
	}
	running, err = fx.store.Load(context.Background(), fx.plan.JobID)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := recoverRunningWorker(context.Background(), running, fx.deps)
	if err == nil || !strings.Contains(err.Error(), "rerun to begin") {
		t.Fatalf("recovery result = %v, want settled-stop retry instruction", err)
	}
	if recovered.State != StateInterrupted || fx.admitter.reattaches != 1 || fx.admission.completed != 1 || fx.admission.released != 1 {
		t.Fatalf("recovery state/admission = %s reattached=%d completed=%d released=%d", recovered.State, fx.admitter.reattaches, fx.admission.completed, fx.admission.released)
	}
	verified, err := RunQuantize(context.Background(), fx.plan.JobID, fx.deps)
	if err != nil {
		t.Fatalf("fresh admitted retry: %v", err)
	}
	if verified.State != StateVerified || fx.process.starts.Load() != 1 {
		t.Fatalf("retry state=%s process starts=%d", verified.State, fx.process.starts.Load())
	}
}

func TestRecoverFinalizedOutputAfterPostRenameLedgerFailureWithoutRerun(t *testing.T) {
	fx := newWorkerFixture(t, false)
	ctx := context.Background()
	record, err := fx.store.Load(ctx, fx.plan.JobID)
	if err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Join(filepath.Dir(fx.plan.ArtifactPath), ".variant-jobs", fx.plan.JobID, "attempt-001")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	start := workerReceipt{Schema: WorkerReceiptSchema, JobID: fx.plan.JobID, PlanSHA256: record.PlanSHA256, StepID: "q4", Attempt: 1, Status: "running", Admission: fx.admission.Receipt(), ExecutablePath: fx.toolPath, ExecutableSHA256: fx.plan.Steps[0].Tool.BinarySHA256, Argv: []string{"input.gguf", "out.gguf", "Q4_K_M", "4"}, WorkDir: workDir, OutputPath: filepath.Join(workDir, "candidate.gguf.partial"), PID: 5151, Incarnation: "fixture-dead-finalized", StartedAt: time.Now().UTC()}
	start.Input = fx.deps.Stage.(fakeStageAuthority).verified
	finalPath := filepath.Join(workDir, "finalize.json")
	start.FinalizationReceiptPath = finalPath
	startPath := filepath.Join(workDir, "start.json")
	startSHA, err := persistWorkerReceipt(startPath, start)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := record.Advance(StateAdmitted, "host-and-disk-admitted", startPath, startSHA, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	admitted.LeaseID = fx.admission.receipt.LeaseID
	if err := fx.store.CompareAndSwap(ctx, record.Version, admitted); err != nil {
		t.Fatal(err)
	}
	admitted.ProcessID, admitted.ProcessStart = start.PID, start.Incarnation
	running, err := admitted.Advance(StateRunning, "quantizer-started", startPath, startSHA, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.store.CompareAndSwap(ctx, admitted.Version, running); err != nil {
		t.Fatal(err)
	}
	fx.process.live = false
	outputBytes := []byte("GGUFcandidate")
	if err := os.WriteFile(fx.plan.ArtifactPath, outputBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	pin := ArtifactPin{Source: fx.plan.Base.Source, Revision: fx.plan.Base.Revision, Format: "gguf", Architecture: fx.plan.Base.Architecture, Files: []FilePin{{Path: filepath.Base(fx.plan.ArtifactPath), SHA256: digestBytes(outputBytes), Bytes: int64(len(outputBytes))}}}
	finalize := start
	finalize.Status, finalize.StoppedAt, finalize.StopVerified = "output-finalizing", time.Now().UTC(), true
	finalize.OutputPath, finalize.Output = fx.plan.ArtifactPath, &pin
	if _, err := persistWorkerReceipt(finalPath, finalize); err != nil {
		t.Fatal(err)
	}
	// Simulate the crash window after the broker committed DiskJob samples but
	// before the worker persisted that receipt or completed the ledger step.
	fx.admission.receipt.DiskJob.Status = "completed"
	got, err := recoverRunningWorker(ctx, running, fx.deps)
	if err != nil {
		t.Fatalf("recover post-rename output: %v", err)
	}
	if got.State != StateVerified || fx.process.starts.Load() != 0 || fx.admitter.reattaches != 1 {
		t.Fatalf("recovery state=%s process starts=%d reattaches=%d", got.State, fx.process.starts.Load(), fx.admitter.reattaches)
	}
	if len(got.Completed) != 1 || got.Completed[0].Output.Files[0].SHA256 != pin.Files[0].SHA256 {
		t.Fatalf("recovered completed step does not bind output digest: %+v", got.Completed)
	}
}

func TestRecoverFinalizationRejectsWrongJobAndArtifactIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*workerReceipt)
	}{
		{name: "wrong-job", mutate: func(r *workerReceipt) { r.JobID = "another-job" }},
		{name: "wrong-artifact", mutate: func(r *workerReceipt) { r.OutputPath += ".other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newWorkerFixture(t, false)
			record, err := fx.store.Load(context.Background(), fx.plan.JobID)
			if err != nil {
				t.Fatal(err)
			}
			workDir := filepath.Join(filepath.Dir(fx.plan.ArtifactPath), ".variant-jobs", fx.plan.JobID, "attempt-001")
			if err := os.MkdirAll(workDir, 0o700); err != nil {
				t.Fatal(err)
			}
			finalPath := filepath.Join(workDir, "finalize.json")
			start := workerReceipt{Schema: WorkerReceiptSchema, JobID: fx.plan.JobID, PlanSHA256: record.PlanSHA256, StepID: "q4", Attempt: 1, Status: "running", ExecutableSHA256: fx.plan.Steps[0].Tool.BinarySHA256, WorkDir: workDir, FinalizationReceiptPath: finalPath, PID: 5151, Incarnation: "fixture-dead-finalized", StartedAt: time.Now().UTC()}
			finalize := start
			finalize.Status, finalize.StopVerified, finalize.StoppedAt = "output-finalizing", true, time.Now().UTC()
			finalize.OutputPath = fx.plan.ArtifactPath
			finalize.Output = &ArtifactPin{Source: fx.plan.Base.Source, Revision: fx.plan.Base.Revision, Format: "gguf", Architecture: fx.plan.Base.Architecture, Files: []FilePin{{Path: filepath.Base(fx.plan.ArtifactPath), SHA256: digestBytes([]byte("GGUFcandidate")), Bytes: int64(len("GGUFcandidate"))}}}
			tc.mutate(&finalize)
			if _, err := persistWorkerReceipt(finalPath, finalize); err != nil {
				t.Fatal(err)
			}
			if _, err := recoverFinalizingWorker(context.Background(), record, start, fx.deps); err == nil {
				t.Fatal("accepted finalization receipt for a different job or artifact")
			}
			if fx.admitter.reattaches != 0 || fx.process.starts.Load() != 0 || fx.admission.released != 0 {
				t.Fatal("identity mismatch reached resource settlement or producer launch")
			}
		})
	}
}

func TestExecSupervisorRunsOnlyTemporaryFakeBinaryAndVerifiesStop(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process incarnation verification is Linux-specific")
	}
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(root, "fake-quantizer")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf 'GGUFfake' > \"$2\"\nsleep 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(work, "output.gguf")
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	shell, err = filepath.EvalSymlinks(shell)
	if err != nil {
		t.Fatal(err)
	}
	proc, err := (ExecSupervisor{}).Start(context.Background(), shell, []string{fake, "input.gguf", output, "Q4_K_M"}, work, filepath.Join(work, "stdout.log"), filepath.Join(work, "stderr.log"))
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := proc.VerifyStopped(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := verifyGGUFFile(output); err != nil {
		t.Fatalf("fake binary output = %v", err)
	}
}

type workerFixture struct {
	plan      Plan
	deps      WorkerDeps
	store     *FileStore
	toolPath  string
	process   *fixtureSupervisor
	admission *fixtureAdmission
	admitter  *fixtureAdmitter
}

func newWorkerFixture(t *testing.T, interrupt bool) workerFixture {
	t.Helper()
	root := t.TempDir()
	modelDir := filepath.Join(root, "models")
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		t.Fatal(err)
	}
	inputBytes := []byte("GGUFfixture-model")
	inputPath := filepath.Join(modelDir, "base.gguf")
	if err := os.WriteFile(inputPath, inputBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	inputSHA := digestBytes(inputBytes)
	managed := newManagedToolFixture(t)
	fakeTool := []byte("#!/bin/sh\nif [ \"$3\" = \"Q4_K_M\" ]; then printf 'GGUFcandidate' > \"$2\"; else exec /bin/sleep 10; fi\n")
	if interrupt {
		fakeTool = []byte("#!/bin/sh\nexec /bin/sleep 10\n")
	}
	if err := os.WriteFile(managed.toolPath, fakeTool, 0o700); err != nil {
		t.Fatal(err)
	}
	managed.receipt.Tools[0].SHA256 = digestBytes(fakeTool)
	managed.receipt.Tools[0].Bytes = int64(len(fakeTool))
	writeManagedBuildReceipt(t, managed.receiptPath, managed.receipt)
	toolPin := pinForManagedReceipt(t, managed.root, managed.receipt, managed.toolPath, fakeTool)
	plan := fixturePlan()
	plan.JobID = "worker-fixture"
	plan.Base.Format = "gguf"
	plan.Base.Files = []FilePin{{Path: "base.gguf", SHA256: inputSHA, Bytes: int64(len(inputBytes))}}
	plan.BaseRuntimeBuildInputSHA = inputSHA
	plan.ArtifactPath = filepath.Join(modelDir, "candidate.gguf")
	plan.DiskPaths = []DiskPath{{Path: modelDir, Role: "variant-output", PeakBytes: 1 << 20}}
	plan.RAMPeakBytes, plan.VRAMPeakBytes = 1024, 0
	plan.Steps = []Step{{ID: "q4", Operation: "quantize", Tool: toolPin, InputSHA256: []string{inputSHA}, ConfigSHA256: digestConfig, Seed: 42, OutputFormat: "gguf", VariantLabel: "Q4_K_M"}}
	plan.Steps[0].ConfigSHA256 = QuantizeConfigDigest(plan.Steps[0], inputSHA)
	if err := plan.Validate(); err != nil {
		t.Fatalf("worker fixture plan invalid: %v", err)
	}
	store, err := NewFileStore(filepath.Join(root, "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := NewRecord(plan, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	stage := fixtureStage(t, modelDir, inputPath, plan.Base.Source, plan.Base.Revision, inputSHA, int64(len(inputBytes)))
	processes := &fixtureSupervisor{interrupt: interrupt}
	admission := &fixtureAdmission{receipt: WorkerAdmissionReceipt{
		LeaseID: "lease-fixture", Attempt: 1, LeaseExpiresAt: time.Now().Add(time.Hour),
		RAM:     HostClaimPin{ClaimID: "ram-fixture", Generation: 1, OwnerID: workerDiskOwner + ":worker-fixture", Kind: "ram", Amount: 1024, Status: "granted"},
		CPU:     HostClaimPin{ClaimID: "cpu-fixture", Generation: 1, OwnerID: workerDiskOwner + ":worker-fixture", Kind: "cpu", Amount: 4000, Status: "granted"},
		DiskJob: capacity.DiskJobReceipt{ID: "disk-fixture", OwnerID: workerDiskOwner, JobID: workerDiskJobID(plan.JobID, 1), Status: "active", HeartbeatDeadline: time.Now().Add(time.Hour), Paths: []capacity.DiskJobPathReceipt{{Path: modelDir, PeakBytes: plan.DiskPaths[0].PeakBytes}}},
		Paths:   []DiskPath{{Path: modelDir, Role: "variant-output", PeakBytes: 1 << 20}},
	}}
	admitter := &fixtureAdmitter{admission: admission}
	return workerFixture{plan: plan, deps: WorkerDeps{Store: store, Stage: stage, Admitter: admitter, Processes: processes, ResourceDataDir: managed.root, HeartbeatInterval: time.Hour}, store: store, toolPath: managed.toolPath, process: processes, admission: admission, admitter: admitter}
}

func fixtureStage(t *testing.T, root, input, source, revision, sha string, bytes int64) StageAuthority {
	t.Helper()
	writeReceipt := func(name string, value any) (string, string) {
		path := filepath.Join(root, name)
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		return path, digestBytes(body)
	}
	req := StageRequirement{SourceID: source, SourceRevision: revision, SourceSHA256: sha, SourceBytes: bytes}
	mainRef, mainSHA := writeReceipt("lm7-stage-fixture.json", map[string]any{"fixture_only": true})
	cleanupRef, cleanupSHA := writeReceipt("cleanup-fixture.json", map[string]any{"fixture_only": true})
	rollbackRef, rollbackSHA := writeReceipt("rollback-fixture.json", map[string]any{"fixture_only": true})
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = info
	stagedInfo, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	verified := VerifiedStage{AuthorityID: "fixture-only-not-lm7", ContractVersion: "fixture-mechanics/v0", ReceiptRef: mainRef, ReceiptSHA256: mainSHA, Requirement: req, StagedPath: input, StagedSHA256: sha, StagedBytes: bytes, DiskJob: capacity.DiskJobReceipt{ID: "lm7-disk-fixture", OwnerID: "fixture", JobID: "fixture", Status: "completed", Paths: []capacity.DiskJobPathReceipt{{Path: root, PeakBytes: 1 << 20, Samples: []capacity.DiskJobPathSample{{Path: root, Bytes: stagedInfo.Size(), ReservedPeakBytes: 1 << 20}}}}}, DiskJobPath: root, PathPeakBytes: 1 << 20, FinalMeasuredBytes: stagedInfo.Size(), CleanupReceiptRef: cleanupRef, CleanupReceiptSHA256: cleanupSHA, RollbackReceiptRef: rollbackRef, RollbackReceiptSHA256: rollbackSHA}
	return fakeStageAuthority{requirement: req, verified: verified}
}

type fakeStageAuthority struct {
	requirement StageRequirement
	verified    VerifiedStage
}

type mutateToolOnSecondStageRead struct {
	fakeStageAuthority
	toolPath string
	reads    int
}

type failStageOnRead struct {
	fakeStageAuthority
	reads  int
	failAt int
	err    error
}

func (f *failStageOnRead) Verify(ctx context.Context, req StageRequirement) (VerifiedStage, error) {
	f.reads++
	if f.reads == f.failAt {
		return VerifiedStage{}, f.err
	}
	return f.fakeStageAuthority.Verify(ctx, req)
}

func (f *mutateToolOnSecondStageRead) Verify(ctx context.Context, req StageRequirement) (VerifiedStage, error) {
	f.reads++
	if f.reads == 2 {
		if err := os.WriteFile(f.toolPath, []byte("changed tool bytes"), 0o700); err != nil {
			return VerifiedStage{}, err
		}
	}
	return f.fakeStageAuthority.Verify(ctx, req)
}

func (f fakeStageAuthority) Present(context.Context) error { return nil }
func (f fakeStageAuthority) Verify(_ context.Context, req StageRequirement) (VerifiedStage, error) {
	if req != f.requirement {
		return VerifiedStage{}, errors.New("fixture input pin mismatch")
	}
	return f.verified, nil
}

type fixtureAdmission struct {
	receipt      WorkerAdmissionReceipt
	heartbeat    atomic.Bool
	heartbeatErr error
	// failHeartbeatsAfter, when positive, fails every heartbeat past that many.
	failHeartbeatsAfter int32
	heartbeats          atomic.Int32
	completed           int
	released            int
}

func (f *fixtureAdmission) Receipt() WorkerAdmissionReceipt { return f.receipt }
func (f *fixtureAdmission) Heartbeat(context.Context) error {
	f.heartbeat.Store(true)
	if n := f.heartbeats.Add(1); f.failHeartbeatsAfter > 0 && n > f.failHeartbeatsAfter {
		return errors.New("lease lost mid-run")
	}
	return f.heartbeatErr
}
func (f *fixtureAdmission) Complete(_ context.Context, samples []capacity.DiskJobPathSample) (capacity.DiskJobReceipt, error) {
	if f.receipt.DiskJob.Status == "completed" {
		return f.receipt.DiskJob, nil
	}
	f.completed++
	paths := make([]capacity.DiskJobPathReceipt, 0, len(samples))
	for _, sample := range samples {
		paths = append(paths, capacity.DiskJobPathReceipt{Path: sample.Path, PeakBytes: 1 << 20, Samples: []capacity.DiskJobPathSample{{Path: sample.Path, Bytes: sample.Bytes, ReservedPeakBytes: 1 << 20}}})
	}
	receipt := f.receipt.DiskJob
	receipt.Status, receipt.Paths = "completed", paths
	return receipt, nil
}
func (f *fixtureAdmission) Release(context.Context) error { f.released++; return nil }

type fixtureAdmitter struct {
	admission  *fixtureAdmission
	reattaches int
}

func (f *fixtureAdmitter) Acquire(_ context.Context, plan Plan, workDir string) (WorkerAdmission, error) {
	attempt, err := attemptFromWorkDir(plan.JobID, workDir)
	if err != nil {
		return nil, err
	}
	f.admission.receipt.Attempt = attempt
	f.admission.receipt.DiskJob.JobID = workerDiskJobID(plan.JobID, attempt)
	return f.admission, nil
}
func (f *fixtureAdmitter) Reattach(context.Context, WorkerAdmissionReceipt) (WorkerAdmission, error) {
	f.reattaches++
	return f.admission, nil
}

type fixtureSupervisor struct {
	starts    atomic.Int32
	interrupt bool
	// runUntilCancelled makes the producer run until the context it was started
	// under is cancelled, as a real producer does.
	runUntilCancelled bool
	live              bool
	livePID           int
	liveIncarnation   string
	verifyStoppedErr  error
}

func (f *fixtureSupervisor) Start(ctx context.Context, _ string, argv []string, _ string, _ string, _ string) (ManagedProcess, error) {
	f.starts.Add(1)
	if f.runUntilCancelled {
		return &fixtureProcess{pid: 1236, incarnation: "fixture-cancelled", stopped: true, verifyErr: f.verifyStoppedErr, runUntil: ctx}, nil
	}
	if !f.interrupt {
		if err := os.WriteFile(argv[1], []byte("GGUFcandidate"), 0o600); err != nil {
			return nil, err
		}
		return &fixtureProcess{pid: 1234, incarnation: "fixture-start", stopped: true, verifyErr: f.verifyStoppedErr}, nil
	}
	return &fixtureProcess{pid: 1235, incarnation: "fixture-interrupt", waitErr: errors.New("context canceled"), stopped: true, verifyErr: f.verifyStoppedErr}, nil
}
func (f *fixtureSupervisor) Observe(_ context.Context, pid int, incarnation, _ string, _ []string) (bool, error) {
	return f.live && f.livePID == pid && f.liveIncarnation == incarnation, nil
}

type fixtureProcess struct {
	pid         int
	incarnation string
	waitErr     error
	stopped     bool
	verifyErr   error
	runUntil    context.Context
}

func (f *fixtureProcess) PID() int            { return f.pid }
func (f *fixtureProcess) Incarnation() string { return f.incarnation }
func (f *fixtureProcess) Wait() error {
	if f.runUntil != nil {
		<-f.runUntil.Done()
		return f.runUntil.Err()
	}
	return f.waitErr
}
func (f *fixtureProcess) Stop(context.Context) error { f.stopped = true; return nil }
func (f *fixtureProcess) VerifyStopped(context.Context) error {
	if f.verifyErr != nil {
		return f.verifyErr
	}
	if !f.stopped {
		return errors.New("fixture process still running")
	}
	return nil
}

func digestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
