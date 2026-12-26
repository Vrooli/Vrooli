package lifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/packagegov"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

// validateGeneratedOwnerContract keeps generated output declarations from
// becoming passive metadata. Once a package advertises a generated projection,
// its lifecycle must name the command that owns publication. Treating that
// package as source-only would let a stale or missing tree reach an arbitrary
// consumer, where the resulting compiler error is both late and misleading.
// This is deliberately package-agnostic: protobufs, selectors, registries,
// descriptors, and future generated owners all use the same fail-closed gate.
func validateGeneratedOwnerContract(pkg packagegov.Package) error {
	if len(pkg.Manifest.Package.GeneratedOutputs) == 0 {
		return nil
	}
	if len(pkg.Manifest.Package.Lifecycle.Generate) > 0 || len(pkg.Manifest.Package.Lifecycle.Build) > 0 {
		return nil
	}
	return &SharedPackageProvisioningError{
		PackageName: pkg.Name,
		Command:     "<declared lifecycle>",
		Code:        "missing-generator-contract",
		Reason:      "declares generated outputs but no lifecycle.generate or lifecycle.build command",
	}
}

func dependencyUsesProtoArtifact(dependency sharedPackageDependency) bool {
	for _, command := range append(append([]packagegov.CommandSpec{}, dependency.Generation...), dependency.Build...) {
		if strings.EqualFold(strings.TrimSpace(command.ArtifactSelection), protoArtifactSelection) {
			return true
		}
	}
	return false
}

func provisionSelectedProtoArtifact(dependency sharedPackageDependency, options sharedPackageProvisionOptions, logWriter io.Writer) error {
	if strings.TrimSpace(options.Home) == "" {
		return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: "resolve selected Proto artifact", Code: "missing-last-good", Reason: "runtime home is unavailable"}
	}
	root := strings.TrimSpace(environmentValue(options.Env, protoArtifactRootEnv))
	if root == "" {
		root = strings.TrimSpace(os.Getenv(protoArtifactRootEnv))
	}
	if root == "" {
		root = protogen.DefaultArtifactRoot(options.Home)
	}
	store, err := protogen.NewArtifactStore(root)
	if err != nil {
		return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: "resolve selected Proto artifact", Code: "active-record-corrupt", Reason: "invalid artifact root", Err: err}
	}
	resolveStartedAt := time.Now()
	snapshot, err := store.Resolve(options.Context)
	if err != nil {
		return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: "resolve selected Proto artifact", Code: protogen.ArtifactErrorCode(err), Reason: "no valid active or last-known-good snapshot; run an explicit Proto refresh", Err: err}
	}
	defer snapshot.Close()
	resolveDuration := time.Since(resolveStartedAt)
	materializeStartedAt := time.Now()
	if err := store.MaterializeCompatibilityView(options.Context, snapshot, filepath.Join(dependency.Root, "gen")); err != nil {
		return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: "materialize selected Proto artifact", Code: "publication-failed", Reason: "compatibility view could not be installed", Err: err}
	}
	materializeDuration := time.Since(materializeStartedAt)
	_, _ = fmt.Fprintf(logWriter, "proto-artifact event=selected artifact_id=%q source_digest=%q selection=%q degraded=%t root=%q compatibility_root=%q resolve_ms=%d materialize_ms=%d\n", snapshot.ArtifactID, snapshot.Metadata.SourceDigest, snapshot.Selection, snapshot.Degraded, root, filepath.Join(dependency.Root, "gen"), resolveDuration.Milliseconds(), materializeDuration.Milliseconds())
	return nil
}

func environmentValue(env []string, key string) string {
	prefix := key + "="
	for _, value := range env {
		if strings.HasPrefix(value, prefix) {
			return strings.TrimPrefix(value, prefix)
		}
	}
	return ""
}

func commandStatus(err error) string {
	if err != nil {
		return "failed"
	}
	return "completed"
}

func firstProvisioningCommand(dependency sharedPackageDependency) string {
	commands := append(append([]packagegov.CommandSpec{}, dependency.Generation...), dependency.Build...)
	if len(commands) == 0 {
		return "<declared lifecycle>"
	}
	for _, command := range commands {
		if strings.EqualFold(strings.TrimSpace(command.Name), "build") {
			return strings.Join(command.Run, " ")
		}
	}
	return strings.Join(commands[0].Run, " ")
}

// sharedPackageOutputsFresh reports whether a package's declared outputs
// already reflect its current sources, so the generating command can be
// skipped.
//
// Freshness is decided by hashing sources, not by comparing mtimes. A
// generator's publish step is typically content-addressed — it does not
// rewrite a file whose bytes are unchanged — so an output's mtime can stay
// frozen for weeks while the package is regenerated on every start. An mtime
// comparison then reports "stale" forever, and does so most stubbornly for
// the packages whose publish works best. Hashing also survives a fresh clone,
// where checkout order rather than authorship decides mtimes, and filesystems
// whose mtime granularity is coarser than a build.
//
// Scope: the digest covers files inside the package root only. A generator
// whose toolchain is pinned outside the package (a globally installed plugin
// binary, say) is not covered; upgrading such a tool needs an explicit
// regeneration. Output integrity is likewise out of scope — that is what a
// generator's own verify command and its lock manifests are for.
func sharedPackageOutputsFresh(home, root, commandName string, patterns []string, declared ...[]string) (bool, error) {
	outputs, err := declaredOutputFiles(root, patterns)
	if err != nil {
		return false, err
	}
	// No outputs on disk means nothing has been generated yet, whatever a
	// stamp claims.
	if len(outputs) == 0 {
		return false, nil
	}
	stampPath, err := sharedPackageStampPath(home, root, commandName)
	if err != nil {
		return false, err
	}
	// Without a runtime home there is nowhere to record what produced the
	// outputs, so the only safe answer is to regenerate.
	if stampPath == "" {
		return false, nil
	}
	stamp, found, err := readSharedPackageStamp(stampPath)
	if err != nil || !found {
		return false, err
	}
	if stamp.Version != sharedPackageStampVersion {
		return false, nil
	}
	if sharedPackageOutputsListDigest(root, outputs) != stamp.OutputsDigest {
		return false, nil
	}
	digest, err := sharedPackageSourceDigestWithHome(home, root, patterns, declared...)
	if err != nil {
		return false, err
	}
	return digest == stamp.SourceDigest, nil
}

// sharedPackageOutputsListDigest hashes the sorted relative paths of the
// declared outputs. declaredOutputFiles already returns them sorted, so this
// is stable, and it reads no file contents.
func sharedPackageOutputsListDigest(root string, outputs []string) string {
	hash := sha256.New()
	for _, filePath := range outputs {
		rel, err := filepath.Rel(root, filePath)
		if err != nil {
			rel = filePath
		}
		_, _ = fmt.Fprintf(hash, "%s\n", filepath.ToSlash(rel))
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil))
}

func sharedPackageOutputsContentDigest(root string, outputs []string) (string, error) {
	hash := sha256.New()
	for _, filePath := range outputs {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, filePath)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(hash, "%s\x00", filepath.ToSlash(rel))
		_, _ = hash.Write(data)
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil)), nil
}

func sharedPackageOutputsStatDigest(root string, outputs []string) (string, error) {
	hash := sha256.New()
	for _, filePath := range outputs {
		info, err := os.Stat(filePath)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("output %s is not a regular file", filePath)
		}
		rel, err := filepath.Rel(root, filePath)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(hash, "%s\x00%d\x00%d\x00", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano())
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil)), nil
}

func sharedPackageOutputSnapshot(root string, outputs []string) ([]string, []sharedPackageOutputDirectory, error) {
	files := make([]string, 0, len(outputs))
	seenDirs := map[string]struct{}{}
	directories := make([]sharedPackageOutputDirectory, 0, len(outputs))
	for _, filePath := range outputs {
		rel, err := filepath.Rel(root, filePath)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, filepath.ToSlash(rel))
		dirRel := filepath.ToSlash(filepath.Dir(rel))
		if _, ok := seenDirs[dirRel]; ok {
			continue
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(dirRel)))
		if err != nil {
			return nil, nil, err
		}
		seenDirs[dirRel] = struct{}{}
		directories = append(directories, sharedPackageOutputDirectory{Rel: dirRel, Size: info.Size(), MTimeNS: info.ModTime().UnixNano()})
	}
	slices.Sort(files)
	slices.SortFunc(directories, func(a, b sharedPackageOutputDirectory) int { return strings.Compare(a.Rel, b.Rel) })
	return files, directories, nil
}

func sharedPackageOutputDirectoriesFresh(root string, directories []sharedPackageOutputDirectory) bool {
	for _, directory := range directories {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(directory.Rel)))
		if err != nil || !info.IsDir() || info.Size() != directory.Size || info.ModTime().UnixNano() != directory.MTimeNS {
			return false
		}
	}
	return true
}

// sharedPackageSourceDigest hashes every regular file under root that is not a
// declared output. Path and content both feed the hash so a rename is a
// change, and WalkDir's lexical order makes the result stable across runs and
// machines.
func sharedPackageSourceDigest(root string, outputPatterns []string, declared ...[]string) (string, error) {
	return sharedPackageSourceDigestWithHome("", root, outputPatterns, declared...)
}

// sharedPackageSourceDigestWithHome adds optional control-plane identities to
// the package-root source digest. An artifact selection is intentionally not a
// filesystem input: it is the immutable runtime pointer that tells lifecycle
// whether the compatibility facade is behind the selected verified artifact.
func sharedPackageSourceDigestWithHome(home, root string, outputPatterns []string, declared ...[]string) (string, error) {
	snapshot, err := sharedPackageSourceSnapshotWithHome(home, root, outputPatterns, declared...)
	return snapshot.Digest, err
}

// sharedPackageSourceSnapshot is the digest plus what produced it, so a
// refusal that says "the source changed" can also say which files changed.
type sharedPackageSourceSnapshot struct {
	Digest string
	// Files maps a root-relative path to the sha256 of its content.
	Files map[string]string
	// Selection is the artifact-selection digest, "" when the command has none.
	Selection string
}

// changedFilesSince lists the files that differ between an earlier snapshot and
// this one, in path order, each marked modified, added or removed.
func (s sharedPackageSourceSnapshot) changedFilesSince(earlier sharedPackageSourceSnapshot) []string {
	var changed []string
	for path, hash := range s.Files {
		switch before, ok := earlier.Files[path]; {
		case !ok:
			changed = append(changed, path+" (added)")
		case before != hash:
			changed = append(changed, path+" (modified)")
		}
	}
	for path := range earlier.Files {
		if _, ok := s.Files[path]; !ok {
			changed = append(changed, path+" (removed)")
		}
	}
	sort.Strings(changed)
	return changed
}

// changedSince is changedFilesSince plus the artifact selection when it moved.
func (s sharedPackageSourceSnapshot) changedSince(earlier sharedPackageSourceSnapshot) []string {
	changed := s.changedFilesSince(earlier)
	if s.Selection != earlier.Selection {
		changed = append(changed, "artifact selection")
	}
	return changed
}

// summarizeChangedFiles names the first few changed entries and counts the rest.
func summarizeChangedFiles(changed []string) string {
	const shown = 5
	if len(changed) == 0 {
		return "no file differs by content; the digest moved with its inputs"
	}
	text := strings.Join(changed[:min(shown, len(changed))], ", ")
	if len(changed) > shown {
		text += fmt.Sprintf(", and %d more", len(changed)-shown)
	}
	return fmt.Sprintf("%d changed: %s", len(changed), text)
}

func sharedPackageSourceSnapshotWithHome(home, root string, outputPatterns []string, declared ...[]string) (sharedPackageSourceSnapshot, error) {
	var inputPatterns, ignorePatterns []string
	artifactSelection := ""
	if len(declared) > 0 && len(declared[0]) > 0 {
		inputPatterns = declared[0]
	}
	if len(declared) > 1 {
		ignorePatterns = declared[1]
	}
	if len(declared) > 2 && len(declared[2]) > 0 {
		artifactSelection = declared[2][0]
	}
	hash := sha256.New()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if filePath != root && shouldSkipSharedPackageDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || sharedPackageOutputMatch(root, filePath, outputPatterns) || (len(inputPatterns) > 0 && !sharedPackageInputMatch(root, filePath, inputPatterns, ignorePatterns)) {
			return nil
		}
		rel, err := filepath.Rel(root, filePath)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(hash, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
		_, _ = hash.Write(data)
		sum := sha256.Sum256(data)
		files[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:8])
		return nil
	})
	if err != nil {
		return sharedPackageSourceSnapshot{}, err
	}
	selection := ""
	if artifactSelection != "" {
		selectionDigest, digestErr := sharedPackageArtifactSelectionDigest(home, artifactSelection)
		if digestErr != nil {
			return sharedPackageSourceSnapshot{}, digestErr
		}
		selection = selectionDigest
		_, _ = fmt.Fprintf(hash, "artifact-selection:%s\x00%s\x00", artifactSelection, selectionDigest)
	}
	return sharedPackageSourceSnapshot{Digest: fmt.Sprintf("sha256:%x", hash.Sum(nil)), Files: files, Selection: selection}, nil
}
