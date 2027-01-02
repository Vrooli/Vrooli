package audio

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestNativeDiagnosticFixtureChild(t *testing.T) {
	mode := os.Getenv("VROOLI_AUDIO_NATIVE_DIAGNOSTIC_FIXTURE")
	if mode == "" {
		return
	}
	// A benign stand-in for a long native diagnostic stream. A recognisable
	// suffix lets the parent verify the exact surviving measurement and error.
	block := bytes.Repeat([]byte{'x'}, 16<<10)
	_, _ = os.Stderr.WriteString("initial diagnostic\n")
	for range 512 {
		_, _ = os.Stderr.Write(block)
	}
	_, _ = os.Stderr.WriteString("\nfinal native diagnostic\n{\"input_i\":\"-21.42\"}\n")
	_, _ = os.Stdout.WriteString("rendered media")
	if mode == "failure" {
		os.Exit(2)
	}
	os.Exit(0)
}

func TestNativeProcessCapturesOnlyDiagnosticTail(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	t.Setenv("VROOLI_AUDIO_NATIVE_DIAGNOSTIC_FIXTURE", "success")
	cmd := os.Args[0]
	args := []string{"-test.run=^TestNativeDiagnosticFixtureChild$"}

	stdout, stderr, err := (execRunner{}).RunWithStderr(ctx, cmd, nil, args...)
	if err != nil || string(stdout) != "rendered media" {
		t.Fatalf("stdout=%q, err=%v", stdout, err)
	}
	if len(stderr) != 32<<10 || bytes.Contains(stderr, []byte("initial diagnostic")) {
		t.Errorf("captured %d diagnostic bytes, want exactly 32 KiB of trailing output", len(stderr))
	}
	if report, err := parseLoudnormReport(stderr); err != nil || report.InputI != "-21.42" {
		t.Errorf("final loudnorm report = %q, error present = %t", report.InputI, err != nil)
	}

	t.Setenv("VROOLI_AUDIO_NATIVE_DIAGNOSTIC_FIXTURE", "failure")
	var streamed bytes.Buffer
	err = (execRunner{}).RunToWriter(ctx, cmd, nil, &streamed, args...)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || streamed.String() != "rendered media" {
		t.Fatalf("streamed stdout=%q, native exit preserved=%t", streamed.String(), exit != nil)
	}
	message := err.Error()
	if len(message) > (32<<10)+512 || strings.Contains(message, "initial diagnostic") || !strings.Contains(message, "final native diagnostic") {
		t.Errorf("unexpected native failure diagnostic size or tail: %d bytes", len(message))
	}
}
