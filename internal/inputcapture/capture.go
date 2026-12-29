// Package inputcapture copies a validated set of compiler inputs byte-for-byte
// into an immutable temporary directory. It is dependency-neutral so build
// metadata owners and setup builders can share the same capture primitive.
package inputcapture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/retention"
	platform "github.com/vrooli/platform-go"
)

type Options struct {
	Root      string
	Paths     []string
	Files     []Input
	ParentDir string
}

// Input maps a validated relative file beneath SourceRoot to a validated
// relative destination beneath the snapshot root.
type Input struct {
	SourceRoot      string
	RelativePath    string
	DestinationPath string
}

type Snapshot struct {
	Dir   string
	Files int
	Bytes int64

	hold      *os.File
	unlock    func()
	closeHold sync.Once
}

func Capture(ctx context.Context, options Options) (*Snapshot, error) {
	root := strings.TrimSpace(options.Root)
	if root == "" {
		return nil, errors.New("input snapshot root is required")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve input snapshot root: %w", err)
	}
	paths := append([]string(nil), options.Paths...)
	files := append([]Input(nil), options.Files...)
	for _, relative := range paths {
		files = append(files, Input{SourceRoot: absoluteRoot, RelativePath: relative, DestinationPath: relative})
	}
	if len(files) == 0 {
		return nil, errors.New("input snapshot paths are required")
	}
	if options.ParentDir != "" {
		// The system temporary directory has its own cleanup owner.
		collectAbandoned(options.ParentDir, time.Now())
	}
	dir, err := os.MkdirTemp(options.ParentDir, retention.BuildSnapshotTemporaryPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("create the input snapshot directory: %w", err)
	}
	snapshot := &Snapshot{Dir: dir}
	marker := filepath.Join(dir, retention.BuildSnapshotTemporaryMarker)
	snapshot.hold, err = os.OpenFile(marker, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		_ = snapshot.Remove(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("register the temporary input snapshot: %w", err)
	}
	// The lock tells a later collector that this copy still has its producer.
	// Where it cannot be taken, the copy's age still protects it.
	if unlock, lockErr := platform.LockFile(snapshot.hold, true); lockErr == nil {
		snapshot.unlock = unlock
	}
	seen := make(map[string]Input, len(files))
	unique := make([]Input, 0, len(files))
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			_ = snapshot.Remove(context.WithoutCancel(ctx))
			return nil, err
		}
		if !filepath.IsLocal(file.RelativePath) || !filepath.IsLocal(file.DestinationPath) {
			_ = snapshot.Remove(context.WithoutCancel(ctx))
			return nil, fmt.Errorf("input snapshot path must be relative and local: %q -> %q", file.RelativePath, file.DestinationPath)
		}
		destination := filepath.Clean(file.DestinationPath)
		file.DestinationPath = destination
		if previous, exists := seen[destination]; exists {
			if filepath.Clean(previous.SourceRoot) == filepath.Clean(file.SourceRoot) && filepath.Clean(previous.RelativePath) == filepath.Clean(file.RelativePath) {
				continue
			}
			_ = snapshot.Remove(context.WithoutCancel(ctx))
			return nil, fmt.Errorf("conflicting input snapshot destination %s", destination)
		}
		seen[destination] = file
		sourceRoot := strings.TrimSpace(file.SourceRoot)
		if sourceRoot == "" {
			sourceRoot = absoluteRoot
		}
		sourceRoot, err = filepath.Abs(sourceRoot)
		if err != nil {
			_ = snapshot.Remove(context.WithoutCancel(ctx))
			return nil, fmt.Errorf("resolve input root for %s: %w", file.RelativePath, err)
		}
		file.SourceRoot = sourceRoot
		unique = append(unique, file)
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers > len(unique) {
		workers = len(unique)
	}
	type copyResult struct {
		err   error
		bytes int64
	}
	results := make([]copyResult, len(unique))
	jobs := make(chan int, len(unique))
	for i := range unique {
		jobs <- i
	}
	close(jobs)
	copyCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var copies sync.WaitGroup
	copies.Add(workers)
	for range workers {
		go func() {
			defer copies.Done()
			for index := range jobs {
				if err := copyCtx.Err(); err != nil {
					results[index].err = err
					continue
				}
				file := unique[index]
				results[index].bytes, results[index].err = copyInput(file.SourceRoot, dir, file.RelativePath, file.DestinationPath)
				if results[index].err != nil {
					cancel()
				}
			}
		}()
	}
	copies.Wait()
	for index, result := range results {
		if result.err != nil && !errors.Is(result.err, context.Canceled) {
			_ = snapshot.Remove(context.WithoutCancel(ctx))
			return nil, fmt.Errorf("capture compiler input %s: %w", unique[index].RelativePath, result.err)
		}
		snapshot.Bytes += result.bytes
	}
	if err := copyCtx.Err(); err != nil {
		_ = snapshot.Remove(context.WithoutCancel(ctx))
		return nil, err
	}
	snapshot.Files = len(unique)
	return snapshot, nil
}

// Remove removes the copy, also one that was made read-only.
func (s *Snapshot) Remove(context.Context) error {
	if s == nil || s.Dir == "" {
		return nil
	}
	return removeSnapshot(s.Dir, s.release)
}

func (s *Snapshot) release() {
	if s.hold == nil {
		return
	}
	s.closeHold.Do(func() {
		if s.unlock != nil {
			s.unlock()
		}
		_ = s.hold.Close()
	})
}

func (s *Snapshot) HasActiveDeclaration() bool {
	if s == nil || s.hold == nil {
		return false
	}
	_, err := s.hold.Stat()
	return err == nil
}

func copyInput(root, snapshotDir, relative, destinationRelative string) (int64, error) {
	if !filepath.IsLocal(relative) {
		return 0, fmt.Errorf("compiler input %q escapes the build root", relative)
	}
	source := filepath.Join(root, relative)
	info, err := os.Lstat(source)
	if err != nil {
		return 0, fmt.Errorf("inspect compiler input %s: %w", relative, err)
	}
	if info.IsDir() {
		return 0, fmt.Errorf("compiler input %s is a directory", relative)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := os.Stat(source)
		if err != nil {
			return 0, fmt.Errorf("resolve compiler input %s: %w", relative, err)
		}
		if resolved.IsDir() {
			return 0, fmt.Errorf("compiler input %s is a directory link", relative)
		}
	}
	target := filepath.Join(snapshotDir, destinationRelative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, fmt.Errorf("prepare %s in the input snapshot: %w", destinationRelative, err)
	}
	mode := os.FileMode(0o644)
	if info.Mode().Perm()&0o111 != 0 {
		mode = 0o755
	}
	in, err := os.Open(source)
	if err != nil {
		return 0, fmt.Errorf("read compiler input %s: %w", relative, err)
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return 0, fmt.Errorf("write %s into the input snapshot: %w", destinationRelative, err)
	}
	n, copyErr := io.Copy(out, in)
	if copyErr != nil {
		_ = out.Close()
		return 0, fmt.Errorf("copy compiler input %s: %w", relative, copyErr)
	}
	if err := out.Close(); err != nil {
		return 0, fmt.Errorf("close the snapshot copy of %s: %w", relative, err)
	}
	return n, nil
}
