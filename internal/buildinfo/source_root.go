package buildinfo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ResolveSourceRoot returns the repository root used for source fingerprinting.
func ResolveSourceRoot() (string, error) {
	for _, key := range []string{SourceRootEnvVar, SourceRootFallbackEnvVar} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return filepath.Clean(value), nil
		}
	}

	if cwd, err := os.Getwd(); err == nil {
		if root, ok := findModuleRoot(cwd); ok {
			return root, nil
		}
	}

	executable, err := executablePathFn()
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	if root, ok := findModuleRoot(filepath.Dir(executable)); ok {
		return root, nil
	}

	if home, homeErr := homeDirFn(); homeErr == nil {
		if root, ok := readSourceRootPointer(home); ok {
			return root, nil
		}

		// Local development installs historically did not write the source
		// pointer. Make the bootstrap path forgiving, while requiring strong
		// repository identity so a random Go module in the home directory is
		// never selected as Vrooli's source root.
		if root, ok := findVrooliSourceRootFromHome(home); ok {
			return root, nil
		}
	}

	return "", errors.New("unable to resolve source root")
}

const (
	vrooliModulePath       = "github.com/vrooli/vrooli"
	maxHomeDiscoveryDepth  = 4
	sourceRootMainFilePath = "cmd/vrooli/main.go"
)

// findVrooliSourceRootFromHome finds an existing checkout below the invoking
// user's home directory. This is intentionally bounded and identity-checked:
// it provides a useful bootstrap fallback without searching arbitrary mounts
// or accepting an unrelated Go repository.
func findVrooliSourceRootFromHome(home string) (string, bool) {
	home = filepath.Clean(strings.TrimSpace(home))
	if home == "" || home == "." {
		return "", false
	}

	var found string
	err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry == nil {
			return nil
		}

		rel, relErr := filepath.Rel(home, path)
		if relErr != nil {
			return nil
		}
		depth := 0
		if rel != "." {
			depth = strings.Count(filepath.ToSlash(rel), "/") + 1
		}
		if depth > maxHomeDiscoveryDepth {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if rel != "." && entry.IsDir() {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "go" {
				return filepath.SkipDir
			}
		}
		if entry.IsDir() && isVrooliSourceRoot(path) {
			found = filepath.Clean(path)
			return errSourceRootFound
		}
		return nil
	})
	if err != nil && !errors.Is(err, errSourceRootFound) {
		return "", false
	}
	return found, found != ""
}

var errSourceRootFound = errors.New("source root found")

func isVrooliSourceRoot(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	moduleLine := "module " + vrooliModulePath
	moduleFound := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == moduleLine {
			moduleFound = true
			break
		}
	}
	if !moduleFound {
		return false
	}
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(sourceRootMainFilePath)))
	return err == nil && !info.IsDir()
}

func findModuleRoot(start string) (string, bool) {
	dir := filepath.Clean(start)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
