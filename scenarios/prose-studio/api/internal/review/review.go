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

// NewWorker runs scripts/review_ledger.py with the host Python. The scenario
// root is found the same way the declaration scan finds it, so the helper is
// located without a hard-coded path.
func NewWorker(scenarioRoot string) Worker {
	script := filepath.Join(scenarioRoot, "scripts", "review_ledger.py")
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		if _, err := os.Stat(script); err != nil {
			return nil, errors.New("review ledger helper is not installed")
		}
		ctx, cancel := context.WithTimeout(ctx, workerTimeout)
		defer cancel()
		executable := strings.TrimSpace(os.Getenv("PROSE_STUDIO_PYTHON"))
		if executable == "" {
			executable = "python3"
		}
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
