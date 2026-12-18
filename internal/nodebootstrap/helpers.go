package nodebootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	nodestate "github.com/vrooli/platform-go/nodestate"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func (e *Engine) bootstrapDir() string {
	return nodestate.BootstrapDir(e.stateDir)
}

func (e *Engine) bundlePaths() (vrooliName, bridgeName, agentName string) {
	return publicbundle.Paths(publicbundle.Target{OS: e.goos, Arch: e.goarch}, false)
}

func (e *Engine) run(ctx context.Context, spec ExecSpec) (ExecResult, error) {
	spec.Env = e.withRuntimeEnv(spec.Env)
	return e.rt.Exec.Run(ctx, spec)
}

func (e *Engine) withRuntimeEnv(overrides []string) []string {
	out := append([]string(nil), overrides...)
	merged := e.mergedPATH()
	if merged != os.Getenv("PATH") {
		out = mergeEnv(out, []string{"PATH=" + merged})
	}
	return out
}

func (e *Engine) mergedPATH() string {
	current := envValue(e.rt.Environ, "PATH")
	if len(e.extraPathDirs) == 0 {
		return current
	}
	parts := append([]string(nil), e.extraPathDirs...)
	if current != "" {
		parts = append(parts, current)
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

func (e *Engine) lookPath(name string) (string, bool) {
	if path, ok := findExecutablePath(name, e.goos, e.mergedPATH()); ok {
		return path, true
	}
	if e.rt.LookPath != nil {
		if path, err := e.rt.LookPath(name); err == nil {
			return path, true
		}
	}
	return "", false
}

// findExecutablePath resolves one bare command name over an explicit PATH for
// the target OS. It is shared by the engine's PATH lookup and OSExecer so both
// honor Windows extensions and executable bits identically.
func findExecutablePath(name, goos, pathValue string) (string, bool) {
	if strings.TrimSpace(name) == "" {
		return "", false
	}
	exts := []string{""}
	if goos == platformWindows && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		exts = append([]string{".exe", ".cmd", ".bat"}, exts...)
	}
	for _, ext := range exts {
		for _, dir := range filepath.SplitList(pathValue) {
			if dir == "" {
				dir = "."
			}
			candidate := filepath.Join(dir, name+ext)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				if goos == platformWindows || info.Mode()&0o111 != 0 {
					return candidate, true
				}
			}
		}
	}
	return "", false
}

func (e *Engine) refreshProcessPath() {
	if e.rt.RefreshProcessPath == nil {
		return
	}
	if refreshed := strings.TrimSpace(e.rt.RefreshProcessPath()); refreshed != "" {
		e.rt.Environ = mergeEnv(e.rt.Environ, []string{"PATH=" + refreshed})
	}
}

func (e *Engine) canSudo(ctx context.Context) bool {
	if e.goos == platformWindows {
		return false
	}
	if e.rt.Uid == 0 {
		return true
	}
	result, err := e.run(ctx, ExecSpec{Name: "sudo", Args: []string{"-n", "true"}})
	return err == nil && result.ExitCode == 0
}

func (e *Engine) canPromptSudo() bool {
	if e.goos == platformWindows || e.rt.Uid == 0 || !e.rt.Interactive {
		return false
	}
	_, found := e.lookPath("sudo")
	return found
}

func (e *Engine) runAsRoot(ctx context.Context, spec ExecSpec) (ExecResult, error) {
	if e.goos != platformWindows && e.rt.Uid != 0 {
		spec.Args = append([]string{"-n", spec.Name}, spec.Args...)
		spec.Name = "sudo"
	}
	return e.run(ctx, spec)
}

// runAsRootInteractive is the operator-terminal variant of runAsRoot. It keeps
// unattended operations strictly non-interactive (`sudo -n`) but lets a
// deliberate one-command join on a terminal use the operator's normal sudo
// prompt for a bounded install/autostart action instead of failing outright.
func (e *Engine) runAsRootInteractive(ctx context.Context, spec ExecSpec) (ExecResult, error) {
	if e.goos != platformWindows && e.rt.Uid != 0 {
		args := append([]string{spec.Name}, spec.Args...)
		if !e.rt.Interactive || e.canSudo(ctx) {
			args = append([]string{"-n"}, args...)
		}
		spec.Name = "sudo"
		spec.Args = args
	}
	return e.run(ctx, spec)
}

func (e *Engine) runCombined(ctx context.Context, name string, args []string, dir string, env []string, stdin []byte) (ExecResult, error) {
	var reader *strings.Reader
	if stdin != nil {
		reader = strings.NewReader(string(stdin))
	}
	spec := ExecSpec{Name: name, Args: append([]string(nil), args...), Dir: dir, Env: append([]string(nil), env...), Combined: true}
	if reader != nil {
		spec.Stdin = reader
	}
	return e.run(ctx, spec)
}

func (e *Engine) runCapture(ctx context.Context, name string, args []string) (ExecResult, error) {
	return e.run(ctx, ExecSpec{Name: name, Args: append([]string(nil), args...)})
}

func (e *Engine) runCaptureEnv(ctx context.Context, name string, args, env []string) (ExecResult, error) {
	return e.run(ctx, ExecSpec{Name: name, Args: append([]string(nil), args...), Env: append([]string(nil), env...)})
}

func (e *Engine) streamCommand(ctx context.Context, name string, args []string) (ExecResult, error) {
	return e.run(ctx, ExecSpec{
		Name:   name,
		Args:   append([]string(nil), args...),
		Stdout: e.logOut,
		Stderr: e.logOut,
	})
}

func (e *Engine) writeLog(result ExecResult) {
	if result.Stdout != "" {
		_, _ = fmt.Fprint(e.logOut, result.Stdout)
		if !strings.HasSuffix(result.Stdout, "\n") {
			_, _ = fmt.Fprintln(e.logOut)
		}
	}
	if result.Stderr != "" {
		_, _ = fmt.Fprint(e.logOut, result.Stderr)
		if !strings.HasSuffix(result.Stderr, "\n") {
			_, _ = fmt.Fprintln(e.logOut)
		}
	}
}

func fileSHA256(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// fileDigest streams a file through SHA-256 so service convergence can detect
// replaced binaries without loading a large executable into memory.
func fileDigest(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return ""
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func shortHash(value string, length int) string {
	sum := sha256.Sum256([]byte(value))
	encoded := hex.EncodeToString(sum[:])
	if length <= 0 || length > len(encoded) {
		return encoded
	}
	return encoded[:length]
}

func fileNonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func writeFile(path, content string, mode os.FileMode) error {
	return platformgo.WriteFileAtomic(path, []byte(content), mode)
}

func dirHasEntries(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}

// agentServiceResult is the typed JSON contract emitted by the node agent's
// `service install|status|uninstall --json` verbs.
type agentServiceResult struct {
	Kind       string `json:"kind"`
	UnitName   string `json:"unit_name"`
	UnitPath   string `json:"unit_path"`
	Detail     string `json:"detail"`
	PID        int    `json:"pid"`
	Installed  bool   `json:"installed"`
	Configured bool   `json:"configured"`
	Enabled    bool   `json:"enabled"`
	Running    bool   `json:"running"`
	Removed    bool   `json:"removed"`
}

func parseAgentServiceResult(encoded string) (agentServiceResult, bool) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return agentServiceResult{}, false
	}
	var result agentServiceResult
	if err := json.Unmarshal([]byte(encoded), &result); err != nil {
		return agentServiceResult{}, false
	}
	return result, true
}

func lookupUserID(name string) (int, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return -1, false
	}
	if account, err := user.Lookup(name); err == nil {
		if uid, convErr := strconv.Atoi(account.Uid); convErr == nil {
			return uid, true
		}
	}
	return -1, false
}

func currentUserName() string {
	if current, err := user.Current(); err == nil {
		if current.Username != "" {
			return current.Username
		}
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		return filepath.Base(home)
	}
	return ""
}

// prebuiltSupportPathsFor resolves the canonical host-safeguard support
// artifacts installed beside the Vrooli CLI for one target.
func prebuiltSupportPathsFor(goos, dir string) (string, string, string) {
	watchdog, loop, loopManifest := publicbundle.SupportPaths(publicbundle.Target{OS: goos}, false)
	return filepath.Join(dir, watchdog), filepath.Join(dir, loop), filepath.Join(dir, loopManifest)
}
