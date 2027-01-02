package buildinfo

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/values"
)

// GoToolchainInvocation is the resolved form of one Go command. Vrooli's
// supported shell launcher is reduced to its actual Go driver and explicit
// environment effects; its bytes remain a separate receipt authority.
type GoToolchainInvocation struct {
	Command       string
	Environment   []string
	AuthorityPath string
	GOROOT        string
}

func normalizeGoToolchainInvocation(command string, environment []string, exact bool, authorityPath string) (GoToolchainInvocation, error) {
	composed := compilerEnvironment(environment, exact)
	invocation, err := ResolveGoToolchainInvocation(command, composed)
	if err != nil {
		return GoToolchainInvocation{}, err
	}
	if authorityPath != "" {
		invocation.AuthorityPath = authorityPath
	}
	return invocation, nil
}

// UnsupportedGoLauncherError identifies a shell launcher whose behavior
// cannot be represented by the frozen compiler context.
type UnsupportedGoLauncherError struct {
	Path   string
	Reason string
}

func (e UnsupportedGoLauncherError) Error() string {
	return fmt.Sprintf("Go launcher %s is unsupported: %s; use the resolved Go driver or the Vrooli Go launcher contract", e.Path, e.Reason)
}

// ResolveGoToolchainInvocation accepts direct Go binaries, symlinks to them,
// and the single Vrooli launcher contract emitted by runtime setup. The
// launcher contract is intentionally narrow so snapshot builds can preserve
// its GOROOT and loader-path effects without executing mutable shell code.
func ResolveGoToolchainInvocation(command string, environment []string) (GoToolchainInvocation, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		command = "go"
	}
	if !filepath.IsAbs(command) {
		resolved, err := execLookPath(command)
		if err != nil {
			return GoToolchainInvocation{}, fmt.Errorf("resolve Go command %q: %w", command, err)
		}
		command = resolved
	}
	absolute, err := filepath.Abs(command)
	if err != nil {
		return GoToolchainInvocation{}, fmt.Errorf("resolve Go command path: %w", err)
	}
	command = filepath.Clean(absolute)
	file, err := os.Open(command)
	if err != nil {
		return GoToolchainInvocation{}, fmt.Errorf("read Go command %s: %w", command, err)
	}
	var prefix [2]byte
	_, prefixErr := io.ReadFull(file, prefix[:])
	if prefixErr != nil && prefixErr != io.EOF && prefixErr != io.ErrUnexpectedEOF {
		_ = file.Close()
		return GoToolchainInvocation{}, fmt.Errorf("inspect Go command %s: %w", command, prefixErr)
	}
	if string(prefix[:]) != "#!" {
		_ = file.Close()
		resolved, err := filepath.EvalSymlinks(command)
		if err != nil {
			return GoToolchainInvocation{}, fmt.Errorf("resolve Go command symlink %s: %w", command, err)
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil {
			return GoToolchainInvocation{}, err
		}
		return GoToolchainInvocation{Command: filepath.Clean(resolved), Environment: append([]string(nil), environment...)}, nil
	}
	data, err := io.ReadAll(file)
	_ = file.Close()
	if err != nil {
		return GoToolchainInvocation{}, fmt.Errorf("read Go launcher %s: %w", command, err)
	}
	contract, err := parseVrooliGoLauncher(command, string(prefix[:])+string(data))
	if err != nil {
		return GoToolchainInvocation{}, err
	}
	loaderPath := contract.GOROOTBin
	if inherited := values.EnvValue(environment, "LD_LIBRARY_PATH"); inherited != "" {
		loaderPath += string(os.PathListSeparator) + inherited
	}
	environment = values.SetEnv(environment, "GOROOT", contract.GOROOT)
	environment = values.SetEnv(environment, "LD_LIBRARY_PATH", loaderPath)
	return GoToolchainInvocation{
		Command:       contract.Driver,
		Environment:   environment,
		AuthorityPath: command,
		GOROOT:        contract.GOROOT,
	}, nil
}

// RebindGoToolchainEnvironment maps launcher-provided library paths inside
// the selected GOROOT to its immutable snapshot counterpart.
func RebindGoToolchainEnvironment(environment []string, originalGOROOT, snapshotRoot string) []string {
	if strings.TrimSpace(originalGOROOT) == "" || strings.TrimSpace(snapshotRoot) == "" {
		return append([]string(nil), environment...)
	}
	snapshotGOROOT := filepath.Join(snapshotRoot, CapturedGoRootDir)
	return rebaseGoToolchainEnvironment(environment, originalGOROOT, snapshotGOROOT)
}

func rebaseGoToolchainEnvironment(environment []string, originalGOROOT, selectedGOROOT string) []string {
	if strings.TrimSpace(originalGOROOT) == "" || strings.TrimSpace(selectedGOROOT) == "" {
		return append([]string(nil), environment...)
	}
	for _, key := range []string{"LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH"} {
		value := values.EnvValue(environment, key)
		if value == "" {
			continue
		}
		parts := filepath.SplitList(value)
		for index, part := range parts {
			if !filepath.IsAbs(part) || !pathWithinRoot(originalGOROOT, part) {
				continue
			}
			relative, err := filepath.Rel(originalGOROOT, part)
			if err == nil {
				parts[index] = filepath.Join(selectedGOROOT, relative)
			}
		}
		environment = values.SetEnv(environment, key, strings.Join(parts, string(os.PathListSeparator)))
	}
	return environment
}

type vrooliGoLauncherContract struct {
	GOROOT    string
	GOROOTBin string
	Driver    string
}

func parseVrooliGoLauncher(path, content string) (vrooliGoLauncherContract, error) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var meaningful []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			meaningful = append(meaningful, line)
		}
	}
	if len(meaningful) != 5 || meaningful[0] != "#!/bin/sh" || meaningful[2] != `export LD_LIBRARY_PATH="$DIR:$LD_LIBRARY_PATH"` {
		return vrooliGoLauncherContract{}, UnsupportedGoLauncherError{Path: path, Reason: "shell actions do not match the supported GOROOT/LD_LIBRARY_PATH/exec contract"}
	}
	dir, ok := quotedAssignment(meaningful[1], "DIR")
	if !ok {
		return vrooliGoLauncherContract{}, UnsupportedGoLauncherError{Path: path, Reason: "missing literal DIR assignment"}
	}
	goRoot, ok := quotedAssignment(meaningful[3], "export GOROOT")
	if !ok {
		return vrooliGoLauncherContract{}, UnsupportedGoLauncherError{Path: path, Reason: "missing literal GOROOT export"}
	}
	driver, ok := quotedExec(meaningful[4])
	if !ok {
		return vrooliGoLauncherContract{}, UnsupportedGoLauncherError{Path: path, Reason: "missing direct Go driver exec"}
	}
	goRoot, err := filepath.Abs(goRoot)
	if err != nil {
		return vrooliGoLauncherContract{}, fmt.Errorf("resolve Go launcher GOROOT: %w", err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return vrooliGoLauncherContract{}, err
	}
	driver, err = filepath.Abs(driver)
	if err != nil {
		return vrooliGoLauncherContract{}, err
	}
	wantDir := filepath.Join(goRoot, "bin")
	wantDriver := filepath.Join(wantDir, goExecutableName())
	if filepath.Clean(dir) != filepath.Clean(wantDir) || filepath.Clean(driver) != filepath.Clean(wantDriver) {
		return vrooliGoLauncherContract{}, UnsupportedGoLauncherError{Path: path, Reason: "DIR, GOROOT, and exec target do not identify one Go installation"}
	}
	if _, err := os.Stat(driver); err != nil {
		return vrooliGoLauncherContract{}, fmt.Errorf("inspect Go launcher driver %s: %w", driver, err)
	}
	return vrooliGoLauncherContract{GOROOT: filepath.Clean(goRoot), GOROOTBin: filepath.Clean(wantDir), Driver: filepath.Clean(driver)}, nil
}

func quotedAssignment(line, key string) (string, bool) {
	prefix := key + "='"
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, "'") {
		return "", false
	}
	value := strings.TrimSuffix(strings.TrimPrefix(line, prefix), "'")
	return value, value != "" && !strings.Contains(value, "'")
}

func quotedExec(line string) (string, bool) {
	if !strings.HasPrefix(line, "exec '") || !strings.HasSuffix(line, "' \"$@\"") {
		return "", false
	}
	value := strings.TrimSuffix(strings.TrimPrefix(line, "exec '"), "' \"$@\"")
	return value, value != "" && !strings.Contains(value, "'")
}

func goExecutableName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}

var execLookPath = func(file string) (string, error) {
	return exec.LookPath(file)
}
