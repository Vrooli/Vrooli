package cliutil

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/agentcatalog/harness"
)

// CodingAgentAliases returns the binary names a shim may be installed under,
// sorted so installers and tests see a stable order. These are the binaries the
// harness descriptors declare, because that is what a shim on PATH has to
// impersonate.
func CodingAgentAliases() []string {
	descriptors := harness.Active().All()
	names := make([]string, 0, len(descriptors))
	for _, descriptor := range descriptors {
		names = append(names, descriptor.Binary)
	}
	sort.Strings(names)
	return names
}

// CodingAgentForAlias maps an installed shim name (with any executable
// extension already stripped) to its canonical runner name.
func CodingAgentForAlias(alias string) (string, bool) {
	alias = strings.ToLower(strings.TrimSpace(alias))
	for _, descriptor := range harness.Active().All() {
		if descriptor.Binary == alias {
			return descriptor.Resource, true
		}
	}
	return "", false
}

// ShimAliasFromArgv0 reports the agent a shim was invoked as, given argv[0].
// It exists so one binary can serve as every agent's shim: the installer
// creates a link per alias and the alias is read back here.
func ShimAliasFromArgv0(argv0 string) (string, bool) {
	base := filepath.Base(strings.TrimSpace(argv0))
	if ext := filepath.Ext(base); ext != "" && isExecutableExtension(ext) {
		base = strings.TrimSuffix(base, ext)
	}
	return CodingAgentForAlias(base)
}

// ResolveAgentBinaryExcluding finds the real agent executable on PATH while
// refusing to resolve to self.
//
// This is the whole safety story for PATH shims. A shim installed as `codex`
// ahead of the real `codex` would otherwise resolve to itself and fork-bomb the
// machine, so candidates are compared by resolved path against the shim's own
// executable and skipped on a match. Comparing resolved paths (rather than
// directories) also covers the case where the shim is reachable from more than
// one PATH entry — a copy, a symlink farm, or a bind mount.
func ResolveAgentBinaryExcluding(binary, selfPath string) (string, error) {
	return ResolveAgentBinaryExcludingInEnvironment(binary, selfPath, os.Environ())
}

// ResolveAgentBinary selects the same real executable as the operator shim.
// Managed launch and discovery skip the shim, without skipping the user-owned
// installation that the resource installer updates.
func ResolveAgentBinary(binary string) (string, error) {
	path, err := exec.LookPath(binary)
	if err != nil {
		return "", err
	}
	// Portable installs can place aliases outside ~/.vrooli/shims. Identify
	// symlinked launchers by their target as well as the managed directory.
	if filepath.Base(binary) == binary {
		switch strings.ToLower(filepath.Base(resolvedPath(path))) {
		case "vrooli-agent-launcher", "vrooli-agent-launcher.exe":
			return ResolveAgentBinaryExcluding(binary, path)
		}
	}
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i, part := range parts {
		if part == ".vrooli" && i+1 < len(parts) && parts[i+1] == "shims" {
			return ResolveAgentBinaryExcluding(binary, path)
		}
	}
	return path, nil
}

// ResolveAgentBinaryExcludingInEnvironment is ResolveAgentBinaryExcluding with
// an explicit environment. Launchers must use this variant after preparing a
// child environment; exec.LookPath reads the current process environment and
// would otherwise miss PATH entries that are valid only for the child.
func ResolveAgentBinaryExcludingInEnvironment(binary, selfPath string, environment []string) (string, error) {
	binary = strings.TrimSpace(binary)
	if binary == "" {
		return "", fmt.Errorf("no agent binary requested")
	}
	// An explicit path bypasses PATH entirely; honour it as-is.
	if strings.ContainsRune(binary, filepath.Separator) {
		if isExecutableFile(binary) {
			return binary, nil
		}
		return "", fmt.Errorf("resolve %q: not an executable file", binary)
	}

	self := resolvedPath(selfPath)
	selfInfo := statOrNil(selfPath)
	var skipped bool
	for _, dir := range filepath.SplitList(environmentValue(environment, "PATH")) {
		if strings.TrimSpace(dir) == "" {
			dir = "."
		}
		for _, candidate := range executableCandidates(filepath.Join(dir, binary)) {
			if !isExecutableFile(candidate) {
				continue
			}
			if isSelf(candidate, self, selfInfo) {
				skipped = true
				continue
			}
			return candidate, nil
		}
	}
	if skipped {
		return "", fmt.Errorf("resolve %q: only the Vrooli shim was found on PATH; the real agent is not installed", binary)
	}
	return "", fmt.Errorf("resolve %q: not found on PATH", binary)
}

// CodingAgentBinary returns the executable name a runner ships as, so callers
// outside this package can resolve it themselves without duplicating the
// runner-to-binary table.
func CodingAgentBinary(agent string) (string, error) {
	_, binary, err := codingAgentSpec(agent)
	return binary, err
}

// ExecAgent hands this process over to the agent. On Unix it replaces the
// process image and never returns on success; on Windows, which has no such
// primitive, it spawns the agent and propagates its exit status. Callers that
// own a resolved workspace should use ExecAgentInDir.
//
// argv0 is the name the agent should see as its own, which is the agent's name
// rather than the shim's path.
func ExecAgent(path, argv0 string, args, environment []string) error {
	return ExecAgentInDir(path, argv0, args, environment, "")
}

// ExecAgentInDir is ExecAgent with an explicit, validated child directory.
// Unix exec replacement has no Dir field, so the small platform adapter moves
// the launcher into the directory immediately before replacement. Windows
// uses exec.Cmd.Dir in its spawn path.
func ExecAgentInDir(path, argv0 string, args, environment []string, workingDir string) error {
	if execReplaceSupported {
		// Only returns on failure, in which case spawning is still correct.
		_ = execReplace(path, append([]string{argv0}, args...), environment, workingDir)
	}
	command := exec.Command(path, args...)
	if len(command.Args) > 0 {
		command.Args[0] = argv0
	}
	command.Env = environment
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Dir = workingDir
	return command.Run()
}

// isSelf reports whether candidate is this shim, by either of the two ways a
// shim can be reachable under more than one path.
//
// Resolved-path equality covers symlinks, including a stale alias left in
// another PATH directory: both links resolve to the launcher's real path. It
// does not cover hard links, which is how the aliases are installed on Windows
// -- creating a symlink there needs a privilege this safeguard does not ask
// for. Two hard links to one file are two distinct paths that EvalSymlinks
// leaves alone, so identity has to be asked of the filesystem instead.
//
// Missing either check means the launcher can resolve to a copy of itself and
// exec in a loop, which is the one failure mode a PATH shim must not have.
func isSelf(candidate, self string, selfInfo os.FileInfo) bool {
	if self != "" && resolvedPath(candidate) == self {
		return true
	}
	if selfInfo == nil {
		return false
	}
	info, err := os.Stat(candidate)
	if err != nil {
		return false
	}
	return os.SameFile(info, selfInfo)
}

// statOrNil returns path's FileInfo, or nil when it cannot be stat'd. Nil is
// the safe direction: an identity check that cannot run must never make the
// resolver skip a real agent.
func statOrNil(path string) os.FileInfo {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return info
}

// resolvedPath returns path with symlinks resolved, or "" when it cannot be
// resolved. Callers treat "" as "cannot be self", which is the safe direction:
// a failed comparison must never make the resolver skip a real agent.
func resolvedPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	absolute, err := filepath.Abs(resolved)
	if err != nil {
		return resolved
	}
	return absolute
}
