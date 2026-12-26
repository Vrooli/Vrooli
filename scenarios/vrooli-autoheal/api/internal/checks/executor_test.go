// Package checks tests for real executor implementations
// [REQ:TEST-SEAM-001] Verify real executor works correctly
package checks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// =============================================================================
// RealExecutor Tests
// =============================================================================

// TestRealExecutorOutput verifies Output runs a command
func TestRealExecutorOutput(t *testing.T) {
	exec := &RealExecutor{}
	ctx := context.Background()

	output, err := exec.Output(ctx, "echo", "hello")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if string(output) != "hello\n" {
		t.Errorf("Output = %q, want %q", output, "hello\n")
	}
}

// TestRealExecutorOutputError verifies error handling
func TestRealExecutorOutputError(t *testing.T) {
	exec := &RealExecutor{}
	ctx := context.Background()

	_, err := exec.Output(ctx, "nonexistent-command-12345")

	if err == nil {
		t.Error("expected error for nonexistent command")
	}
}

// TestRealExecutorCombinedOutput verifies CombinedOutput runs a command
func TestRealExecutorCombinedOutput(t *testing.T) {
	exec := &RealExecutor{}
	ctx := context.Background()

	output, err := exec.CombinedOutput(ctx, "echo", "test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if string(output) != "test\n" {
		t.Errorf("CombinedOutput = %q, want %q", output, "test\n")
	}
}

// TestRealExecutorRun verifies Run executes a command
func TestRealExecutorRun(t *testing.T) {
	exec := &RealExecutor{}
	ctx := context.Background()

	err := exec.Run(ctx, "true")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestRealExecutorRunError verifies Run error handling
func TestRealExecutorRunError(t *testing.T) {
	exec := &RealExecutor{}
	ctx := context.Background()

	err := exec.Run(ctx, "false")

	if err == nil {
		t.Error("expected error for 'false' command")
	}
}

// TestRealExecutorContextTimeout verifies context cancellation
func TestRealExecutorContextTimeout(t *testing.T) {
	exec := &RealExecutor{}
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
	defer cancel()

	// Sleep to ensure context times out
	time.Sleep(1 * time.Millisecond)

	_, err := exec.Output(ctx, "sleep", "10")

	if err == nil {
		t.Error("expected context timeout error")
	}
}

// =============================================================================
// control-plane invocation
// =============================================================================

// writeFakeVrooliBinary writes a shell script at a path the executor will pick
// up via VROOLI_CMD_PATH. The script echoes one arg per line so tests can
// recover what was actually invoked.
func writeFakeVrooliBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-vrooli.sh")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	return path
}

func TestRealExecutorLeavesVrooliArgumentsUntouched(t *testing.T) {
	fake := writeFakeVrooliBinary(t)
	t.Setenv("VROOLI_CMD_PATH", fake)

	exec := &RealExecutor{}
	out, err := exec.Output(context.Background(), "vrooli", "scenario", "status")
	if err != nil {
		t.Fatalf("Output() error = %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if got := strings.Join(lines, " "); got != "scenario status" {
		t.Fatalf("arguments = %q, want %q", got, "scenario status")
	}
}

func TestRealExecutorMakesVrooliRefreshLatencyBound(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-vrooli.sh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$VROOLI_CLI_LATENCY_BOUND\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	t.Setenv("VROOLI_CMD_PATH", fake)
	t.Setenv("VROOLI_CLI_LATENCY_BOUND", "0")

	out, err := (&RealExecutor{}).Output(context.Background(), "vrooli", "supervision-set", "--json")
	if err != nil {
		t.Fatalf("Output() error = %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "1" {
		t.Fatalf("latency-bound mode = %q, want 1", got)
	}
}

func TestRealExecutorSkipsRefreshOnlyForSupervisionSet(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-vrooli.sh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$VROOLI_LOCAL_REFRESH\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	t.Setenv("VROOLI_CMD_PATH", fake)
	t.Setenv("VROOLI_LOCAL_REFRESH", "")

	exec := &RealExecutor{}
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{name: "supervision set", args: []string{"supervision-set", "--json"}, want: "0"},
		{name: "lifecycle mutation", args: []string{"scenario", "restart", "agent-manager"}, want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			out, err := exec.Output(context.Background(), "vrooli", test.args...)
			if err != nil {
				t.Fatalf("Output() error = %v", err)
			}
			if got := strings.TrimSpace(string(out)); got != test.want {
				t.Fatalf("VROOLI_LOCAL_REFRESH = %q, want %q", got, test.want)
			}
		})
	}
}

// TestRealExecutor_LeavesNonVrooliCommandsUntouched ensures the injection only
// fires for the vrooli CLI; other commands (echo, etc.) see their args
// verbatim.
func TestRealExecutor_LeavesNonVrooliCommandsUntouched(t *testing.T) {
	exec := &RealExecutor{}
	out, err := exec.Output(context.Background(), "echo", "hello", "world")
	if err != nil {
		t.Fatalf("Output() error = %v", err)
	}
	if got := strings.TrimRight(string(out), "\n"); got != "hello world" {
		t.Fatalf("Output = %q, want %q", got, "hello world")
	}
}

// TestDefaultExecutorExists verifies DefaultExecutor is set
func TestDefaultExecutorExists(t *testing.T) {
	if DefaultExecutor == nil {
		t.Error("DefaultExecutor should not be nil")
	}

	// Verify it's a RealExecutor
	_, ok := DefaultExecutor.(*RealExecutor)
	if !ok {
		t.Error("DefaultExecutor should be *RealExecutor")
	}
}

// =============================================================================
// RealDialer Tests
// =============================================================================

// TestRealDialerDialTimeout verifies real dialer works
func TestRealDialerDialTimeout(t *testing.T) {
	dialer := &RealDialer{}

	// Connect to localhost on a port that should exist (SSH or some common service)
	// If no service is running, this will fail with connection refused, which is fine
	// We're just testing the interface works
	_, err := dialer.DialTimeout("tcp", "127.0.0.1:12345", 100*time.Millisecond)

	// We expect either a successful connection or a connection refused error
	// Not testing the actual connection, just that the method works
	if err == nil {
		t.Log("Unexpectedly found a service on port 12345")
	} else {
		t.Logf("Expected error (no service on port 12345): %v", err)
	}
}

// TestRealDialerDialTimeoutExpired verifies timeout behavior
func TestRealDialerDialTimeoutExpired(t *testing.T) {
	dialer := &RealDialer{}

	// Try to connect to a non-routable IP with a very short timeout
	start := time.Now()
	_, err := dialer.DialTimeout("tcp", "10.255.255.1:80", 50*time.Millisecond)
	elapsed := time.Since(start)

	if err == nil {
		t.Skip("Unexpectedly connected to 10.255.255.1")
	}

	// Should timeout within a reasonable window (give some slack for test environments)
	if elapsed > 1*time.Second {
		t.Errorf("DialTimeout took %v, expected faster timeout", elapsed)
	}
}

// TestDefaultDialerExists verifies DefaultDialer is set
func TestDefaultDialerExists(t *testing.T) {
	if DefaultDialer == nil {
		t.Error("DefaultDialer should not be nil")
	}

	// Verify it's a RealDialer
	_, ok := DefaultDialer.(*RealDialer)
	if !ok {
		t.Error("DefaultDialer should be *RealDialer")
	}
}

// =============================================================================
// DefaultHTTPClient Tests
// =============================================================================

// TestDefaultHTTPClientExists verifies DefaultHTTPClient is set
func TestDefaultHTTPClientExists(t *testing.T) {
	if DefaultHTTPClient == nil {
		t.Error("DefaultHTTPClient should not be nil")
	}
}
