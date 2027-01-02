// Package review runs Prose Studio's review-ledger helper: the one script that
// reads and records the shared deliverable records for the copy the studio owns.
//
// The HTTP layer takes a Worker, so a test substitutes a fake and production
// wires the real process runner here. Nothing in this package decides a verdict
// or edits a draft; it only invokes the helper and returns its JSON.
package review

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Worker runs the review ledger helper and returns its JSON stdout.
type Worker func(ctx context.Context, input io.Reader, args ...string) ([]byte, error)

const workerTimeout = 20 * time.Second

// pythonBinary resolves the trusted host interpreter. The default is the fixed
// python3 program; an operator override must name an existing executable file.
func pythonBinary() (string, error) {
	configured := strings.TrimSpace(os.Getenv("PROSE_STUDIO_PYTHON"))
	if configured == "" {
		return "python3", nil
	}
	if strings.ContainsRune(configured, '\x00') {
		return "", errors.New("configured Python executable is invalid")
	}
	resolved := configured
	if filepath.Base(configured) == configured {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", errors.New("configured Python executable is unavailable")
		}
		resolved = path
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", errors.New("configured Python executable is unavailable")
	}
	return resolved, nil
}

func validateWorkerArgs(args []string) error {
	for _, arg := range args {
		if strings.ContainsRune(arg, '\x00') {
			return errors.New("review ledger argument is invalid")
		}
	}
	return nil
}

// NewWorker runs scripts/review_ledger.py with the host Python. The scenario
// root is found the same way the declaration scan finds it, so the helper is
// located without a hard-coded path.
func NewWorker(scenarioRoot string) Worker {
	script := filepath.Join(scenarioRoot, "scripts", "review_ledger.py")
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		info, err := os.Stat(script)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("review ledger helper is not installed")
		}
		executable, err := pythonBinary()
		if err != nil {
			return nil, err
		}
		if err := validateWorkerArgs(args); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, workerTimeout)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append([]string{script}, args...)...)
		command.Stdin = input
		command.Env = os.Environ()
		var stderr bytes.Buffer
		command.Stderr = &stderr
		data, err := command.Output()
		if err != nil {
			return append(data, stderr.Bytes()...), err
		}
		return data, nil
	}
}
