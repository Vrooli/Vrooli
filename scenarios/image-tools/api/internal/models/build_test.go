package models

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/fetch"
)

type buildCapacityStub struct {
	lease     capacity.RenewableLease
	verdict   capacity.Verdict
	owner     string
	ram, cpu  int64
	noReclaim bool
	closed    bool
}

func (b *buildCapacityStub) Admit(_ context.Context, work capacity.Work) (capacity.RenewableLease, capacity.Verdict, error) {
	b.owner, b.ram, b.cpu, b.noReclaim = work.OwnerID, work.Demand.RAMBytes, work.Demand.CPUMilli, work.NoReclaim
	return b.lease, b.verdict, nil
}
func (b *buildCapacityStub) Close() error { b.closed = true; return nil }

type buildLeaseStub struct{ released bool }

func (l *buildLeaseStub) Release(context.Context) error   { l.released = true; return nil }
func (l *buildLeaseStub) Heartbeat(context.Context) error { return nil }

type buildOperationStub struct {
	intent            platform.OperationIntent
	ref               platform.OperationRef
	spec              platform.OperationSpec
	started, released bool
	startErr          error
	lookupCalls       int
	lookupsAfterStart error
	inspectCalls      int
	inspectFn         func(context.Context, platform.OperationRef, int) (platform.OperationObservation, error)
	stopCalled        bool
}

func (b *buildOperationStub) NewIntent(owner, attempt string, spec platform.OperationSpec) (platform.OperationIntent, error) {
	b.spec = spec
	return platform.NewOperationIntent(owner, attempt, spec)
}

func (b *buildOperationStub) Start(_ context.Context, intent platform.OperationIntent, spec platform.OperationSpec) (*platform.OwnedOperation, error) {
	if b.startErr != nil {
		return nil, b.startErr
	}
	b.intent, b.spec, b.started = intent, spec, true
	b.ref = platform.OperationRef{Intent: intent, Unit: "unit", NativeInvocationID: intent.InvocationID}
	return &platform.OwnedOperation{Ref: b.ref}, nil
}

func (b *buildOperationStub) Lookup(_ context.Context, intent platform.OperationIntent) (platform.OperationRef, error) {
	b.lookupCalls++
	if !b.started {
		if b.lookupCalls > 1 && b.lookupsAfterStart != nil {
			return platform.OperationRef{}, b.lookupsAfterStart
		}
		return platform.OperationRef{}, platform.ErrOperationOutcomeLost
	}
	return b.ref, nil
}

func (b *buildOperationStub) Inspect(_ context.Context, ref platform.OperationRef) (platform.OperationObservation, error) {
	b.inspectCalls++
	if b.inspectFn != nil {
		return b.inspectFn(context.Background(), ref, b.inspectCalls)
	}
	return platform.OperationObservation{Ref: ref, State: platform.OperationStoppedOutcomeKnown, Result: "success", ExitKnown: true, ExecMainStatus: 0}, nil
}

func (b *buildOperationStub) Stop(context.Context, platform.OperationRef) (platform.OperationStopReceipt, error) {
	b.stopCalled = true
	return platform.OperationStopReceipt{NativeQuiescent: true}, nil
}

func (b *buildOperationStub) Release(context.Context, platform.OperationRef) error {
	b.released = true
	return nil
}

func TestOwnedBuildPersistsIntentAndUsesMatchingMemoryCeiling(t *testing.T) {
	db := newStateDB(t)
	store := NewInstallStore(db)
	owner := &buildOperationStub{}
	installer := &Installer{State: store, Build: &BuildConfig{Operations: owner}}
	threadEnv := []string{"OMP_NUM_THREADS=2", "MKL_NUM_THREADS=2", "OPENBLAS_NUM_THREADS=2", "NUMEXPR_NUM_THREADS=2", "VECLIB_MAXIMUM_THREADS=2"}
	if _, err, retain := installer.runOwnedBuild(context.Background(), "job-123", "big-lama", t.TempDir(), "/usr/bin/python3", []string{"-m", lamaBuildModule}, threadEnv); err != nil || retain {
		t.Fatal(err)
	}
	if !owner.started || !owner.released || owner.spec.Limits.MemoryMaxBytes != lamaBuildRAMBytes || owner.spec.Limits.CPUWeight != 100 || owner.spec.Limits.WallTime != lamaBuildTimeout {
		t.Fatalf("native operation was not bounded and released: started=%v released=%v limits=%+v", owner.started, owner.released, owner.spec.Limits)
	}
	for _, want := range []string{"OMP_NUM_THREADS=2", "MKL_NUM_THREADS=2", "OPENBLAS_NUM_THREADS=2", "NUMEXPR_NUM_THREADS=2", "VECLIB_MAXIMUM_THREADS=2"} {
		found := false
		for _, setting := range owner.spec.Env {
			if setting == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("native exporter environment is missing bounded thread setting %q", want)
		}
	}
	row, ok, err := store.getBuildOperation(context.Background(), "job-123")
	if err != nil || !ok || row.State != "terminal" || row.Intent != owner.intent {
		t.Fatalf("terminal operation intent was not durably retained: row=%+v ok=%v err=%v", row, ok, err)
	}
}

func TestOwnedBuildCancellationStopsAndReleasesBeforeReturning(t *testing.T) {
	db := newStateDB(t)
	store := NewInstallStore(db)
	ctx, cancel := context.WithCancel(context.Background())
	owner := &buildOperationStub{}
	owner.inspectFn = func(_ context.Context, ref platform.OperationRef, call int) (platform.OperationObservation, error) {
		if call == 1 {
			cancel()
			return platform.OperationObservation{}, ctx.Err()
		}
		return platform.OperationObservation{Ref: ref, State: platform.OperationStoppedOutcomeKnown, Result: "signal", ExitKnown: true}, nil
	}
	installer := &Installer{State: store, Build: &BuildConfig{Operations: owner}}
	_, err, retain := installer.runOwnedBuild(ctx, "job-cancel", "big-lama", t.TempDir(), "/usr/bin/python3", []string{"-m", lamaBuildModule}, nil)
	if err == nil || retain || !owner.stopCalled || !owner.released {
		t.Fatalf("cancellation must stop/reap/release before returning: err=%v retain=%v stop=%v release=%v", err, retain, owner.stopCalled, owner.released)
	}
}

func TestOwnedBuildAmbiguousStartRetainsRAMClaimUntilExpiry(t *testing.T) {
	db := newStateDB(t)
	store := NewInstallStore(db)
	owner := &buildOperationStub{startErr: errors.New("transport lost after dispatch"), lookupsAfterStart: platform.ErrOperationOutcomeLost}
	installer := &Installer{State: store, Build: &BuildConfig{Operations: owner}}
	_, err, retain := installer.runOwnedBuild(context.Background(), "job-ambiguous", "big-lama", t.TempDir(), "/usr/bin/python3", []string{"-m", lamaBuildModule}, nil)
	row, ok, readErr := store.getBuildOperation(context.Background(), "job-ambiguous")
	if err == nil || !retain || !ok || readErr != nil || row.State != "outcome_unknown" || owner.released {
		t.Fatalf("ambiguous dispatch must retain claim and intent: err=%v retain=%v row=%+v ok=%v readErr=%v released=%v", err, retain, row, ok, readErr, owner.released)
	}
}

func TestOwnedBuildStateWriteFailureCleansUpExactOperation(t *testing.T) {
	db := newStateDB(t)
	store := NewInstallStore(db)
	if _, err := db.Exec(`CREATE TRIGGER fail_build_state BEFORE UPDATE ON model_build_operation BEGIN SELECT RAISE(FAIL, 'injected state update failure'); END`); err != nil {
		t.Fatal(err)
	}
	owner := &buildOperationStub{}
	installer := &Installer{State: store, Build: &BuildConfig{Operations: owner}}
	_, err, retain := installer.runOwnedBuild(context.Background(), "job-state-fail", "big-lama", t.TempDir(), "/usr/bin/python3", []string{"-m", lamaBuildModule}, nil)
	if err == nil || retain || !owner.stopCalled || !owner.released {
		t.Fatalf("state write failure must clean up before claim release: err=%v retain=%v stop=%v release=%v", err, retain, owner.stopCalled, owner.released)
	}
}

func TestRecoverPendingBuildStopsExactPriorOperationBeforeReplacement(t *testing.T) {
	db := newStateDB(t)
	store := NewInstallStore(db)
	owner := &buildOperationStub{started: true}
	spec := platform.OperationSpec{Path: "/usr/bin/python3", Args: []string{"-m", lamaBuildModule}, Env: []string{}, Dir: t.TempDir(), Limits: platform.OperationLimits{MemoryMaxBytes: lamaBuildRAMBytes, TasksMax: 4096, CPUWeight: 100, WallTime: lamaBuildTimeout}}
	intent, err := owner.NewIntent("image-tools-model-build", "job-prior", spec)
	if err != nil {
		t.Fatal(err)
	}
	owner.intent, owner.spec = intent, spec
	owner.ref = platform.OperationRef{Intent: intent, Unit: "unit", NativeInvocationID: intent.InvocationID}
	if err := store.saveBuildOperation(context.Background(), buildOperationRecord{JobID: "job-prior", ModelID: "big-lama", Intent: intent, State: "starting"}); err != nil {
		t.Fatal(err)
	}
	if err := store.updateBuildOperation(context.Background(), buildOperationRecord{JobID: "job-prior", ModelID: "big-lama", Intent: intent, State: "running"}); err != nil {
		t.Fatal(err)
	}
	owner.inspectFn = func(_ context.Context, ref platform.OperationRef, call int) (platform.OperationObservation, error) {
		if call == 1 {
			return platform.OperationObservation{Ref: ref, State: platform.OperationRunning, Populated: true}, nil
		}
		return platform.OperationObservation{Ref: ref, State: platform.OperationStoppedOutcomeKnown, Result: "signal", ExitKnown: true}, nil
	}
	installer := &Installer{State: store, Build: &BuildConfig{Operations: owner}}
	if err := installer.recoverPendingBuild(context.Background(), "big-lama"); err != nil {
		t.Fatal(err)
	}
	row, ok, err := store.getBuildOperation(context.Background(), "job-prior")
	if err != nil || !ok || row.State != "recovered" || !owner.stopCalled || !owner.released {
		t.Fatalf("prior operation was not stopped and reconciled: row=%+v ok=%v err=%v stop=%v released=%v", row, ok, err, owner.stopCalled, owner.released)
	}
}

func TestBuildUsesExactNoReclaimRAMAdmissionAndReleases(t *testing.T) {
	dir := t.TempDir()
	for name, contents := range map[string][]byte{"source.zip": []byte("source"), "checkpoint.zip": []byte("checkpoint")} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sourceHash, _, _ := hashFile(filepath.Join(dir, "source.zip"))
	checkpointHash, _, _ := hashFile(filepath.Join(dir, "checkpoint.zip"))
	lease := &buildLeaseStub{}
	broker := &buildCapacityStub{lease: lease, verdict: capacity.Verdict{Kind: "grant"}}
	db := newStateDB(t)
	owner := &buildOperationStub{inspectFn: func(_ context.Context, ref platform.OperationRef, _ int) (platform.OperationObservation, error) {
		return platform.OperationObservation{Ref: ref, State: platform.OperationStoppedOutcomeKnown, Result: "failure", ExitKnown: true, ExecMainStatus: 1}, nil
	}}
	installer := &Installer{Build: &BuildConfig{
		Python: "/usr/bin/python3", ReferenceONNX: "reference.onnx", Capacity: func(context.Context) (BuildCapacityBroker, error) { return broker, nil }, Operations: owner,
	}}
	installer.State = NewInstallStore(db)
	model := Model{ID: "big-lama-test", BuildProfile: &BuildProfile{Kind: "big-lama-onnx", SourceAsset: "source.zip", CheckpointAsset: "checkpoint.zip", SourceSHA256: sourceHash, CheckpointSHA256: checkpointHash}}
	_, err := installer.ensureBuild(context.Background(), model, dir, "job-build", func(int, string) {})
	if err == nil || !owner.started {
		t.Fatalf("expected owner-managed exporter to start after grant and return its failure; err=%v started=%v", err, owner.started)
	}
	if broker.owner != "image-tools:model-build:big-lama-test" || broker.ram != lamaBuildRAMBytes || broker.cpu != lamaBuildCPUMillicores || !broker.noReclaim {
		t.Fatalf("unexpected capacity request: owner=%q ram=%d cpu=%d", broker.owner, broker.ram, broker.cpu)
	}
	if !lease.released || !broker.closed || !owner.released {
		t.Fatalf("capacity lifecycle incomplete: lease released=%v broker closed=%v owner released=%v", lease.released, broker.closed, owner.released)
	}
}

func TestBuildTempCleanupFailureIsMarkedUnverified(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".lama-export-in-progress.onnx")
	if err := os.WriteFile(path, []byte("partial export"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeErr := errors.New("simulated filesystem refusal")
	err := removeBuildTempPaths([]string{path}, func(string) error { return removeErr })
	if !errors.Is(err, fetch.ErrCleanupUnverified) || !errors.Is(err, removeErr) {
		t.Fatalf("cleanup error=%v, want cleanup sentinel and underlying failure", err)
	}
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("injected cleanup failure removed fixture: %v", statErr)
	}
	if err := removeBuildTempPaths([]string{path}, os.RemoveAll); err != nil {
		t.Fatalf("verified cleanup: %v", err)
	}
}

func TestBuildDoesNotStartWithoutSharedBrokerGrant(t *testing.T) {
	dir := t.TempDir()
	for name, contents := range map[string][]byte{"source.zip": []byte("source"), "checkpoint.zip": []byte("checkpoint")} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sourceHash, _, _ := hashFile(filepath.Join(dir, "source.zip"))
	checkpointHash, _, _ := hashFile(filepath.Join(dir, "checkpoint.zip"))
	broker := &buildCapacityStub{verdict: capacity.Verdict{Kind: "deny", Reason: "memory PSI above threshold"}}
	owner := &buildOperationStub{}
	db := newStateDB(t)
	installer := &Installer{Build: &BuildConfig{
		Python: "python", ReferenceONNX: "reference.onnx", Capacity: func(context.Context) (BuildCapacityBroker, error) { return broker, nil }, Operations: owner,
	}}
	installer.State = NewInstallStore(db)
	model := Model{ID: "big-lama-test", BuildProfile: &BuildProfile{Kind: "big-lama-onnx", SourceAsset: "source.zip", CheckpointAsset: "checkpoint.zip", SourceSHA256: sourceHash, CheckpointSHA256: checkpointHash}}
	_, err := installer.ensureBuild(context.Background(), model, dir, "job-denied", func(int, string) {})
	if err == nil || !strings.Contains(err.Error(), "memory PSI above threshold") || owner.started {
		t.Fatalf("denial must prevent exporter start: err=%v started=%v", err, owner.started)
	}
	if !broker.closed {
		t.Fatal("capacity broker was not closed after denial")
	}
}

func validBuildReceipt(profile *BuildProfile, sum string, size int64) buildReceipt {
	return buildReceipt{
		Schema: "vrooli.image-tools.lama-onnx-build/v2", SourceArchiveSHA256: profile.SourceSHA256,
		CheckpointSHA256: profile.CheckpointSHA256, CheckpointBytes: 204348820, OutputSHA256: sum, OutputBytes: size,
		CheckpointKeyPrefix: lamaCheckpointKeyPrefix,
		CapacityClaimBytes:  lamaBuildRAMBytes, ProcessPeakRSSBytes: 14 << 30,
		CPUClaimMillicores: lamaBuildCPUMillicores, TorchThreadLimit: 2,
		OperationCPUWeight: 100, CPUQuotaMillicores: 0,
		ProcessPeakRSSScope:     "single exporter process kernel high-water mark; excludes other cgroup processes",
		ProcessPeakRSSAfterLoad: 3 << 30, ProcessPeakRSSAfter512: 7 << 30,
		ProcessPeakRSSAfterExport: 13 << 30, ProcessPeakRSSAfterParity: 14 << 30,
		Resolution: []int{1024, 1024}, Opset: 17, OutputFinite: true, ParityMaxAbs: 0.01,
		UpstreamUtilsSourceSHA256: lamaUtilsSourceSHA256, UpstreamUtilsPreparedSHA256: lamaUtilsPreparedSHA256,
		SourcePreparation: lamaSourcePreparation, ReferenceONNXSHA256: lamaReferenceONNXSHA256,
		ReferenceProbeResolution: []int{512, 512}, ReferenceProbeMaxAbs: 0.1, ReferenceProbeTolerance: lamaReferenceTolerance,
	}
}

func (r buildReceipt) write(t *testing.T, path string) {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBuildOutputReadyRequiresMatchingOutputAndReceipt(t *testing.T) {
	dir := t.TempDir()
	output := []byte("validated onnx artifact")
	outputPath := filepath.Join(dir, "lama_1024.onnx")
	if err := os.WriteFile(outputPath, output, 0o600); err != nil {
		t.Fatal(err)
	}
	sum, size, err := hashFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	profile := &BuildProfile{
		SourceAsset: "lama-source.zip", CheckpointAsset: "big-lama.safetensors",
		SourceSHA256: "source-hash", CheckpointSHA256: "checkpoint-hash",
		OutputFilename: "lama_1024.onnx", OutputSHA256: sum, Resolution: 1024, Opset: 17,
	}

	receipt := validBuildReceipt(profile, sum, size)
	path := filepath.Join(dir, "build-provenance.json")
	receipt.write(t, path)
	if got, ready := buildOutputReady(profile, dir); !ready || got != sum {
		t.Fatalf("valid receipt should make output ready: hash=%q ready=%v", got, ready)
	}
	installer := &Installer{}
	model := Model{ID: "lama", BuildProfile: profile}
	record := InstallRecord{ID: model.ID, Installed: true, Path: dir}
	if !installer.BuildReadyForRecord(model, record) {
		t.Fatal("listed installed record with a valid build receipt should project ready")
	}
	record.Installed = false
	if installer.BuildReadyForRecord(model, record) {
		t.Fatal("build output alone must not mark an uninstalled record ready")
	}
	record.Installed, record.ID = true, "another-model"
	if installer.BuildReadyForRecord(model, record) {
		t.Fatal("a record for a different model must not be projected ready")
	}
	record.ID, record.Path = model.ID, filepath.Join(dir, "missing")
	if installer.BuildReadyForRecord(model, record) {
		t.Fatal("missing install path must not be projected ready")
	}

	for reason, alter := range map[string]func(*buildReceipt){
		"schema":                   func(r *buildReceipt) { r.Schema = "earlier" },
		"different source":         func(r *buildReceipt) { r.SourceArchiveSHA256 = "other" },
		"different checkpoint":     func(r *buildReceipt) { r.CheckpointSHA256 = "other" },
		"training code":            func(r *buildReceipt) { r.UpstreamUtilsPreparedSHA256 = "other" },
		"insufficient reservation": func(r *buildReceipt) { r.CapacityClaimBytes = 7 << 30 },
		"peak above capacity":      func(r *buildReceipt) { r.ProcessPeakRSSBytes = lamaBuildRAMBytes + 1 },
		"no peak sample":           func(r *buildReceipt) { r.ProcessPeakRSSAfterExport = 0 },
		"extra threads":            func(r *buildReceipt) { r.TorchThreadLimit++ },
		"changed shape":            func(r *buildReceipt) { r.Resolution = []int{1024, 512} },
		"wrong opset":              func(r *buildReceipt) { r.Opset++ },
		"nonfinite":                func(r *buildReceipt) { r.OutputFinite = false },
		"parity failed":            func(r *buildReceipt) { r.ParityMaxAbs = .051 },
		"reference differs":        func(r *buildReceipt) { r.ReferenceONNXSHA256 = "other" },
		"reference shape":          func(r *buildReceipt) { r.ReferenceProbeResolution = []int{512} },
		"reference failed":         func(r *buildReceipt) { r.ReferenceProbeMaxAbs = lamaReferenceTolerance + 0.1 },
		"reference tolerance":      func(r *buildReceipt) { r.ReferenceProbeTolerance++ },
	} {
		t.Run(reason, func(t *testing.T) {
			changed := receipt
			alter(&changed)
			changed.write(t, path)
			if _, ready := buildOutputReady(profile, dir); ready {
				t.Fatal("accepted altered receipt")
			}
		})
	}
	receipt.write(t, path)
	profile.OutputSHA256 = "another-output-digest"
	if _, ready := buildOutputReady(profile, dir); ready {
		t.Fatal("accepted wrong digest for intact output")
	}
	profile.OutputSHA256 = sum
	if err := os.WriteFile(outputPath, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ready := buildOutputReady(profile, dir); ready {
		t.Fatal("accepted tampered output for intact receipt")
	}
}

// The operation owner is a stub. The installer, persistence, staging, receipt
// checks and promotion are real, with temporary text files standing in for weights.
func TestBuildPublicationAndReadinessRequireSameProof(t *testing.T) {
	for _, bad := range []bool{false, true} {
		t.Run(map[bool]string{false: "publish", true: "reject"}[bad], func(t *testing.T) {
			dir := t.TempDir()
			p := &BuildProfile{SourceAsset: "source.zip", CheckpointAsset: "checkpoint", OutputFilename: "export.onnx", Resolution: 1024, Opset: 17}
			write := func(name string) (string, int64) {
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
				sum, n, err := hashFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return sum, n
			}
			p.SourceSHA256, _ = write(p.SourceAsset)
			p.CheckpointSHA256, _ = write(p.CheckpointAsset)
			owner := &buildOperationStub{}
			owner.inspectFn = func(_ context.Context, ref platform.OperationRef, _ int) (platform.OperationObservation, error) {
				sum, n := write(".lama-export-in-progress.onnx")
				r := validBuildReceipt(p, sum, n)
				if bad {
					r.ProcessPeakRSSAfterLoad = 0
				}
				r.write(t, filepath.Join(dir, ".lama-export-in-progress.json"))
				return platform.OperationObservation{Ref: ref, State: platform.OperationStoppedOutcomeKnown, Result: "success", ExitKnown: true}, nil
			}
			lease := &buildLeaseStub{}
			broker := &buildCapacityStub{lease: lease}
			in := Installer{State: NewInstallStore(newStateDB(t)), Build: &BuildConfig{
				Python: "/usr/bin/python3", ReferenceONNX: "reference.onnx", Operations: owner,
				Capacity: func(context.Context) (BuildCapacityBroker, error) { return broker, nil },
			}}
			m := Model{ID: "test-export", BuildProfile: p}
			got, err := in.ensureBuild(t.Context(), m, dir, "publish-job", noEmit)
			if !owner.released || !lease.released || !broker.closed {
				t.Error("exporter or capacity lease leaked")
			}
			seen, ready := buildOutputReady(p, dir)
			if bad {
				if err == nil || ready || pathExists(filepath.Join(dir, p.OutputFilename)) {
					t.Fatalf("published export with missing memory evidence %v", err)
				}
				return
			}
			if err != nil || !ready || seen != got {
				t.Fatalf("digest %s, observed %s ready=%t err=%v", got, seen, ready, err)
			}
			reused, err := in.ensureBuild(t.Context(), m, dir, "later-job", noEmit)
			if err != nil || reused != got || owner.inspectCalls != 1 {
				t.Fatalf("did not reuse published export: %s %v", reused, err)
			}
		})
	}
}

func TestBuildRefusesToDispatchExistingIntentAfterOutcomeLost(t *testing.T) {
	ctx := t.Context()
	owner := &buildOperationStub{}
	in := Installer{State: NewInstallStore(newStateDB(t)), Build: &BuildConfig{Operations: owner}}
	dir := t.TempDir()
	run := func(job, model string) error {
		_, err, _ := in.runOwnedBuild(ctx, job, model, dir, "/usr/bin/python3", []string{"-m", lamaBuildModule}, nil)
		return err
	}
	if err := run("initial", "test-export"); err != nil {
		t.Fatal(err)
	}
	owner.started = false // lookup lost the operation
	if err := run("initial", "test-export"); !errors.Is(err, platform.ErrOperationOutcomeLost) || owner.started {
		t.Fatalf("redispatched after losing prior outcome: %v", err)
	}
	if err := run("initial", "other"); err == nil || owner.started {
		t.Fatalf("rebound prior job identity: %v", err)
	}
}

func TestBuildCleanupRetainsClaimUntilExitAndEmptyTreeAreProven(t *testing.T) {
	for _, state := range []platform.OperationObservation{
		{ExitKnown: false, Populated: false},
		{ExitKnown: true, Populated: true},
	} {
		owner := &buildOperationStub{}
		owner.inspectFn = func(_ context.Context, _ platform.OperationRef, n int) (platform.OperationObservation, error) {
			if n == 1 {
				return platform.OperationObservation{}, errors.New("lost contact with exporter")
			}
			return state, nil
		}
		in := Installer{State: NewInstallStore(newStateDB(t)), Build: &BuildConfig{Operations: owner}}
		_, err, retain := in.runOwnedBuild(t.Context(), "unconfirmed", "test-export", t.TempDir(), "/usr/bin/python3", []string{"-m", lamaBuildModule}, nil)
		if !errors.Is(err, platform.ErrOperationNotQuiescent) || !retain || !owner.stopCalled || owner.released {
			t.Fatalf("unconfirmed exit released its reservation: state=%+v retain=%v err=%v", state, retain, err)
		}
		pending, ok, err := in.State.pendingBuildOperation(t.Context(), "test-export")
		if err != nil || !ok || pending.State != "outcome_unknown" {
			t.Fatalf("lost pending operation: %+v, err %v", pending, err)
		}
		if err := in.recoverPendingBuild(t.Context(), "test-export"); !errors.Is(err, platform.ErrOperationNotQuiescent) || owner.released {
			t.Fatalf("recovery accepted an unconfirmed exit: %v", err)
		}
	}
}
