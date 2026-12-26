package main

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"

	internalhosttool "image-tools/internal/hosttool"
	"image-tools/internal/pydeps"
	"image-tools/internal/sidecar"

	"github.com/vrooli/pyenv-go"
)

// Expose stable interpreter and sidecar paths at boot. Installing runtime
// packages is a separate, serialized operation requested by provisioning.
func pythonRuntime(runtimeRoot string, backendEnsurer *internalhosttool.Ensurer) (string, string, func(context.Context, func(int, string)) error) {
	var sidecarPath string
	if p, scErr := sidecar.EnsureOnPath(filepath.Join(runtimeRoot, "sidecar")); scErr != nil {
		slog.Warn("sidecar materialize failed; onnxruntime AI ops will be unavailable", "error", scErr)
	} else {
		sidecarPath = p
		slog.Info("sidecar ready", "path", sidecarPath)
	}

	// Runtime paths are stable before installation, so providers become usable
	// immediately when provisioning finishes without an API restart.

	venvDir := filepath.Join(runtimeRoot, "pyenv")
	pythonInterpreter := pyenv.InterpreterPath(venvDir)
	runtimeSerial := make(chan struct{}, 1)
	ensureRuntime := func(ctx context.Context, emit func(int, string)) error {
		select {
		case runtimeSerial <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		defer func() { <-runtimeSerial }()
		if _, err := exec.LookPath("uv"); err != nil {
			status, err := backendEnsurer.Ensure(ctx, "uv")
			if err != nil {
				return err
			}
			if !status.GetOk() {
				return fmt.Errorf("provision uv: %s", strings.Join(status.GetNotes(), "; "))
			}
		}
		lockPath, err := pydeps.Materialize(runtimeRoot)
		if err != nil {
			return err
		}
		emit(0, "preparing locked Python runtime")
		_, err = pyenv.Ensure(ctx, pyenv.Spec{VenvDir: venvDir, LockFile: lockPath}, nil)
		return err
	}

	return pythonInterpreter, sidecarPath, ensureRuntime
}
