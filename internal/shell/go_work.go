package shell

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/values"
)

// GoWorkRoot resolves the managed work parent from the child environment.
// Operator-selected GOTMPDIR values outside this root remain caller-owned.
func GoWorkRoot(env []string) string {
	if root := values.EnvValue(env, "VROOLI_HOME"); root != "" {
		dir, _ := repocontract.RuntimeHomeEntryPathAtRoot(root, repocontract.HomeKeyGoWork)
		return dir
	}
	if home := values.EnvValue(env, "HOME"); home != "" {
		dir, _ := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyGoWork)
		return dir
	}
	return ""
}

// prepareGoWork gives one synchronous compiler operation a private workspace.
// Call after setting the final environment and defer the release until Wait
// has returned. Do not apply this to long-lived servers, go run, or arbitrary
// scripts: they may intentionally keep the workspace alive after returning.
func prepareGoWork(cmd *exec.Cmd) (func(), error) {
	noop := func() {}
	// Leave caller containment and platforms without group verification intact.
	if runtime.GOOS != "linux" || cmd.Cancel == nil || cmd.SysProcAttr != nil {
		return noop, nil
	}
	if len(cmd.Args) < 2 || programName(cmd.Path) != "go" || (cmd.Args[1] != "build" && cmd.Args[1] != "list") {
		return noop, nil
	}
	env := cmd.Environ()
	root := values.EnvValue(env, "GOTMPDIR")
	if !filepath.IsAbs(root) || filepath.Clean(root) != GoWorkRoot(env) || strings.Contains(values.EnvValue(env, "GOFLAGS"), "-work") {
		return noop, nil
	}
	for _, arg := range cmd.Args[2:] {
		flag := strings.TrimLeft(arg, "-")
		if flag == "work" || strings.HasPrefix(flag, "work=") {
			return noop, nil
		}
	}
	path, err := os.MkdirTemp(root, "compiler-")
	if err != nil {
		return nil, fmt.Errorf("create Go compiler workspace: %w", err)
	}
	original, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	cmd.Env = values.SetEnv(env, "GOTMPDIR", path)
	// Killing only cmd/go leaves a compiler holding files and output pipes.
	cmd.SysProcAttr = platform.DetachedProcessAttrs()
	cmd.Cancel = func() error { return platform.SignalProcessGroup(cmd.Process.Pid, true) }
	return func() {
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(original, current) {
			return
		}
		// On normal exit cmd/go already removed its own work. A nonempty
		// workspace is safe to reap only after the private process group exited.
		if os.Remove(path) == nil || cmd.ProcessState == nil || cmd.ProcessState.Success() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if platform.WaitProcessGroupContext(ctx, cmd.Process.Pid, 0) != nil {
			return // the storage owner can recheck after the lease expires
		}
		// Never remove caller evidence a wrapper wrote alongside Go's work.
		entries, err := os.ReadDir(path)
		if err != nil {
			return
		}
		for _, entry := range entries {
			suffix, ok := strings.CutPrefix(entry.Name(), "go-build")
			if ok && entry.IsDir() && suffix != "" && strings.Trim(suffix, "0123456789") == "" {
				_ = os.RemoveAll(filepath.Join(path, entry.Name()))
			}
		}
		_ = os.Remove(path)
	}, nil
}
