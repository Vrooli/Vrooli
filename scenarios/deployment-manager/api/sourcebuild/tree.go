package sourcebuild

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxTreeFiles     = 100000
	maxManifestBytes = 1 << 20
)

type treeInfo struct {
	ScenarioRoot          string
	ScenarioVersion       string
	ContentManifestSHA256 string
	ScenarioTreeSHA256    string
	FileCount             int
}

// inspectTree validates the pinned checkout without trusting its metadata.
// Nested repositories, submodules, escaping symlinks, special files and
// version/scenario mismatches are refused before any build command runs.
func inspectTree(root, scenario, requestedVersion string) (treeInfo, error) {
	root = filepath.Clean(root)
	scenarioRoot := "scenarios/" + scenario
	manifestRel := scenarioRoot + "/.vrooli/service.json"
	lines := make([]string, 0, 256)
	scenarioLines := make([]string, 0, 64)
	fileCount := 0
	foundManifest := false

	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return newError(CodeUnsafeSource, "pinned source tree cannot be read", walkErr)
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return newError(CodeUnsafeSource, "pinned source path cannot be resolved", err)
		}
		if rel == "." {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if strings.ContainsAny(slash, "\n\r\t") {
			return newError(CodeUnsafeSource, "pinned source contains an unsafe file name", nil)
		}
		if entry.Name() == ".git" {
			return newError(CodeUnsafeSource, "pinned source contains a nested repository", nil)
		}
		if entry.Name() == ".gitmodules" {
			return newError(CodeUnsafeSource, "pinned source declares submodules or nested repositories", nil)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(current)
			if err != nil {
				return newError(CodeUnsafeSource, "pinned source contains an unreadable symlink", err)
			}
			if filepath.IsAbs(target) {
				return newError(CodeUnsafeSource, "pinned source contains an absolute symlink", nil)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(current), target))
			if !isWithinRoot(root, resolved) {
				return newError(CodeUnsafeSource, "pinned source contains a symlink escaping the repository", nil)
			}
			line := "L\t" + slash + "\t" + target + "\n"
			lines = append(lines, line)
			if strings.HasPrefix(slash, scenarioRoot+"/") {
				scenarioLines = append(scenarioLines, line)
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return newError(CodeUnsafeSource, "pinned source contains a special file", nil)
		}
		fileCount++
		if fileCount > maxTreeFiles {
			return newError(CodeUnsafeSource, "pinned source exceeds the supported file limit", nil)
		}
		digest, err := hashRegularFile(current)
		if err != nil {
			return newError(CodeUnsafeSource, "pinned source file cannot be read", err)
		}
		line := slash + "\t" + digest + "\n"
		lines = append(lines, line)
		if strings.HasPrefix(slash, scenarioRoot+"/") {
			scenarioLines = append(scenarioLines, line)
		}
		if slash == manifestRel {
			foundManifest = true
		}
		return nil
	})
	if err != nil {
		if typed, ok := err.(*Error); ok {
			return treeInfo{}, typed
		}
		return treeInfo{}, newError(CodeUnsafeSource, "pinned source tree is unsafe", err)
	}
	if !foundManifest {
		return treeInfo{}, newError(CodeInvalidRequest, fmt.Sprintf("pinned source has no scenario %q manifest at %s", scenario, manifestRel), nil)
	}
	manifest, err := readScenarioManifest(filepath.Join(root, filepath.FromSlash(manifestRel)))
	if err != nil {
		return treeInfo{}, err
	}
	manifestVersion := strings.TrimSpace(manifest.Version)
	if manifestVersion != "" {
		if len(manifestVersion) > 64 || !versionPattern.MatchString(manifestVersion) {
			return treeInfo{}, newError(CodeInvalidRequest, "pinned scenario manifest version is not an exact semantic version", nil)
		}
		if requestedVersion != "" && manifestVersion != requestedVersion {
			return treeInfo{}, newError(CodeInvalidRequest, fmt.Sprintf("requested version %q does not match the pinned scenario version %q", requestedVersion, manifestVersion), nil)
		}
	} else if requestedVersion == "" {
		return treeInfo{}, newError(CodeInvalidRequest, "pinned scenario manifest does not declare an exact version; enter an exact version to continue", nil)
	} else {
		// Older repositories may have a manifest without a version. An explicit
		// exact request is still checked and pinned in the review digest.
		manifestVersion = requestedVersion
	}
	if manifest.Service.Name != "" && manifest.Service.Name != scenario {
		return treeInfo{}, newError(CodeInvalidRequest, fmt.Sprintf("pinned scenario manifest identifies %q, not %q", manifest.Service.Name, scenario), nil)
	}
	sort.Strings(lines)
	sort.Strings(scenarioLines)
	return treeInfo{
		ScenarioRoot:          scenarioRoot,
		ScenarioVersion:       manifestVersion,
		ContentManifestSHA256: digestLines(lines),
		ScenarioTreeSHA256:    digestLines(scenarioLines),
		FileCount:             fileCount,
	}, nil
}

type scenarioManifest struct {
	Version string `json:"version"`
	Service struct {
		Name string `json:"name"`
	} `json:"service"`
}

func readScenarioManifest(path string) (scenarioManifest, error) {
	var manifest scenarioManifest
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxManifestBytes {
		return manifest, newError(CodeUnsafeSource, "pinned scenario manifest is not a regular bounded file", err)
	}
	file, err := os.Open(path)
	if err != nil {
		return manifest, newError(CodeUnsafeSource, "pinned scenario manifest cannot be read", err)
	}
	defer file.Close()
	if err := json.NewDecoder(io.LimitReader(file, maxManifestBytes)).Decode(&manifest); err != nil {
		return manifest, newError(CodeUnsafeSource, "pinned scenario manifest is not valid JSON", err)
	}
	return manifest, nil
}

func hashRegularFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func digestLines(sorted []string) string {
	h := sha256.New()
	for _, line := range sorted {
		_, _ = io.WriteString(h, line)
	}
	return hex.EncodeToString(h.Sum(nil))
}
