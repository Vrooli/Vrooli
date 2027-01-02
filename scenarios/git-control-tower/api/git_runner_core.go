package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// ExecGitRunner implements GitRunner by executing the real git binary.
// This is the production implementation used when the API is running.
type ExecGitRunner struct {
	// GitPath is the path to the git binary. Defaults to "git" if empty.
	GitPath   string
	indexFile string
}

// gitPath returns the configured git path or "git" as default.
func (r *ExecGitRunner) gitPath() string {
	p := strings.TrimSpace(r.GitPath)
	if p == "" {
		return "git"
	}
	return p
}

// Run executes a fixed-shape worktree command through the scenario's configured
// Git binary. Keep this narrow seam's plain -C behavior separate from typed
// read and index operations, which apply additional locking and index rules.
func (r *ExecGitRunner) Run(ctx context.Context, repoDir string, args ...string) ([]byte, error) {
	full := append([]string{"-C", repoDir}, args...)
	return exec.CommandContext(ctx, r.gitPath(), full...).CombinedOutput() // #nosec G702 -- Worktree domain callers supply fixed Git subcommands and validated repository paths.
}

func (r *ExecGitRunner) withIndexFile(path string) *ExecGitRunner {
	return &ExecGitRunner{GitPath: r.GitPath, indexFile: path}
}

func (r *ExecGitRunner) bindIndex(cmd *exec.Cmd) {
	env := os.Environ()
	filtered := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, "GIT_INDEX_FILE=") {
			filtered = append(filtered, entry)
		}
	}
	if r != nil && strings.TrimSpace(r.indexFile) != "" {
		filtered = append(filtered, "GIT_INDEX_FILE="+r.indexFile)
	}
	cmd.Env = filtered
}

// readArgs builds command arguments for read-only git operations.
// Prepends --no-optional-locks to prevent git from acquiring the index
// lock for optional stat-cache refreshes (primarily git status and git diff).
// This allows reads to run concurrently with index-modifying writes
// without contending for .git/index.lock.
func readArgs(repoDir string, args ...string) []string {
	result := make([]string, 0, len(args)+3)
	result = append(result, "--no-optional-locks", "-C", repoDir)
	result = append(result, args...)
	return result
}

func (r *ExecGitRunner) StatusPorcelainV2(ctx context.Context, repoDir string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, // #nosec G702 -- The service configures the executable. The status arguments are fixed and the repository is the value of -C.
		r.gitPath(),
		readArgs(repoDir, "status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z")...,
	)
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}

	exitErr := &exec.ExitError{}
	if errors.As(err, &exitErr) {
		return nil, fmt.Errorf("git status failed: %w (%s)", err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return nil, fmt.Errorf("git status failed: %w", err)
}

func (r *ExecGitRunner) Diff(ctx context.Context, repoDir string, path string, staged bool) ([]byte, error) {
	args := readArgs(repoDir, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "--no-textconv")
	if staged {
		args = append(args, "--cached")
	}
	if path != "" {
		args = append(args, "--", path)
	}

	cmd := exec.CommandContext(ctx, r.gitPath(), args...) // #nosec G702 -- The service fixes the Git executable and diff options; any filename follows the path separator.
	r.bindIndex(cmd)
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}

	exitErr := &exec.ExitError{}
	if errors.As(err, &exitErr) {
		return nil, fmt.Errorf("git diff failed: %w (%s)", err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return nil, fmt.Errorf("git diff failed: %w", err)
}

// Blame executes Git's read-only porcelain blame format. The caller supplies
// an output bound; no hooks, text conversion, submodule traversal, or network
// access is enabled by this command.
func (r *ExecGitRunner) Blame(ctx context.Context, repoDir, revision, path string, maxBytes int) ([]byte, error) {
	args := readArgs(repoDir, "-c", "core.hooksPath=/dev/null", "-c", "diff.submodule=short", "blame", "--line-porcelain", "--no-textconv")
	if strings.EqualFold(strings.TrimSpace(revision), "index") {
		args = append(args, "--cached")
	} else if strings.TrimSpace(revision) != "" && !strings.EqualFold(strings.TrimSpace(revision), "worktree") {
		if strings.HasPrefix(strings.TrimSpace(revision), "-") {
			return nil, fmt.Errorf("invalid blame revision")
		}
		args = append(args, strings.TrimSpace(revision))
	}
	args = append(args, "--", path)
	cmd := exec.CommandContext(ctx, r.gitPath(), args...)
	var stdout limitedBuffer
	stdout.limit = maxBytes
	var stderr limitedBuffer
	stderr.limit = 16 << 10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git blame failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.exceeded {
		return nil, fmt.Errorf("git blame output exceeded %d bytes", maxBytes)
	}
	return stdout.Bytes(), nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit    int
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return 0, fmt.Errorf("output limit is required")
	}
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		b.exceeded = true
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.Buffer.Write(p[:remaining])
		b.exceeded = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

func (r *ExecGitRunner) indexMutationCommand(ctx context.Context, repoDir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, r.gitPath(), append([]string{"--literal-pathspecs", "-C", repoDir}, args...)...)
	r.bindIndex(cmd)
	return cmd
}

func (r *ExecGitRunner) Stage(ctx context.Context, repoDir string, paths []string) ([]string, error) {
	build := func() *exec.Cmd {
		return r.indexMutationCommand(ctx, repoDir, append([]string{"add", "--"}, paths...)...)
	}
	// Capture stderr separately so warnings can be parsed; the retry wrapper
	// inspects these bytes for index.lock contention.
	run := func(cmd *exec.Cmd) ([]byte, error) {
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		e := cmd.Run()
		return stderr.Bytes(), e
	}
	stderrBytes, err := execWithIndexLockRetry(ctx, build, run)
	stderrStr := strings.TrimSpace(string(stderrBytes))
	var warnings []string

	// Git cannot add a path below a symlink. When the selected path was
	// previously tracked, Git reports it as deleted from this worktree, so
	// stage that exact deletion from the index rather than traversing the link
	// or reading anything from its target. Retry each requested path
	// individually so unaffected paths in a mixed selection still use git add.
	if err != nil && strings.Contains(stderrStr, "beyond a symbolic link") {
		for _, path := range paths {
			addBuild := func() *exec.Cmd {
				return r.indexMutationCommand(ctx, repoDir, "add", "--", path)
			}
			addOutput, addErr := execWithIndexLockRetry(ctx, addBuild, runCombined)
			if addErr == nil {
				continue
			}
			if !strings.Contains(string(addOutput), "beyond a symbolic link") {
				return warnings, fmt.Errorf("git add failed: %w (%s)", addErr, strings.TrimSpace(string(addOutput)))
			}

			removeBuild := func() *exec.Cmd {
				return r.indexMutationCommand(ctx, repoDir, "update-index", "--force-remove", "--", path)
			}
			removeOutput, removeErr := execWithIndexLockRetry(ctx, removeBuild, runCombined)
			if removeErr != nil {
				return warnings, fmt.Errorf("git could not stage the deletion for %q beneath a symbolic link: %w (%s)", path, removeErr, strings.TrimSpace(string(removeOutput)))
			}
		}
		return warnings, nil
	}

	// Parse stderr for warnings even if command succeeded
	if stderrStr != "" {
		// Check for known warning patterns that aren't fatal errors
		if strings.Contains(stderrStr, "ignored by one of your .gitignore files") ||
			strings.Contains(stderrStr, "hint:") ||
			strings.Contains(stderrStr, "warning:") {
			warnings = append(warnings, stderrStr)
		}
	}

	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return warnings, fmt.Errorf("git add failed: %w (%s)", err, stderrStr)
		}
		return warnings, fmt.Errorf("git add failed: %w", err)
	}
	return warnings, nil
}

func (r *ExecGitRunner) Unstage(ctx context.Context, repoDir string, paths []string) error {
	build := func() *exec.Cmd {
		return r.indexMutationCommand(ctx, repoDir, append([]string{"reset", "HEAD", "--"}, paths...)...)
	}
	out, err := execWithIndexLockRetry(ctx, build, runCombined)
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return fmt.Errorf("git reset failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return fmt.Errorf("git reset failed: %w", err)
	}
	return nil
}

func (r *ExecGitRunner) Commit(ctx context.Context, repoDir string, message string, options CommitOptions) (CommitResult, error) {
	// Create the commit. index.lock contention fails before any commit is
	// written, so retrying on that error is safe (nothing was committed).
	build := func() *exec.Cmd {
		args := []string{"-C", repoDir, "commit"}
		if options.Amend {
			args = append(args, "--amend")
		}
		if options.NoVerify {
			args = append(args, "--no-verify")
		}
		if options.NoEdit {
			args = append(args, "--no-edit")
		} else {
			args = append(args, "-m", message)
		}
		cmd := exec.CommandContext(ctx, r.gitPath(), args...)
		r.bindIndex(cmd)
		if options.PrecommitCandidateTree != "" {
			env := cmd.Env
			if env == nil {
				env = os.Environ()
			}
			cmd.Env = append(env, "VROOLI_GCT_PRECOMMIT_TREE="+options.PrecommitCandidateTree)
		}
		if options.AuthorName != "" || options.AuthorEmail != "" {
			env := cmd.Env
			if env == nil {
				env = os.Environ()
			}
			if options.AuthorName != "" {
				env = append(env,
					fmt.Sprintf("GIT_AUTHOR_NAME=%s", options.AuthorName),
					fmt.Sprintf("GIT_COMMITTER_NAME=%s", options.AuthorName),
				)
			}
			if options.AuthorEmail != "" {
				env = append(env,
					fmt.Sprintf("GIT_AUTHOR_EMAIL=%s", options.AuthorEmail),
					fmt.Sprintf("GIT_COMMITTER_EMAIL=%s", options.AuthorEmail),
				)
			}
			cmd.Env = env
		}
		return cmd
	}
	out, err := execWithIndexLockRetry(ctx, build, runCombined)
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return CommitResult{}, fmt.Errorf("git commit failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return CommitResult{}, fmt.Errorf("git commit failed: %w", err)
	}

	// Read both identities in one command. Git may report a successful commit
	// while a hook or external writer changes the index/ref; callers must
	// compare the committed tree with the frozen candidate tree.
	identityCmd := exec.CommandContext(ctx, r.gitPath(), "-C", repoDir, "show", "-s", "--format=%H%x00%T", "HEAD")
	identityOut, err := identityCmd.Output()
	if err != nil {
		return CommitResult{}, fmt.Errorf("%w: commit succeeded but HEAD identity could not be read: %v", ErrCommitOutcomeUnknown, err)
	}
	return parseCommitIdentity(identityOut)
}

func parseCommitIdentity(raw []byte) (CommitResult, error) {
	identity := bytes.SplitN(bytes.TrimSpace(raw), []byte{0}, 2)
	if len(identity) != 2 {
		return CommitResult{}, fmt.Errorf("%w: git returned an incomplete HEAD identity", ErrCommitOutcomeUnknown)
	}
	result := CommitResult{Hash: strings.TrimSpace(string(identity[0])), Tree: strings.TrimSpace(string(identity[1]))}
	if result.Hash == "" || result.Tree == "" {
		return CommitResult{}, fmt.Errorf("%w: git returned an incomplete HEAD identity", ErrCommitOutcomeUnknown)
	}
	return result, nil
}

func (r *ExecGitRunner) WriteTree(ctx context.Context, repoDir string) (string, error) {
	cmd := exec.CommandContext(ctx, r.gitPath(), "-C", repoDir, "write-tree")
	r.bindIndex(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git write-tree failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *ExecGitRunner) RevParse(ctx context.Context, repoDir string, args ...string) ([]byte, error) {
	for i, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		// Only named inspection forms used by GitRunner are supported. A ref
		// supplied alongside --verify must never be interpreted as an option.
		switch arg {
		case "--is-inside-work-tree", "--show-toplevel", "--absolute-git-dir", "--git-common-dir":
			if len(args) == 1 {
				continue
			}
		case "--verify", "--symbolic-full-name":
			if i == 0 && len(args) == 2 && !strings.HasPrefix(args[1], "-") {
				continue
			}
		}
		return nil, fmt.Errorf("unsupported rev-parse option")
	}
	cmdArgs := readArgs(repoDir, "rev-parse")
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.CommandContext(ctx, r.gitPath(), cmdArgs...) // #nosec G702 -- Options are checked above and each remaining revision is a single argv value.
	out, err := cmd.CombinedOutput()
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("git rev-parse failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil, fmt.Errorf("git rev-parse failed: %w", err)
	}
	return out, nil
}

func (r *ExecGitRunner) LastCommitMessage(ctx context.Context, repoDir string) (string, error) {
	cmd := exec.CommandContext(ctx, r.gitPath(), readArgs(repoDir, "log", "-1", "--pretty=%s")...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("git log failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return "", fmt.Errorf("git log failed: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *ExecGitRunner) LookPath() (string, error) {
	return exec.LookPath(r.gitPath())
}

func (r *ExecGitRunner) ResolveRepoRoot(ctx context.Context) string {
	root, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err == nil {
		return root
	}

	cmd := exec.CommandContext(ctx, r.gitPath(), "rev-parse", "--show-toplevel") // #nosec G702 -- The executable is service configuration and both arguments are constants.
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}

	return ""
}

func (r *ExecGitRunner) ConfigGet(ctx context.Context, repoDir string, key string) (string, error) {
	if strings.TrimSpace(key) == "" || strings.HasPrefix(key, "-") {
		return "", fmt.Errorf("config key is required")
	}
	cmd := exec.CommandContext(ctx, r.gitPath(), readArgs(repoDir, "config", "--get", key)...) // #nosec G702 -- The config key cannot be an option, and the repository occupies the -C value.
	out, err := cmd.CombinedOutput()
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("git config failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return "", fmt.Errorf("git config failed: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *ExecGitRunner) Discard(ctx context.Context, repoDir string, paths []string, untracked bool) error {
	if len(paths) == 0 {
		return nil
	}

	if untracked {
		// For untracked files, use git clean -f
		build := func() *exec.Cmd {
			args := []string{"-C", repoDir, "clean", "-f", "--"}
			args = append(args, paths...)
			return exec.CommandContext(ctx, r.gitPath(), args...)
		}
		out, err := execWithIndexLockRetry(ctx, build, runCombined)
		if err != nil {
			exitErr := &exec.ExitError{}
			if errors.As(err, &exitErr) {
				return fmt.Errorf("git clean failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			return fmt.Errorf("git clean failed: %w", err)
		}
	} else {
		// For tracked files, use git checkout -- <paths>
		build := func() *exec.Cmd {
			args := []string{"-C", repoDir, "checkout", "--"}
			args = append(args, paths...)
			return exec.CommandContext(ctx, r.gitPath(), args...)
		}
		out, err := execWithIndexLockRetry(ctx, build, runCombined)
		if err != nil {
			exitErr := &exec.ExitError{}
			if errors.As(err, &exitErr) {
				return fmt.Errorf("git checkout failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			return fmt.Errorf("git checkout failed: %w", err)
		}
	}

	return nil
}

func (r *ExecGitRunner) DiffNumstat(ctx context.Context, repoDir string, staged bool, paths ...string) ([]byte, error) {
	args := readArgs(repoDir, "diff", "--numstat", "--no-color", "-z")
	if staged {
		args = append(args, "--cached")
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}

	cmd := exec.CommandContext(ctx, r.gitPath(), args...)
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}

	exitErr := &exec.ExitError{}
	if errors.As(err, &exitErr) {
		return nil, fmt.Errorf("git diff --numstat failed: %w (%s)", err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return nil, fmt.Errorf("git diff --numstat failed: %w", err)
}

func (r *ExecGitRunner) RemoveFromIndex(ctx context.Context, repoDir string, paths []string) error {
	build := func() *exec.Cmd {
		args := []string{"-C", repoDir, "rm", "--cached", "--ignore-unmatch", "--"}
		args = append(args, paths...)
		return exec.CommandContext(ctx, r.gitPath(), args...)
	}
	out, err := execWithIndexLockRetry(ctx, build, runCombined)
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return fmt.Errorf("git rm --cached failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return fmt.Errorf("git rm --cached failed: %w", err)
	}
	return nil
}
