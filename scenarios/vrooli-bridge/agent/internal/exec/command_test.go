package exec_test

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	bridgeexec "vrooli-bridge/agent/internal/exec"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cliresolve"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

// [REQ:BRG-P0-004] End-to-end with the REAL os/exec command runner (no fake
// seam): a typed argv runs the binary directly, captures its output as LOG
// events, and reports the real exit code — with no shell anywhere in the path.
func TestRunner_RealExecNoShell(t *testing.T) {
	// Reinvoke this test binary so the Windows path also runs a native
	// executable and checks that a value containing spaces stays one argument.
	binary, err := os.Executable()
	require.NoError(t, err)

	rep := &fakeReporter{}
	runner := bridgeexec.NewRunner(binary, "", rep)
	require.NoError(t, runner.Execute(context.Background(), &channelv1.JobPush{
		RunId: "r", Verb: "-test.run=^TestRunnerChildProcess",
		Args: []string{"--", "bridge-runner-ok", "two words"}, TimeoutSeconds: 15,
	}))

	var gotLog string
	var exitCode int32 = -1
	for _, ev := range rep.events {
		switch ev.Kind {
		case sharedv1.RunEventKind_RUN_EVENT_KIND_LOG:
			gotLog += ev.LogChunk
		case sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT:
			exitCode = ev.ExitCode
		}
	}
	require.Equal(t, int32(0), exitCode)
	require.Contains(t, strings.TrimSpace(gotLog), "bridge-runner-ok")
}

func TestRunner_RealInstalledScenarioRelay(t *testing.T) {
	home := filepath.Join(t.TempDir(), "Trial User")
	binDir := filepath.Join(home, ".vrooli", "bin")
	require.NoError(t, os.MkdirAll(binDir, 0o700))
	path := filepath.Join(binDir, "sample")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	binary, err := os.Executable()
	require.NoError(t, err)
	data, err := os.ReadFile(binary)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o700))

	var log strings.Builder
	runner := bridgeexec.NewRunner("vrooli", "", nil, bridgeexec.WithCLIResolver(cliresolve.New(home)))
	result := runner.ExecuteRelay(context.Background(), &channelv1.RelayRequest{
		Scenario: "sample", Command: "sample -test.run=^TestRunnerChildProcess",
		Args: []string{"--", "bridge-runner-ok", "two words"}, TimeoutSeconds: 15,
	}, 1024, func(data []byte) { log.Write(data) })
	require.Zero(t, result.ExitCode, result.Reason)
	require.Contains(t, log.String(), "bridge-runner-ok")
}

func TestRunnerChildProcess(t *testing.T) {
	if flag.Arg(0) != "bridge-runner-ok" {
		return
	}
	require.Equal(t, []string{"bridge-runner-ok", "two words"}, flag.Args())
	fmt.Println(flag.Arg(0))
}
