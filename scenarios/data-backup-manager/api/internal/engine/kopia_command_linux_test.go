package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCancelledRepoConnectStopsNativeChild(t *testing.T) {
	dir := t.TempDir()
	pidPath := filepath.Join(dir, "pid")
	t.Setenv("DBM_TEST_KOPIA_PID_PATH", pidPath)
	binary := filepath.Join(dir, "resource-kopia")
	script := "#!/bin/sh\n" +
		"sleep 30 </dev/null >/dev/null 2>&1 &\n" +
		"printf '%s\\n' \"$!\" > \"$DBM_TEST_KOPIA_PID_PATH\"\n" +
		"wait\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := (ExecRunner{Binary: binary}).command(ctx, "snapshot", "restore", "--repo", "test")
	result := make(chan error, 1)
	go func() {
		result <- stoppedBy(ctx, cmd, cmd.Args[1:], cmd.Run())
	}()
	var child int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(pidPath)
		if err == nil {
			child, err = strconv.Atoi(strings.TrimSpace(string(raw)))
			if err == nil && child > 1 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if child <= 1 {
		t.Fatal("fake native Kopia did not start")
	}
	statPath := filepath.Join("/proc", strconv.Itoa(child), "stat")
	childRunning := func() bool {
		raw, err := os.ReadFile(statPath)
		if errors.Is(err, os.ErrNotExist) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		_, attributes, _ := strings.Cut(string(raw), ") ")
		return !strings.HasPrefix(attributes, "Z ")
	}
	t.Cleanup(func() {
		if childRunning() {
			_ = syscall.Kill(child, syscall.SIGKILL)
		}
	})
	cancel()
	select {
	case err := <-result:
		if childRunning() {
			t.Fatalf("the command returned while its native child %d still ran", child)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want it to name the cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled repository connection did not return")
	}
}
