package handlers

import (
	"testing"

	driverexec "workspace-sandbox/internal/driver/exec"
)

func TestExecutionEnvCanHideHostHomeFromFrozenEvaluator(t *testing.T) {
	ordinary := executionEnv(false)
	if ordinary.Home != driverexec.CaptureEnv().Home {
		t.Fatalf("ordinary process host home = %q, want configured %q", ordinary.Home, driverexec.CaptureEnv().Home)
	}
	sealed := executionEnv(true)
	if sealed.Home != "" {
		t.Fatalf("frozen evaluator env exposes host home %q", sealed.Home)
	}
}
