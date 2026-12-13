// Package buildsnapshot resolves a worktree's declared compiler inputs and
// delegates their byte-for-byte capture to the dependency-neutral inputcapture
// primitive.
package buildsnapshot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/inputcapture"
)

type Options struct {
	Root      string
	Targets   []string
	ParentDir string
}

type Snapshot struct {
	Dir   string
	Files int
	Bytes int64

	inner *inputcapture.Snapshot
}

func Create(ctx context.Context, options Options) (*Snapshot, error) {
	root := strings.TrimSpace(options.Root)
	if root == "" {
		return nil, errors.New("build snapshot root is required")
	}
	paths, err := buildinfo.CompilerInputPaths(root, options.Targets...)
	if err != nil {
		return nil, fmt.Errorf("enumerate compiler inputs: %w", err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no compiler inputs under %s", strings.Join(options.Targets, ", "))
	}
	inner, err := inputcapture.Capture(ctx, inputcapture.Options{Root: root, Paths: paths, ParentDir: options.ParentDir})
	if err != nil {
		return nil, err
	}
	return &Snapshot{Dir: inner.Dir, Files: inner.Files, Bytes: inner.Bytes, inner: inner}, nil
}

func (s *Snapshot) Remove(ctx context.Context) error {
	if s == nil {
		return nil
	}
	return s.inner.Remove(ctx)
}

func (s *Snapshot) HasActiveDeclaration() bool {
	return s != nil && s.inner != nil && s.inner.HasActiveDeclaration()
}
