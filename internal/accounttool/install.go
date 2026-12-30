package accounttool

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func parseMode(value string) (os.FileMode, error) {
	if strings.TrimSpace(value) == "" {
		return 0o755, nil
	}
	parsed, err := strconv.ParseUint(strings.TrimPrefix(value, "0o"), 8, 32)
	if err != nil || parsed == 0 || parsed > 0o777 {
		return 0, errors.New("invalid file mode")
	}
	return os.FileMode(parsed), nil
}

func verifyFileExact(ctx context.Context, path, expectedSHA string, expectedSize int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("downloaded artifact is not a regular file")
	}
	if info.Size() != expectedSize {
		return errors.New("downloaded artifact size differs")
	}
	actual, err := binaryfetch.FileDigestContext(ctx, path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, expectedSHA) {
		return errors.New("downloaded artifact digest differs")
	}
	return nil
}

// validateTreeLinks accepts only safe, contained, relative symlinks to an
// existing entry inside root. Absolute targets, escapes, broken links, cycles
// (including links to an ancestor directory) and special files are refused.
func validateTreeLinks(ctx context.Context, root string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return err
	}
	return filepath.WalkDir(rootAbs, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if path == rootAbs {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			converted := filepath.FromSlash(link)
			if filepath.IsAbs(converted) || filepath.IsAbs(link) {
				return errors.New("tree symlink has an absolute target")
			}
			lexical := filepath.Clean(filepath.Join(filepath.Dir(path), converted))
			relLex, err := filepath.Rel(rootAbs, lexical)
			if err != nil || relLex == ".." || strings.HasPrefix(relLex, ".."+string(filepath.Separator)) || filepath.IsAbs(relLex) {
				return errors.New("tree symlink target escapes root")
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return errors.New("tree symlink is broken or cyclic")
			}
			resolvedAbs, err := filepath.Abs(resolved)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(rootResolved, resolvedAbs)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return errors.New("tree symlink resolves outside root")
			}
			if filepath.Clean(resolvedAbs) == filepath.Clean(rootResolved) {
				return errors.New("tree symlink targets the root")
			}
			targetInfo, err := os.Stat(resolvedAbs)
			if err != nil || (!targetInfo.Mode().IsRegular() && !targetInfo.IsDir()) {
				return errors.New("tree symlink target is unavailable or unsupported")
			}
			parentResolved, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return err
			}
			if targetInfo.IsDir() {
				parentRel, err := filepath.Rel(resolvedAbs, parentResolved)
				if err == nil && (parentRel == "." || (parentRel != ".." && !strings.HasPrefix(parentRel, ".."+string(filepath.Separator)) && !filepath.IsAbs(parentRel))) {
					return errors.New("tree symlink creates a directory cycle")
				}
			}
			return nil
		}
		if entry.IsDir() || entry.Type().IsRegular() {
			return nil
		}
		return errors.New("tree contains an unexpected file type")
	})
}

// verifyPlainEntry requires the declared executable and every ancestor below
// root to be plain directories/regular file, never a symlink.
func verifyPlainEntry(root, binPath string) error {
	clean := filepath.Clean(filepath.FromSlash(binPath))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return errors.New("invalid entry path")
	}
	parts := strings.Split(clean, string(filepath.Separator))
	current := root
	for idx, part := range parts {
		if part == "" || part == "." || part == ".." {
			return errors.New("invalid entry path")
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return errors.New("entry path is unavailable")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("entry or ancestor is a symlink")
		}
		if idx == len(parts)-1 {
			if !info.Mode().IsRegular() {
				return errors.New("entry is not a regular file")
			}
		} else if !info.IsDir() {
			return errors.New("entry ancestor is not a directory")
		}
	}
	return nil
}

// removeTreeNoFollow removes a tree without following any data symlink.
func removeTreeNoFollow(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return os.Remove(path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		child := filepath.Join(path, entry.Name())
		childInfo, err := os.Lstat(child)
		if err != nil {
			return err
		}
		if childInfo.Mode()&os.ModeSymlink != 0 || !childInfo.IsDir() {
			if err := os.Remove(child); err != nil {
				return err
			}
			continue
		}
		if err := removeTreeNoFollow(child); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

func verifyOwnedTree(ctx context.Context, root, binPath, expectedSHA string) error {
	if !isHexDigest(expectedSHA) {
		return errors.New("invalid expected tree digest")
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return errors.New("tree root is absent or unsafe")
	}
	if err := validateTreeLinks(ctx, root); err != nil {
		return err
	}
	if err := verifyPlainEntry(root, binPath); err != nil {
		return err
	}
	actual, err := binaryfetch.TreeDigestContext(ctx, root)
	if err != nil {
		return err
	}
	if actual != expectedSHA {
		return errors.New("tree digest differs")
	}
	return nil
}

func validateExtractedTree(ctx context.Context, extractRoot string, info manifestInfo) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	rootInfo, err := os.Lstat(extractRoot)
	if err != nil || rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return "", errors.New("extracted tree root is unsafe")
	}
	entries, err := os.ReadDir(extractRoot)
	if err != nil {
		return "", err
	}
	firstSegment := strings.Split(filepath.ToSlash(filepath.Clean(filepath.FromSlash(info.binPath))), "/")[0]
	if len(entries) != 1 || entries[0].Name() != firstSegment || !entries[0].IsDir() || entries[0].Type()&os.ModeSymlink != 0 {
		return "", errors.New("archive has an unexpected tree root")
	}
	if err := validateTreeLinks(ctx, extractRoot); err != nil {
		return "", err
	}
	if err := verifyPlainEntry(extractRoot, info.binPath); err != nil {
		return "", err
	}
	entry, err := hostreqkit.ManagedToolEntryPath(extractRoot, info.binPath)
	if err != nil {
		return "", err
	}
	if err := binaryfetch.ValidateNotHTMLAndSized(entry, info.command, 0); err != nil {
		return "", err
	}
	mode, err := parseMode(info.mode)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(entry, mode); err != nil {
		return "", err
	}
	return binaryfetch.TreeDigestContext(ctx, extractRoot)
}

func ensureOwnedParent(home, parent string) error {
	obs, err := observePath(home, parent, true)
	if err != nil {
		return err
	}
	if obs.unsafe {
		return errors.New("accounttool: parent path is an alias or unexpected type")
	}
	if !obs.exists {
		if _, err := config.EnsureOwnedDir(parent); err != nil {
			return err
		}
	}
	obs, err = observePath(home, parent, true)
	if err != nil || obs.unsafe || !obs.exists {
		return errors.New("accounttool: parent path could not be secured")
	}
	return nil
}

// publishNoReplace links a staged regular file into its final path. A hard
// link is created atomically and fails if the destination already exists.
func publishNoReplace(source, destination string) error {
	if err := os.Link(source, destination); err != nil {
		return err
	}
	return config.SyncOwnedDirectoryChain(filepath.Dir(destination))
}

func (e *engine) fetchTarget(ctx context.Context, target binaryfetch.Target, destination string) error {
	if e.fetch != nil {
		return e.fetch(ctx, target, destination)
	}
	return binaryfetch.DownloadExact(ctx, target, destination, target.DownloadBytes)
}

func (e *engine) finishBlocked(home string, info manifestInfo, reason string) (Plan, error) {
	plan := Plan{
		Name: info.name, Version: info.version, SHA256: info.sha256,
		Action: actionBlocked, Reason: reason,
		DownloadBytes: info.downloadBytes, InstalledBytes: info.installedBytes, RequiredBytes: info.requiredBytes,
	}
	return e.finishPlan(&info, home, plan)
}

func (e *engine) discardJournal(home string, info manifestInfo, stageDir string) {
	root, err := accountStateRoot(home)
	if err == nil {
		_ = removeIfExists(pendingPathFor(root, info.name))
	}
	if stageDir != "" {
		_ = cleanupStage(home, stageDir)
	}
}

func (e *engine) install(ctx context.Context, home string, info manifestInfo) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if _, err := ensurePrivateState(home); err != nil {
		return e.finishBlocked(home, info, reasonUnavailable)
	}
	stateRoot, err := accountStateRoot(home)
	if err != nil {
		return Plan{}, err
	}
	stageDir, err := os.MkdirTemp(stageRootFor(stateRoot), "stage-")
	if err != nil {
		return Plan{}, errors.New("accounttool: private staging is unavailable")
	}
	stageBase := filepath.Base(stageDir)
	journalOwned := false
	defer func() {
		if !journalOwned {
			_ = removeTreeNoFollow(stageDir)
		}
	}()

	mode, err := parseMode(info.mode)
	if err != nil {
		return e.finishBlocked(home, info, reasonUnsupported)
	}
	spec := binaryfetch.Target{
		Name: info.command, URL: info.url, SHA256: info.sha256, Archive: info.archive,
		Layout: info.layout, BinPath: info.binPath, Mode: info.mode,
		DownloadBytes: int64(info.downloadBytes), MaxExpandedBytes: info.maxExpanded,
		MaxEntries: info.maxEntries, RejectArchiveLinks: true,
	}
	downloadPath := filepath.Join(stageDir, "download")
	if err := e.fetchTarget(ctx, spec, downloadPath); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Plan{}, ctxErr
		}
		return e.finishBlocked(home, info, reasonUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if err := verifyFileExact(ctx, downloadPath, info.sha256, int64(info.downloadBytes)); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Plan{}, ctxErr
		}
		return e.finishBlocked(home, info, reasonUnavailable)
	}

	var artifactSHA, launcherSHA, launcherStage string
	var pending pendingRecord
	if info.layout == "dir" {
		extractDir := filepath.Join(stageDir, "tree")
		options := binaryfetch.ExtractOptions{
			MaxEntries: info.maxEntries, MaxExpandedBytes: info.maxExpanded,
			Context: ctx, ExclusiveFiles: true,
		}
		if _, err := binaryfetch.InspectArchiveBounded(downloadPath, info.archive, options); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Plan{}, ctxErr
			}
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if _, err := binaryfetch.ExtractArchiveBounded(downloadPath, info.archive, extractDir, options); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Plan{}, ctxErr
			}
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		artifactSHA, err = validateExtractedTree(ctx, extractDir, info)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Plan{}, ctxErr
			}
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		launcherSHA = sha256Hex(info.launcherBytes)
		launcherStage = filepath.Join(stageDir, "launcher")
		if err := os.WriteFile(launcherStage, info.launcherBytes, 0o755); err != nil {
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if err := os.Chmod(launcherStage, 0o755); err != nil {
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		pending = pendingRecord{
			Schema: stateSchema, Name: info.name, Layout: info.layout, Command: info.command,
			Version: info.version, ManifestSHA256: info.manifestSHA256, TargetSHA256: info.targetSHA256,
			ArtifactSHA256: artifactSHA, LauncherSHA256: launcherSHA, StageDir: stageBase,
		}
	} else {
		if err := binaryfetch.ValidateNotHTMLAndSized(downloadPath, info.command, 0); err != nil {
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if err := os.Chmod(downloadPath, mode); err != nil {
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		artifactSHA = info.sha256
		pending = pendingRecord{
			Schema: stateSchema, Name: info.name, Layout: info.layout, Command: info.command,
			Version: info.version, ManifestSHA256: info.manifestSHA256, TargetSHA256: info.targetSHA256,
			ArtifactSHA256: artifactSHA, StageDir: stageBase,
		}
	}
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if err := writePending(home, info, pending); err != nil {
		return Plan{}, errors.New("accounttool: could not prepare its transaction record")
	}
	journalOwned = true
	if err := e.checkFailpoint("afterJournal"); err != nil {
		return Plan{}, err
	}
	if info.layout == "dir" {
		if err := ensureOwnedParent(home, filepath.Dir(info.installPath)); err != nil {
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if err := ensureOwnedParent(home, filepath.Dir(info.launcherPath)); err != nil {
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if obs, _ := observePath(home, info.installPath, true); obs.exists || obs.unsafe {
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			return e.finishBlocked(home, info, reasonOccupied)
		}
		extractDir := filepath.Join(stageDir, "tree")
		if err := config.PublishOwnedDirectory(extractDir, info.installPath); err != nil {
			obs, _ := observePath(home, info.installPath, true)
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			if obs.exists || obs.unsafe || errors.Is(err, os.ErrExist) {
				return e.finishBlocked(home, info, reasonOccupied)
			}
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if err := e.checkFailpoint("afterTarget"); err != nil {
			return Plan{}, err
		}
		if err := publishNoReplace(launcherStage, info.launcherPath); err != nil {
			if rollbackErr := e.removeOwnedArtifact(ctx, home, info, artifactSHA, launcherSHA); rollbackErr != nil {
				return Plan{}, rollbackErr
			}
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			if errors.Is(err, os.ErrExist) {
				return e.finishBlocked(home, info, reasonOccupied)
			}
			obs, _ := observePath(home, info.launcherPath, false)
			if obs.exists || obs.unsafe {
				return e.finishBlocked(home, info, reasonOccupied)
			}
			return e.finishBlocked(home, info, reasonUnavailable)
		}
	} else {
		if err := ensureOwnedParent(home, filepath.Dir(info.installPath)); err != nil {
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if obs, _ := observePath(home, info.installPath, false); obs.exists || obs.unsafe {
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			return e.finishBlocked(home, info, reasonOccupied)
		}
		if err := publishNoReplace(downloadPath, info.installPath); err != nil {
			obs, _ := observePath(home, info.installPath, false)
			e.discardJournal(home, info, stageBase)
			journalOwned = false
			if obs.exists || obs.unsafe || errors.Is(err, os.ErrExist) {
				return e.finishBlocked(home, info, reasonOccupied)
			}
			return e.finishBlocked(home, info, reasonUnavailable)
		}
		if err := e.checkFailpoint("afterTarget"); err != nil {
			return Plan{}, err
		}
	}
	if err := e.checkFailpoint("afterLauncher"); err != nil {
		return Plan{}, err
	}
	if err := e.recordOwnership(home, info); err != nil {
		return Plan{}, errors.New("accounttool: could not record installed ownership")
	}
	if err := writeOwned(home, info, ownedFromPending(pending)); err != nil {
		return Plan{}, errors.New("accounttool: could not record installed state")
	}
	if err := cleanupStage(home, stageBase); err != nil {
		return Plan{}, errors.New("accounttool: could not clear staging")
	}
	if err := removeIfExists(pendingPathFor(stateRoot, info.name)); err != nil {
		return Plan{}, errors.New("accounttool: could not clear transaction record")
	}
	journalOwned = false
	final, err := e.reviewResolved(ctx, home, info)
	if err != nil {
		return Plan{}, err
	}
	if final.Action != actionKeep {
		return final, errors.New("accounttool: installed tool did not verify as keep")
	}
	return final, nil
}
