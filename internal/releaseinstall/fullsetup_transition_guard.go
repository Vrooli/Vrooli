package releaseinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	platformgo "github.com/vrooli/platform-go"
	nodestate "github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/artifactlease"
	"github.com/vrooli/vrooli/internal/artifactledger"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func fullSetupArtifactRoots(home string, record fullSetupGenerationRecord) []string {
	return []string{filepath.Clean(record.InstallDir), nodestate.RuntimeArtifactsDir(home)}
}

func fullSetupArtifactSubject(path string) string {
	clean := filepath.Clean(path)
	if strings.HasSuffix(clean, publicbundle.SidecarSuffix) {
		return strings.TrimSuffix(clean, publicbundle.SidecarSuffix)
	}
	return clean
}

func fullSetupArtifactRootFor(path string, roots []string) (string, bool) {
	clean := filepath.Clean(path)
	for _, root := range roots {
		root = filepath.Clean(root)
		if clean == root || !within(clean, root) {
			continue
		}
		return root, true
	}
	return "", false
}

func fullSetupValidateAncestors(home string, roots []string, path string) error {
	return validateTransitionAncestors(home, roots, path, config.VerifyAccountHome, config.PrivatePathOwner)
}

// Only the profile can be provisioned by Windows. The account must own
// every directory from the profile down to the artifact's parent.
func validateTransitionAncestors(home string, roots []string, path string,
	verifyHome func(string, os.FileInfo, string) error,
	ownerOf func(string, os.FileInfo) (string, error),
) error {
	home = filepath.Clean(strings.TrimSpace(home))
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(home) || !filepath.IsAbs(path) || path == home || !within(path, home) {
		return errors.New("artifact path is outside the current account home")
	}
	if _, ok := fullSetupArtifactRootFor(path, roots); !ok {
		return errors.New("artifact path is outside the verified installation roots")
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return err
	}
	checkDir := func(dir string) error {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
			return fmt.Errorf("ancestor %s is redirected, a reparse point or not a directory", dir)
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil || !strings.EqualFold(filepath.Clean(resolved), dir) {
			return fmt.Errorf("ancestor %s resolves through a redirected path", dir)
		}
		if dir == home {
			if err := verifyHome(dir, info, principal); err != nil {
				return fmt.Errorf("account home %s: %w", dir, err)
			}
			return nil
		}
		owner, err := ownerOf(dir, info)
		if err != nil {
			return err
		}
		if owner != principal {
			return fmt.Errorf("ancestor %s is owned by %s, not the current account %s", dir, owner, principal)
		}
		return nil
	}
	if err := checkDir(home); err != nil {
		return err
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("artifact path is not contained in the current account home")
	}
	parts := strings.Split(rel, string(filepath.Separator))
	current := home
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		if err := checkDir(current); err != nil {
			return err
		}
	}
	return nil
}

func fullSetupValidateOwnedLeaf(home string, roots []string, path, expectedSHA string, expectedMode uint32) (os.FileInfo, error) {
	if !isHexSHA256(expectedSHA) {
		return nil, errors.New("expected artifact digest is invalid")
	}
	if expectedMode&^uint32(fullSetupGenerationModeMask) != 0 {
		return nil, errors.New("expected artifact mode is invalid")
	}
	if err := fullSetupValidateAncestors(home, roots, path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
		return nil, fmt.Errorf("%s is not a regular non-symlink file", path)
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return nil, err
	}
	owner, err := config.PrivatePathOwner(path, info)
	if err != nil {
		return nil, err
	}
	if owner != principal {
		return nil, fmt.Errorf("%s is owned by %s, not the current account %s", path, owner, principal)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(filepath.Clean(resolved), filepath.Clean(path)) {
		return nil, fmt.Errorf("%s resolves through a redirected path", path)
	}
	if uint32(info.Mode().Perm()) != expectedMode {
		return nil, fmt.Errorf("%s has changed file permissions", path)
	}
	digest, err := fileSHA256(path)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(digest, expectedSHA) {
		return nil, fmt.Errorf("%s has changed bytes", path)
	}
	return info, nil
}

func fullSetupCheckOwnedPath(home, path string) error {
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return fmt.Errorf("load ownership ledger: %w", err)
	}
	clean := filepath.Clean(path)
	found := false
	for _, entry := range record.Entries {
		if filepath.Clean(entry.Path) == clean && (entry.Scope == cliinstall.ScopeRuntime || entry.Scope == cliinstall.ScopeAgent) {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("%s is not recorded in the ownership ledger", path)
	}
	return nil
}

func fullSetupRefuseHeldLease(paths ...string) error {
	seen := map[string]bool{}
	now := time.Now().UTC()
	for _, path := range paths {
		clean := filepath.Clean(strings.TrimSpace(path))
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		lease, found, err := artifactlease.Load(clean)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		expiresAt := strings.TrimSpace(lease.ExpiresAt)
		if expiresAt == "" {
			return fmt.Errorf("artifact lease %s has no readable expiry; preserve the path", artifactlease.Path(clean))
		}
		expires, err := time.Parse(time.RFC3339Nano, expiresAt)
		if err != nil {
			return fmt.Errorf("artifact lease %s has no readable expiry; preserve the path", artifactlease.Path(clean))
		}
		if now.Before(expires) {
			return fmt.Errorf("artifact lease %s is held until %s", artifactlease.Path(clean), expiresAt)
		}
	}
	return nil
}

func fullSetupCheckLeaseAndOwnership(home string, roots []string, path, expectedSHA string, expectedMode uint32) error {
	if err := fullSetupValidateAncestors(home, roots, path); err != nil {
		return err
	}
	if err := fullSetupRefuseHeldLease(path, fullSetupArtifactSubject(path)); err != nil {
		return err
	}
	if _, err := fullSetupValidateOwnedLeaf(home, roots, path, expectedSHA, expectedMode); err != nil {
		return err
	}
	return fullSetupCheckOwnedPath(home, path)
}

func fullSetupForgetExactOwnedPaths(home string, paths ...string) error {
	targets := map[string]bool{}
	for _, path := range paths {
		clean := filepath.Clean(strings.TrimSpace(path))
		if clean != "" && filepath.IsAbs(clean) {
			targets[clean] = true
		}
	}
	if len(targets) == 0 {
		return nil
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return fmt.Errorf("load ownership ledger: %w", err)
	}
	kept := make([]cliinstall.InstallEntry, 0, len(record.Entries))
	changed := false
	for _, entry := range record.Entries {
		artifactKind := entry.Kind == cliinstall.EntryFile || entry.Kind == cliinstall.EntryBinary || entry.Kind == cliinstall.EntryDirectory
		if artifactKind && (entry.Scope == cliinstall.ScopeRuntime || entry.Scope == cliinstall.ScopeAgent) &&
			targets[filepath.Clean(entry.Path)] {
			changed = true
			continue
		}
		kept = append(kept, entry)
	}
	if !changed {
		return nil
	}
	record.Entries = kept
	return cliinstall.WriteInstallRecord(home, record)
}

func fullSetupGuardRemoveExact(ctx context.Context, home string, record fullSetupGenerationRecord, removal fullSetupTransitionRemovalPath, resuming bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean := filepath.Clean(removal.Path)
	if clean == "" || !filepath.IsAbs(clean) || clean != removal.Path {
		return errors.New("reviewed removal path is not a canonical absolute path")
	}
	roots := fullSetupArtifactRoots(home, record)
	if !removal.Present {
		if _, err := os.Lstat(clean); err == nil {
			return fmt.Errorf("a path authorized as absent appeared before removal; preserve it: %s", clean)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if _, err := os.Lstat(clean); errors.Is(err, os.ErrNotExist) {
		if !resuming {
			return fmt.Errorf("a reviewed removal path disappeared before removal: %s", clean)
		}
		_ = artifactlease.Remove(clean)
		return fullSetupForgetExactOwnedPaths(home, clean)
	} else if err != nil {
		return err
	}
	if err := fullSetupCheckLeaseAndOwnership(home, roots, clean, removal.SHA256, removal.Mode); err != nil {
		return err
	}
	ledger, err := artifactledger.New(home)
	if err != nil {
		return fmt.Errorf("open removal ledger: %w", err)
	}
	subject := fullSetupArtifactSubject(clean)
	verify := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return fullSetupCheckLeaseAndOwnership(home, roots, clean, removal.SHA256, removal.Mode)
	}
	removeErr := ledger.Guard(artifactledger.Removal{
		Path: clean, Subject: subject, Kind: "full-setup-transition-file",
		Component: "releaseinstall.ConfirmFullSetupRollback",
		Predicate: "reviewed full setup rollback removes only exact owned, unleased newer-release-only signed files",
		Verify:    verify,
	}, func() error {
		if err := verify(); err != nil {
			return err
		}
		return os.Remove(clean)
	})
	if removeErr != nil {
		if errors.Is(removeErr, fs.ErrNotExist) {
			if !resuming {
				return fmt.Errorf("a reviewed removal path disappeared before removal: %s", clean)
			}
		} else {
			return removeErr
		}
	}
	if err := artifactlease.Remove(clean); err != nil {
		return err
	}
	return fullSetupForgetExactOwnedPaths(home, clean)
}

func fullSetupRestoreGuarded(ctx context.Context, home string, record fullSetupGenerationRecord, file FullSetupGenerationFile, allowed map[string]map[string]bool, markerPresent bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean := filepath.Clean(file.Path)
	roots := fullSetupArtifactRoots(home, record)
	if _, ok := fullSetupArtifactRootFor(clean, roots); !ok {
		return errors.New("retained target path is outside the verified installation roots")
	}
	if err := fullSetupValidateAncestors(home, roots, clean); err != nil {
		return err
	}
	subject := fullSetupArtifactSubject(clean)
	unlock, err := platformgo.AcquireFileLockContext(ctx, subject+".lock")
	if err != nil {
		return fmt.Errorf("lock %s before restoring retained file: %w", subject, err)
	}
	defer unlock()
	if err := fullSetupValidateAncestors(home, roots, clean); err != nil {
		return err
	}
	if err := fullSetupRefuseHeldLease(clean, subject); err != nil {
		return err
	}
	info, statErr := os.Lstat(clean)
	switch {
	case statErr == nil:
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
			return fmt.Errorf("retained target %s is redirected or not a regular file; preserve it", clean)
		}
		principal, err := config.CurrentPrivatePrincipal()
		if err != nil {
			return err
		}
		owner, err := config.PrivatePathOwner(clean, info)
		if err != nil {
			return err
		}
		if owner != principal {
			return fmt.Errorf("retained target %s is owned by %s, not the current account %s", clean, owner, principal)
		}
		resolved, err := filepath.EvalSymlinks(clean)
		if err != nil || !strings.EqualFold(filepath.Clean(resolved), clean) {
			return fmt.Errorf("retained target %s resolves through a redirected path", clean)
		}
		digest, err := fileSHA256(clean)
		if err != nil {
			return err
		}
		key := fmt.Sprintf("%s:%d", strings.ToLower(digest), uint32(info.Mode().Perm()))
		if !allowed[clean][key] {
			return fmt.Errorf("retained target %s changed after review; preserve it instead of overwriting", clean)
		}
	case errors.Is(statErr, os.ErrNotExist):
		if !markerPresent {
			return fmt.Errorf("retained target %s is missing without an interrupted transition; preserve the state and review again", clean)
		}
	default:
		return statErr
	}
	if err := fullSetupCheckOwnedPath(home, clean); err != nil {
		return err
	}
	source := filepath.Join(fullSetupGenerationDir(home, record.ManifestSHA256), filepath.FromSlash(file.Stored))
	if err := restoreFullSetupSnapshotFile(ctx, source, clean, file.SHA256, os.FileMode(file.Mode)); err != nil {
		return err
	}
	if _, err := fullSetupValidateOwnedLeaf(home, roots, clean, file.SHA256, file.Mode); err != nil {
		return fmt.Errorf("verify restored retained file: %w", err)
	}
	return nil
}

func fullSetupTransitionProofAllowedNames() map[string]bool {
	return map[string]bool{
		ManifestAsset: true, SignatureAsset: true, PublicKeyAsset: true, InfoAsset: true, ResourceIndexAsset: true,
	}
}

// discardFullSetupPrivateStage removes only exact files this owner staged. Any
// unknown file or directory is preserved and reported; no broad RemoveAll is
// used on a potentially long-lived directory.
func discardFullSetupPrivateStage(stage string, allowEvidence bool) error {
	if strings.TrimSpace(stage) == "" {
		return nil
	}
	info, err := os.Lstat(stage)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(stage, info, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(stage, entry.Name())
		if _, err := os.Lstat(path); err != nil {
			return err
		}
		switch entry.Name() {
		case fullSetupGenerationMetaName:
			if err := config.RemovePrivateFileDurable(path, config.PrivatePathPolicy{}); err != nil {
				return err
			}
		case fullSetupGenerationEvidenceName, fullSetupGenerationFilesName:
			if !entry.IsDir() {
				return fmt.Errorf("staged %s is not a plain directory; preserve it", entry.Name())
			}
			if err := discardFullSetupStageDirectory(path, entry.Name() == fullSetupGenerationEvidenceName); err != nil {
				return err
			}
		default:
			if allowEvidence && fullSetupTransitionProofAllowedNames()[entry.Name()] && !entry.IsDir() {
				if err := config.RemovePrivateFileDurable(path, config.PrivatePathPolicy{}); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("staged directory contains unknown entry %q; preserve it", entry.Name())
		}
	}
	entries, err = os.ReadDir(stage)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("staged directory still contains unknown entries; preserve it")
	}
	if err := os.Remove(stage); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func discardFullSetupStageDirectory(dir string, evidence bool) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if entry.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("staged directory contains unknown nested entry %q; preserve it", entry.Name())
		}
		if evidence {
			if !fullSetupEvidenceFileNames[entry.Name()] {
				return fmt.Errorf("staged evidence contains unknown file %q; preserve it", entry.Name())
			}
		} else if !isFullSetupStoredFileName(entry.Name()) {
			return fmt.Errorf("staged files contain unknown file %q; preserve it", entry.Name())
		}
		if err := config.RemovePrivateFileDurable(path, config.PrivatePathPolicy{}); err != nil {
			return err
		}
	}
	return os.Remove(dir)
}

func isFullSetupStoredFileName(name string) bool {
	if len(name) != 6 {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// pruneFullSetupGenerations keeps only the current and retained generation
// snapshots. Unknown, tampered or unsafe directories are preserved and
// reported. Canonical source caches are never touched here.
func pruneFullSetupGenerations(ctx context.Context, home string, anchor []byte, target publicbundle.Target, keep ...string) []string {
	root := fullSetupGenerationRoot(home)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []string{"could not inspect retained generations: " + err.Error()}
	}
	keepSet := map[string]bool{}
	for _, manifest := range keep {
		if isHexSHA256(manifest) {
			keepSet[manifest] = true
		}
	}
	ledger, ledgerErr := artifactledger.New(home)
	var warnings []string
	for _, entry := range entries {
		manifest := entry.Name()
		if !entry.IsDir() || !isHexSHA256(manifest) || keepSet[manifest] {
			if entry.IsDir() && !isHexSHA256(manifest) && !strings.HasPrefix(manifest, ".") {
				warnings = append(warnings, "preserved unknown generation entry "+manifest)
			}
			continue
		}
		record, _, err := verifyStoredFullSetupGeneration(ctx, home, anchor, target, manifest)
		if err != nil {
			warnings = append(warnings, "preserved unverifiable generation "+manifest+": "+err.Error())
			continue
		}
		if ledgerErr != nil {
			warnings = append(warnings, "preserved generation "+manifest+": removal ledger unavailable: "+ledgerErr.Error())
			continue
		}
		dir := fullSetupGenerationDir(home, manifest)
		err = ledger.Record(artifactledger.Removal{
			Path: dir, Kind: "full-setup-retained-generation", Component: "releaseinstall.pruneFullSetupGenerations",
			Predicate: "verified signed generation is no longer current or retained by transition history",
		}, func() error {
			return removeVerifiedFullSetupGenerationTree(dir, record)
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			warnings = append(warnings, "preserved generation "+manifest+": "+err.Error())
			continue
		}
		if err := fullSetupForgetExactOwnedPaths(home, dir); err != nil {
			warnings = append(warnings, "retained generation removed but ownership entry cleanup failed: "+err.Error())
		}
	}
	return warnings
}

func removeVerifiedFullSetupGenerationTree(dir string, record fullSetupGenerationRecord) error {
	topAllowed := map[string]bool{fullSetupGenerationMetaName: true, fullSetupGenerationEvidenceName: true, fullSetupGenerationFilesName: true}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !topAllowed[entry.Name()] {
			return fmt.Errorf("generation contains unknown entry %q; preserve it", entry.Name())
		}
	}
	evidenceDir := filepath.Join(dir, fullSetupGenerationEvidenceName)
	evidenceNames := []string{ManifestAsset, SignatureAsset, PublicKeyAsset, InfoAsset, fullSetupEvidenceIdentityName}
	if record.ResourceArtifacts {
		evidenceNames = append(evidenceNames, ResourceIndexAsset)
	}
	if err := verifyAndRemoveGenerationDirFiles(evidenceDir, evidenceNames); err != nil {
		return err
	}
	storedNames := make([]string, 0, len(record.Files))
	for _, file := range record.Files {
		storedNames = append(storedNames, filepath.Base(file.Stored))
	}
	if err := verifyAndRemoveGenerationDirFiles(filepath.Join(dir, fullSetupGenerationFilesName), storedNames); err != nil {
		return err
	}
	if err := config.RemovePrivateFileDurable(filepath.Join(dir, fullSetupGenerationMetaName), config.PrivatePathPolicy{}); err != nil {
		return err
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("generation directory still has unknown entries; preserve it")
	}
	return os.Remove(dir)
}

func verifyAndRemoveGenerationDirFiles(dir string, expected []string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, name := range expected {
		allowed[name] = true
	}
	for _, entry := range entries {
		if entry.IsDir() || !allowed[entry.Name()] {
			return fmt.Errorf("generation directory %s contains unknown entry %q; preserve it", filepath.Base(dir), entry.Name())
		}
	}
	for _, name := range expected {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := config.RemovePrivateFileDurable(path, config.PrivatePathPolicy{}); err != nil {
			return err
		}
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("generation directory %s still contains unknown entries; preserve it", filepath.Base(dir))
	}
	return os.Remove(dir)
}
