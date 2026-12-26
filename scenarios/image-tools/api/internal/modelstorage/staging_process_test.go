package modelstorage

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"image-tools/internal/fetch"
)

func TestSweepDoesNotRemoveAnotherProcessStage(t *testing.T) {
	const childEnv = "VROOLI_SWEEP_LOCK_TEST_CHILD"
	if os.Getenv(childEnv) == "1" {
		if !fetch.HoldStage(os.Getenv("VROOLI_SWEEP_LOCK_TEST_PATH")) {
			t.Fatal("child could not hold stage")
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	h, root := stagingHarness(t, Config{StagingGrace: time.Hour})
	stage := stageDir(t, filepath.Join(root, "staging", "models"), ".acquiring-model-aaaaaaaaaaaa", 4096, 48*time.Hour)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSweepDoesNotRemoveAnotherProcessStage$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "VROOLI_SWEEP_LOCK_TEST_PATH="+stage)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = stdin.Close(); _ = cmd.Wait() }()
	scan := bufio.NewScanner(stdout)
	if !scan.Scan() || scan.Text() != "held" {
		t.Fatalf("child lock: %q %v", scan.Text(), scan.Err())
	}
	entries, err := h.svc.Staging(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, entries, stage); got.State != StageActive {
		t.Fatalf("other producer stage = %+v", got)
	}
	reclaimed, err := h.svc.SweepStaging(context.Background(), TriggerPeriodic, false)
	if err != nil || len(reclaimed) != 0 {
		t.Fatalf("reclaimed=%v err=%v", reclaimed, err)
	}
	if _, err := os.Stat(stage); err != nil {
		t.Fatalf("active stage removed: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()
	reclaimed, err = h.svc.SweepStaging(context.Background(), TriggerPeriodic, false)
	if err != nil || len(reclaimed) != 1 {
		t.Fatalf("after crash reclaimed=%v err=%v", reclaimed, err)
	}
}
