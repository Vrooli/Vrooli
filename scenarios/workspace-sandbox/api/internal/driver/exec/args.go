package exec

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/types"
)

// BuildExecCommand builds the full command line for executing in a sandbox
// under the bwrap containment backend (ContainmentPreferred, ContainmentRequired).
// Resource limits wrap the payload inside bwrap. Applying RLIMIT_NPROC to the
// host-side bwrap process can prevent it from creating its user namespace when
// other processes share the UID, before the sandbox limits exist.
func BuildExecCommand(s *types.Sandbox, cfg BwrapConfig, cmd string, cmdArgs ...string) (string, []string) {
	bwrapArgs := BuildBwrapArgs(s, cfg)
	prlimitArgs := BuildPrlimitArgs(cfg.ResourceLimits)
	if prlimitArgs == nil {
		bwrapArgs = append(bwrapArgs, cmd)
		bwrapArgs = append(bwrapArgs, cmdArgs...)
		return "bwrap", bwrapArgs
	}

	// prlimit must run after bwrap has established its namespaces. The full
	// isolation profile bind-mounts /usr read-only, making the fixed system
	// utility available inside the namespace without granting writable access.
	bwrapArgs = append(bwrapArgs, "prlimit")
	bwrapArgs = append(bwrapArgs, prlimitArgs...)
	bwrapArgs = append(bwrapArgs, cmd)
	bwrapArgs = append(bwrapArgs, cmdArgs...)
	return "bwrap", bwrapArgs
}

// BuildPrlimitArgs constructs prlimit arguments for resource limiting.
// Returns nil if no limits are configured.
func BuildPrlimitArgs(limits ResourceLimits) []string {
	if !limits.HasLimits() {
		return nil
	}
	args := []string{}
	if limits.MemoryLimitMB > 0 {
		bytes := int64(limits.MemoryLimitMB) * 1024 * 1024
		args = append(args, fmt.Sprintf("--as=%d", bytes))
	}
	if limits.CPUTimeSec > 0 {
		args = append(args, fmt.Sprintf("--cpu=%d", limits.CPUTimeSec))
	}
	if limits.MaxProcesses > 0 {
		args = append(args, fmt.Sprintf("--nproc=%d", limits.MaxProcesses))
	}
	if limits.MaxOpenFiles > 0 {
		args = append(args, fmt.Sprintf("--nofile=%d", limits.MaxOpenFiles))
	}
	args = append(args, "--")
	return args
}

// BuildBwrapArgs constructs the bubblewrap argument list. Pure function
// of (sandbox, cfg) — every input that varies per request lives in cfg,
// captured by CaptureEnv().ApplyTo and ApplyIsolationProfile at the
// wiring boundary. This is the contract a golden test pins.
func BuildBwrapArgs(s *types.Sandbox, cfg BwrapConfig) []string {
	args := []string{}

	// Unshare namespaces for isolation.
	args = append(args, "--unshare-user")
	args = append(args, "--unshare-ipc")
	args = append(args, "--unshare-uts")
	args = append(args, "--unshare-cgroup")

	if !cfg.SharePID {
		args = append(args, "--unshare-pid")
	}

	if !cfg.AllowNetwork {
		args = append(args, "--unshare-net")
	}

	// Die with parent — ensures the bwrap supervisor exits when the API
	// process holding it does.
	args = append(args, "--die-with-parent")

	if cfg.Hostname != "" {
		args = append(args, "--hostname", cfg.Hostname)
	}

	// Create private temporary storage before workspace aliases. A trailing
	// /tmp mount would hide projects or merged directories located beneath it.
	args = append(args, "--tmpfs", "/tmp")

	// Bind the sandbox merged directory as the agent-visible workspace path.
	args = append(args, "--bind", s.MergedDir, driver.NamespaceWorkspacePath)

	// Bind the per-sandbox home overlay at the host $HOME path inside the
	// namespace so agent CLIs find their host config (auth tokens, tool
	// caches, etc.) via the overlay's lower layer; writes land in the
	// per-sandbox upper layer that's discarded at sandbox teardown.
	if s.HomeMergedDir != "" && cfg.HostHome != "" && filepath.IsAbs(cfg.HostHome) {
		addDirHierarchy(&args, cfg.HostHome)
		args = append(args, "--bind", s.HomeMergedDir, filepath.Clean(cfg.HostHome))

		// Re-bind the merged dir at its own host path, AFTER the home
		// overlay bind so it mounts over it. The merged dir usually lives
		// under $HOME, and overlayfs does not surface submounts of a lower
		// layer — without this bind a leaked host-side merged path resolves
		// through the home overlay to the EMPTY underlying directory
		// instead of failing loudly (root cause of the 2026-07-20
		// empty-workspace incident, sandbox cc371116).
		if filepath.IsAbs(s.MergedDir) {
			addDirHierarchy(&args, s.MergedDir)
			args = append(args, "--bind", s.MergedDir, filepath.Clean(s.MergedDir))
		}
	}

	// Optional: mirror the workspace at the project's host path so prompts
	// using host-absolute paths work. Set by the wiring layer from
	// WORKSPACE_SANDBOX_MIRROR_PROJECT_ROOT.
	if cfg.MirrorProjectRoot && s.ProjectRoot != "" && filepath.IsAbs(s.ProjectRoot) {
		addDirHierarchy(&args, s.ProjectRoot)
		args = append(args, "--bind", s.MergedDir, filepath.Clean(s.ProjectRoot))
	}

	// Lower layer mounted read-only as /workspace-readonly.
	args = append(args, "--ro-bind", s.LowerDir, "/workspace-readonly")

	// Profile-driven binds. Iterated in stable (sorted-by-source) order so
	// the argv contract is deterministic for golden tests.
	for _, src := range sortedKeys(cfg.ReadOnlyBinds) {
		args = append(args, "--ro-bind", src, cfg.ReadOnlyBinds[src])
	}
	for _, src := range sortedKeys(cfg.ReadWriteBinds) {
		args = append(args, "--bind", src, cfg.ReadWriteBinds[src])
	}
	// Owner-provisioned toolchain roots have fixed destinations below the
	// builder root. The handler validates their registered source; launch
	// re-validates before emitting the read-only bind and mount hierarchy.
	for _, role := range sortedKeys(cfg.ToolchainRoots) {
		target := driver.BuilderToolchainTarget(role)
		addDirHierarchy(&args, target)
		args = append(args, "--ro-bind", cfg.ToolchainRoots[role], target)
	}
	// Persisted per-sandbox authority wins over launch profiles. Apply it to
	// every workspace alias, including the project path exposed by HOME.
	if s.Behavior.WritePolicy != nil {
		for _, root := range workspaceWritePolicyRoots(s) {
			addDirHierarchy(&args, root)
			args = append(args, "--ro-bind", s.MergedDir, root)
			for _, path := range s.Behavior.WritePolicy.Paths {
				args = append(args, "--bind", filepath.Join(s.MergedDir, path), filepath.Join(root, path))
			}
		}
	}

	// Mask paths: empty tmpfs over-binds emitted after every other bind so
	// deny beats allow. Hides host state the home overlay would otherwise
	// expose (e.g. unrelated checkouts under $HOME). Sorted for a
	// deterministic argv contract. A mask that would cover the workspace,
	// the merged dir, or the lower layer is skipped — masks restrict what a
	// workload can see beyond its workspace, never the workspace itself.
	masks := append([]string{}, cfg.MaskPaths...)
	sort.Strings(masks)
	for _, mask := range masks {
		if mask == "" || !filepath.IsAbs(mask) {
			continue
		}
		mask = filepath.Clean(mask)
		if pathsOverlap(mask, driver.NamespaceWorkspacePath) ||
			pathsOverlap(mask, s.MergedDir) ||
			(cfg.MirrorProjectRoot && pathsOverlap(mask, s.ProjectRoot)) ||
			pathsOverlap(mask, "/workspace-readonly") {
			continue
		}
		args = append(args, "--tmpfs", mask)
	}

	// Owner policy wins over profile binds. Mount each source alias read-only
	// too, so the workload cannot edit the consumer's inode through that alias.
	// Validation refuses workspace/writable-root/mask collisions before launch.
	for _, file := range cfg.PolicyFiles {
		for _, target := range []string{file.Source, file.Target} {
			addDirHierarchy(&args, filepath.Dir(target))
			args = append(args, "--ro-bind", file.Source, target)
		}
	}

	args = append(args, "--proc", "/proc")
	args = append(args, "--dev", "/dev")

	workDir := cfg.WorkingDir
	if workDir == "" {
		workDir = driver.NamespaceWorkspacePath
	}
	args = append(args, "--chdir", workDir)

	// Separator between bwrap args and command.
	args = append(args, "--")
	return args
}

// pathsOverlap reports whether a and b are equal or one is an ancestor
// directory of the other. Used to refuse masks that would shadow any part
// of the workspace — in either direction: a mask over the workspace root
// hides it entirely, and a mask inside it would hide part of one alias of
// the overlay while other aliases (e.g. /workspace vs the host merged
// path) still show it, which is worse than not masking.
func pathsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == string(filepath.Separator) || b == string(filepath.Separator) {
		return filepath.IsAbs(a) && filepath.IsAbs(b)
	}
	return a == b ||
		strings.HasPrefix(b, a+string(filepath.Separator)) ||
		strings.HasPrefix(a, b+string(filepath.Separator))
}

// sortedKeys returns the keys of m in lexicographic order. Used to make
// BuildBwrapArgs's output deterministic regardless of map iteration order.
func sortedKeys(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// addDirHierarchy emits --dir entries for every parent of absPath
// (excluding well-known system roots). Required so bwrap can create the
// final mount point inside the namespace when the host-side path is not
// already covered by the system root binds.
func addDirHierarchy(args *[]string, absPath string) {
	clean := filepath.Clean(absPath)
	if clean == "" || clean == "/" || !filepath.IsAbs(clean) {
		return
	}
	switch clean {
	case "/bin", "/sbin", "/usr", "/etc", "/lib", "/lib64", "/proc", "/dev", "/tmp":
		return
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), string(filepath.Separator))
	cur := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		cur = cur + string(filepath.Separator) + p
		*args = append(*args, "--dir", cur)
	}
}
