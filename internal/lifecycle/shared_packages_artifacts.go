package lifecycle

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/packagegov"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

func sharedPackageArtifactSelectionDigest(home, packageName string) (string, error) {
	if strings.TrimSpace(home) == "" {
		return "missing-runtime-home", nil
	}
	artifactRoot := os.Getenv("VROOLI_RCL_ARTIFACT_ROOT")
	selectionName := "current.json"
	if packageName == protoArtifactSelection {
		artifactRoot = os.Getenv(protoArtifactRootEnv)
		if strings.TrimSpace(artifactRoot) == "" {
			artifactRoot = protogen.DefaultArtifactRoot(home)
		}
		selectionName = "active.json"
	}
	if strings.TrimSpace(artifactRoot) == "" {
		artifacts, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyArtifacts)
		if err != nil {
			return "", fmt.Errorf("resolve runtime-home artifacts entry: %w", err)
		}
		artifactRoot = filepath.Join(artifacts, "react-component-library")
	}
	selectionPath := filepath.Join(artifactRoot, selectionName)
	data, err := os.ReadFile(selectionPath)
	if errors.Is(err, os.ErrNotExist) {
		return "missing-selection", nil
	}
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(append([]byte(packageName+"\x00"), data...))
	return fmt.Sprintf("sha256:%x", hash[:]), nil
}

func sharedPackageInputMatch(root, filePath string, inputs, ignores []string) bool {
	rel, err := filepath.Rel(root, filePath)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	for _, pattern := range ignores {
		if ok, _ := filepath.Match(filepath.ToSlash(pattern), rel); ok {
			return false
		}
	}
	for _, pattern := range inputs {
		if ok, _ := filepath.Match(filepath.ToSlash(pattern), rel); ok {
			return true
		}
		if strings.HasSuffix(filepath.ToSlash(pattern), "/**") && strings.HasPrefix(rel, strings.TrimSuffix(filepath.ToSlash(pattern), "**")) {
			return true
		}
	}
	return false
}

// sharedPackageStampVersion invalidates every recorded stamp when the meaning
// of the digest changes. Bump it alongside any change to what is hashed.
const sharedPackageStampVersion = 2

// sharedPackageStamp records which sources produced a package's outputs.
type sharedPackageStamp struct {
	Version int    `json:"version"`
	Package string `json:"package"`
	Command string `json:"command"`
	// SourceDigest identifies the inputs that produced the outputs.
	SourceDigest string `json:"source_digest"`
	// OutputsDigest identifies the *set* of files produced — paths only, not
	// content. Generators publish by mirroring a staging tree, which deletes
	// target files the staging tree lacks, so a partial or interrupted publish
	// can silently drop outputs. Without this, unchanged sources would report
	// fresh forever and the gap would never heal. Hashing paths rather than
	// bytes keeps the check cheap on a large generated tree.
	OutputsDigest string `json:"outputs_digest"`
	// OutputContentDigest is the digest consumed by downstream freshness keys.
	// OutputContentDigestVersion lets consumers reject older digest semantics
	// without invalidating the generator's source/output freshness stamp.
	OutputContentDigest        string `json:"output_content_digest,omitempty"`
	OutputContentDigestVersion int    `json:"output_content_digest_version,omitempty"`
	// OutputsStatDigest lets consumers validate the full declared output set
	// with metadata-only probes.
	OutputsStatDigest    string                         `json:"outputs_stat_digest,omitempty"`
	OutputPatternsDigest string                         `json:"output_patterns_digest,omitempty"`
	OutputFiles          []string                       `json:"output_files,omitempty"`
	OutputDirectories    []sharedPackageOutputDirectory `json:"output_directories,omitempty"`
	RecordedAt           string                         `json:"recorded_at"`
}

type sharedPackageOutputDirectory struct {
	Rel     string `json:"rel"`
	Size    int64  `json:"size"`
	MTimeNS int64  `json:"mtime_ns"`
}

// sharedPackageStampPath locates the stamp for one package command. The file
// name is a digest rather than the package name because package names carry
// characters ("@", "/") that are not portable in a path. Returns "" when no
// runtime home is available.
func sharedPackageStampPath(home, root, commandName string) (string, error) {
	if strings.TrimSpace(home) == "" {
		return "", nil
	}
	// home is the user's home directory; the runtime home lives beneath it and
	// its layout is owned by the repo contract, not by this file.
	cacheDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyCache)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(filepath.ToSlash(canonical) + "\x00" + commandName))
	return filepath.Join(cacheDir, "shared-packages", fmt.Sprintf("%x.json", key[:16])), nil
}

// readSharedPackageStamp reads a stamp. A missing or unreadable stamp is not
// an error: it simply means the package must be regenerated.
func readSharedPackageStamp(stampPath string) (sharedPackageStamp, bool, error) {
	data, err := os.ReadFile(stampPath)
	if errors.Is(err, os.ErrNotExist) {
		return sharedPackageStamp{}, false, nil
	}
	if err != nil {
		return sharedPackageStamp{}, false, err
	}
	var stamp sharedPackageStamp
	if err := json.Unmarshal(data, &stamp); err != nil {
		// A corrupt stamp must never be load-bearing; regenerate instead.
		return sharedPackageStamp{}, false, nil
	}
	return stamp, true, nil
}

// recordSharedPackageStamp captures the current source digest for a command
// that has just produced its declared outputs.
func recordSharedPackageStamp(home string, dependency sharedPackageDependency, command packagegov.CommandSpec) error {
	digest, err := sharedPackageSourceDigestWithHome(home, dependency.Root, command.Outputs, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
	if err != nil {
		return fmt.Errorf("hash sources: %w", err)
	}
	return recordSharedPackageStampForDigest(home, dependency, command, digest)
}

func recordSharedPackageStampForDigest(home string, dependency sharedPackageDependency, command packagegov.CommandSpec, digest string) error {
	stampPath, err := sharedPackageStampPath(home, dependency.Root, command.Name)
	if err != nil {
		return err
	}
	if stampPath == "" {
		return fmt.Errorf("no runtime home is configured, so freshness cannot be cached")
	}
	outputs, err := declaredOutputFiles(dependency.Root, command.Outputs)
	if err != nil {
		return fmt.Errorf("list outputs: %w", err)
	}
	consumedOutputs := sharedPackageConsumedOutputFiles(dependency.Root, outputs)
	outputContentDigest, err := sharedPackageOutputsContentDigest(dependency.Root, consumedOutputs)
	if err != nil {
		return fmt.Errorf("hash consumed outputs: %w", err)
	}
	outputStatDigest, err := sharedPackageOutputsStatDigest(dependency.Root, outputs)
	if err != nil {
		return fmt.Errorf("stat outputs: %w", err)
	}
	outputFiles, outputDirectories, err := sharedPackageOutputSnapshot(dependency.Root, outputs)
	if err != nil {
		return fmt.Errorf("snapshot outputs: %w", err)
	}
	return writeSharedPackageStampWithSnapshot(
		stampPath,
		dependency.Name,
		command.Name,
		digest,
		sharedPackageOutputsListDigest(dependency.Root, outputs),
		outputContentDigest,
		sharedPackageOutputContentDigestVersion,
		outputStatDigest,
		sharedPackageOutputPatternsDigest(command.Outputs),
		outputFiles,
		outputDirectories,
	)
}

// writeSharedPackageStamp records the sources that produced the current
// outputs. It is written only after a command succeeds and its outputs are
// confirmed present.
func writeSharedPackageStamp(stampPath, packageName, commandName, digest, outputsDigest string) error {
	return writeSharedPackageStampWithSnapshot(stampPath, packageName, commandName, digest, outputsDigest, "", 0, "", "", nil, nil)
}

func writeSharedPackageStampWithSnapshot(stampPath, packageName, commandName, digest, outputsDigest, outputContentDigest string, outputContentDigestVersion int, outputsStatDigest, outputPatternsDigest string, outputFiles []string, outputDirectories []sharedPackageOutputDirectory) error {
	if stampPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(stampPath), tuning.PermDir); err != nil {
		return err
	}
	data, err := json.Marshal(sharedPackageStamp{
		Version:                    sharedPackageStampVersion,
		Package:                    packageName,
		Command:                    commandName,
		SourceDigest:               digest,
		OutputsDigest:              outputsDigest,
		OutputContentDigest:        outputContentDigest,
		OutputContentDigestVersion: outputContentDigestVersion,
		OutputsStatDigest:          outputsStatDigest,
		OutputPatternsDigest:       outputPatternsDigest,
		OutputFiles:                outputFiles,
		OutputDirectories:          outputDirectories,
		RecordedAt:                 time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	return os.WriteFile(stampPath, data, tuning.PermFile)
}

func declaredOutputFiles(root string, patterns []string) ([]string, error) {
	seen := make(map[string]struct{})
	for _, pattern := range patterns {
		pattern = filepath.Clean(filepath.FromSlash(pattern))
		if filepath.IsAbs(pattern) || pattern == ".." || strings.HasPrefix(pattern, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("output pattern %q must be relative", pattern)
		}
		if strings.Contains(filepath.ToSlash(pattern), "/**") {
			prefix := strings.SplitN(filepath.ToSlash(pattern), "/**", sharedPackagePatternSplitParts)[0]
			base := filepath.Join(root, filepath.FromSlash(prefix))
			if err := filepath.WalkDir(base, func(filePath string, entry fs.DirEntry, err error) error {
				if err != nil {
					if os.IsNotExist(err) {
						return nil
					}
					return err
				}
				if entry.Type().IsRegular() {
					seen[filepath.Clean(filePath)] = struct{}{}
				}
				return nil
			}); err != nil {
				return nil, err
			}
			continue
		}
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		for _, match := range matches {
			info, statErr := os.Stat(match)
			if statErr != nil {
				return nil, statErr
			}
			if info.Mode().IsRegular() {
				seen[filepath.Clean(match)] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(seen))
	for filePath := range seen {
		result = append(result, filePath)
	}
	slices.Sort(result)
	return result, nil
}

func shouldSkipSharedPackageDir(name string) bool {
	switch name {
	case ".git", "node_modules", "coverage", ".vite", "dist":
		return true
	default:
		return false
	}
}

func sharedPackageOutputMatch(root, filePath string, patterns []string) bool {
	rel, err := filepath.Rel(root, filePath)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	for _, raw := range patterns {
		pattern := filepath.ToSlash(filepath.Clean(filepath.FromSlash(raw)))
		if prefix, ok := strings.CutSuffix(pattern, "/**"); ok {
			if rel == prefix || strings.HasPrefix(rel, prefix+"/") {
				return true
			}
			continue
		}
		if matched, _ := path.Match(pattern, rel); matched {
			return true
		}
	}
	return false
}

// Older readers do not bind snapshots to output patterns. Version 3 makes
// them recompute rather than consume a snapshot selected by a newer caller.
const sharedPackageOutputContentDigestVersion = 3

func sharedPackageOutputPatternsDigest(patterns []string) string {
	data, _ := json.Marshal(patterns)
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

// sharedPackageConsumedOutputFiles projects declared outputs to consumer bytes.
// Proto's compatibility marker remains in the generated output set for owner
// freshness, snapshots, and frozen-root provenance; it is a control-plane
// selection receipt, not a file imported by @vrooli/proto-types consumers.
func sharedPackageConsumedOutputFiles(root string, outputs []string) []string {
	marker := filepath.ToSlash(filepath.Join("gen", filepath.Base(ProtoArtifactStampPath)))
	filtered := make([]string, 0, len(outputs))
	for _, output := range outputs {
		rel, err := filepath.Rel(root, output)
		if err == nil && filepath.ToSlash(rel) == marker {
			continue
		}
		filtered = append(filtered, output)
	}
	return filtered
}

func sharedPackageConsumedDigest(root, commandName string, patterns []string, deps *hostProbeDeps) (string, error) {
	// The command is part of the durable stamp identity. Keep it in the
	// runner-local key as well: two commands may enumerate the same path set
	// while producing different artifacts or using different stamps.
	cacheKey := root + "\x00" + commandName + "\x00" + strings.Join(patterns, "\x00")
	if deps != nil && deps.cache != nil {
		deps.cache.mu.Lock()
		if digest, ok := deps.cache.sharedPackageDigests[cacheKey]; ok {
			deps.cache.mu.Unlock()
			return digest, nil
		}
		deps.cache.mu.Unlock()
	}
	var stamp sharedPackageStamp
	var stampPath string
	if deps != nil && deps.userHomeDir != nil {
		if home, homeErr := deps.userHomeDir(); homeErr == nil {
			stampPath, _ = sharedPackageStampPath(home, root, commandName)
			if stampPath != "" {
				stamp, _, _ = readSharedPackageStamp(stampPath)
			}
		}
	}
	patternsDigest := sharedPackageOutputPatternsDigest(patterns)
	if stamp.Version == sharedPackageStampVersion && stamp.OutputPatternsDigest == patternsDigest && stamp.OutputContentDigestVersion == sharedPackageOutputContentDigestVersion && stamp.OutputContentDigest != "" && len(stamp.OutputFiles) > 0 && len(stamp.OutputDirectories) > 0 && sharedPackageOutputDirectoriesFresh(root, stamp.OutputDirectories) {
		files := make([]string, 0, len(stamp.OutputFiles))
		valid := true
		for _, rel := range stamp.OutputFiles {
			filePath := filepath.Join(root, filepath.FromSlash(rel))
			info, statErr := os.Stat(filePath)
			if statErr != nil || !info.Mode().IsRegular() {
				valid = false
				break
			}
			files = append(files, filePath)
		}
		if valid {
			if statDigest, statErr := sharedPackageOutputsStatDigest(root, files); statErr == nil && statDigest == stamp.OutputsStatDigest {
				if deps != nil && deps.cache != nil {
					deps.cache.mu.Lock()
					if deps.cache.sharedPackageDigests == nil {
						deps.cache.sharedPackageDigests = make(map[string]string)
					}
					deps.cache.sharedPackageDigests[cacheKey] = stamp.OutputContentDigest
					deps.cache.mu.Unlock()
				}
				return stamp.OutputContentDigest, nil
			}
		}
	}
	files, err := declaredOutputFiles(root, patterns)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		if deps != nil && deps.cache != nil {
			deps.cache.mu.Lock()
			if deps.cache.sharedPackageDigests == nil {
				deps.cache.sharedPackageDigests = make(map[string]string)
			}
			deps.cache.sharedPackageDigests[cacheKey] = "missing"
			deps.cache.mu.Unlock()
		}
		return "missing", nil
	}
	consumedFiles := sharedPackageConsumedOutputFiles(root, files)
	digest, err := sharedPackageOutputsContentDigest(root, consumedFiles)
	if err != nil {
		return "", err
	}
	// Refresh the digest and stat snapshot after a fallback read. The marker
	// stays in the full snapshot, but only consumer-visible output bytes feed
	// the downstream key.
	if stampPath != "" && stamp.Version == sharedPackageStampVersion && stamp.Package != "" {
		if statDigest, statErr := sharedPackageOutputsStatDigest(root, files); statErr == nil {
			outputFiles, outputDirectories, snapshotErr := sharedPackageOutputSnapshot(root, files)
			needsRefresh := stamp.OutputPatternsDigest != patternsDigest || stamp.OutputContentDigestVersion != sharedPackageOutputContentDigestVersion || stamp.OutputContentDigest == "" ||
				len(stamp.OutputFiles) == 0 || len(stamp.OutputDirectories) == 0 || stamp.OutputsStatDigest != statDigest ||
				!sharedPackageOutputDirectoriesFresh(root, stamp.OutputDirectories)
			if snapshotErr == nil && needsRefresh {
				_ = writeSharedPackageStampWithSnapshot(stampPath, stamp.Package, stamp.Command, stamp.SourceDigest, stamp.OutputsDigest, digest, sharedPackageOutputContentDigestVersion, statDigest, patternsDigest, outputFiles, outputDirectories)
			}
		}
	}
	if deps != nil && deps.cache != nil {
		deps.cache.mu.Lock()
		if deps.cache.sharedPackageDigests == nil {
			deps.cache.sharedPackageDigests = make(map[string]string)
		}
		deps.cache.sharedPackageDigests[cacheKey] = digest
		deps.cache.mu.Unlock()
	}
	return digest, nil
}
