// Package realkopia runs the installed kopia on a throwaway repository, for
// tests of what kopia itself does with the commands it gets.
package realkopia

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Runner passes the resource's commands to kopia. The resource itself needs the
// credential authority.
type Runner struct {
	// Repository is the folder that holds it.
	Repository string
	dir        string
}

// New skips the test where kopia is not installed.
func New(t *testing.T) Runner {
	t.Helper()
	return NewAt(t, "repo")
}

// NewAt uses a repository path relative to a new, test-owned volume. This lets
// recovery tests exercise an actual mounted bundle layout.
func NewAt(t *testing.T, relative string) Runner {
	t.Helper()
	if !filepath.IsLocal(relative) || relative == "." {
		t.Fatal("a test repository must be inside its temporary directory")
	}
	if _, err := exec.LookPath("kopia"); err != nil {
		t.Skip("kopia is not installed here")
	}
	dir := t.TempDir()
	k := Runner{Repository: filepath.Join(dir, relative), dir: dir}
	if err := os.MkdirAll(k.Repository, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := k.kopia(t.Context(), "repository", "create", "filesystem", "--path", k.Repository,
		"--cache-directory", filepath.Join(dir, "cache"), "--no-persist-credentials"); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k Runner) kopia(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "kopia", append([]string{
		"--config-file=" + filepath.Join(k.dir, "config"), "--log-dir=" + filepath.Join(k.dir, "log")}, args...)...)
	cmd.Env = append(os.Environ(), "KOPIA_PASSWORD=only-for-this-test", "KOPIA_CHECK_FOR_UPDATES=false")
	var problem bytes.Buffer
	cmd.Stderr = &problem
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("kopia %v: %w: %s", args, err, problem.String())
	}
	return out, nil
}

// Run is engine.CommandRunner.
func (k Runner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) >= 2 && args[0] == "repo" && args[1] == "inventory-filesystem" {
		if len(args) != 7 || args[4] != "--path" || args[5] != k.Repository || args[6] != "--json" {
			return nil, fmt.Errorf("inventory must use this test repository")
		}
		dir, err := os.MkdirTemp(k.dir, "inventory-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		reader := Runner{Repository: k.Repository, dir: dir}
		if _, err := reader.kopia(ctx, "repository", "connect", "filesystem", "--path", k.Repository,
			"--cache-directory", filepath.Join(dir, "cache"), "--readonly", "--no-persist-credentials"); err != nil {
			return nil, err
		}
		return reader.kopia(ctx, "snapshot", "list", "--all", "--json")
	}
	out := append([]string{}, args[:2]...)
	var at []string
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--repo":
			i++
		case "--path", "--snapshot", "--target":
			i++
			at = append(at, args[i])
		case "--everything":
			out = append(out, "--inherit=false", "--ignore-cache-dirs=false")
		default:
			out = append(out, args[i])
		}
	}
	if args[1] == "delete" {
		out = append(out, "--delete")
	}
	return k.kopia(ctx, append(out, at...)...)
}
