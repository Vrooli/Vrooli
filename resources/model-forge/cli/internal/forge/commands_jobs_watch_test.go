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
)

func TestJobsWatchLogsAndCapacityCommands(t *testing.T) {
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
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	deps.Now = func() time.Time { return now }

	if err := runPlansCreate(deps, []string{"--input", inputPath, "--out", planPath}); err != nil {
		t.Fatalf("plans create: %v\n%s", err, errOut.String())
	}
	if err := runJobsCreate(deps, []string{"--plan", planPath}); err != nil {
		t.Fatalf("jobs create: %v\n%s", err, errOut.String())
	}
	store, err := modelvariant.NewFileStore(filepath.Join(root, "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return now }
	if _, err := store.AppendProgress(context.Background(), testPlanJobID, modelvariant.ProgressEvent{
		Kind: modelvariant.ProgressStarted, Message: "engine started", Percent: 10,
	}, now); err != nil {
		t.Fatal(err)
	}
	artifactDir := filepath.Join(root, "artifacts", testPlanJobID)
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "00-adapter_train.log"), []byte("first line\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runJobsWatch(deps, []string{"--id", testPlanJobID, "--json"}); err != nil {
		t.Fatalf("jobs watch: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"type":"snapshot"`) || !strings.Contains(out.String(), `"message":"engine started"`) {
		t.Fatalf("watch output = %s", out.String())
	}

	out.Reset()
	if err := runJobsLogs(deps, []string{"--id", testPlanJobID, "--tail", "1"}); err != nil {
		t.Fatalf("jobs logs: %v\n%s", err, errOut.String())
	}
	if strings.Contains(out.String(), "first line") || !strings.Contains(out.String(), "second line") {
		t.Fatalf("tail output = %s", out.String())
	}

	out.Reset()
	if err := runJobsLogs(deps, []string{"--id", testPlanJobID, "--json"}); err != nil {
		t.Fatalf("jobs logs json: %v", err)
	}
	if !strings.Contains(out.String(), `"step_id": "adapter_train"`) {
		t.Fatalf("json logs output = %s", out.String())
	}

	out.Reset()
	if err := runPlansEstimateCapacity(deps, []string{"--file", planPath, "--json"}); err != nil {
		t.Fatalf("plans estimate-capacity: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"vram_peak_bytes"`) || !strings.Contains(out.String(), `"breakdown"`) {
		t.Fatalf("capacity output = %s", out.String())
	}
}
