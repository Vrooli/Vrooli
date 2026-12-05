package fetch

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStagingOwnershipAcrossProcessesAndCrash(t *testing.T) {
	const childEnv = "VROOLI_STAGE_LOCK_TEST_CHILD"
	if os.Getenv(childEnv) == "1" {
		if !HoldStage(os.Getenv("VROOLI_STAGE_LOCK_TEST_PATH")) {
			t.Fatal("child could not hold stage")
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	stage := filepath.Join(t.TempDir(), ".acquiring-model-123456789abc")
	cmd := exec.Command(os.Args[0], "-test.run=^TestStagingOwnershipAcrossProcessesAndCrash$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "VROOLI_STAGE_LOCK_TEST_PATH="+stage)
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
		t.Fatalf("child failed to hold lock: %q %v", scan.Text(), scan.Err())
	}
	if !StageHeld(stage) {
		t.Fatal("other process's stage reported unowned")
	}
	if HoldStage(stage) {
		ReleaseStage(stage)
		t.Fatal("concurrent owner acquired stage")
	}
	otherRevision := filepath.Join(filepath.Dir(stage), ".acquiring-model-bbbbbbbbbbbb")
	if !StageHeld(otherRevision) {
		t.Fatal("same destination with a different revision was not protected")
	}
	if HoldStage(otherRevision) {
		ReleaseStage(otherRevision)
		t.Fatal("different revision acquired the same destination")
	}
	caseAlias := filepath.Join(filepath.Dir(stage), ".acquiring-MODEL-cccccccccccc")
	if !StageHeld(caseAlias) {
		t.Fatal("case alias on case-insensitive volumes was not protected")
	}
	if HoldStage(caseAlias) {
		ReleaseStage(caseAlias)
		t.Fatal("case alias acquired the same destination")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()
	if StageHeld(stage) {
		t.Fatal("lock was not released after producer exit")
	}
	if !HoldStage(stage) {
		t.Fatal("could not recover ownership after producer exit")
	}
	ReleaseStage(stage)
}
