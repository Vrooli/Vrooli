package setup

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	repocontract "github.com/vrooli/repo-contract-go"
	vroolibuild "github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tools"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/internal/values"
)

const (
	accountToolManifestLimit = 1 << 20
	accountToolOutputLimit   = 64 << 10
)

// checkAccountTools performs read-only live checks for the tools needed by the
// account setup posture. The repository tool manifests own the commands,
// version probes, and exact pins; this boundary only resolves what is actually
// installed and refuses to report a pin as satisfied unless the live tool
// reports it.
func checkAccountTools(ctx context.Context, home string, tools []string, stdout io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdout == nil {
		stdout = io.Discard
	}
	home = strings.TrimSpace(home)
	if home == "" {
		return errors.New("check account tools: account home is required")
	}
	binDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return fmt.Errorf("check account tools: resolve Vrooli runtime bin directory: %w", err)
	}
	env := os.Environ()
	seen := make(map[string]struct{}, len(tools))
	var failures []error
	for _, raw := range tools {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("check account tools: %w", err)
		}
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			failures = append(failures, errors.New("check account tools: tool name is empty"))
			continue
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}

		version, commandPath, checkErr := checkAccountTool(ctx, home, binDir, name, env)
		if checkErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return fmt.Errorf("check account tools: %w", ctxErr)
			}
			failures = append(failures, checkErr)
			continue
		}
		if _, writeErr := fmt.Fprintf(stdout, "Account tool %s is ready: %s (%s)\n", name, version, commandPath); writeErr != nil {
			failures = append(failures, fmt.Errorf("write account tool %s check result: %w", name, writeErr))
		}
	}
	return errors.Join(failures...)
}

func checkAccountTool(ctx context.Context, home, binDir, name string, env []string) (string, string, error) {
	manifest, err := loadAccountToolManifest(name)
	if err != nil {
		return "", "", err
	}
	command, err := accountToolCommand(manifest)
	if err != nil {
		return "", "", err
	}
	resolved, err := resolveAccountTool(home, binDir, manifest, command, env)
	if err != nil {
		return "", "", err
	}
	if name == "go" {
		version, err := probeAccountGoTool(ctx, manifest, resolved, env)
		if err != nil {
			return "", "", err
		}
		return version, resolved.Path, nil
	}
	if len(manifest.VersionArgs) == 0 {
		return "", "", fmt.Errorf("account tool %s manifest declares no versionArgs; cannot verify its version", name)
	}
	commandPath, commandEnv, err := accountToolExecution(resolved, env)
	if err != nil {
		return "", "", err
	}
	version, err := probeAccountToolVersion(ctx, manifest, commandPath, commandEnv)
	if err != nil {
		return "", "", err
	}
	return version, resolved.Path, nil
}

func loadAccountToolManifest(name string) (hostreqkit.ToolManifest, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return hostreqkit.ToolManifest{}, fmt.Errorf("account tool name %q is not a repository tool name", name)
	}
	data, err := tools.Manifests.ReadFile(name + "/tool.json")
	if err != nil {
		return hostreqkit.ToolManifest{}, fmt.Errorf("account tool %q has no repository tool manifest: %w", name, err)
	}
	if len(data) > accountToolManifestLimit {
		return hostreqkit.ToolManifest{}, fmt.Errorf("repository tool manifest %s/tool.json exceeds %d bytes", name, accountToolManifestLimit)
	}
	var manifest hostreqkit.ToolManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return hostreqkit.ToolManifest{}, fmt.Errorf("parse repository tool manifest %s/tool.json: %w", name, err)
	}
	if manifest.Name != name {
		return hostreqkit.ToolManifest{}, fmt.Errorf("repository tool manifest %s/tool.json names tool %q", name, manifest.Name)
	}
	return manifest, nil
}

func accountToolCommand(manifest hostreqkit.ToolManifest) (string, error) {
	for _, candidate := range manifest.Commands {
		if command := strings.TrimSpace(candidate); command != "" {
			if filepath.Base(command) != command || strings.ContainsAny(command, `/\`) {
				return "", fmt.Errorf("account tool %s declares non-canonical command %q", manifest.Name, command)
			}
			return command, nil
		}
	}
	return "", fmt.Errorf("account tool %s manifest declares no command", manifest.Name)
}

type resolvedAccountTool struct {
	Path     string
	Launcher *hostreqkit.ToolLauncher
}

type canonicalAccountToolCandidate struct {
	Path     string
	Launcher *hostreqkit.ToolLauncher
}

func resolveAccountTool(home, binDir string, manifest hostreqkit.ToolManifest, command string, env []string) (resolvedAccountTool, error) {
	canonical, err := accountToolCanonicalCandidate(home, binDir, manifest, command)
	if err != nil {
		return resolvedAccountTool{}, err
	}
	if canonical.Path != "" {
		info, statErr := os.Stat(canonical.Path)
		if statErr == nil && !info.IsDir() {
			return resolvedAccountTool{Path: canonical.Path, Launcher: canonical.Launcher}, nil
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return resolvedAccountTool{}, fmt.Errorf("inspect canonical Vrooli %s path %s: %w", manifest.Name, canonical.Path, statErr)
		}
	}
	path, err := shell.LookPathIn(command, env)
	if err == nil && strings.TrimSpace(path) != "" {
		return resolvedAccountTool{Path: path}, nil
	}
	if hint := strings.TrimSpace(manifest.InstallHint); hint != "" {
		return resolvedAccountTool{}, fmt.Errorf("account tool %s is not available on PATH or in %s; %s", manifest.Name, binDir, hint)
	}
	return resolvedAccountTool{}, fmt.Errorf("account tool %s is not available on PATH or in %s; install it before running setup account", manifest.Name, binDir)
}

func accountToolCanonicalCandidate(home, binDir string, manifest hostreqkit.ToolManifest, command string) (canonicalAccountToolCandidate, error) {
	if manifest.Acquisition == nil || manifest.SourceType() == "package" {
		return canonicalAccountToolCandidate{}, nil
	}
	if target, found, err := hostreqkit.UniqueLauncherTarget(manifest.Acquisition, runtime.GOOS, runtime.GOARCH); err != nil {
		return canonicalAccountToolCandidate{}, fmt.Errorf("resolve canonical launcher for account tool %s: %w", manifest.Name, err)
	} else if found {
		runtimeRoot, err := repocontract.VrooliUserRoot(home)
		if err != nil {
			return canonicalAccountToolCandidate{}, fmt.Errorf("resolve Vrooli runtime root for account tool %s: %w", manifest.Name, err)
		}
		optDir := filepath.Join(runtimeRoot, "opt", manifest.Name)
		launcher, err := hostreqkit.ToolLauncherForTarget(runtime.GOOS, command, optDir, target)
		if err != nil {
			return canonicalAccountToolCandidate{}, fmt.Errorf("derive canonical launcher for account tool %s: %w", manifest.Name, err)
		}
		return canonicalAccountToolCandidate{Path: launcher.Path(binDir), Launcher: &launcher}, nil
	}
	if target, ok := hostreqkit.TargetFor(manifest.Acquisition, runtime.GOOS, runtime.GOARCH); ok && !target.IsDir() {
		path := filepath.Join(binDir, command)
		if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(command), ".exe") {
			path += ".exe"
		}
		return canonicalAccountToolCandidate{Path: path}, nil
	}
	return canonicalAccountToolCandidate{}, nil
}

func (r resolvedAccountTool) canonicalLauncherMatches() (bool, error) {
	if r.Launcher == nil {
		return false, nil
	}
	data, err := os.ReadFile(r.Path)
	if err != nil {
		return false, fmt.Errorf("read canonical Vrooli launcher %s: %w", r.Path, err)
	}
	return bytes.Equal(data, r.Launcher.Render()), nil
}

func accountToolExecution(resolved resolvedAccountTool, env []string) (string, []string, error) {
	if resolved.Launcher == nil {
		return resolved.Path, env, nil
	}
	matches, err := resolved.canonicalLauncherMatches()
	if err != nil {
		return "", nil, err
	}
	if !matches {
		return resolved.Path, env, nil
	}
	if runtime.GOOS != "windows" {
		return resolved.Path, env, nil
	}
	// Windows batch launchers are not directly executable through CreateProcess.
	// The canonical bytes were verified above, so execute the payload with the
	// same PATH and runtime environment the launcher renders.
	payload := resolved.Launcher.OptBinPath
	payloadDir := filepath.Dir(payload)
	currentPath := values.EnvValue(env, "PATH")
	envWithPATH := values.SetEnv(env, "PATH", payloadDir+string(os.PathListSeparator)+currentPath)
	for key, value := range resolved.Launcher.RuntimeEnv {
		envWithPATH = values.SetEnv(envWithPATH, key, value)
	}
	return payload, envWithPATH, nil
}

func probeAccountToolVersion(ctx context.Context, manifest hostreqkit.ToolManifest, commandPath string, env []string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, tuning.HostPresentationCommandTimeout())
	defer cancel()
	output := &accountToolLimitedOutput{remaining: accountToolOutputLimit}
	cmd := shell.Command(shell.Spec{
		Context: probeCtx,
		Name:    commandPath,
		Args:    manifest.VersionArgs,
		Env:     env,
		Stdout:  output,
		Stderr:  output,
	})
	runErr := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", fmt.Errorf("probe account tool %s: %w", manifest.Name, ctxErr)
	}
	if runErr != nil {
		if probeCtx.Err() != nil {
			return "", fmt.Errorf("account tool %s version probe timed out after %s: %w", manifest.Name, tuning.HostPresentationCommandTimeout(), runErr)
		}
		detail := hostreqkit.FirstLine(output.String())
		if detail != "" {
			return "", fmt.Errorf("account tool %s at %s could not report its version (%s): %w", manifest.Name, commandPath, detail, runErr)
		}
		return "", fmt.Errorf("account tool %s at %s could not report its version: %w", manifest.Name, commandPath, runErr)
	}
	version := hostreqkit.FirstLine(output.String())
	if version == "" {
		return "", fmt.Errorf("account tool %s at %s reported no version", manifest.Name, commandPath)
	}
	if err := requireAccountToolVersion(manifest, commandPath, version); err != nil {
		return "", err
	}
	return version, nil
}

func probeAccountGoTool(ctx context.Context, manifest hostreqkit.ToolManifest, resolved resolvedAccountTool, env []string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("probe account tool go: %w", err)
	}
	driver := ""
	if resolved.Launcher != nil {
		matches, err := resolved.canonicalLauncherMatches()
		if err != nil {
			return "", err
		}
		if matches {
			driver = resolved.Launcher.OptBinPath
		}
	}
	if driver == "" {
		invocation, err := vroolibuild.ResolveGoToolchainInvocation(resolved.Path, env)
		if err != nil {
			return "", fmt.Errorf("account tool go at %s is not a supported Go toolchain or canonical Vrooli launcher: %w", resolved.Path, err)
		}
		driver = invocation.Command
	}
	binary, err := buildinfo.ReadFile(driver)
	if err != nil {
		return "", fmt.Errorf("account tool go at %s could not be read as a Go toolchain: %w", resolved.Path, err)
	}
	if binary.Path != "cmd/go" {
		return "", fmt.Errorf("account tool go at %s is not the Go compiler driver %q (found %q)", resolved.Path, "cmd/go", binary.Path)
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("probe account tool go: %w", err)
	}
	observed := strings.TrimSpace(binary.GoVersion)
	if observed == "" {
		return "", fmt.Errorf("account tool go at %s reported no Go version", resolved.Path)
	}
	if err := requireAccountToolVersion(manifest, resolved.Path, observed); err != nil {
		return "", err
	}
	return observed, nil
}

func requireAccountToolVersion(manifest hostreqkit.ToolManifest, commandPath, observed string) error {
	expected := strings.TrimSpace(manifest.Version)
	if expected == "" || hostreqkit.VersionMatches(observed, expected) {
		return nil
	}
	return fmt.Errorf("account tool %s version mismatch: %s reports %q; require exactly %s", manifest.Name, commandPath, observed, expected)
}

type accountToolLimitedOutput struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	remaining int
}

func (w *accountToolLimitedOutput) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.remaining > 0 {
		keep := len(data)
		if keep > w.remaining {
			keep = w.remaining
		}
		_, _ = w.buf.Write(data[:keep])
		w.remaining -= keep
	}
	return len(data), nil
}

func (w *accountToolLimitedOutput) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}
