package releaseinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

type fullSetupRollbackState struct {
	plan          FullSetupTransitionPlan
	targetRecord  fullSetupGenerationRecord
	targetProof   *fullSetupProof
	allowedProofs []*fullSetupProof
	marker        *fullSetupTransitionMarker
	removePaths   []string
	removals      []FullSetupTransitionRemoval
	allowed       map[string]map[string]bool
}

// ReviewFullSetupRollback authenticates the retained signed generation from
// private disk evidence and returns a read-only frozen plan to restore it.
func ReviewFullSetupRollback(ctx context.Context, home string) (FullSetupTransitionPlan, error) {
	state, err := inspectFullSetupRollback(ctx, home, installtrust.ReleasePublicKey(), fullSetupToolLookup(home))
	return state.plan, err
}

// ConfirmFullSetupRollback requires the exact reviewed digest, takes the
// existing account lock, revalidates the frozen plan, and restores only the
// retained signed generation's exact unchanged files from disk evidence.
func ConfirmFullSetupRollback(ctx context.Context, home, reviewSHA256 string) (FullSetupTransitionOutcome, error) {
	return confirmFullSetupRollback(ctx, home, reviewSHA256, installtrust.ReleasePublicKey(), fullSetupToolLookup(home))
}

func normalizeFullSetupHome(home string) (string, error) {
	home = strings.TrimSpace(home)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	if err := checkRuntimePath(home); err != nil {
		return "", err
	}
	return home, nil
}

func fullSetupFileExact(path, expectedSHA string, expectedMode uint32) (bool, bool) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, false
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return true, false
	}
	if uint32(info.Mode().Perm()) != expectedMode {
		return true, false
	}
	digest, err := fileSHA256(path)
	if err != nil {
		return true, false
	}
	return true, strings.EqualFold(digest, expectedSHA)
}

func sortUniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		clean := filepath.Clean(value)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	sort.Strings(out)
	return out
}

func fullSetupLeaseOrOwnershipBlockerCode(err error) string {
	if err == nil {
		return "unsafe-path"
	}
	if strings.Contains(strings.ToLower(err.Error()), "lease") {
		return "active-lease"
	}
	if strings.Contains(strings.ToLower(err.Error()), "ownership ledger") {
		return "unclear-ownership"
	}
	return "unsafe-path"
}

func inspectFullSetupRollback(ctx context.Context, home string, anchor []byte, lookPath func(string) (string, error)) (fullSetupRollbackState, error) {
	var state fullSetupRollbackState
	normalizedHome, err := normalizeFullSetupHome(home)
	if err != nil {
		return state, err
	}
	home = normalizedHome
	target := currentTarget()
	plan := FullSetupTransitionPlan{
		SchemaVersion: FullSetupTransitionSchemaVersion, Operation: fullSetupOpRollback,
		Supported: true, Target: target, Account: "", State: "ready",
		ApprovalBoundaries: fullSetupApprovalBoundaries(target),
	}
	var blockers []FullSetupBlocker
	add := func(code, detail string) {
		blockers = append(blockers, FullSetupBlocker{Code: code, Owner: "releaseinstall", Recoverable: false, Detail: detail})
	}
	finish := func() (fullSetupRollbackState, error) {
		plan.Blockers = blockers
		plan.RemovePaths = sortUniqueStrings(state.removePaths)
		removals := append([]FullSetupTransitionRemoval(nil), state.removals...)
		sort.Slice(removals, func(i, j int) bool { return removals[i].Path < removals[j].Path })
		plan.Removals = removals
		state.removals = removals
		if len(blockers) > 0 {
			plan.State = "blocked"
		} else if state.marker != nil {
			plan.State = "recovering"
		}
		digest, err := fullSetupTransitionDigest(plan)
		if err != nil {
			return state, err
		}
		plan.ReviewSHA256 = digest
		state.plan = plan
		return state, nil
	}
	marker, markerErr := readFullSetupTransitionMarker(home)
	if markerErr != nil {
		add("transition-record-unreadable", "the interrupted full setup transition record is unreadable; preserve files and resolve it before rollback")
		return finish()
	}
	state.marker = marker
	if pending, pendingErr := readFullSetupPending(home); pendingErr != nil {
		add("full-setup-in-progress", "an interrupted full setup record is unreadable")
	} else if pending != nil {
		add("full-setup-in-progress", "an ordinary full setup repair is pending; finish or recover it before rollback")
	}
	if _, err := os.Lstat(runtimeRemovalMarkerPath(home)); err == nil {
		add("runtime-removal-in-progress", "a managed runtime removal is in progress")
	} else if !errors.Is(err, os.ErrNotExist) {
		return state, err
	}
	if err := fullSetupServicesBlock(home); err != nil {
		add("active-service", err.Error())
	}
	if principal, err := config.CurrentPrivatePrincipal(); err == nil {
		plan.Account = principal
	}
	history, historyErr := readFullSetupTransitionRecord(home)
	if historyErr != nil {
		add("transition-history-unreadable", "the full setup transition history is unreadable")
	}
	var targetManifest string
	if marker != nil {
		targetManifest = marker.Retained.ManifestSHA256
	} else if history != nil && history.RetainedManifestSHA256 != "" {
		targetManifest = history.RetainedManifestSHA256
	} else {
		add("no-retained-generation", "no retained known-good signed generation is recorded for this installation")
	}
	if !isHexSHA256(targetManifest) {
		return finish()
	}
	record, proof, err := verifyStoredFullSetupGeneration(ctx, home, anchor, target, targetManifest)
	if err != nil {
		add("retained-generation-unavailable", "the retained signed generation could not be verified from disk: "+err.Error())
		return finish()
	}
	state.targetRecord, state.targetProof = record, proof
	if !proof.Identity.SetupCompleted {
		add("retained-generation-not-ready", "the retained generation has no recorded successful setup; rollback would not restore a ready full host")
	}
	plan.RetainedGeneration = fullSetupGenerationRefFromRecord(record)
	plan.Release = fullSetupTransitionRelease(proof)
	plan.Target = record.Target
	plan.Location = FullSetupLocation{InstallDir: record.InstallDir, SourceDir: record.SourceRoot, SourceIsCache: true}
	profile, profileErr := setupcontract.ResolveAccount(record.Profile)
	if profileErr != nil || profile.Name != record.Profile {
		add("incompatible-profile", "the retained generation has no supported full profile")
	} else {
		plan.Profile = profile
		plan.Selection = FullSetupSelection{
			Profile: profile.Name, Environment: profile.Environment, InstallSource: true, InstallNodeBundle: true,
			ResourceArtifacts: record.ResourceArtifacts, RunSetup: false,
			BootstrapTools:        append([]string(nil), profile.BootstrapTools...),
			SkipGeneratedPackages: profile.SkipGeneratedPackages, SkipScenarioCLIs: profile.SkipScenarioCLIs,
		}
		plan.Dependencies = fullSetupDependencies(profile, lookPath, nil)
		for _, dep := range plan.Dependencies {
			if !dep.Present {
				add("missing-dependency", "the retained generation's profile tool is missing: "+dep.Name)
			}
		}
	}
	treeDigest, treeErr := fullSetupSourceTreeDigest(ctx, record.SourceRoot)
	if treeErr != nil || treeDigest != record.SourceTreeDigest {
		add("source-tree-changed", "the retained generation's source tree is missing or has changed; preserve it and do not claim an unknown source tree")
	}
	if repocontract.SourceDigestFromRoot(home, record.SourceRoot) != record.SourceDigest ||
		filepath.Clean(record.SourceRoot) != filepath.Clean(repocontract.SourceRootInCache(home, record.SourceDigest)) {
		add("incompatible-source-location", "the retained source tree is not its canonical verified cache location")
	}
	if err := fullSetupEvidenceReplaceable(home); err != nil {
		add("unclear-evidence", err.Error())
	}
	owned, ownedErr := fullSetupOwnedPaths(home)
	if ownedErr != nil {
		add("unclear-ownership", "could not read the existing ownership ledger: "+ownedErr.Error())
	} else {
		for _, file := range record.Files {
			if !owned[filepath.Clean(file.Path)] {
				add("unclear-ownership", "a retained generation path is not recorded in the ownership ledger: "+file.Path)
			}
		}
	}
	if ok, missing, detail := ownershipCheck(home, record.Receipt, record.Target, proof); !ok {
		detailText := detail
		if len(missing) > 0 {
			detailText += ": " + strings.Join(missing, ", ")
		}
		add("unclear-ownership", detailText)
	}
	if marker != nil {
		if marker.Retained.ManifestSHA256 != targetManifest {
			add("retained-generation-mismatch", "the transition record does not name the retained generation being reviewed")
		}
		if marker.Retained.SnapshotSHA256 != "" && marker.Retained.SnapshotSHA256 != record.SnapshotSHA256 {
			add("retained-generation-changed", "the retained generation snapshot changed after the transition review")
		}
		if filepath.Clean(marker.InstallDir) != filepath.Clean(record.InstallDir) {
			add("incompatible-location", "the transition record names a different install location")
		}
		if marker.Target != record.Target {
			add("incompatible-target", "the transition record names a different target")
		}
		if marker.Profile != record.Profile {
			add("incompatible-profile", "the transition record names a different profile")
		}
		if marker.Operation == fullSetupOpUpgrade {
			plan.From = marker.To
			plan.CurrentGeneration = FullSetupGenerationRef{
				ManifestSHA256: marker.To.ManifestSHA256, Version: marker.To.Version, Revision: marker.To.Revision,
				Channel: marker.To.Channel, SourceDigest: marker.To.SourceDigest, Publisher: marker.To.Publisher,
				Profile: record.Profile, Target: record.Target,
			}
		} else {
			plan.From = marker.From
			plan.CurrentGeneration = marker.CurrentGeneration
		}
		if evidenceProof, _, proofErr := readSignedProofForTarget(fullSetupTransitionEvidenceDir(home), anchor, record.Target); proofErr == nil {
			if !fullSetupTransitionReleased(marker.To, evidenceProof) {
				add("transition-target-mismatch", "the transition target proof does not match the recorded transition release")
			} else if marker.TargetEvidenceDigest != "" && marker.TargetEvidenceDigest != fullSetupTransitionMarkerEvidenceDigest(fullSetupTransitionEvidenceDir(home), record.Target, anchor) {
				add("transition-target-changed", "the transition target proof changed after the transition review")
			} else {
				state.allowedProofs = append(state.allowedProofs, evidenceProof)
			}
		} else if marker.TargetEvidenceDigest != "" {
			add("transition-target-proof-unavailable", "the interrupted transition target proof is missing or damaged; preserve current files")
		}
		if installedProof, _, proofErr := readFullSetupProof(home, anchor); proofErr == nil &&
			installedProof.Identity.Target == record.Target && installedProof.Identity.ManifestSHA256 != targetManifest {
			state.allowedProofs = append(state.allowedProofs, installedProof)
		}
	} else {
		installedProof, _, proofErr := readFullSetupProof(home, anchor)
		if proofErr != nil {
			add("current-proof-unavailable", "the current installation proof is missing or damaged: "+proofErr.Error())
		} else {
			state.allowedProofs = append(state.allowedProofs, installedProof)
			plan.From = fullSetupTransitionRelease(installedProof)
			currentRecord, _, captureErr := captureFullSetupGeneration(ctx, home, anchor, target, lookPath, false)
			if captureErr != nil {
				add("current-installation-not-verified", captureErr.Error())
			} else {
				plan.CurrentGeneration = fullSetupGenerationRefFromRecord(currentRecord)
			}
			readiness, inspection, err := inspectFullSetup(ctx, home, lookPath, anchor, false, target)
			if err != nil {
				return state, err
			}
			if readiness.State != "ready" || !readiness.Ready || !readiness.FullHost || inspection.conflict || inspection.pending {
				add("current-installation-not-ready", "rollback requires the current full installation to be verified ready with all required dependencies")
			}
			if installedProof.Identity.ManifestSHA256 == targetManifest {
				add("already-at-retained-generation", "the current installation is already the retained signed generation")
			}
			receipt, found, receiptErr := ReadReceipt(home)
			if receiptErr != nil {
				return state, receiptErr
			}
			if !found {
				add("current-receipt-unavailable", "the current full installation has no receipt")
			} else {
				blockers = append(blockers, fullSetupCurrentRestriction(home, installedProof, receipt)...)
				if filepath.Clean(record.InstallDir) != filepath.Clean(receipt.InstallDir) {
					add("incompatible-location", "the retained generation install location does not match the current installation")
				}
			}
			if history == nil {
				add("transition-history-missing", "no recorded upgrade links this installation to its retained predecessor")
			} else {
				if history.CurrentManifestSHA256 != installedProof.Identity.ManifestSHA256 {
					add("transition-history-mismatch", "the transition history does not match the current installed release")
				}
				if history.RetainedManifestSHA256 != targetManifest {
					add("retained-generation-mismatch", "the transition history names a different retained generation")
				}
			}
		}
	}
	if state.targetProof != nil {
		state.allowedProofs = append([]*fullSetupProof{state.targetProof}, state.allowedProofs...)
	}
	// Build every exact allowed destination from the retained generation and
	// any signed current/transition proof. Files may only be replaced or
	// removed when their current bytes and mode match one of those proofs.
	allowed := map[string]map[string]bool{}
	addSpec := func(files []FullSetupGenerationFile) {
		for _, file := range files {
			clean := filepath.Clean(file.Path)
			if allowed[clean] == nil {
				allowed[clean] = map[string]bool{}
			}
			allowed[clean][fmt.Sprintf("%s:%d", strings.ToLower(file.SHA256), file.Mode)] = true
		}
	}
	addSpec(record.Files)
	for _, allowedProof := range state.allowedProofs {
		if allowedProof == nil {
			continue
		}
		files, err := fullSetupProofExpectedFiles(home, record.Target, record.InstallDir, record.Receipt.BinaryPath, allowedProof)
		if err != nil {
			add("current-proof-unavailable", err.Error())
			continue
		}
		addSpec(files)
	}
	roots := fullSetupArtifactRoots(home, record)
	frozenRemovals := map[string]FullSetupTransitionRemoval{}
	if marker != nil && marker.Operation == fullSetupOpRollback {
		for _, removal := range marker.Removals {
			clean := filepath.Clean(removal.Path)
			if clean != "" && filepath.IsAbs(clean) {
				frozenRemovals[clean] = removal
			}
		}
		for _, path := range marker.RemovePaths {
			clean := filepath.Clean(path)
			if clean == "" || !filepath.IsAbs(clean) {
				continue
			}
			if _, ok := frozenRemovals[clean]; ok {
				continue
			}
			keys := make([]string, 0, len(allowed[clean]))
			for key := range allowed[clean] {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			if len(keys) > 0 {
				sha, modeText, _ := strings.Cut(keys[0], ":")
				var mode uint64
				_, err := fmt.Sscanf(modeText, "%d", &mode)
				if err == nil {
					frozenRemovals[clean] = FullSetupTransitionRemoval{Path: clean, SHA256: sha, Mode: uint32(mode), Present: true}
				}
			}
		}
	}
	targetPaths := map[string]bool{}
	for _, file := range record.Files {
		clean := filepath.Clean(file.Path)
		targetPaths[clean] = true
		if err := fullSetupRefuseHeldLease(clean, fullSetupArtifactSubject(clean)); err != nil {
			add("active-lease", err.Error())
		}
		info, statErr := os.Lstat(clean)
		if errors.Is(statErr, os.ErrNotExist) {
			if marker == nil {
				add("modified-current-file", "a current installed file is missing; review repair before rollback: "+clean)
			}
			continue
		}
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
			add("modified-current-file", "a current installed file is redirected or not regular; preserve it: "+clean)
			continue
		}
		if err := fullSetupValidateAncestors(home, roots, clean); err != nil {
			add("unsafe-path", err.Error())
			continue
		}
		digest, err := fileSHA256(clean)
		if err != nil {
			add("modified-current-file", "could not verify a current installed file: "+clean)
			continue
		}
		key := fmt.Sprintf("%s:%d", strings.ToLower(digest), uint32(info.Mode().Perm()))
		if !allowed[clean][key] {
			add("modified-current-file", "a current installed file has changed; preserve it instead of overwriting it: "+clean)
			continue
		}
		if _, err := fullSetupValidateOwnedLeaf(home, roots, clean, strings.ToLower(digest), uint32(info.Mode().Perm())); err != nil {
			add("unsafe-path", err.Error())
		}
	}
	removalCandidates := map[string]bool{}
	for path := range allowed {
		if !targetPaths[path] {
			removalCandidates[path] = true
		}
	}
	for path := range frozenRemovals {
		if !targetPaths[path] {
			removalCandidates[path] = true
		}
	}
	candidatePaths := make([]string, 0, len(removalCandidates))
	for path := range removalCandidates {
		candidatePaths = append(candidatePaths, path)
	}
	sort.Strings(candidatePaths)
	for _, path := range candidatePaths {
		hashes := allowed[path]
		info, statErr := os.Lstat(path)
		if frozen, ok := frozenRemovals[path]; ok {
			if !frozen.Present {
				if statErr == nil {
					add("modified-current-file", "a path authorized as absent appeared before rollback; preserve it: "+path)
				} else if !errors.Is(statErr, os.ErrNotExist) {
					add("modified-current-file", "could not inspect an absent-approved path: "+path)
				} else {
					state.removals = append(state.removals, frozen)
				}
				continue
			}
			if errors.Is(statErr, os.ErrNotExist) {
				if marker != nil && marker.Operation == fullSetupOpRollback {
					state.removals = append(state.removals, frozen)
					continue
				}
				add("modified-current-file", "a reviewed newer-release-only file disappeared before rollback: "+path)
				continue
			}
			if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
				add("modified-current-file", "a newer-release-only file is redirected or not regular; preserve it: "+path)
				continue
			}
			key := fmt.Sprintf("%s:%d", strings.ToLower(frozen.SHA256), frozen.Mode)
			if len(hashes) > 0 && !hashes[key] {
				add("modified-current-file", "a reviewed removal no longer matches any signed proof; preserve it: "+path)
				continue
			}
			if err := fullSetupCheckLeaseAndOwnership(home, roots, path, frozen.SHA256, frozen.Mode); err != nil {
				add(fullSetupLeaseOrOwnershipBlockerCode(err), err.Error())
				continue
			}
			state.removals = append(state.removals, frozen)
			state.removePaths = append(state.removePaths, path)
			continue
		}
		if errors.Is(statErr, os.ErrNotExist) {
			keys := make([]string, 0, len(hashes))
			for key := range hashes {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			if len(keys) == 0 {
				continue
			}
			sha, modeText, _ := strings.Cut(keys[0], ":")
			var mode uint64
			_, err := fmt.Sscanf(modeText, "%d", &mode)
			if err != nil {
				add("current-proof-unavailable", "newer-release-only path has no valid expected mode: "+path)
				continue
			}
			state.removals = append(state.removals, FullSetupTransitionRemoval{Path: path, SHA256: sha, Mode: uint32(mode), Present: false})
			continue
		}
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
			add("modified-current-file", "a file added by the newer release has changed or is redirected; preserve it: "+path)
			continue
		}
		if err := fullSetupValidateAncestors(home, roots, path); err != nil {
			add("unsafe-path", err.Error())
			continue
		}
		digest, err := fileSHA256(path)
		if err != nil {
			add("modified-current-file", "could not verify a newer release file: "+path)
			continue
		}
		key := fmt.Sprintf("%s:%d", strings.ToLower(digest), uint32(info.Mode().Perm()))
		if !hashes[key] {
			add("modified-current-file", "a file added by the newer release has changed; preserve it: "+path)
			continue
		}
		if ownedErr == nil && !owned[path] {
			add("unclear-ownership", "a file added by the newer release is not recorded in the ownership ledger: "+path)
			continue
		}
		if err := fullSetupCheckLeaseAndOwnership(home, roots, path, strings.ToLower(digest), uint32(info.Mode().Perm())); err != nil {
			add(fullSetupLeaseOrOwnershipBlockerCode(err), err.Error())
			continue
		}
		state.removals = append(state.removals, FullSetupTransitionRemoval{
			Path: path, SHA256: strings.ToLower(digest), Mode: uint32(info.Mode().Perm()), Present: true,
		})
		state.removePaths = append(state.removePaths, path)
	}
	state.allowed = allowed
	return finish()
}

func fullSetupTransitionMarkerEvidenceDigest(dir string, target publicbundle.Target, anchor []byte) string {
	_, raw, err := readSignedProofForTarget(dir, anchor, target)
	if err != nil {
		return ""
	}
	return fullSetupEvidenceDigest(raw)
}

func restoreFullSetupSnapshotFile(ctx context.Context, source, destination, expected string, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("retained generation source file is not regular")
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	directory := filepath.Dir(destination)
	dirInfo, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || dirInfo.Mode()&os.ModeIrregular != 0 {
		return errors.New("retained file target parent is redirected or not a directory")
	}
	staged, err := os.CreateTemp(directory, "."+filepath.Base(destination)+".restore-*")
	if err != nil {
		return err
	}
	stagedPath := staged.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(stagedPath)
		}
	}()
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(staged, hasher), in); err != nil {
		_ = staged.Close()
		return err
	}
	if actual := hex.EncodeToString(hasher.Sum(nil)); !strings.EqualFold(actual, expected) {
		_ = staged.Close()
		return errors.New("retained generation file bytes do not match the signed evidence")
	}
	if err := staged.Chmod(mode); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Sync(); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if err := platformgo.AtomicReplace(stagedPath, destination); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func confirmFullSetupRollback(ctx context.Context, home, reviewSHA256 string, anchor []byte, lookPath func(string) (string, error)) (FullSetupTransitionOutcome, error) {
	reviewSHA256 = strings.TrimSpace(strings.ToLower(reviewSHA256))
	if !isHexSHA256(reviewSHA256) {
		return FullSetupTransitionOutcome{}, errors.New("a valid reviewed full setup transition digest is required")
	}
	normalizedHome, err := normalizeFullSetupHome(home)
	if err != nil {
		return FullSetupTransitionOutcome{}, err
	}
	home = normalizedHome
	unlock, err := runtimeLock(ctx, home)
	if err != nil {
		return FullSetupTransitionOutcome{}, err
	}
	defer unlock()
	state, err := inspectFullSetupRollback(ctx, home, anchor, lookPath)
	if err != nil {
		return FullSetupTransitionOutcome{Plan: state.plan}, err
	}
	plan := state.plan
	if plan.ReviewSHA256 != reviewSHA256 {
		return FullSetupTransitionOutcome{Plan: plan}, errors.New("the reviewed full setup rollback, retained generation or files changed. Review the new plan")
	}
	if len(plan.Blockers) > 0 {
		return FullSetupTransitionOutcome{Plan: plan}, errors.New("full setup rollback is blocked: " + fullSetupBlockerDetails(plan.Blockers))
	}
	record := state.targetRecord
	marker := fullSetupTransitionMarker{
		SchemaVersion: fullSetupTransitionSchemaVersion, Operation: fullSetupOpRollback,
		ReviewSHA256: plan.ReviewSHA256, From: plan.From, To: plan.From,
		Retained: plan.RetainedGeneration, CurrentGeneration: plan.CurrentGeneration,
		Target: record.Target, Profile: record.Profile, InstallDir: record.InstallDir,
		SourceRootFrom: plan.Location.SourceDir, SourceRootTo: record.SourceRoot,
		RemovePaths: append([]string(nil), plan.RemovePaths...),
		Removals:    append([]FullSetupTransitionRemoval(nil), plan.Removals...),
	}
	if currentReceipt, found, _ := ReadReceipt(home); found {
		marker.SourceRootFrom = currentReceipt.SourceRoot
	}
	if state.marker != nil {
		marker.TargetEvidenceDigest = state.marker.TargetEvidenceDigest
	}
	if err := writeFullSetupTransitionMarker(home, marker); err != nil {
		return FullSetupTransitionOutcome{Plan: plan}, err
	}
	// Restore exact retained files from private snapshot bytes under each
	// artifact subject lock, revalidating bytes, mode, ancestors, owner and
	// leases at the point of effect.
	for _, file := range record.Files {
		if err := ctx.Err(); err != nil {
			return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback stopped before every retained file was restored. Retry the same reviewed plan."}, err
		}
		if err := fullSetupRestoreGuarded(ctx, home, record, file, state.allowed, state.marker != nil); err != nil {
			return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback stopped before overwriting a changed or leased target file. Retry the same reviewed plan."}, err
		}
	}
	resumingRollback := state.marker != nil && state.marker.Operation == fullSetupOpRollback
	for _, removal := range plan.Removals {
		if err := ctx.Err(); err != nil {
			return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback stopped before every newer-release-only file was removed. Retry the same reviewed plan."}, err
		}
		if err := fullSetupGuardRemoveExact(ctx, home, record, removal, resumingRollback); err != nil {
			return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback refused a changed, leased or unowned newer-release-only file before removal."}, err
		}
	}
	if err := writeSourceRootPointer(home, record.SourceRoot); err != nil {
		return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback stopped while restoring the source root pointer. Retry the same reviewed plan."}, err
	}
	if _, err := writeReceipt(home, record.Receipt); err != nil {
		return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback stopped while restoring the installation receipt. Retry the same reviewed plan."}, err
	}
	evidenceFiles, _, err := readFullSetupEvidenceFiles(filepath.Join(fullSetupGenerationDir(home, record.ManifestSHA256), fullSetupGenerationEvidenceName), record.ResourceArtifacts)
	if err != nil {
		return FullSetupTransitionOutcome{Plan: plan}, err
	}
	if err := publishFullSetupEvidence(ctx, home, evidenceFiles); err != nil {
		return FullSetupTransitionOutcome{Plan: plan, Message: "Rollback stopped while restoring the signed evidence. Retry the same reviewed plan."}, err
	}
	readiness, verifyErr := verifyFullSetupForTargetWithAnchor(ctx, home, lookPath, anchor, true, record.Target)
	outcome := FullSetupTransitionOutcome{
		Plan: plan,
		Result: Result{
			InstallDir: record.InstallDir, BinaryPath: record.Receipt.BinaryPath,
			SourceRoot: record.SourceRoot, ReceiptPath: ReceiptPath(home),
		},
		ReceiptPath: ReceiptPath(home),
	}
	if verifyErr != nil {
		return outcome, verifyErr
	}
	outcome.Verification = readiness
	if !readiness.Ready || !readiness.FullHost {
		outcome.Message = "The retained files were restored but verification did not report ready. Keep the transition record and retry the same reviewed rollback."
		return outcome, errors.New("the restored full setup is not ready: " + readiness.Message)
	}
	if err := writeFullSetupTransitionRecord(home, fullSetupTransitionRecord{
		SchemaVersion: fullSetupTransitionSchemaVersion, CurrentManifestSHA256: record.ManifestSHA256,
	}); err != nil {
		outcome.Message = "The retained generation is ready but the transition record could not be updated. Retry the same reviewed rollback."
		return outcome, err
	}
	if err := clearFullSetupTransitionMarker(home); err != nil {
		outcome.Message = "The retained generation is ready but the temporary transition record could not be cleared. Retry the same reviewed rollback."
		return outcome, err
	}
	finalReadiness, err := verifyFullSetupForTargetWithAnchor(ctx, home, lookPath, anchor, false, record.Target)
	if err != nil {
		return outcome, err
	}
	outcome.Verification = finalReadiness
	if !finalReadiness.Ready || !finalReadiness.FullHost {
		outcome.Message = "The retained generation did not verify ready after rollback."
		return outcome, errors.New("the rolled-back full setup did not verify ready: " + finalReadiness.Message)
	}
	warnings := pruneFullSetupGenerations(ctx, home, anchor, record.Target, record.ManifestSHA256)
	outcome.Complete = true
	outcome.Message = "Rolled back to the retained known-good signed full local Vrooli host generation and preserved app data and unrelated files."
	if len(warnings) > 0 {
		outcome.Message += " Preserved uncertain retained generation state: " + strings.Join(warnings, "; ")
	}
	return outcome, nil
}
