package sourcebuild

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const gitOutputLimit = 64 << 10

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.max - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			b.buf.Write(p[:remaining])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

// gitTool runs Git with a sanitized environment. Parent credentials, host
// configuration, hooks, replace refs and fsmonitor helpers are never visible
// to the repository being inspected.
type gitTool struct {
	bin string
	env []string
}

func newGitTool(tempHome string) (*gitTool, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return nil, newPrerequisite("git is required for source acquisition")
	}
	configDir := filepath.Join(tempHome, "config")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return nil, newPrerequisite("source acquisition needs a private temporary home: " + err.Error())
	}
	env := []string{
		"PATH=/usr/bin:/bin",
		"LC_ALL=C",
		"LANG=C",
		"HOME=" + tempHome,
		"XDG_CONFIG_HOME=" + configDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/bin/false",
		"SSH_ASKPASS=/bin/false",
		"GIT_SSH_COMMAND=/bin/false",
		"GIT_ALLOW_PROTOCOL=file:https",
		"GIT_PROTOCOL_FROM_USER=0",
		"GIT_LFS_SKIP_SMUDGE=1",
		"GIT_NO_REPLACE_OBJECTS=1",
	}
	return &gitTool{bin: bin, env: env}, nil
}

func (g *gitTool) baseArgs() []string {
	return []string{
		"--no-replace-objects",
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "filter.lfs.smudge=",
		"-c", "filter.lfs.clean=",
		"-c", "filter.lfs.required=false",
	}
}

func (g *gitTool) run(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, g.bin, append(g.baseArgs(), args...)...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append([]string(nil), g.env...)
	var out limitedBuffer
	out.max = gitOutputLimit
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if runCtx.Err() != nil && err != nil {
		return out.buf.String(), fmt.Errorf("git timed out: %w", runCtx.Err())
	}
	return out.buf.String(), err
}

type resolvedRef struct {
	Reference ReferenceReceipt
	Commit    string
}

func (g *gitTool) resolve(ctx context.Context, loc Location, branch, tag string) (resolvedRef, error) {
	if loc.Kind == "local" {
		if err := g.ensureLocalRoot(ctx, loc.Value); err != nil {
			return resolvedRef{}, err
		}
	}
	switch loc.Kind {
	case "local":
		return g.resolveLocal(ctx, loc.Value, branch, tag)
	case "https":
		return g.resolveRemote(ctx, loc.Value, branch, tag)
	default:
		return resolvedRef{}, newError(CodeUnsupportedLocation, "unsupported repository location", nil)
	}
}

func (g *gitTool) ensureLocalRoot(ctx context.Context, path string) error {
	bare, err := g.run(ctx, path, 30*time.Second, "rev-parse", "--is-bare-repository")
	if err != nil {
		return newError(CodeUnsupportedLocation, "repository location is not a Git repository", err)
	}
	if strings.TrimSpace(bare) == "true" {
		return nil
	}
	top, err := g.run(ctx, path, 30*time.Second, "rev-parse", "--show-toplevel")
	if err != nil {
		return newError(CodeUnsupportedLocation, "repository location is not a Git repository", err)
	}
	topPath := strings.TrimSpace(top)
	if resolved, err := filepath.EvalSymlinks(topPath); err == nil {
		topPath = resolved
	}
	if filepath.Clean(topPath) != filepath.Clean(path) {
		return newError(CodeUnsafeSource, "repository location is nested inside another repository", nil)
	}
	return nil
}

func (g *gitTool) resolveLocal(ctx context.Context, path, branch, tag string) (resolvedRef, error) {
	ref := ReferenceReceipt{Kind: "default", Name: "HEAD"}
	expr := "HEAD^{commit}"
	switch {
	case branch != "":
		ref = ReferenceReceipt{Kind: "branch", Name: branch}
		expr = "refs/heads/" + branch + "^{commit}"
	case tag != "":
		ref = ReferenceReceipt{Kind: "tag", Name: tag}
		expr = "refs/tags/" + tag + "^{commit}"
	default:
		if name, err := g.run(ctx, path, 30*time.Second, "symbolic-ref", "-q", "--short", "HEAD"); err == nil {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				ref.Name = trimmed
			}
		}
	}
	out, err := g.run(ctx, path, 30*time.Second, "rev-parse", "--verify", "--end-of-options", expr)
	if err != nil {
		if ref.Kind == "default" {
			return resolvedRef{}, newError(CodeInvalidRequest, "repository default reference cannot be resolved", err)
		}
		return resolvedRef{}, newError(CodeInvalidRequest, fmt.Sprintf("repository %s %q cannot be resolved", ref.Kind, ref.Name), err)
	}
	commit := strings.TrimSpace(out)
	if err := validateCommit(commit); err != nil {
		return resolvedRef{}, newError(CodeInvalidRequest, "repository resolved an invalid commit ID", err)
	}
	return resolvedRef{Reference: ref, Commit: commit}, nil
}

func (g *gitTool) resolveRemote(ctx context.Context, repoURL, branch, tag string) (resolvedRef, error) {
	ref := ReferenceReceipt{Kind: "default", Name: "HEAD"}
	var args []string
	switch {
	case branch != "":
		ref = ReferenceReceipt{Kind: "branch", Name: branch}
		args = []string{"ls-remote", repoURL, "refs/heads/" + branch}
	case tag != "":
		ref = ReferenceReceipt{Kind: "tag", Name: tag}
		args = []string{"ls-remote", repoURL, "refs/tags/" + tag, "refs/tags/" + tag + "^{}"}
	default:
		args = []string{"ls-remote", "--symref", repoURL, "HEAD"}
	}
	out, err := g.run(ctx, "", 2*time.Minute, args...)
	if err != nil {
		return resolvedRef{}, newError(CodeAcquisitionFailed, "remote reference lookup failed", err)
	}
	entries := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ref: ") {
			fields := strings.SplitN(strings.TrimPrefix(line, "ref: "), "\t", 2)
			if len(fields) == 2 && fields[1] == "HEAD" {
				ref.Name = strings.TrimPrefix(fields[0], "refs/heads/")
			}
			continue
		}
		fields := strings.SplitN(line, "\t", 2)
		if len(fields) != 2 {
			continue
		}
		if _, exists := entries[fields[1]]; exists {
			return resolvedRef{}, newError(CodeAcquisitionFailed, "remote reference lookup was ambiguous", nil)
		}
		entries[fields[1]] = fields[0]
	}
	var commit string
	switch {
	case tag != "":
		commit = entries["refs/tags/"+tag+"^{}"]
		if commit == "" {
			commit = entries["refs/tags/"+tag]
		}
	case branch != "":
		commit = entries["refs/heads/"+branch]
	default:
		commit = entries["HEAD"]
	}
	if commit == "" {
		if ref.Kind == "default" {
			return resolvedRef{}, newError(CodeInvalidRequest, "repository default reference cannot be resolved", nil)
		}
		return resolvedRef{}, newError(CodeInvalidRequest, fmt.Sprintf("repository %s %q cannot be resolved", ref.Kind, ref.Name), nil)
	}
	if err := validateCommit(commit); err != nil {
		return resolvedRef{}, newError(CodeInvalidRequest, "repository resolved an invalid commit ID", err)
	}
	return resolvedRef{Reference: ref, Commit: commit}, nil
}

func (g *gitTool) acquire(ctx context.Context, loc Location, resolved resolvedRef, staging string) error {
	switch loc.Kind {
	case "local":
		_, err := g.run(ctx, "", 2*time.Minute,
			"-c", "protocol.file.allow=always",
			"clone", "--quiet", "--no-hardlinks", "--no-checkout", "--no-recurse-submodules",
			"--", loc.Value, staging)
		if err != nil {
			return newError(CodeAcquisitionFailed, "clone local repository failed", err)
		}
		if err := g.checkoutPinned(ctx, staging, resolved.Commit); err != nil {
			return err
		}
	case "https":
		if _, err := g.run(ctx, "", 30*time.Second, "init", "--quiet", "--template=", staging); err != nil {
			return newError(CodeAcquisitionFailed, "initialize isolated source checkout failed", err)
		}
		if err := g.fetchPinned(ctx, staging, loc.Value, resolved); err != nil {
			return err
		}
		if err := g.checkoutPinned(ctx, staging, resolved.Commit); err != nil {
			return err
		}
	default:
		return newError(CodeUnsupportedLocation, "unsupported repository location", nil)
	}
	if err := g.ensureNoGitlinks(ctx, staging); err != nil {
		return err
	}
	return removeGitMetadata(staging)
}

// ensureNoGitlinks refuses submodules because their content is not part of
// the pinned commit tree and would require acquiring an unreviewed second
// repository.
func (g *gitTool) ensureNoGitlinks(ctx context.Context, staging string) error {
	out, err := g.run(ctx, staging, 30*time.Second, "ls-files", "--stage")
	if err != nil {
		return newError(CodeAcquisitionFailed, "inspect pinned tree index failed", err)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "160000 ") {
			return newError(CodeUnsafeSource, "nested repositories and submodules are not supported in source builds", nil)
		}
	}
	return nil
}

func (g *gitTool) fetchPinned(ctx context.Context, staging, repoURL string, resolved resolvedRef) error {
	_, err := g.run(ctx, staging, 5*time.Minute, "fetch", "--quiet", "--no-tags", "--depth", "1", repoURL, resolved.Commit)
	if err != nil {
		refspec := "HEAD"
		if resolved.Reference.Kind == "branch" {
			refspec = "refs/heads/" + resolved.Reference.Name
		} else if resolved.Reference.Kind == "tag" {
			refspec = "refs/tags/" + resolved.Reference.Name
		}
		if _, fallbackErr := g.run(ctx, staging, 5*time.Minute, "fetch", "--quiet", "--no-tags", "--depth", "1", repoURL, refspec); fallbackErr != nil {
			return newError(CodeAcquisitionFailed, "fetch pinned source failed", fallbackErr)
		}
	}
	head, headErr := g.run(ctx, staging, 30*time.Second, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if headErr != nil || strings.TrimSpace(head) != resolved.Commit {
		return newError(CodeReferenceChanged, "repository reference changed while acquiring; retry to pin the current commit", headErr)
	}
	return nil
}

func (g *gitTool) checkoutPinned(ctx context.Context, staging, commit string) error {
	if _, err := g.run(ctx, staging, 30*time.Second, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return newError(CodeReferenceChanged, "pinned commit is no longer available; retry to pin the current commit", err)
	}
	if _, err := g.run(ctx, staging, 2*time.Minute, "checkout", "--quiet", "--detach", "--force", commit); err != nil {
		return newError(CodeAcquisitionFailed, "checkout pinned commit failed", err)
	}
	head, err := g.run(ctx, staging, 30*time.Second, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) != commit {
		return newError(CodeReferenceChanged, "checked out source does not match the pinned commit", err)
	}
	return nil
}

func removeGitMetadata(root string) error {
	path := filepath.Join(root, ".git")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return newError(CodeAcquisitionFailed, "inspect checkout metadata failed", err)
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().IsRegular() {
		if err := os.RemoveAll(path); err != nil {
			return newError(CodeAcquisitionFailed, "remove checkout metadata failed", err)
		}
	}
	return nil
}
