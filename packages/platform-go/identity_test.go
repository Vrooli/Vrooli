package platform

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestIdentityWindowsRunsInTheElevatedOperatorSession(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	output, err := RunAsInvokingUserInSessionOutput(context.Background(), "cmd.exe", []string{"/c", "echo", "identity-output"}, IdentityCommandOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(output)); got != "identity-output" {
		t.Fatalf("output = %q, want identity-output", got)
	}
}

func TestIdentityCommandRejectsEmptyName(t *testing.T) {
	if err := RunAsInvokingUserInSession(context.Background(), "", nil, IdentityCommandOptions{}); err == nil {
		t.Fatal("empty command unexpectedly succeeded")
	}
}

func TestIdentityOutputKeepsCommandOutputSeparate(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "portable command fixture is Unix-specific")
	}
	output, err := RunAsInvokingUserInSessionOutput(context.Background(), "printf", []string{"%s", "identity-output"}, IdentityCommandOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != "identity-output" {
		t.Fatalf("output = %q", output)
	}
}

func TestIdentityOutputRejectsCaptureAboveLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "portable command fixture is Unix-specific")
	}
	exactLimit, err := RunAsInvokingUserInSessionOutput(context.Background(), "printf", []string{"%1048576s", "x"}, IdentityCommandOptions{})
	if err != nil || len(exactLimit) != maxIdentityCommandOutputBytes {
		t.Fatalf("exact-limit capture = %d bytes, %v", len(exactLimit), err)
	}
	output, err := RunAsInvokingUserInSessionOutput(context.Background(), "printf", []string{"%1048577s", "x"}, IdentityCommandOptions{})
	if !errors.Is(err, errIdentityCommandOutputLimit) {
		t.Fatalf("error = %v, want output-limit error", err)
	}
	if output != nil {
		t.Fatalf("oversized output returned partial bytes: %d", len(output))
	}
}

func TestIdentityEnvOverridesAreVisibleToCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "portable shell fixture is Unix-specific")
	}
	output, err := RunAsInvokingUserInSessionOutput(context.Background(), "sh", []string{"-c", `printf "%s" "$VROOLI_IDENTITY_TEST"`}, IdentityCommandOptions{
		Env: []string{"VROOLI_IDENTITY_TEST=env-ok", "VROOLI_IDENTITY_TEST=last-wins"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != "last-wins" {
		t.Fatalf("env output = %q, want last-wins", output)
	}
}

func TestIdentityInputUsesStdinInsteadOfArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "portable command fixture is Unix-specific")
	}
	var output bytes.Buffer
	if err := RunAsInvokingUserInSessionWithInput(context.Background(), "cat", nil, []byte("secret-through-stdin"), IdentityCommandOptions{Stdout: &output}); err != nil {
		t.Fatal(err)
	}
	if output.String() != "secret-through-stdin" {
		t.Fatalf("output = %q", output.String())
	}
}

func TestIdentityCommandPreservesWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "portable command fixture is Unix-specific")
	}
	dir := t.TempDir()
	output, err := RunAsInvokingUserInSessionOutput(context.Background(), "pwd", nil, IdentityCommandOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(output)); got != dir {
		t.Fatalf("working directory = %q, want %q", got, dir)
	}
}
