package seeds

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
)

func TestOwnerRestartRecoversPreDispatchJournalAndRetiresPrivateFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "owner")
	owner, err := OpenOwner(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	attempt := "3f9d3652-4ee0-4d52-ad34-36be5f4fb727"
	operationRoot := owner.OperationRoot()
	if err := os.MkdirAll(operationRoot, 0700); err != nil {
		t.Fatal(err)
	}
	gate, err := platform.PrepareOperationGate(operationRoot, attempt)
	if err != nil {
		t.Fatal(err)
	}
	worker, input, grant, log := privateWorkerPaths(operationRoot, attempt)
	record := &OperationRecord{AttemptID: attempt, Gate: &gate, WorkerPath: worker, InputPath: input, GrantPath: grant, LogPath: log}
	for _, path := range []string{worker, input, grant} {
		if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := owner.RecordOperation(record); err != nil {
		t.Fatal(err)
	}
	// Simulate process loss: release only the process lock. The persisted record
	// remains for a replacement owner to recover before it serves requests.
	owner.release()
	owner.release = nil

	replacement, err := OpenOwner(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close(context.Background())
	for _, path := range []string{worker, input, grant, filepath.Join(operationRoot, attempt+".json")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("recovery retained %s: %v", path, err)
		}
	}
	if revoked, err := gate.Revoked(); err != nil || !revoked {
		t.Fatalf("recovery did not leave the exact gate revoked: revoked=%t err=%v", revoked, err)
	}
}

func TestOwnerExcludesConcurrentServingOwner(t *testing.T) {
	root := filepath.Join(t.TempDir(), "owner")
	owner, err := OpenOwner(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(context.Background())
	if second, err := OpenOwner(t.Context(), root); err == nil {
		second.Close(context.Background())
		t.Fatal("second seed owner acquired process-lifetime ownership")
	}
}

func TestOwnerRestartStopsDispatchedNativeSeed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "owner")
	scenario := filepath.Join(t.TempDir(), "scenario")
	seedDir := filepath.Join(scenario, "bas", "seeds")
	if err := os.MkdirAll(seedDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, ShellEntrypoint), []byte("echo $BASHPID > "+filepath.Join(scenario, "child.pid")+"\nwhile true; do sleep 1; done\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOwnerCrashHelper$")
	cmd.Env = append(os.Environ(), "WORKFLOW_HEALTH_SEED_CRASH_HELPER=1", "WORKFLOW_HEALTH_SEED_OWNER_DIR="+root, "WORKFLOW_HEALTH_SEED_SCENARIO_DIR="+scenario)
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	var recordPath string
	var record *OperationRecord
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(filepath.Join(root, "gates"))
		if err == nil {
			for _, entry := range entries {
				if strings.HasSuffix(entry.Name(), ".json") && !strings.HasSuffix(entry.Name(), ".input.json") && !strings.HasSuffix(entry.Name(), ".grant.json") {
					recordPath = filepath.Join(root, "gates", entry.Name())
					record, _ = readOperationRecord(recordPath)
				}
			}
		}
		if record != nil && record.Ref != nil {
			if _, err := os.Stat(filepath.Join(scenario, "child.pid")); err == nil {
				break
			}
		}
		if cmd.ProcessState != nil {
			t.Fatalf("seed worker owner exited before dispatch: %s", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if record == nil || record.Ref == nil {
		t.Fatalf("seed worker did not durably publish native dispatch: %s", stderr.String())
	}
	pidBytes, err := os.ReadFile(filepath.Join(scenario, "child.pid"))
	if err != nil {
		t.Fatalf("seed child did not start: %v", err)
	}
	pid := strings.TrimSpace(string(pidBytes))
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	replacement, err := OpenOwner(context.Background(), root)
	if err != nil {
		t.Fatalf("replacement owner failed to recover dispatched seed: %v", err)
	}
	defer replacement.Close(context.Background())
	if _, err := os.Lstat(recordPath); !os.IsNotExist(err) {
		t.Fatalf("recovered dispatch journal remains: %v", err)
	}
	for _, path := range []string{record.WorkerPath, record.InputPath, record.GrantPath} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("recovery retained private worker state %s: %v", path, err)
		}
	}
	if stat, err := os.ReadFile("/proc/" + pid + "/stat"); err == nil {
		fields := strings.Fields(string(stat))
		if len(fields) < 3 || (fields[2] != "Z" && fields[2] != "X") {
			t.Fatalf("native seed child survived replacement-owner recovery: %s", stat)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// TestOwnerCrashHelper is the serving-process side of the restart test. The
// parent kills it after the native operation is journaled and its child runs.
func TestOwnerCrashHelper(t *testing.T) {
	if os.Getenv("WORKFLOW_HEALTH_SEED_CRASH_HELPER") != "1" {
		return
	}
	owner, err := OpenOwner(t.Context(), os.Getenv("WORKFLOW_HEALTH_SEED_OWNER_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(os.Getenv("WORKFLOW_HEALTH_SEED_SCENARIO_DIR"), os.Getenv("WORKFLOW_HEALTH_SEED_SCENARIO_DIR")).
		WithOperationRoot(owner.OperationRoot()).WithOperationRecorder(owner.RecordOperation)
	if err := manager.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Fatal("seed helper completed instead of remaining owned")
}
