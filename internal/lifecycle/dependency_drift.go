package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

const dependencySpecifierMatchParts = 3

// checkNodeLockfileDrift is deliberately read-only. It runs immediately
// before a JavaScript component install/build and makes a stale lockfile a
// typed lifecycle failure instead of an opaque package-manager error.
func checkNodeLockfileDrift(root string) ([]string, error) {
	manifest, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, err
	}
	var raw struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Optional        map[string]string `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(manifest, &raw); err != nil {
		return nil, fmt.Errorf("decode package.json: %w", err)
	}
	lock, err := os.ReadFile(filepath.Join(root, "pnpm-lock.yaml"))
	if err != nil {
		return nil, nil
	}
	text := string(lock)
	if !strings.Contains(text, "specifiers:") {
		return nil, nil
	}
	declared := map[string]string{}
	for _, group := range []map[string]string{raw.Dependencies, raw.DevDependencies, raw.Optional} {
		for name, spec := range group {
			declared[name] = spec
		}
	}
	found := map[string]string{}
	linePattern := regexp.MustCompile(`^\s{2}([^:#]+):\s*(\S+)\s*$`)
	inSpecifiers := false
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "specifiers:" {
			inSpecifiers = true
			continue
		}
		if inSpecifiers && len(line) > 0 && line[0] != ' ' {
			break
		}
		if inSpecifiers {
			match := linePattern.FindStringSubmatch(line)
			if len(match) == dependencySpecifierMatchParts {
				found[strings.TrimSpace(match[1])] = strings.TrimSpace(match[2])
			}
		}
	}
	var drift []string
	for name, spec := range declared {
		if found[name] != spec {
			drift = append(drift, name)
		}
	}
	for name := range found {
		if _, ok := declared[name]; !ok {
			drift = append(drift, name)
		}
	}
	sort.Strings(drift)
	return drift, nil
}

// diagnoseGoModuleDrift runs only after a Go component build fails. It asks the
// toolchain, read-only, whether the module's go.mod/go.sum lag its import
// closure — the class where one new import in a shared in-repo package breaks
// every consumer module that lacks the matching requirement or checksum — and
// returns the toolchain's diagnostics for that class. Any other failure, or an
// unavailable toolchain, yields nil so the original build error stands alone.
func diagnoseGoModuleDrift(parent context.Context, invocation goBuildInvocation) []string {
	if goModuleMode(invocation) == "vendor" {
		// Vendor mode is an explicit build authority. Forcing -mod=readonly
		// changes its package graph and can turn an ordinary compiler error
		// into a false missing-sum diagnostic.
		return nil
	}
	goBin, err := goDriverForInvocation(invocation, nil)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, tuning.LifecycleOperationTimeout())
	defer cancel()
	argv, err := invocation.goListArgv(goBin)
	if err != nil {
		return nil
	}
	// Diagnostic probing uses the exact target, tags, workspace and selected
	// Go environment from the failed build. Pin mod read-only after build flags
	// so the probe cannot repair the evidence it is trying to classify.
	if len(argv) > 0 {
		packageArg := argv[len(argv)-1]
		argv = append(argv[:len(argv)-1], "-mod=readonly", packageArg)
	}
	cmd := shell.NewCommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = invocation.Dir
	cmd.Env = invocation.Env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := shell.RunCommand(cmd); err == nil {
		return nil
	}
	return goModuleDriftDiagnostics(stderr.String())
}

func goModuleMode(invocation goBuildInvocation) string {
	mode := ""
	apply := func(flags []string) {
		for index := 0; index < len(flags); index++ {
			flag := flags[index]
			if flag == "-mod" && index+1 < len(flags) {
				index++
				mode = flags[index]
				continue
			}
			if strings.HasPrefix(flag, "-mod=") {
				mode = strings.TrimPrefix(flag, "-mod=")
			}
		}
	}
	for _, entry := range invocation.Env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(key, "GOFLAGS") {
			apply(tokenizeCommand(value))
			break
		}
	}
	if flags, err := invocation.goCompilerBuildFlags(); err == nil {
		// Explicit command-line flags override GOFLAGS.
		apply(flags)
	}
	return mode
}

// goModuleDriftSignatures are the toolchain diagnostics for module metadata
// that lags the import closure under -mod=readonly.
var goModuleDriftSignatures = []string{
	"missing go.sum entry",
	"updates to go.mod needed",
	"no required module provides package",
	"implicitly required module",
}

// goModuleDriftDiagnostics extracts the distinct drift diagnostics from
// toolchain output, at most three. The toolchain's own advice (`go get`,
// `go mod tidy`) is dropped: dependency changes go through the governed
// reconcile named in the lifecycle error.
func goModuleDriftDiagnostics(output string) []string {
	const limit = 3
	var out []string
	seen := map[string]struct{}{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		matched := false
		for _, signature := range goModuleDriftSignatures {
			if strings.Contains(line, signature) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if cut := strings.Index(line, "; to add"); cut >= 0 {
			line = line[:cut]
		}
		if cut := strings.Index(line, "; to update it"); cut >= 0 {
			line = line[:cut]
		}
		line = strings.TrimSuffix(strings.TrimSpace(line), ":")
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		out = append(out, line)
		if len(out) == limit {
			break
		}
	}
	return out
}
