package resources

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vrooli/binaryfetch"
)

func composeManagedWheelCatalog(ctx context.Context, step binaryfetch.ComposeStep, dest string) error {
	if !step.ModuleOnly || len(step.Wheels) == 0 {
		return fmt.Errorf("bounded wheel catalog requires a non-empty module-only wheel list")
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for index, wheel := range step.Wheels {
		parsed, _ := url.Parse(wheel.URL)
		base := filepath.Base(parsed.Path)
		if !strings.HasSuffix(strings.ToLower(base), ".whl") {
			return fmt.Errorf("wheel catalog entry %d URL must name a .whl archive", index)
		}
		stage := filepath.Join(dest, fmt.Sprintf(".wheel-%04d", index))
		target := binaryfetch.Target{
			Name: base, URL: wheel.URL, SHA256: wheel.SHA256, Archive: "zip",
			DownloadBytes: wheel.DownloadBytes, MaxExpandedBytes: wheel.MaxExpandedBytes,
			MaxEntries: wheel.MaxEntries, RejectArchiveLinks: true,
		}
		if err := binaryfetch.FetchTree(ctx, target, stage, nil); err != nil {
			return fmt.Errorf("acquire wheel %s: %w", base, err)
		}
		if err := mergeWheelModuleFiles(ctx, stage, dest); err != nil {
			return fmt.Errorf("install wheel %s: %w", base, err)
		}
		if err := os.RemoveAll(stage); err != nil {
			return err
		}
	}
	return nil
}

var (
	wheelLockRequirement = regexp.MustCompile(`^([A-Za-z0-9_.-]+)==([^\s\\]+)\s*\\?\s*$`)
	wheelLockHash        = regexp.MustCompile(`--hash=sha256:([a-fA-F0-9]{64})`)
)

// validateWheelCatalogLock requires an exact one-wheel-per-locked-project
// closure. A digest merely occurring somewhere in the lock is not enough: it
// must belong to the named project and pinned version in that lock.
func validateWheelCatalogLock(lock string, wheels []binaryfetch.WheelArtifact) error {
	type lockedPackage struct {
		version string
		hashes  map[string]struct{}
	}
	locked := map[string]lockedPackage{}
	current := ""
	for _, line := range strings.Split(lock, "\n") {
		if match := wheelLockRequirement.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			current = canonicalWheelName(match[1])
			if _, exists := locked[current]; exists {
				return fmt.Errorf("lockfile repeats package %q", match[1])
			}
			locked[current] = lockedPackage{version: match[2], hashes: map[string]struct{}{}}
			continue
		}
		if current == "" {
			continue
		}
		for _, match := range wheelLockHash.FindAllStringSubmatch(line, -1) {
			pkg := locked[current]
			pkg.hashes[strings.ToLower(match[1])] = struct{}{}
			locked[current] = pkg
		}
	}
	if len(locked) == 0 || len(wheels) != len(locked) {
		return fmt.Errorf("wheel catalog has %d artifacts for %d locked packages", len(wheels), len(locked))
	}
	seen := map[string]struct{}{}
	for index, wheel := range wheels {
		parsed, err := url.Parse(wheel.URL)
		if err != nil {
			return fmt.Errorf("wheel catalog entry %d URL: %w", index, err)
		}
		filename := filepath.Base(parsed.Path)
		if !strings.HasSuffix(strings.ToLower(filename), ".whl") {
			return fmt.Errorf("wheel catalog entry %d URL must name a .whl file", index)
		}
		parts := strings.Split(strings.TrimSuffix(filename, ".whl"), "-")
		if len(parts) < 5 {
			return fmt.Errorf("wheel catalog entry %d has invalid wheel filename %q", index, filename)
		}
		name, version := canonicalWheelName(parts[0]), parts[1]
		pkg, ok := locked[name]
		if !ok || pkg.version != version {
			return fmt.Errorf("wheel catalog entry %d %s does not match a pinned lock requirement", index, filename)
		}
		if _, duplicate := seen[name]; duplicate {
			return fmt.Errorf("wheel catalog repeats locked package %q", name)
		}
		if _, ok := pkg.hashes[strings.ToLower(wheel.SHA256)]; !ok {
			return fmt.Errorf("wheel catalog entry %d digest is not pinned for %s==%s", index, name, version)
		}
		seen[name] = struct{}{}
	}
	return nil
}

func canonicalWheelName(value string) string {
	value = strings.ToLower(value)
	value = strings.NewReplacer("_", "-", ".", "-").Replace(value)
	for strings.Contains(value, "--") {
		value = strings.ReplaceAll(value, "--", "-")
	}
	return strings.Trim(value, "-")
}

// mergeWheelModuleFiles implements the module-only subset of wheel installation:
// root, .data/purelib and .data/platlib files are merged into one site directory.
// Scripts and data-prefix installs are rejected or omitted rather than guessed.
func mergeWheelModuleFiles(ctx context.Context, root, dest string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("wheel materialization contains a symlink")
		}
		if entry.IsDir() {
			return nil
		}
		if len(parts) >= 3 && strings.HasSuffix(parts[0], ".data") {
			if parts[1] == "scripts" {
				return nil
			}
			if parts[1] == "data" && strings.Join(parts[2:], "/") == "share/man/man1/isympy.1" {
				// This sole data-scheme file in the pinned closure is SymPy's
				// optional command manual. Module-only runtimes do not install
				// command scripts or documentation; other data-scheme files may
				// be runtime assets and must be handled explicitly.
				return nil
			}
			if parts[1] != "purelib" && parts[1] != "platlib" {
				return fmt.Errorf("wheel has unsupported .data section %q", parts[1])
			}
			rel = filepath.Join(append([]string(nil), parts[2:]...)...)
		} else if len(parts) >= 2 && strings.HasSuffix(parts[0], ".data") {
			return nil
		}
		sourceInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if !sourceInfo.Mode().IsRegular() {
			return fmt.Errorf("wheel contains non-regular entry %q", rel)
		}
		destination := filepath.Join(dest, filepath.FromSlash(filepath.ToSlash(rel)))
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		if existingInfo, err := os.Lstat(destination); err == nil {
			if !existingInfo.Mode().IsRegular() {
				return fmt.Errorf("wheel file collision at %q", rel)
			}
			equal, compareErr := equalWheelFiles(ctx, path, destination)
			if compareErr != nil {
				return fmt.Errorf("compare colliding wheel file %q: %w", rel, compareErr)
			}
			if !equal {
				return fmt.Errorf("wheel file collision with different contents at %q", rel)
			}
			// Multiple CUDA wheels include the same empty `nvidia` namespace
			// marker. Accept an overlap only when the installed bytes match
			// exactly; conflicting package files still fail closed.
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(path, destination); err != nil {
			return err
		}
		return nil
	})
}

func equalWheelFiles(ctx context.Context, leftPath, rightPath string) (bool, error) {
	left, err := os.Open(leftPath)
	if err != nil {
		return false, err
	}
	defer left.Close()
	right, err := os.Open(rightPath)
	if err != nil {
		return false, err
	}
	defer right.Close()
	leftInfo, err := left.Stat()
	if err != nil {
		return false, err
	}
	rightInfo, err := right.Stat()
	if err != nil {
		return false, err
	}
	if leftInfo.Size() != rightInfo.Size() {
		return false, nil
	}
	const compareBufferSize = 32 * 1024
	leftBuffer, rightBuffer := make([]byte, compareBufferSize), make([]byte, compareBufferSize)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		leftN, leftErr := left.Read(leftBuffer)
		rightN, rightErr := right.Read(rightBuffer)
		if leftN != rightN || !bytes.Equal(leftBuffer[:leftN], rightBuffer[:rightN]) {
			return false, nil
		}
		if leftErr == io.EOF || rightErr == io.EOF {
			return leftErr == io.EOF && rightErr == io.EOF, nil
		}
		if leftErr != nil {
			return false, leftErr
		}
		if rightErr != nil {
			return false, rightErr
		}
	}
}
