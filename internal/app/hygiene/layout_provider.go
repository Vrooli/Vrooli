package hygiene

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

const layoutProviderID = "repo-layout"

// layoutProvider owns repository-wide layout checks that are independent of a
// scenario's structure-health profile. The roots come from repo-contract so
// the check follows the canonical repository vocabulary instead of embedding
// another copy of the layout in the hygiene command.
type layoutProvider struct {
	root           string
	statusSnapshot *gitStatusSnapshot
}

func (p layoutProvider) ID() string { return layoutProviderID }

func (p layoutProvider) Run(ctx context.Context, req Request, report *Report) error {
	contract, err := repocontract.LoadDefault(p.root)
	if err != nil {
		// Structure Health reports malformed or missing contract state. Do not
		// turn the same condition into a second, less useful hygiene failure.
		return nil
	}

	if err := reportInternalPackageDocs(ctx, p.root, report); err != nil {
		return err
	}
	reportRepositoryArtifactResidue(ctx, p.root, p.statusSnapshot, report)
	return reportEmptyDirectories(ctx, p.root, contract.Layout(), req.FixSafe, report)
}

func reportInternalPackageDocs(ctx context.Context, root string, report *Report) error {
	undocumented, err := findUndocumentedInternalPackagesContext(ctx, root)
	if err != nil {
		return err
	}
	for _, rel := range undocumented {
		report.addFinding(Finding{
			Severity:   SeverityError,
			Code:       "repo_contract_internal_package_doc",
			Path:       rel,
			Message:    fmt.Sprintf("internal package has no package documentation: %s", rel),
			Why:        "every control-plane package must state what it owns and what it does not own before it becomes a new maintenance boundary",
			Fixability: FixabilityManual,
			NextActions: []Action{{
				Code:       "document_internal_package",
				Message:    "Add a package comment beginning with the package name and describe its ownership boundary.",
				Fixability: FixabilityManual,
			}},
		})
	}
	report.addCheck("repo_layout_internal_package_docs", len(undocumented) == 0, SeverityError, fmt.Sprintf("%d internal packages lack package documentation", len(undocumented)))
	return nil
}

func reportRepositoryArtifactResidue(ctx context.Context, root string, snapshot *gitStatusSnapshot, report *Report) {
	var statuses map[string]string
	var statusErr error
	if snapshot != nil {
		statuses, statusErr = snapshot.entries(ctx)
	} else {
		statuses, statusErr = gitStatuses(root)
	}
	if statusErr != nil {
		reportArtifactResidueUnavailable(report, statusErr)
	} else {
		reportArtifactResidue(detectArtifactResidue(root, statuses), report)
	}
}

func reportEmptyDirectories(ctx context.Context, root string, layout repocontract.Layout, fixSafe bool, report *Report) error {
	// The general contract roots cover internal/ and packages/. Test Genie is
	// also governed explicitly: its empty package directories are scenario
	// residue and must fail hygiene even though scenarios are not part of the
	// repository-wide package layout roots.
	//
	// The scratch and documentation roots that follow are where abandoned plan
	// phase directories collect. scenarios/ as a whole is deliberately NOT a
	// root: it holds dozens of empty Go package scaffolds, and this check is
	// error severity, so adding it would turn the pre-commit hook red for
	// everyone over a backlog that needs its own review.
	roots := []string{
		layout.InternalDir,
		layout.PackageDir,
		filepath.Join("scenarios", "test-genie"),
		"docs",
		"scratch",
		".artifacts",
		".plan-authoring",
		".codex-plan-authoring",
	}
	empty, err := findEmptyDirectoriesContext(ctx, root, roots)
	if err != nil {
		return err
	}
	if fixSafe {
		return fixEmptyDirectories(ctx, root, roots, empty, report)
	}
	if err := reportEmptyDirectoryFindings(root, empty, report); err != nil {
		return err
	}
	report.addCheck("repo_layout_empty_directories", len(empty) == 0, SeverityError, fmt.Sprintf("found %d empty directories without .gitkeep", len(empty)))
	return nil
}

func reportEmptyDirectoryFindings(root string, paths []string, report *Report) error {
	for _, path := range paths {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		report.addFinding(emptyDirectoryFinding(filepath.ToSlash(rel), nil))
	}
	return nil
}

func fixEmptyDirectories(ctx context.Context, root string, roots, candidates []string, report *Report) error {
	removed := 0
	for len(candidates) > 0 {
		progress := false
		for _, path := range candidates {
			didRemove, err := removeEmptyDirectory(root, path, report)
			if err != nil {
				return err
			}
			if didRemove {
				removed++
				progress = true
			}
		}
		if !progress {
			break
		}
		var err error
		candidates, err = findEmptyDirectoriesContext(ctx, root, roots)
		if err != nil {
			return err
		}
	}
	if len(candidates) == 0 {
		report.addCheck("repo_layout_empty_directories", true, SeverityInfo, fmt.Sprintf("removed %d empty directories without .gitkeep", removed))
	} else {
		report.addCheck("repo_layout_empty_directories", false, SeverityError, fmt.Sprintf("%d empty directories remain after safe fix", len(candidates)))
	}
	return nil
}

func removeEmptyDirectory(root, path string, report *Report) (bool, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false, err
	}
	rel = filepath.ToSlash(rel)
	if err := os.Remove(path); err != nil {
		report.addFinding(emptyDirectoryFinding(rel, err))
		return false, nil
	}
	report.ConfigFixes = append(report.ConfigFixes, "removed empty directory: "+rel)
	return true, nil
}

func findUndocumentedInternalPackages(root string) ([]string, error) {
	return findUndocumentedInternalPackagesContext(context.Background(), root)
}

func findUndocumentedInternalPackagesContext(ctx context.Context, root string) ([]string, error) {
	internalRoot := filepath.Join(root, "internal")
	documented := make(map[string]bool)
	hasGo := make(map[string]bool)
	fset := token.NewFileSet()
	err := filepath.WalkDir(internalRoot, func(path string, entry os.DirEntry, walkErr error) error {
		return scanInternalPackageDocFile(ctx, internalRoot, path, entry, walkErr, fset, hasGo, documented)
	})
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	missing := make([]string, 0)
	for dir := range hasGo {
		if documented[dir] {
			continue
		}
		rel, relErr := filepath.Rel(root, dir)
		if relErr != nil {
			return nil, relErr
		}
		missing = append(missing, filepath.ToSlash(rel))
	}
	slices.Sort(missing)
	return missing, nil
}

func scanInternalPackageDocFile(ctx context.Context, root, path string, entry os.DirEntry, walkErr error, fset *token.FileSet, hasGo, documented map[string]bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if walkErr != nil {
		return skipUnreadable(walkErr, entry)
	}
	if entry.IsDir() {
		return skipUndocumentedPackageDirectory(root, path, entry.Name())
	}
	if !isProductionGoFile(entry.Name()) {
		return nil
	}
	file, err := parser.ParseFile(fset, path, nil, parser.PackageClauseOnly|parser.ParseComments)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	hasGo[dir] = true
	if packageComment(file) {
		documented[dir] = true
	}
	return nil
}

func skipUndocumentedPackageDirectory(root, path, name string) error {
	if path != root && (name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".")) {
		return filepath.SkipDir
	}
	return nil
}

func isProductionGoFile(name string) bool {
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

func packageComment(file *ast.File) bool {
	if file.Doc == nil {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(file.Doc.Text()), "Package ")
}

func emptyDirectoryFinding(rel string, removeErr error) Finding {
	message := fmt.Sprintf("empty directory without .gitkeep: %s", rel)
	if removeErr != nil {
		message = fmt.Sprintf("empty directory without .gitkeep could not be removed: %s: %v", rel, removeErr)
	}
	return Finding{
		Severity:   SeverityError,
		Code:       "repo_contract_empty_directory",
		Path:       rel,
		Message:    message,
		Why:        "empty directories are local residue; use .gitkeep when an empty directory is deliberate",
		Fixability: FixabilityAutomatic,
		NextActions: []Action{{
			Code:       "remove_empty_directory",
			Message:    "Remove the empty directory with the safe hygiene fixer.",
			Command:    "vrooli hygiene --fix-safe --contract-only",
			Fixability: FixabilityAutomatic,
		}},
	}
}

func (s Service) layoutProvider(snapshot *gitStatusSnapshot) Provider {
	return layoutProvider{root: s.Root, statusSnapshot: snapshot}
}

// artifactResidueSampleLimit bounds how many paths one finding lists. The
// message always states the full count, so a truncated sample never reads as
// full coverage.
const artifactResidueSampleLimit = 20

func reportArtifactResidue(residue []string, report *Report) {
	report.addCheck(
		"repo_layout_artifact_residue",
		len(residue) == 0,
		SeverityWarning,
		fmt.Sprintf("%d untracked generated artifacts in source trees", len(residue)),
	)
	if len(residue) == 0 {
		return
	}

	locations := residue
	message := fmt.Sprintf("%d untracked generated artifacts sit in source trees", len(residue))
	if len(locations) > artifactResidueSampleLimit {
		locations = locations[:artifactResidueSampleLimit]
		message = fmt.Sprintf("%s (showing the first %d)", message, artifactResidueSampleLimit)
	}

	report.addFinding(Finding{
		Severity:  SeverityWarning,
		Code:      "repo_layout_artifact_residue",
		Locations: locations,
		Message:   message,
		Why: "generated run evidence in a source tree is untracked and unignored, so it is invisible to every other gate " +
			"and one broad `git add` away from entering history permanently",
		Fixability: FixabilityGuided,
		NextActions: []Action{{
			Code:       "triage_artifact_residue",
			Message:    "Promote anything that is real documentation into its docs manifest, and move generated captures to the owning storage class.",
			Fixability: FixabilityGuided,
		}},
	})
}

func reportArtifactResidueUnavailable(report *Report, err error) {
	message := fmt.Sprintf("repository status is unavailable for artifact residue check: %v", err)
	report.addCheck("repo_layout_artifact_residue", false, SeverityError, message)
	report.addFinding(Finding{
		Severity:   SeverityError,
		Code:       "repo_layout_artifact_residue_unavailable",
		Message:    message,
		Why:        "Artifact residue detection requires Git's working-tree classification; a failed status command cannot certify a clean tree.",
		Fixability: FixabilityManual,
	})
}

func findEmptyDirectories(root string, relativeRoots []string) ([]string, error) {
	return findEmptyDirectoriesContext(context.Background(), root, relativeRoots)
}

func findEmptyDirectoriesContext(ctx context.Context, root string, relativeRoots []string) ([]string, error) {
	var empty []string
	for _, relativeRoot := range relativeRoots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		absoluteRoot, err := layoutRootPath(root, relativeRoot)
		if err != nil {
			return nil, err
		}
		found, err := findEmptyDirectoriesUnderRoot(ctx, absoluteRoot)
		if err != nil {
			return nil, err
		}
		empty = append(empty, found...)
	}
	// Removing deepest paths first also makes the fixer converge when an
	// entire abandoned scaffold is empty at several nesting levels.
	sort.Slice(empty, func(i, j int) bool { return directoryDepth(empty[i]) > directoryDepth(empty[j]) })
	return empty, nil
}

func layoutRootPath(root, relativeRoot string) (string, error) {
	relativeRoot = filepath.Clean(strings.TrimSpace(relativeRoot))
	if relativeRoot == "" || relativeRoot == "." || filepath.IsAbs(relativeRoot) || relativeRoot == ".." || strings.HasPrefix(relativeRoot, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid layout root %q", relativeRoot)
	}
	return filepath.Join(root, relativeRoot), nil
}

func findEmptyDirectoriesUnderRoot(ctx context.Context, root string) ([]string, error) {
	rootInfo, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) || isUnreadable(err) {
			return nil, nil
		}
		return nil, err
	}
	// Lstat avoids following a root symlink; non-directory roots are ignored.
	if !rootInfo.IsDir() {
		return nil, nil
	}
	var empty []string
	if err := walkEmptyDirectories(ctx, root, true, &empty); err != nil {
		return nil, err
	}
	return empty, nil
}

func walkEmptyDirectories(ctx context.Context, path string, isRoot bool, empty *[]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	children, err := os.ReadDir(path)
	if err != nil {
		// Match WalkDir's unreadable-subtree behavior without retrying a
		// directory listing after it has already been enumerated.
		if isUnreadable(err) {
			return nil
		}
		return err
	}
	if !isRoot && len(children) == 0 {
		*empty = append(*empty, path)
	}
	for _, child := range children {
		if err := walkEmptyDirectoryChild(ctx, path, child, empty); err != nil {
			return err
		}
	}
	return nil
}

func walkEmptyDirectoryChild(ctx context.Context, parent string, child os.DirEntry, empty *[]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !child.IsDir() || ignoredEmptyDirectoryTree(child.Name()) {
		return nil
	}
	return walkEmptyDirectories(ctx, filepath.Join(parent, child.Name()), false, empty)
}

func ignoredEmptyDirectoryTree(name string) bool {
	switch name {
	case "node_modules", "vendor", ".git", ".vrooli", "dist", "coverage":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func directoryDepth(path string) int {
	return strings.Count(filepath.Clean(path), string(filepath.Separator))
}
