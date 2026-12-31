package buildinfo

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildflags"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

// ComputeSourceFingerprint hashes selected compiler sources, embedded assets,
// module files and the canonical runtime-home snapshot when declared.
func ComputeSourceFingerprint(rootDir string) (string, error) {
	return ComputeSourceFingerprintForPaths(rootDir)
}

// ComputeSourceFingerprintReport returns a fingerprint plus details about the
// source set that participated in the calculation.
func ComputeSourceFingerprintReport(rootDir string, options FingerprintOptions, relPaths ...string) (FingerprintReport, error) {
	report, entries, err := collectFingerprintReport(rootDir, options, relPaths...)
	if err != nil {
		return FingerprintReport{}, err
	}
	return finishFingerprintReport(report, entries, options)
}

// ComputeSnapshotFingerprints hashes each shared source tree once per immutable
// snapshot. Each command's canonical roots are disjoint, and Go embed patterns
// cannot escape their package, so their entries can be merged before sorting.
func ComputeSnapshotFingerprints(root string, commands []string) (map[string]string, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("root directory is required")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	byTarget := make(map[string][]fingerprintEntry)
	result := make(map[string]string, len(commands))
	for _, command := range commands {
		targets := FingerprintTargetsForExecutable(command)
		if len(targets) == 0 {
			return nil, fmt.Errorf("missing fingerprint targets for %s", command)
		}
		var entries []fingerprintEntry
		for _, target := range targets {
			if _, ok := byTarget[target]; !ok {
				_, files, err := collectFingerprintReport(absoluteRoot, FingerprintOptions{}, target)
				if err != nil {
					return nil, fmt.Errorf("fingerprint %s: %w", target, err)
				}
				byTarget[target] = files
			}
			entries = append(entries, byTarget[target]...)
		}
		report, err := finishFingerprintReport(FingerprintReport{Root: absoluteRoot, Targets: targets}, entries, FingerprintOptions{})
		if err != nil {
			return nil, err
		}
		result[command] = report.Fingerprint
	}
	return result, nil
}

func finishFingerprintReport(report FingerprintReport, entries []fingerprintEntry, options FingerprintOptions) (FingerprintReport, error) {
	absoluteRoot := report.Root

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].rel < entries[j].rel
	})

	report.MatchedFiles = len(entries)
	hasher := sha256.New()
	for _, entry := range entries {
		fmt.Fprintf(hasher, "%s|%d|%x\n", entry.rel, entry.size, entry.hash)
	}
	// Native artifacts embed this structural authority. A layout-only source
	// change must invalidate freshness just like a Go change. Generic Go
	// source trees without a repo contract keep their existing semantics;
	// governed native builds separately require the contract to exist.
	contractPath := repocontractmeta.ContractPath(absoluteRoot)
	if _, err := os.Lstat(contractPath); err == nil {
		contract, err := repocontract.LoadDefault(absoluteRoot)
		if err != nil {
			return FingerprintReport{}, err
		}
		snapshot, err := contract.RuntimeHomeSnapshot()
		if err != nil {
			return FingerprintReport{}, err
		}
		sum := sha256.Sum256(snapshot)
		report.RuntimeHomeSnapshotDigest = fmt.Sprintf("%x", sum)
		fmt.Fprintf(hasher, "runtime-home-snapshot|%s\n", report.RuntimeHomeSnapshotDigest)
		policy, err := buildflags.Load(absoluteRoot)
		if err != nil {
			return FingerprintReport{}, err
		}
		encoded, err := json.Marshal(policy)
		if err != nil {
			return FingerprintReport{}, err
		}
		policySum := sha256.Sum256(encoded)
		report.BuildFlagPolicyDigest = fmt.Sprintf("%x", policySum)
		fmt.Fprintf(hasher, "build-flag-policy|%s\n", report.BuildFlagPolicyDigest)
	} else if !os.IsNotExist(err) {
		return FingerprintReport{}, err
	}
	report.Fingerprint = fmt.Sprintf("%x", hasher.Sum(nil))

	if isFingerprintDebugEnabled() {
		dumpFingerprintEntries(debugWriter, report.Root, report.Fingerprint, entries)
	}

	if options.RequireGoFiles && !slices.ContainsFunc(entries, func(entry fingerprintEntry) bool { return strings.HasSuffix(entry.rel, ".go") }) {
		return FingerprintReport{}, NoGoFilesMatchedError{
			Root:    report.Root,
			Targets: append([]string(nil), report.Targets...),
		}
	}

	return report, nil
}

// ComputeSourceFingerprintForPaths returns a deterministic fingerprint of Go
// sources and go.mod/go.sum beneath the relative paths. With no paths, the
// entire root is scanned.
func ComputeSourceFingerprintForPaths(rootDir string, relPaths ...string) (string, error) {
	report, err := ComputeSourceFingerprintReport(rootDir, FingerprintOptions{}, relPaths...)
	if err != nil {
		return "", err
	}
	return report.Fingerprint, nil
}

// collectFingerprintReport gathers the fingerprint inputs without hashing them.
func collectFingerprintReport(rootDir string, options FingerprintOptions, relPaths ...string) (FingerprintReport, []fingerprintEntry, error) {
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return FingerprintReport{}, nil, errors.New("root directory is required")
	}
	absoluteRoot, err := filepath.Abs(filepath.Clean(rootDir))
	if err != nil {
		return FingerprintReport{}, nil, fmt.Errorf("resolve root directory: %w", err)
	}

	targets := normalizeTargets(relPaths)
	if len(targets) == 0 {
		targets = []string{"."}
	}

	report := FingerprintReport{
		Root:    absoluteRoot,
		Targets: append([]string(nil), targets...),
	}
	entries := make([]fingerprintEntry, 0)
	for _, target := range targets {
		base, err := resolveTargetPath(absoluteRoot, target)
		if err != nil {
			return FingerprintReport{}, nil, err
		}
		info, err := os.Stat(base)
		if err != nil {
			if os.IsNotExist(err) {
				report.MissingTargets = append(report.MissingTargets, target)
				continue
			}
			return FingerprintReport{}, nil, fmt.Errorf("stat %s: %w", target, err)
		}

		if info.IsDir() {
			if err := collectFingerprintEntries(absoluteRoot, base, &entries); err != nil {
				return FingerprintReport{}, nil, err
			}
			continue
		}

		if !fingerprintSourceFile(info.Name()) {
			continue
		}
		entry, err := fingerprintFile(absoluteRoot, base)
		if err != nil {
			return FingerprintReport{}, nil, err
		}
		entries = append(entries, entry)
	}

	if options.RequireExistingTargets && len(report.MissingTargets) > 0 {
		return FingerprintReport{}, nil, MissingTargetsError{Targets: append([]string(nil), report.MissingTargets...)}
	}
	entries, err = completeCompilerInputs(absoluteRoot, entries)
	if err != nil {
		return FingerprintReport{}, nil, err
	}
	if len(options.OnlyFiles) > 0 {
		entries = onlyFingerprintFiles(entries, options.OnlyFiles)
	}
	return report, entries, nil
}

// onlyFingerprintFiles keeps the entries a sender named, so a computer that was
// given a source tree is judged on the files it received and not on work of its
// own beside them. Names the fingerprint would not read are already absent from
// the entries, so listing more cannot widen the check.
func onlyFingerprintFiles(entries []fingerprintEntry, files []string) []fingerprintEntry {
	allowed := make(map[string]struct{}, len(files))
	for _, file := range files {
		file = filepath.ToSlash(strings.TrimSpace(file))
		file = strings.TrimPrefix(file, "./")
		if file != "" {
			allowed[file] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		return nil
	}
	return slices.DeleteFunc(entries, func(entry fingerprintEntry) bool {
		_, named := allowed[entry.rel]
		return !named
	})
}

func isFingerprintDebugEnabled() bool {
	v := strings.TrimSpace(os.Getenv(FingerprintDebugEnvVar))
	if v == "" {
		return false
	}
	switch strings.ToLower(v) {
	case "0", "false", "no", "off":
		return false
	}
	return true
}

func dumpFingerprintEntries(w io.Writer, root, fingerprint string, entries []fingerprintEntry) {
	if w == nil {
		return
	}
	fmt.Fprintf(w, "# fingerprint=%s root=%s files=%d\n", fingerprint, root, len(entries))
	for _, e := range entries {
		fmt.Fprintf(w, "%s %d %x\n", e.rel, e.size, e.hash)
	}
}

type fingerprintEntry struct {
	rel  string
	size int64
	hash [32]byte
}

func collectFingerprintEntries(rootDir, start string, entries *[]fingerprintEntry) error {
	paths, err := collectFingerprintPaths(rootDir, start)
	if err != nil {
		return err
	}
	for _, relative := range paths {
		path := filepath.Join(rootDir, filepath.FromSlash(relative))
		entry, err := fingerprintFile(rootDir, path)
		if err != nil {
			return err
		}
		*entries = append(*entries, entry)
	}
	return nil
}

func collectFingerprintPaths(rootDir, start string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, relErr := filepath.Rel(rootDir, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}

		if d.IsDir() {
			if shouldSkipDir(rel) || unusedVendorDir(rootDir, path) || protogen.IsDefaultStagingOrBackupPath(rootDir, path) {
				return filepath.SkipDir
			}
			return nil
		}

		if !fingerprintSourceFile(rel) {
			return nil
		}

		paths = append(paths, rel)
		return nil
	})
	return paths, err
}

func fingerprintSourceFile(path string) bool {
	name := filepath.Base(path)
	return IsGoBuildSource(name) || name == "go.mod" || name == "go.sum"
}

func fingerprintFile(rootDir, path string) (fingerprintEntry, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fingerprintEntry{}, err
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return fingerprintEntry{}, fmt.Errorf("read %s: %w", path, err)
	}

	rel, err := filepath.Rel(rootDir, path)
	if err != nil {
		return fingerprintEntry{}, err
	}

	return fingerprintEntry{
		rel:  filepath.ToSlash(rel),
		size: info.Size(),
		hash: sha256.Sum256(content),
	}, nil
}

func normalizeTargets(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}

	set := make(map[string]struct{}, len(paths))
	targets := make([]string, 0, len(paths))
	for _, candidate := range paths {
		candidate = filepath.ToSlash(strings.TrimSpace(candidate))
		candidate = strings.TrimPrefix(candidate, "./")
		if candidate == "" {
			continue
		}
		if _, exists := set[candidate]; exists {
			continue
		}
		set[candidate] = struct{}{}
		targets = append(targets, candidate)
	}
	slices.Sort(targets)
	return targets
}

func resolveTargetPath(rootDir, target string) (string, error) {
	if filepath.IsAbs(target) {
		return "", TargetPathError{Target: target, Reason: TargetPathMustBeRelative}
	}

	base := filepath.Join(rootDir, filepath.FromSlash(target))
	absoluteBase, err := filepath.Abs(base)
	if err != nil {
		return "", fmt.Errorf("resolve target %s: %w", target, err)
	}

	relToRoot, err := filepath.Rel(rootDir, absoluteBase)
	if err != nil {
		return "", fmt.Errorf("resolve target %s: %w", target, err)
	}
	relToRoot = filepath.ToSlash(relToRoot)
	if relToRoot == ".." || strings.HasPrefix(relToRoot, "../") {
		return "", TargetPathError{Target: target, Root: rootDir, Reason: TargetPathEscapesRoot}
	}

	return absoluteBase, nil
}

// unusedVendorDir says that Go doesn't read this vendor folder when it builds the
// module in rootDir: it reads only the one beside that module's go.mod. Those of
// other modules are ignored by Git, so a copy of the source doesn't have them.
func unusedVendorDir(rootDir, path string) bool {
	return filepath.Base(path) == "vendor" && filepath.Dir(path) != filepath.Clean(rootDir)
}

func shouldSkipDir(rel string) bool {
	rel = filepath.ToSlash(rel)
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if _, skip := skippedDirs[part]; skip {
			return true
		}
	}
	return false
}
