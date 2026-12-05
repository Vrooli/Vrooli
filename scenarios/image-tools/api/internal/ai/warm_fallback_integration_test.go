package ai

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	testdb "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"image-tools/internal/backends"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/storage"
	"image-tools/internal/technique"
)

func TestWarmGPUOOMReadmitsCPUThroughDurableScheduler(t *testing.T) {
	root, _, outputs := writeSleepySidecarPackage(t)
	setPythonPath(t, root)
	module := `import argparse

def main():
    p = argparse.ArgumentParser()
    p.add_argument('--device', required=True)
    p.add_argument('--out', required=True)
    args = p.parse_args()
    if args.device == 'cuda':
        raise RuntimeError('CUDA out of memory')
    with open(args.out, 'w', encoding='utf-8') as out:
        out.write('cpu')
`
	if err := os.WriteFile(filepath.Join(root, "benchmark_sidecar", "fallback.py"), []byte(module), 0600); err != nil {
		t.Fatal(err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip(err)
	}
	broker := &fakeBroker{}
	eng, id := newCapacityTestEngine(t, "face_swap", &fakeProvider{}, broker)
	model, ok := eng.ModelByID(id)
	if !ok || !model.Hardware.CPUCapable {
		t.Fatal("test model must support CPU")
	}
	warm := newWarmSidecarRunner()
	t.Cleanup(func() { _ = warm.Close() })
	provider := &execProvider{backendProcess: backendProcess{name: model.Backend, program: pythonProgram, pythonInterpreter: python, gpuCapable: true, warm: warm}, cpuRetry: true,
		gpuHolders: func(context.Context) []gpuHolder { return nil },
		techniques: technique.Single("face_swap", func(req backends.Request, _ string) ([]string, error) {
			return []string{"-m", "benchmark_sidecar.fallback", "--out", req.Output.LocalPath}, nil
		}),
	}
	registry := backends.New()
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	eng.deps.Backends = registry
	var acquired, released atomic.Int32
	var overlap atomic.Bool
	eng.deps.Memory = func(context.Context, string, int64) (capacity.MemoryLease, error) {
		if acquired.Add(1) == 2 && released.Load() == 0 {
			overlap.Store(true)
		}
		return &memoryTestLease{onRelease: func(context.Context) { released.Add(1) }}, nil
	}
	eng.deps.CPU = func(context.Context, string, int64) (capacity.MemoryLease, error) { return &memoryTestLease{}, nil }
	raw, err := marshalPinnedPayload(t, eng, "face_swap", Payload{Operation: "face_swap", ModelID: id, GPU: true, Backend: model.Backend})
	if err != nil {
		t.Fatal(err)
	}
	db := testdb.NewSQLite(t)
	if _, err = db.ExecContext(context.Background(), jobs.Schema()); err != nil {
		t.Fatal(err)
	}
	clock := schedule.NewFake(time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC))
	var attempts atomic.Int32
	manager := jobs.New(db, jobs.Config{Clock: clock, Admit: eng.Admit, Runner: func(ctx context.Context, job jobs.Job, _ func(int, string)) (jobs.Result, error) {
		attempts.Add(1)
		prepared, ok := ctx.Value(executionAdmissionKey{}).(*preparedExecution)
		if !ok {
			return jobs.Result{}, errors.New("missing admission")
		}
		req := backends.Request{Operation: "face_swap", Model: prepared.model, GPU: prepared.selection.Tier == backends.TierLocalGPU, GPUUUID: prepared.payload.GPUUUID, Output: storage.OutputTarget{LocalPath: filepath.Join(outputs, "result")}}
		result, err := provider.Execute(ctx, req)
		if err != nil {
			return jobs.Result{}, err
		}
		return jobs.Result{Ref: "out/cpu", Meta: withExecutionDevice(result.Meta, prepared.selection.Tier)}, nil
	}})
	if err = manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	job, err := manager.Submit(context.Background(), jobs.Spec{Operation: "face_swap", Lane: jobs.LaneGPU, Payload: raw})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, _ := manager.Get(context.Background(), job.ID)
		if current.State == jobs.StateQueued && current.Meta[jobs.MetaCapacityRetryDevice] == "cpu" {
			break
		}
		if current.State == jobs.StateFailed || time.Now().After(deadline) {
			t.Fatalf("not requeued on CPU: %+v attempts=%d", current, attempts.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	clock.Advance(20 * time.Second)
	clock.Tick()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := manager.Wait(ctx, job.ID)
	if err != nil || result.State != jobs.StateSucceeded || result.Meta["execution_device"] != "cpu" || result.Meta[jobs.MetaCapacityRetryDevice] != "cpu" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	b, err := os.ReadFile(filepath.Join(outputs, "result"))
	if err != nil || strings.TrimSpace(string(b)) != "cpu" {
		t.Fatalf("output=%q err=%v", b, err)
	}
	if attempts.Load() != 2 || acquired.Load() != 2 || released.Load() < 1 || overlap.Load() {
		t.Fatalf("attempts=%d RAM acquisitions=%d releases=%d overlap=%t", attempts.Load(), acquired.Load(), released.Load(), overlap.Load())
	}
}
