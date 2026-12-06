package resources

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/envkit-go"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

//nolint:gocyclo // managed artifact composition preserves archive, binary, checksum, and filesystem outcomes.
func composeManagedServiceArtifact(ctx context.Context, target binaryfetch.AcquisitionTarget, resourceRoot, artifactRoot string) error {
	return composeManagedServiceArtifactCached(ctx, target, resourceRoot, artifactRoot, nil)
}

func composeManagedServiceArtifactCached(ctx context.Context, target binaryfetch.AcquisitionTarget, resourceRoot, artifactRoot string, cache *composeStepCache) error {
	if err := os.RemoveAll(artifactRoot); err != nil {
		return err
	}
	if err := os.MkdirAll(artifactRoot, tuning.PermDir); err != nil {
		return err
	}
	for index, step := range target.Compose {
		step.Kind = strings.ToLower(strings.TrimSpace(step.Kind))
		if err := step.Validate(); err != nil {
			return fmt.Errorf("compose step %d (%s): %w", index, step.Role, err)
		}
		dest := filepath.Clean(filepath.Join(artifactRoot, filepath.FromSlash(step.Dest)))
		if dest != artifactRoot && !strings.HasPrefix(dest, artifactRoot+string(filepath.Separator)) {
			return fmt.Errorf("compose step %d destination escapes artifact root", index)
		}
		build := func(destination string) error { return composeManagedServiceStep(ctx, step, resourceRoot, destination) }
		if (step.Kind == "url" || step.Kind == "python-wheels") && cache != nil && dest != artifactRoot {
			if err := cache.stage(ctx, step, resourceRoot, dest, build); err != nil {
				return err
			}
		} else {
			offline, _ := ctx.Value(offlineComposeKey{}).(bool)
			if offline && step.Kind != "local" {
				return fmt.Errorf("offline compose cannot acquire uncached/overlay step %q", step.Role)
			}
			if err := build(dest); err != nil {
				return err
			}
		}

	}
	platformOS := runtime.GOOS
	if platformOS == string(hostreqspec.PlatformDarwin) {
		platformOS = "macos"
	}
	return writeManagedComposeManifest(ctx, target, artifactRoot, platformOS+"-"+runtime.GOARCH, resourceRoot)
}

// PythonWheelsCommand builds the governed wheel-only installation command for
// a composed resource target. Release staging and runtime acquisition share
// this path so index, hash, and source-distribution policy cannot drift.
func PythonWheelsCommand(ctx context.Context, step binaryfetch.ComposeStep, dest, lockfile, platform string) (*exec.Cmd, error) {
	// The lock is the complete resolved closure. Installing without dependency
	// re-resolution is important here: it prevents a package metadata edge from
	// reintroducing an unqualified source distribution after the lock has
	// selected a replacement wheel (Kokoro uses pyopenjtalk-plus for Linux).
	args := []string{"pip", "install", "--no-deps", "--target", dest, "--requirement", lockfile, "--python-version", "3.12", "--python-platform", platform}
	if !step.AllowSDists {
		args = append(args, "--only-binary", ":all:")
	}
	if index := strings.TrimSpace(step.IndexURL); index != "" {
		args = append(args, "--index-url", index)
	}
	for _, index := range step.ExtraIndexURLs {
		args = append(args, "--extra-index-url", strings.TrimSpace(index))
	}
	// A CUDA wheel index and PyPI both publish packages such as torch. The
	// default first-index strategy can reject a lock containing a local CUDA
	// version after it sees the PyPI project page. The lock carries hashes, so
	// considering all declared indexes is deterministic and still refuses any
	// byte not present in that lock.
	if strings.TrimSpace(step.IndexURL) != "" && len(step.ExtraIndexURLs) > 0 {
		args = append(args, "--index-strategy", "unsafe-best-match")
	}
	data, err := os.ReadFile(lockfile)
	if err != nil {
		return nil, fmt.Errorf("read python wheel lockfile: %w", err)
	}
	hashed := strings.Contains(string(data), "--hash=sha256:")
	if (strings.TrimSpace(step.IndexURL) != "" || len(step.ExtraIndexURLs) > 0) && !hashed {
		return nil, fmt.Errorf("python-wheels index requires a hash-pinned lockfile")
	}
	if hashed {
		args = append(args, "--require-hashes")
	}
	return shell.NewCommandContext(ctx, "uv", args...), nil
}

func copyManagedComposeSource(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("local compose source must be a file")
	}
	if err := os.MkdirAll(filepath.Dir(destination), tuning.PermDir); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, tuning.PermFile)
	if err != nil {
		return err
	}
	defer output.Close()
	if _, err := io.Copy(output, input); err != nil {
		return err
	}
	return output.Close()
}

func copyManagedComposeSourceBounded(source, destination string, maxBytes int64) error {
	return copyManagedComposeSourceBoundedContext(context.Background(), filepath.Dir(source), filepath.Base(source), destination, maxBytes)
}

func copyManagedComposeSourceBoundedContext(ctx context.Context, resourceRoot, sourceRel, destination string, maxBytes int64) error {
	if maxBytes <= 0 {
		return fmt.Errorf("local compose source requires a positive byte ceiling")
	}
	// Resolve the trusted resource root once, then reject links in every path
	// component below it. Ancestors outside this boundary may use platform links.
	rootAbs, err := filepath.Abs(resourceRoot)
	if err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(sourceRel)))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("local compose source escapes resource root")
	}
	current := root
	for _, component := range strings.Split(rel, string(filepath.Separator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			return statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("local compose source path contains symlink %q", current)
		}
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("local compose source must be a regular file")
	}
	if info.Size() > maxBytes {
		return fmt.Errorf("local compose source size %d exceeds declared ceiling %d", info.Size(), maxBytes)
	}
	input, err := os.Open(abs)
	if err != nil {
		return err
	}
	defer input.Close()
	opened, err := input.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return fmt.Errorf("local compose source changed while opening")
	}
	if err := os.MkdirAll(filepath.Dir(destination), tuning.PermDir); err != nil {
		return err
	}
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermFile)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		_ = output.Close()
		if !complete {
			_ = os.Remove(destination)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	written, err := io.Copy(output, io.LimitReader(&managedUpdateContextReader{ctx: ctx, reader: input}, maxBytes))
	if err != nil {
		return err
	}
	if written == maxBytes {
		var probe [1]byte
		n, readErr := (&managedUpdateContextReader{ctx: ctx, reader: input}).Read(probe[:])
		if n > 0 {
			return fmt.Errorf("local compose source exceeded declared byte ceiling %d", maxBytes)
		}
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
	}
	if err := output.Sync(); err != nil {
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	complete = true
	return nil
}

func flattenManagedComposePrefix(root, prefix string) error {
	prefixPath := filepath.Join(root, filepath.FromSlash(prefix))
	info, err := os.Stat(prefixPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("compose archive root %q is not a directory", prefix)
	}
	flat := root + ".flat"
	if err := os.Rename(root, flat); err != nil { //nolint:forbidigo // intentional directory flattening
		return err
	}
	if err := os.MkdirAll(root, tuning.PermDir); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(flat, filepath.FromSlash(prefix)))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.Rename(filepath.Join(flat, filepath.FromSlash(prefix), entry.Name()), filepath.Join(root, entry.Name())); err != nil { //nolint:forbidigo // intentional directory flattening
			return err
		}
	}
	return os.RemoveAll(flat)
}

func composeManagedServiceStep(ctx context.Context, step binaryfetch.ComposeStep, resourceRoot, dest string) error {
	switch strings.ToLower(strings.TrimSpace(step.Kind)) {
	case "url":
		if err := binaryfetch.FetchTree(ctx, step.ArchiveTarget(), dest, nil); err != nil {
			return err
		}
		if step.BinPath != "" {
			if err := flattenManagedComposePrefix(dest, step.BinPath); err != nil {
				return err
			}
		}
	case "python-wheels":
		if len(step.Wheels) > 0 {
			lockfile := filepath.Join(resourceRoot, filepath.FromSlash(step.Lockfile))
			lock, err := os.ReadFile(lockfile)
			if err != nil {
				return fmt.Errorf("read wheel catalog lock: %w", err)
			}
			if err := validateWheelCatalogLock(string(lock), step.Wheels); err != nil {
				return err
			}
			return composeManagedWheelCatalog(ctx, step, dest)
		}
		lockfile := filepath.Join(resourceRoot, filepath.FromSlash(step.Lockfile))
		if err := os.MkdirAll(dest, tuning.PermDir); err != nil {
			return err
		}
		arch := runtime.GOARCH
		if arch == "amd64" {
			arch = "x86_64"
		}
		if arch == "arm64" {
			arch = "aarch64"
		}
		platform := arch + "-unknown-linux-gnu"
		if runtime.GOOS == string(hostreqspec.PlatformDarwin) {
			platform = arch + "-apple-darwin"
		}
		if runtime.GOOS == string(hostreqspec.PlatformWindows) {
			platform = arch + "-pc-windows-msvc"
		}
		command, err := PythonWheelsCommand(ctx, step, dest, lockfile, platform)
		if err != nil {
			return err
		}
		command.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.Resource, envkit.Env{"UV_NO_PROGRESS=1"})
		if output, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("uv wheel resolution failed: %w: %s (command: %s)", err, strings.TrimSpace(string(output)), strings.Join(command.Args, " "))
		}
		return FinalizePythonWheels(step, dest)
	case "local":
		source := filepath.Join(resourceRoot, filepath.FromSlash(step.Source))
		copy := copyManagedComposeSource
		if step.MaxExpandedBytes > 0 {
			copy = func(_, dst string) error {
				return copyManagedComposeSourceBoundedContext(ctx, resourceRoot, step.Source, dst, step.MaxExpandedBytes)
			}
		}
		if err := copy(source, dest); err != nil {
			return fmt.Errorf("copy local compose source %q: %w", step.Source, err)
		}
	default:
		return fmt.Errorf("unsupported compose step kind %q", step.Kind)
	}
	return nil
}
