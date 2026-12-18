package nodebootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	platformgo "github.com/vrooli/platform-go"
)

// ExecSpec is one argv-only subprocess invocation. No step ever invokes a shell
// string; secrets ride environment variables or stdin and never argv.
type ExecSpec struct {
	Name     string
	Args     []string
	Dir      string
	Env      []string // extra KEY=VALUE overrides appended to the inherited env
	Stdin    io.Reader
	Stdout   io.Writer // nil captures stdout
	Stderr   io.Writer // nil captures stderr
	Combined bool      // capture stdout+stderr together into Result.Stdout
}

// ExecResult carries a command's captured streams and exit status. ExitCode is
// populated for any process that started, including non-zero exits.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Execer runs argv-only commands. Tests substitute a fake.
type Execer interface {
	Run(ctx context.Context, spec ExecSpec) (ExecResult, error)
}

// OSExecer is the production Execer backed by os/exec.
type OSExecer struct{}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (OSExecer) Run(ctx context.Context, spec ExecSpec) (ExecResult, error) {
	if strings.TrimSpace(spec.Name) == "" {
		return ExecResult{}, errors.New("empty command name")
	}
	name := resolveCommandPath(spec.Name, spec.Env)
	// #nosec G204 -- callers pass fixed, code-constructed argv tokens, never a
	// shell string or unvalidated user input.
	cmd := exec.CommandContext(ctx, name, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = mergeEnv(os.Environ(), spec.Env)
	cmd.Stdin = spec.Stdin
	var stdout, stderr *bytes.Buffer
	var shared *lockedBuffer
	if spec.Combined {
		shared = &lockedBuffer{}
		cmd.Stdout = shared
		cmd.Stderr = shared
	} else {
		if spec.Stdout != nil {
			cmd.Stdout = spec.Stdout
		} else {
			stdout = &bytes.Buffer{}
			cmd.Stdout = stdout
		}
		if spec.Stderr != nil {
			cmd.Stderr = spec.Stderr
		} else {
			stderr = &bytes.Buffer{}
			cmd.Stderr = stderr
		}
	}
	err := cmd.Run()
	result := ExecResult{}
	if shared != nil {
		result.Stdout = shared.String()
	}
	if stdout != nil {
		result.Stdout = stdout.String()
	}
	if stderr != nil {
		result.Stderr = stderr.String()
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		return result, err
	}
	return result, nil
}

// resolveCommandPath resolves an argv command using the effective environment
// (including PATH overrides added by toolchain recovery), because os/exec's
// LookPath only consults the current process environment.
func resolveCommandPath(name string, env []string) string {
	if strings.ContainsAny(name, `/\`) {
		return name
	}
	merged := mergeEnv(os.Environ(), env)
	pathValue := envValue(merged, "PATH")
	exts := []string{""}
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		exts = append([]string{".exe", ".cmd", ".bat"}, exts...)
	}
	for _, ext := range exts {
		for _, dir := range filepath.SplitList(pathValue) {
			if dir == "" {
				dir = "."
			}
			candidate := filepath.Join(dir, name+ext)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0) {
				return candidate
			}
		}
	}
	return name
}

// Runtime carries the process seams the engine touches. DefaultRuntime
// populates the production values; tests override only what they exercise.
type Runtime struct {
	Stdout   io.Writer
	Stderr   io.Writer
	Stdin    io.Reader
	Exec     Execer
	LookPath func(string) (string, error)
	Environ  []string
	GOOS     string
	GOARCH   string
	Home     string
	Hostname string
	Uid      int
	Now      func() time.Time
	Sleep    func(time.Duration)
	ExePath  string // path of the running vrooli binary, if known
	// ProcessElevated reports whether the current process has native elevated
	// privileges (Windows UAC administrator token).
	ProcessElevated func() (bool, error)
}

// DefaultRuntime builds the production runtime. Any missing field is filled.
func DefaultRuntime() Runtime {
	home, _ := os.UserHomeDir()
	hostname, _ := os.Hostname()
	exe, _ := os.Executable()
	rt := Runtime{
		Stdout:          os.Stdout,
		Stderr:          os.Stderr,
		Stdin:           os.Stdin,
		Exec:            OSExecer{},
		Environ:         os.Environ(),
		GOOS:            runtime.GOOS,
		GOARCH:          runtime.GOARCH,
		Home:            home,
		Hostname:        hostname,
		Uid:             -1,
		Now:             time.Now,
		Sleep:           time.Sleep,
		ExePath:         exe,
		ProcessElevated: platformgo.CurrentProcessElevated,
	}
	if runtime.GOOS != "windows" {
		rt.Uid = os.Getuid()
	}
	return rt
}

func (r Runtime) getenv(key string) string {
	prefix := key + "="
	for i := len(r.Environ) - 1; i >= 0; i-- {
		if strings.HasPrefix(r.Environ[i], prefix) {
			return strings.TrimPrefix(r.Environ[i], prefix)
		}
	}
	return ""
}

func (r Runtime) withDefaults() Runtime {
	if r.Stdout == nil {
		r.Stdout = os.Stdout
	}
	if r.Stderr == nil {
		r.Stderr = os.Stderr
	}
	if r.Exec == nil {
		r.Exec = OSExecer{}
	}
	if r.Environ == nil {
		r.Environ = os.Environ()
	}
	if r.GOOS == "" {
		r.GOOS = runtime.GOOS
	}
	if r.GOARCH == "" {
		r.GOARCH = runtime.GOARCH
	}
	if r.Home == "" {
		r.Home, _ = os.UserHomeDir()
	}
	if r.Hostname == "" {
		r.Hostname, _ = os.Hostname()
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if r.Sleep == nil {
		r.Sleep = time.Sleep
	}
	if r.ExePath == "" {
		r.ExePath, _ = os.Executable()
	}
	if r.ProcessElevated == nil {
		r.ProcessElevated = platformgo.CurrentProcessElevated
	}
	if r.Uid == 0 && r.GOOS == "windows" {
		r.Uid = -1
	}
	return r
}

func parseEnvFor(r Runtime) ParseEnv {
	username := ""
	if r.GOOS == "windows" {
		if current, err := user.Current(); err == nil {
			username = current.Username
		}
	}
	if username == "" {
		username = r.getenv("USER")
	}
	if username == "" {
		username = r.getenv("USERNAME")
	}
	if username == "" {
		if current, err := user.Current(); err == nil {
			username = current.Username
		}
	}
	return ParseEnv{
		Getenv:   r.getenv,
		Home:     r.Home,
		Hostname: r.Hostname,
		UserName: username,
		GOOS:     r.GOOS,
	}
}

func mergeEnv(base []string, extra []string) []string {
	if len(extra) == 0 {
		return append([]string(nil), base...)
	}
	out := append([]string(nil), base...)
	for _, entry := range extra {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			out = append(out, entry)
			continue
		}
		prefix := key + "="
		filtered := out[:0]
		for _, existing := range out {
			if !strings.HasPrefix(existing, prefix) {
				filtered = append(filtered, existing)
			}
		}
		out = append(filtered, entry)
	}
	return out
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix)
		}
	}
	return ""
}

func isExecutable(path string, goos string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if goos == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func executableName(base, goos string) string {
	if goos == "windows" && !strings.HasSuffix(strings.ToLower(base), ".exe") {
		return base + ".exe"
	}
	return base
}

func copyFile(source, destination string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(destination), ".nodebootstrap-copy-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := io.Copy(temp, input); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, destination)
}
