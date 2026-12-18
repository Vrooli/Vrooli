// Package releasedesk drafts pull-request and release text for the net change
// between two refs. It reads Git objects by commit ID only, keeps operator
// work in a revisioned desk document, runs explicit text-only AI jobs on the
// shared advisory job store, and never mutates the repository except through
// the separately authorized release-file writer in the API package.
package releasedesk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// ErrRefused marks a Git invocation the release desk will not run because it
// is not a pure read.
var ErrRefused = errors.New("release desk refuses non-read git command")

// GitReader is the only path from the release desk to Git. Implementations
// must call ReadOnly before executing anything.
type GitReader interface {
	Read(ctx context.Context, repoDir string, stdin []byte, limit int, args ...string) ([]byte, error)
}

// The desk admits only the command options used by its object reader.
var releaseReadOptions = map[string][]string{
	"rev-parse":  {"--verify", "--quiet"},
	"merge-base": {"--is-ancestor"},
	"diff":       {"--raw", "--name-only", "--numstat", "-z", "-M", "--no-abbrev", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-color", "--submodule=short", "--"},
	"rev-list":   {"--count"},
	"describe":   {"--tags", "--abbrev=0", "--match"},
	"log":        {"--no-color", "--no-merges", "--no-renames", "--name-only", "-z"},
	"ls-tree":    {"-r", "-z", "-l", "--full-tree"},
	"cat-file":   {"--batch"},
}

func ReadOnly(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: empty command", ErrRefused)
	}
	sub := args[0]
	options, allowed := releaseReadOptions[sub]
	if !allowed {
		return fmt.Errorf("%w: unsupported command %q", ErrRefused, sub)
	}
	for _, arg := range args[1:] {
		if !strings.HasPrefix(arg, "-") || slices.Contains(options, arg) {
			continue
		}
		if sub == "log" {
			if strings.HasPrefix(arg, "--format=") {
				continue
			}
			if value, ok := strings.CutPrefix(arg, "--max-count="); ok {
				if _, err := strconv.ParseUint(value, 10, 32); err == nil {
					continue
				}
			}
		}
		return fmt.Errorf("%w: unsupported %s option %q", ErrRefused, sub, arg)
	}
	return nil
}

// ExecReader runs the real git binary after ReadOnly admits the command.
// Optional locks are disabled, external diff and text conversion programs are
// never invoked, and output is bounded.
type ExecReader struct {
	GitPath string
	// Observe, when set, receives every admitted argv (tests use it to prove
	// the exact command set).
	Observe func(args []string)
}

func (r ExecReader) Read(ctx context.Context, repoDir string, stdin []byte, limit int, args ...string) ([]byte, error) {
	if err := ReadOnly(args); err != nil {
		return nil, err
	}
	if r.Observe != nil {
		r.Observe(append([]string(nil), args...))
	}
	bin := strings.TrimSpace(r.GitPath)
	if bin == "" {
		bin = "git"
	}
	full := append([]string{"--no-optional-locks", "-C", repoDir}, args...)
	cmd := exec.CommandContext(ctx, bin, full...)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out := &boundedBuffer{limit: limit}
	var stderr boundedBuffer
	stderr.limit = 16 << 10
	cmd.Stdout, cmd.Stderr = out, &stderr
	if err := cmd.Run(); err != nil {
		if out.exceeded {
			return nil, fmt.Errorf("git %s output exceeded %d bytes", args[0], limit)
		}
		return nil, &GitError{Args: args, Stderr: strings.TrimSpace(stderr.buffer.String()), Err: err}
	}
	if out.exceeded {
		return nil, fmt.Errorf("git %s output exceeded %d bytes", args[0], limit)
	}
	return out.buffer.Bytes(), nil
}

// GitError keeps the failing subcommand and Git's own message.
type GitError struct {
	Args       []string
	Stderr     string
	Err        error
	ExitStatus int
}

func (e *GitError) Error() string {
	name := ""
	if len(e.Args) > 0 {
		name = e.Args[0]
	}
	if e.Stderr != "" {
		return fmt.Sprintf("git %s failed: %s", name, e.Stderr)
	}
	return fmt.Sprintf("git %s failed: %v", name, e.Err)
}

func (e *GitError) Unwrap() error { return e.Err }

// ExitCode returns Git's exit status when available.
func (e *GitError) ExitCode() int {
	if e.ExitStatus != 0 {
		return e.ExitStatus
	}
	var exit *exec.ExitError
	if errors.As(e.Err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

type boundedBuffer struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.limit > 0 && b.buffer.Len()+len(p) > b.limit {
		b.exceeded = true
		remaining := b.limit - b.buffer.Len()
		if remaining > 0 {
			b.buffer.Write(p[:remaining])
		}
		return remaining, io.ErrShortWrite
	}
	return b.buffer.Write(p)
}
