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
)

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
	if strings.TrimSpace(name) == "" {
		return "", false
	}
	exts := []string{""}
	if e.goos == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		exts = append([]string{".exe", ".cmd", ".bat"}, exts...)
	}
	for _, ext := range exts {
		for _, dir := range filepath.SplitList(e.mergedPATH()) {
			if dir == "" {
				dir = "."
			}
			candidate := filepath.Join(dir, name+ext)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				if e.goos == "windows" || info.Mode()&0o111 != 0 {
					return candidate, true
				}
			}
		}
	}
	if e.rt.LookPath != nil {
		if path, err := e.rt.LookPath(name); err == nil {
			return path, true
		}
	}
	return "", false
}

func (e *Engine) canSudo(ctx context.Context) bool {
	if e.goos == "windows" {
		return false
	}
	if e.rt.Uid == 0 {
		return true
	}
	result, err := e.run(ctx, ExecSpec{Name: "sudo", Args: []string{"-n", "true"}})
	return err == nil && result.ExitCode == 0
}

func (e *Engine) rootCommand(name string, args ...string) (string, []string) {
	if e.goos != "windows" && e.rt.Uid != 0 {
		return "sudo", append([]string{"-n", name}, args...)
	}
	return name, args
}

func (e *Engine) runAsRoot(ctx context.Context, spec ExecSpec) (ExecResult, error) {
	if e.goos != "windows" && e.rt.Uid != 0 {
		spec.Args = append([]string{"-n", spec.Name}, spec.Args...)
		spec.Name = "sudo"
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
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".nodebootstrap-file-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.WriteString(content); err != nil {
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
	return os.Rename(tempPath, path)
}

func dirHasEntries(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}

func parseAgentServiceResult(encoded string) (map[string]any, bool) {
	if strings.TrimSpace(encoded) == "" {
		return nil, false
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(encoded), &result); err != nil {
		// Some callers capture service status together with diagnostics. Try the
		// last JSON object in the stream.
		start := strings.LastIndex(encoded, "{")
		for start >= 0 {
			if err := json.Unmarshal([]byte(encoded[start:]), &result); err == nil {
				return result, true
			}
			start = strings.LastIndex(encoded[:start], "{")
		}
		return nil, false
	}
	return result, true
}

func jsonFieldString(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := obj[key]; ok {
			if text, ok := value.(string); ok && text != "" {
				return text
			}
		}
	}
	return ""
}

func jsonFieldBool(obj map[string]any, keys ...string) bool {
	for _, key := range keys {
		if value, ok := obj[key]; ok {
			if flag, ok := value.(bool); ok {
				return flag
			}
		}
	}
	return false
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
