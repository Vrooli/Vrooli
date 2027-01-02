package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Forge is the narrow subprocess seam to the transformation resource. This
// scenario never imports the resource internals and never edits model state
// itself; it can only run the supported CLI commands.
type Forge struct {
	Bin     string
	Root    string
	Timeout time.Duration
}

// RunResult is the exact command, its JSON output, and any diagnostic text.
type RunResult struct {
	Command []string        `json:"command"`
	Output  json.RawMessage `json:"output,omitempty"`
	Stdout  string          `json:"stdout,omitempty"`
	Stderr  string          `json:"stderr,omitempty"`
}

// Run executes one model-forge argv and requires JSON output.
func (f *Forge) Run(ctx context.Context, args []string) (RunResult, error) {
	if f == nil || strings.TrimSpace(f.Bin) == "" {
		return RunResult{}, errors.New("model-forge binary is not configured")
	}
	timeout := f.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := append([]string{f.Bin}, args...)
	// #nosec G204 G702 -- f.Bin is the operator-configured model-forge executable and args are a closed command vocabulary, never a shell.
	cmd := exec.CommandContext(runCtx, f.Bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	result := RunResult{Command: command, Stderr: stderr.String()}
	err := cmd.Run()
	result.Stderr = stderr.String()
	if err != nil {
		result.Stdout = stdout.String()
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return result, fmt.Errorf("%s timed out after %s", strings.Join(command, " "), timeout)
		}
		return result, fmt.Errorf("%s: %w", strings.Join(command, " "), err)
	}
	if !json.Valid(stdout.Bytes()) {
		result.Stdout = stdout.String()
		return result, fmt.Errorf("%s returned non-JSON output", strings.Join(command, " "))
	}
	result.Output = json.RawMessage(stdout.Bytes())
	return result, nil
}

// Stream executes one model-forge argv and calls onLine for each stdout line.
// It is the long-lived seam for `jobs watch --json --follow`; the caller owns
// the context and therefore the stream lifetime. Stderr is bounded and
// returned on failure so the dashboard can explain a broken watch.
func (f *Forge) Stream(ctx context.Context, args []string, onLine func([]byte) error) error {
	if f == nil || strings.TrimSpace(f.Bin) == "" {
		return errors.New("model-forge binary is not configured")
	}
	command := append([]string{f.Bin}, args...)
	// #nosec G204 G702 -- f.Bin is the operator-configured model-forge executable and args are a closed command vocabulary, never a shell.
	cmd := exec.CommandContext(ctx, f.Bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr boundedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(command, " "), err)
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if err := onLine(line); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return fmt.Errorf("%s: %w: %s", strings.Join(command, " "), err, detail)
		}
		return fmt.Errorf("%s: %w", strings.Join(command, " "), err)
	}
	return nil
}

type boundedBuffer struct {
	mu    sync.Mutex
	value strings.Builder
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	const limit = 16 << 10
	remaining := limit - b.value.Len()
	if remaining > 0 {
		if len(p) < remaining {
			remaining = len(p)
		}
		b.value.Write(p[:remaining])
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.value.String()
}

// Available reports whether the configured binary resolves.
func (f *Forge) Available() bool {
	if f == nil || strings.TrimSpace(f.Bin) == "" {
		return false
	}
	if strings.ContainsRune(f.Bin, os.PathSeparator) {
		info, err := os.Stat(f.Bin)
		return err == nil && info.Mode().IsRegular()
	}
	_, err := exec.LookPath(f.Bin)
	return err == nil
}

func (f *Forge) rootArgs(root bool) []string {
	if f == nil || !root || strings.TrimSpace(f.Root) == "" {
		return nil
	}
	return []string{"--root", f.Root}
}
