package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

const maxOutputBytes = 64 << 10

type limitedOutput struct {
	bytes.Buffer
	truncated bool
}

func (o *limitedOutput) Write(data []byte) (int, error) {
	remaining := maxOutputBytes - o.Len()
	if len(data) > remaining {
		o.truncated = true
		_, _ = o.Buffer.Write(data[:remaining])
	} else {
		_, _ = o.Buffer.Write(data)
	}
	return len(data), nil
}

type worker struct {
	root      string
	bwrap     string
	toolchain string
	workspace string
	leanPath  string
}

func newWorker(env environment) (*worker, error) {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, fmt.Errorf("find bubblewrap for offline Lean verification: %w", err)
	}
	workspace, err := filepath.EvalSymlinks(env.Workspace)
	if err != nil {
		return nil, fmt.Errorf("resolve Mathlib workspace: %w", err)
	}
	if filepath.Base(workspace) == "." || workspace == string(os.PathSeparator) {
		return nil, errors.New("invalid Mathlib workspace")
	}
	lean, err := filepath.EvalSymlinks(env.Lean)
	if err != nil {
		return nil, fmt.Errorf("resolve Lean executable: %w", err)
	}
	checker, err := filepath.EvalSymlinks(env.LeanChecker)
	if err != nil {
		return nil, fmt.Errorf("resolve Lean kernel checker: %w", err)
	}
	binDir := filepath.Dir(lean)
	if filepath.Base(lean) != "lean" || filepath.Base(binDir) != "bin" || checker != filepath.Join(binDir, "leanchecker") {
		return nil, errors.New("Lean and leanchecker must belong to the same toolchain")
	}
	var paths []string
	for _, entry := range env.LeanPath {
		if !filepath.IsAbs(entry) {
			return nil, errors.New("Mathlib profile contains a relative import path")
		}
		resolved, err := filepath.EvalSymlinks(entry)
		if errors.Is(err, os.ErrNotExist) {
			continue // Lake may list a project build directory before the project builds.
		}
		if err != nil {
			return nil, fmt.Errorf("resolve Mathlib import path: %w", err)
		}
		rel, err := filepath.Rel(workspace, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("Mathlib import path escapes its workspace: %s", entry)
		}
		paths = append(paths, path.Join("/mathlib", filepath.ToSlash(rel)))
	}
	if len(paths) == 0 {
		return nil, errors.New("Mathlib profile contains no usable import paths")
	}
	root, err := os.MkdirTemp("", "math-research-check-")
	if err != nil {
		return nil, err
	}
	return &worker{
		root: root, bwrap: bwrap, toolchain: filepath.Dir(binDir), workspace: workspace,
		leanPath: strings.Join(paths, ":"),
	}, nil
}

func (w *worker) close() {
	_ = os.RemoveAll(w.root)
}

func (w *worker) stage(target, candidate []byte) error {
	for _, dir := range []string{"checker", "candidate-input", "trusted", "candidate"} {
		if err := os.Mkdir(filepath.Join(w.root, dir), 0700); err != nil {
			return err
		}
	}
	sources := map[string][]byte{
		"checker/MathResearchTarget.lean":    target,
		"checker/MathResearchHarness.lean":   []byte(harness),
		"checker/Audit.lean":                 []byte(audit),
		"candidate-input/Proof.lean":         candidate,
		"checker/MathResearchCandidate.lean": []byte(candidateFile),
	}
	for name, source := range sources {
		if err := os.WriteFile(filepath.Join(w.root, name), source, 0600); err != nil {
			return err
		}
	}
	return nil
}

type mount struct {
	host, guest string
	writable    bool
}

func (w *worker) run(ctx context.Context, imports string, mounts []mount, binary string, argv ...string) (string, error) {
	args := []string{
		"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--dir", "/home/checker", "--setenv", "HOME", "/home/checker",
		"--setenv", "PATH", "/toolchain/bin", "--setenv", "TMPDIR", "/tmp",
		"--setenv", "LEAN_PATH", imports + ":" + w.leanPath,
		"--ro-bind", w.toolchain, "/toolchain",
		"--ro-bind", w.workspace, "/mathlib",
	}
	for _, m := range mounts {
		flag := "--ro-bind"
		if m.writable {
			flag = "--bind"
		}
		args = append(args, flag, filepath.Join(w.root, m.host), m.guest)
	}
	args = append(args, "--chdir", "/tmp", "--", "/toolchain/bin/"+binary)
	args = append(args, argv...)
	var output limitedOutput
	cmd := exec.CommandContext(ctx, w.bwrap, args...)
	cmd.Env = []string{}
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	if ctx.Err() != nil {
		return output.String(), ctx.Err()
	}
	if output.truncated {
		return output.String(), errors.New("Lean worker exceeded its diagnostic output limit")
	}
	return output.String(), err
}

func (w *worker) prepareTarget(ctx context.Context) error {
	mounts := []mount{{"checker", "/checker", false}, {"trusted", "/trusted", true}}
	for _, module := range []string{"MathResearchTarget", "MathResearchHarness"} {
		output, err := w.run(ctx, "/trusted", mounts, "lean", "-M", "4096", "-j", "2",
			"--root=/checker", "-o", "/trusted/"+module+".olean", "/checker/"+module+".lean")
		if err != nil {
			return fmt.Errorf("compile %s in offline worker: %w: %s", module, err, output)
		}
	}
	return nil
}

func (w *worker) checkCandidate(ctx context.Context) ([]string, string, error) {
	mounts := []mount{
		{"checker", "/checker", false}, {"trusted", "/trusted", false},
		{"candidate-input", "/candidate-input", false}, {"candidate", "/candidate", true},
	}
	output, err := w.run(ctx, "/trusted", mounts, "lean", "-M", "4096", "-j", "2",
		"--root=/checker", "-o", "/candidate/MathResearchCandidate.olean", "/checker/MathResearchCandidate.lean")
	if err != nil {
		return failedCandidate(ctx, output, err)
	}
	// Give the replay and audit fresh processes, with all imports read-only.
	mounts = []mount{{"checker", "/checker", false}, {"trusted", "/trusted", false}}
	for _, name := range []string{"MathResearchCandidate.olean", "MathResearchCandidate.olean.private", "MathResearchCandidate.olean.server"} {
		file := filepath.Join(w.root, "candidate", name)
		info, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) && name != "MathResearchCandidate.olean" {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return nil, "Candidate did not produce the expected Lean module files.", nil
		}
		mounts = append(mounts, mount{"candidate/" + name, "/candidate/" + name, false})
	}
	imports := "/trusted:/candidate"
	output, err = w.run(ctx, imports, mounts, "leanchecker", "MathResearchCandidate")
	if err != nil {
		return failedCandidate(ctx, output, err)
	}
	output, err = w.run(ctx, imports, mounts, "lean", "-M", "4096", "-j", "2",
		"--root=/checker", "/checker/Audit.lean")
	if err != nil {
		return failedCandidate(ctx, output, err)
	}
	axioms, err := allowedAxioms(output)
	if err != nil {
		return nil, err.Error() + "\n" + output, nil
	}
	return axioms, output, nil
}

func failedCandidate(ctx context.Context, output string, err error) ([]string, string, error) {
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if strings.HasPrefix(output, "bwrap:") {
		return nil, "", fmt.Errorf("launch offline worker: %w: %s", err, output)
	}
	return nil, output + "\n" + err.Error(), nil
}
