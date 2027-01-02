package exec

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

// osCommandRunner is the production CommandRunner. It runs the argv via
// os/exec.Command — which takes the binary and its arguments as a
// pre-split slice and execs directly, NEVER through a shell — so there is no
// interpretation of metacharacters and no command-injection surface. It streams
// combined stdout+stderr to onLog line-by-line and returns the process exit
// code (cross-platform; no build tags needed — exec.ExitError carries the code
// on every OS).
type osCommandRunner struct{}

var _ CommandRunner = osCommandRunner{}

func (osCommandRunner) Run(ctx context.Context, argv []string, dir string, onLog func(string)) (int, error) {
	return osCommandRunner{}.run(ctx, argv, dir, nil, onLog)
}

func (osCommandRunner) RunWithEnvironment(ctx context.Context, argv []string, dir string, env []string, onLog func(string)) (int, error) {
	return osCommandRunner{}.run(ctx, argv, dir, env, onLog)
}

func (osCommandRunner) run(ctx context.Context, argv []string, dir string, overlay []string, onLog func(string)) (int, error) {
	if len(argv) == 0 {
		return startFailureExitCode, errors.New("empty argv")
	}

	// Build the environment before resolving argv[0]. os/exec performs LookPath
	// during Command construction, so assigning Env afterwards cannot make a
	// service-manager PATH visible to lookup.
	env := commandEnvironment(argv[0])
	resolved, err := resolveExecutable(argv[0], env)
	if err != nil {
		return startFailureExitCode, err
	}
	// #nosec G204 — argv is a typed, validated token list (BuildArgv rejects
	// shell metacharacters); the binary is operator-configured. This is the
	// allowlisted-verb execution path, not a shell.
	cmd := exec.Command(resolved, argv[1:]...)
	controller, err := prepareCommand(cmd)
	if err != nil {
		return startFailureExitCode, err
	}
	defer controller.close()
	cmd.Dir = dir
	// Native service managers intentionally provide a minimal PATH. The Vrooli
	// CLI is often an absolute path in that environment, but its typed commands
	// may invoke the host Go/toolchain binaries. Reconstruct the project-owned
	// toolchain locations that bootstrap already treats as authoritative so a
	// background node behaves like the same node in an interactive shell.
	cmd.Env = env
	if len(overlay) > 0 {
		cmd.Env = append(cmd.Env, overlay...)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return startFailureExitCode, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return startFailureExitCode, err
	}

	if err := ctx.Err(); err != nil {
		return startFailureExitCode, err
	}
	if err := cmd.Start(); err != nil {
		return startFailureExitCode, err
	}
	if err := controller.attach(cmd); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return startFailureExitCode, err
	}
	// Wait closes the pipe readers. Drain them first so a short-lived CLI
	// cannot lose its final output while the node is still reporting logs.
	drained := make(chan error, 2)
	go func() { drained <- streamLines(stdout, onLog) }()
	go func() { drained <- streamLines(stderr, onLog) }()
	waitDone := make(chan error, 1)
	go func() {
		readErr := errors.Join(<-drained, <-drained)
		if err := cmd.Wait(); err != nil {
			waitDone <- err
		} else {
			waitDone <- readErr
		}
	}()
	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-ctx.Done():
		controller.terminate(cmd)
		_ = stdout.Close()
		_ = stderr.Close()
		waitErr = <-waitDone
	}
	err = waitErr
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// A non-zero exit is a normal job outcome, not a runner error.
		return exitErr.ExitCode(), nil
	}
	// ctx cancellation / kill / start failure surfaces here.
	return startFailureExitCode, err
}

// Restrict Windows paths to drive-qualified files. UNC paths, device paths
// and alternate data streams must never be probed during command lookup.
func localAbsolutePath(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	return runtime.GOOS != "windows" || (len(filepath.VolumeName(path)) == 2 && !strings.Contains(path[2:], ":"))
}

func pathEntry(item string) (string, bool) {
	key, value, ok := strings.Cut(item, "=")
	return value, ok && (key == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(key, "PATH"))
}

func executableFile(info os.FileInfo) bool {
	// Windows exposes no Unix execute bits on regular files. The native
	// executable suffix is enforced before either lookup below.
	return info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0)
}

func resolveExecutable(binary string, env []string) (string, error) {
	if runtime.GOOS == "windows" {
		if !localAbsolutePath(binary) && (!filepath.IsLocal(binary) || filepath.Base(binary) != binary) {
			return "", fmt.Errorf("resolve executable %q: expected a local absolute path or command name", binary)
		}
		// Match installed Windows CLIs without consulting PATHEXT or an
		// interpreter. A bare command may resolve only to its .exe.
		if ext := filepath.Ext(binary); ext == "" {
			binary += ".exe"
		} else if !strings.EqualFold(ext, ".exe") {
			return "", fmt.Errorf("resolve executable %q: expected a Windows .exe", binary)
		}
	}
	if filepath.IsAbs(binary) {
		info, err := os.Stat(binary)
		if err != nil {
			return "", fmt.Errorf("resolve executable %q: %w", binary, err)
		}
		if !executableFile(info) {
			return "", fmt.Errorf("resolve executable %q: not an executable file", binary)
		}
		return filepath.Clean(binary), nil
	}
	pathValue := ""
	for _, item := range env {
		if path, ok := pathEntry(item); ok {
			pathValue = path
			break
		}
	}
	for _, dir := range filepath.SplitList(pathValue) {
		if !localAbsolutePath(dir) {
			continue
		}
		candidate := filepath.Join(dir, binary)
		info, err := os.Stat(candidate)
		if err == nil && executableFile(info) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("resolve executable %q in PATH %q: %w", binary, pathValue, exec.ErrNotFound)
}

func commandEnvironment(binary string) []string {
	env := append(os.Environ(), nodestate.CarriedEnv+"=1")
	currentPath := os.Getenv("PATH")
	paths := make([]string, 0, 8)
	add := func(path string) {
		path = strings.TrimSpace(path)
		if !localAbsolutePath(path) {
			return
		}
		if _, err := os.Stat(path); err != nil { // #nosec G703 -- PATH entries are local operator environment, used only for executable discovery.
			return
		}
		for _, existing := range paths {
			if existing == path {
				return
			}
		}
		paths = append(paths, path)
	}

	if binaryDir := filepath.Dir(binary); binaryDir != "." {
		add(binaryDir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(nodestate.RuntimeBinDir(home))
		add(nodestate.LocalBinDir(home))
		add(filepath.Join(home, "go", "bin"))
	}
	for _, path := range []string{"/usr/local/go/bin", "/opt/homebrew/bin", "/usr/local/bin"} {
		add(path)
	}

	for _, existing := range filepath.SplitList(currentPath) {
		add(existing)
	}
	if len(paths) == 0 {
		return env
	}
	pathValue := strings.Join(paths, string(os.PathListSeparator))
	for i, value := range env {
		if _, ok := pathEntry(value); ok {
			env[i] = "PATH=" + pathValue
			return env
		}
	}
	return append(env, "PATH="+pathValue)
}

// streamLines reads r line-by-line and forwards each line (with its trailing
// newline preserved) to onLog until EOF.
func streamLines(r io.Reader, onLog func(string)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		onLog(scanner.Text() + "\n")
	}
	if err := scanner.Err(); err != nil {
		// Drain an oversized line so its producer cannot stall on a full pipe.
		_, _ = io.Copy(io.Discard, r)
		return err
	}
	return nil
}
