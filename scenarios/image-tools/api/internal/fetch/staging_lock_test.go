package fetch

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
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
	require.NoError(t, err)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	defer func() { _ = cmd.Process.Kill(); _ = stdin.Close(); _ = cmd.Wait() }()
	scan := bufio.NewScanner(stdout)
	require.True(t, scan.Scan(), "child lock: %v", scan.Err())
	require.Equal(t, "held", scan.Text())
	// Alternate revisions and case aliases all name the same destination.
	for _, name := range []string{filepath.Base(stage), ".acquiring-model-bbbbbbbbbbbb", ".acquiring-MODEL-cccccccccccc"} {
		alias := filepath.Join(filepath.Dir(stage), name)
		require.True(t, StageHeld(alias), alias)
		if HoldStage(alias) {
			ReleaseStage(alias)
			t.Fatalf("concurrent owner acquired %s", alias)
		}
	}
	require.NoError(t, cmd.Process.Kill())
	_ = stdin.Close()
	_ = cmd.Wait()
	require.False(t, StageHeld(stage))
	require.True(t, HoldStage(stage))
	ReleaseStage(stage)
}
