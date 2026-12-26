package forge

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission/admissiontest"
)

func TestJobsRunResumesInterruptedCheckpoint(t *testing.T) {
	resumeInterruptedCheckpoint(t, "--resume")
}

// The host queue's command passes --deferred, never --resume; an interrupted
// job must still continue from its checkpoint.
func TestJobsRunDeferredResumesInterruptedJobWithoutResumeFlag(t *testing.T) {
	resumeInterruptedCheckpoint(t, "--deferred")
}

func resumeInterruptedCheckpoint(t *testing.T, modeFlag string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	inputPath := filepath.Join(dir, "plan-input.json")
	planPath := filepath.Join(dir, "plan.json")
	writeTestJSON(t, inputPath, testPlanInput(t, dir))
	trainer := filepath.Join(dir, "fake-trainer")
	script := `#!/usr/bin/env bash
set -euo pipefail
out=""
resume=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    --resume-from) resume="$2"; shift 2 ;;
    *) shift ;;
  esac
done
if [ -z "$resume" ] || [ ! -d "$resume" ]; then
  echo "missing resume checkpoint" >&2
  exit 9
fi
mkdir -p "$out"
printf 'adapter weights' > "$out/adapter_model.safetensors"
printf '{}' > "$out/adapter_config.json"
printf '%s' "$resume" > "$out/resume-used.txt"
`
	if err := os.WriteFile(trainer, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", trainer)

	var out, errOut bytes.Buffer
	deps := defaultDeps(func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}, &out, &errOut)
	deps.Now = func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) }
	host := admissiontest.NewHost(t, 0)
	deps.Admission = host.Broker
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v\n%s", err, errOut.String())
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatal(err)
	}
	for _, transition := range [][2]string{{"admitted", "test"}, {"running", "test"}, {"interrupted", "simulated interruption"}} {
		if err := runJobsTransition(deps, []string{"--id", testPlanJobID, "--to", transition[0], "--reason", transition[1]}); err != nil {
			t.Fatalf("transition to %s: %v", transition[0], err)
		}
	}
	checkpoint := filepath.Join(dir, "out", "candidate.safetensors", ".checkpoints", "checkpoint-5")
	if err := os.MkdirAll(checkpoint, 0o700); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, modeFlag, "--admit", "--json"}); err != nil {
		t.Fatalf("jobs run "+modeFlag+": %v\nstderr: %s", err, errOut.String())
	}
	store, err := openStore(deps, root)
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(context.Background(), testPlanJobID)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != modelvariant.StateExported || record.Attempt != 2 {
		t.Fatalf("record state=%s attempt=%d", record.State, record.Attempt)
	}
	if live := host.Live("model-forge:" + testPlanJobID); len(live) != 0 {
		t.Fatalf("claims still held after the run settled: %+v", live)
	}
	receiptPath := filepath.Join(root, "artifacts", testPlanJobID, "run-receipt.json")
	body, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"attempt": 2`) || !strings.Contains(string(body), `"resume_from": "`+checkpoint+`"`) {
		t.Fatalf("run receipt = %s", body)
	}
	used, err := os.ReadFile(filepath.Join(dir, "out", "candidate.safetensors", "resume-used.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(used)) != checkpoint {
		t.Fatalf("trainer resumed from %q, want %q", used, checkpoint)
	}
}

func TestWorkerCommandsDispatchAndRelease(t *testing.T) {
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
	deps.Now = func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) }
	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatal(err)
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatal(err)
	}
	if err := runWorkersRegister(deps, []string{"--id", "worker-a", "--platform", "linux/amd64", "--label", "gpu", "--gpu-count", "1"}); err != nil {
		t.Fatalf("workers register: %v\n%s", err, errOut.String())
	}
	if err := runWorkersList(deps, []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "worker-a") {
		t.Fatalf("workers list = %s", out.String())
	}
	if err := runWorkersDispatch(deps, []string{"--job", testPlanJobID, "--worker", "worker-a"}); err != nil {
		t.Fatalf("workers dispatch: %v\n%s", err, errOut.String())
	}
	assignment, found, err := worker.LoadAssignment(root, testPlanJobID)
	if err != nil || !found || assignment.WorkerID != "worker-a" {
		t.Fatalf("assignment=%+v found=%t err=%v", assignment, found, err)
	}
	if err := runJobsRun(deps, []string{"--id", testPlanJobID, "--admit", "--json"}); err == nil || !strings.Contains(err.Error(), "assigned to worker") {
		t.Fatalf("run without --worker error = %v", err)
	}
	if err := runWorkersRelease(deps, []string{"--job", testPlanJobID}); err != nil {
		t.Fatalf("workers release: %v", err)
	}
	assignment, found, err = worker.LoadAssignment(root, testPlanJobID)
	if err != nil || !found || assignment.State != "released" {
		t.Fatalf("released assignment=%+v err=%v", assignment, err)
	}
}
