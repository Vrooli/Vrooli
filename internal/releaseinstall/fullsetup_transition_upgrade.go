package releaseinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	"golang.org/x/mod/semver"
)

func fullSetupPreparedProof(prepared *preparedFullSetup, plan FullSetupPlan) (*fullSetupProof, error) {
	if prepared == nil {
		return nil, errors.New("prepared release is unavailable")
	}
	resourceArtifacts := false
	var resourceRaw []byte
	if plan.Selection.ResourceArtifacts {
		if _, ok := prepared.manifest[ResourceIndexAsset]; ok {
			raw, err := readRegular(prepared.files[ResourceIndexAsset], 16<<20)
			if err != nil {
				return nil, err
			}
			if hashBytes(raw) != prepared.manifest[ResourceIndexAsset] {
				return nil, errors.New("prepared release resource index changed after review")
			}
			if _, err := parseResourceArtifacts(raw, prepared.manifest, plan.Target.OS, plan.Target.Arch); err != nil {
				return nil, err
			}
			resourceRaw = raw
			resourceArtifacts = true
		}
	}
	return &fullSetupProof{
		Identity: fullSetupEvidence{
			SchemaVersion: fullSetupEvidenceSchemaVersion, Version: plan.Release.Version,
			Revision: plan.Release.Revision, Channel: plan.Release.Channel, Dirty: plan.Release.Dirty,
			BuiltAt: plan.Release.BuiltAt, SourceDigest: plan.Release.SourceDigest,
			Publisher: plan.Release.Publisher, ManifestSHA256: plan.Release.ManifestSHA256,
			Target: plan.Target, Profile: plan.Profile.Name, ResourceArtifacts: resourceArtifacts,
		},
		Manifest: prepared.manifest, Info: prepared.info, ResourceIndexRaw: resourceRaw,
	}, nil
}

func fullSetupPreparedProofFiles(prepared *preparedFullSetup, selection FullSetupSelection) (map[string][]byte, error) {
	files := make(map[string][]byte, 5)
	names := []string{ManifestAsset, SignatureAsset, PublicKeyAsset, InfoAsset}
	if selection.ResourceArtifacts {
		if _, ok := prepared.manifest[ResourceIndexAsset]; ok {
			names = append(names, ResourceIndexAsset)
		}
	}
	for _, name := range names {
		path, ok := prepared.files[name]
		if !ok {
			return nil, fmt.Errorf("prepared release has no %s", name)
		}
		raw, err := readRegular(path, fullSetupMaxAssetBytes)
		if err != nil {
			return nil, err
		}
		if expected, ok := prepared.manifest[name]; ok && hashBytes(raw) != expected {
			return nil, fmt.Errorf("prepared release %s changed after review", name)
		}
		files[name] = raw
	}
	return files, nil
}

func fullSetupServicesBlock(home string) error {
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return err
	}
	for _, entry := range record.Entries {
		if entry.Kind == cliinstall.EntryService && (entry.Scope == cliinstall.ScopeAgent || entry.Scope == cliinstall.ScopeRuntime) {
			return errors.New("an installed service still uses this full setup. Disconnect the service before changing releases")
		}
	}
	if runtime.GOOS == "windows" {
		cfgDir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		state := nodestate.DefaultStateDir("windows", home, os.Getenv)
		if err := verifyDetachedTask(cfgDir, state, platformgo.ObserveWindowsTask); err != nil {
			return err
		}
	}
	return nil
}

func fullSetupOwnedPaths(home string) (map[string]bool, error) {
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]bool, len(record.Entries))
	for _, entry := range record.Entries {
		owned[filepath.Clean(entry.Path)] = true
	}
	return owned, nil
}

func fullSetupTransitionReleased(ref FullSetupRelease, proof *fullSetupProof) bool {
	if proof == nil {
		return false
	}
	identity := proof.Identity
	return ref.Version == identity.Version && ref.Revision == identity.Revision &&
		ref.Channel == identity.Channel && ref.SourceDigest == identity.SourceDigest &&
		ref.ManifestSHA256 == identity.ManifestSHA256 && ref.Publisher == identity.Publisher
}

func fullSetupTransitionDigest(plan FullSetupTransitionPlan) (string, error) {
	plan.ReviewSHA256 = ""
	plan.State = ""
	plan.Blockers = nil
	plan.Dependencies = fullSetupDependencyPins(plan.Dependencies)
	plan.Footprint.Volumes = append([]FullSetupVolume(nil), plan.Footprint.Volumes...)
	for i := range plan.Footprint.Volumes {
		plan.Footprint.Volumes[i].FreeBytes = 0
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return hashBytes(raw), nil
}

func fullSetupTransitionRelease(proof *fullSetupProof) FullSetupRelease {
	identity := proof.Identity
	return FullSetupRelease{
		Version: identity.Version, Revision: identity.Revision, Channel: identity.Channel,
		Dirty: identity.Dirty, BuiltAt: identity.BuiltAt, SourceDigest: identity.SourceDigest,
		Publisher: identity.Publisher, ManifestSHA256: identity.ManifestSHA256,
	}
}

func fullSetupReleaseFromPlan(plan FullSetupPlan) FullSetupRelease {
	return plan.Release
}

func fullSetupTransitionBaseBlockers(ctx context.Context, home string, target publicbundle.Target, lookPath func(string) (string, error), anchor []byte) (FullSetupReadiness, *fullSetupProof, []FullSetupBlocker, error) {
	var blockers []FullSetupBlocker
	add := func(code, detail string) {
		blockers = append(blockers, FullSetupBlocker{Code: code, Owner: "releaseinstall", Recoverable: false, Detail: detail})
	}
	readiness, inspection, err := inspectFullSetup(ctx, home, lookPath, anchor, false, target)
	if err != nil {
		return readiness, nil, nil, err
	}
	if marker, err := readFullSetupTransitionMarker(home); err != nil {
		add("full-setup-transition-in-progress", "an interrupted full setup transition record is unreadable; preserve files and resolve it before another transition")
	} else if marker != nil {
		add("full-setup-transition-in-progress", "a full setup upgrade or rollback is already in progress; finish or roll back that reviewed transition")
	}
	if pending, err := readFullSetupPending(home); err != nil {
		add("full-setup-in-progress", "an interrupted full setup record is unreadable")
	} else if pending != nil {
		add("full-setup-in-progress", "an interrupted full setup operation is pending; complete or recover it before changing releases")
	}
	if inspection.setupFailure != nil {
		add("setup-failed", fullSetupSetupFailureMessage(*inspection.setupFailure))
	}
	if _, err := os.Lstat(runtimeRemovalMarkerPath(home)); err == nil {
		add("runtime-removal-in-progress", "a managed runtime removal is in progress")
	} else if !errors.Is(err, os.ErrNotExist) {
		return readiness, nil, nil, err
	}
	if err := fullSetupServicesBlock(home); err != nil {
		add("active-service", err.Error())
	}
	if !inspection.present || inspection.proof == nil {
		add("no-verified-full-installation", "the current account has no verified signed full setup that can be transitioned")
	}
	if inspection.conflict {
		add("installation-conflict", "the installed receipt, signed evidence or account binding conflicts; preserve the files")
	}
	if !readiness.Removal.Compatible || len(readiness.Removal.MissingOwnership) > 0 {
		add("unclear-ownership", "some installed paths are missing from the existing ownership ledger")
	}
	if err := fullSetupEvidenceReplaceable(home); err != nil {
		add("unclear-evidence", err.Error())
	}
	if inspection.proof != nil && !fullSetupInstallIntact(readiness) {
		add("installation-damaged", "the current full installation is missing or has changed files; repair that exact release first")
	}
	return readiness, inspection.proof, blockers, nil
}

func fullSetupEvidenceReplaceable(home string) error {
	dir := fullSetupEvidenceDir(home)
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := inspectFullSetupEvidenceForReplace(dir); err != nil {
		return fmt.Errorf("the installed evidence directory contains changed or foreign files: %w", err)
	}
	return nil
}

func fullSetupCurrentRestriction(home string, proof *fullSetupProof, receipt Receipt) []FullSetupBlocker {
	var blockers []FullSetupBlocker
	add := func(code, detail string) {
		blockers = append(blockers, FullSetupBlocker{Code: code, Owner: "releaseinstall", Recoverable: false, Detail: detail})
	}
	if proof == nil {
		return blockers
	}
	if repocontract.SourceDigestFromRoot(home, receipt.SourceRoot) == "" {
		add("explicit-source-unsupported", "transition requires the verified cached source location; a custom VROOLI_SOURCE_DIR is kept separate")
	}
	if filepath.Clean(receipt.SourceRoot) != filepath.Clean(repocontract.SourceRootInCache(home, proof.Identity.SourceDigest)) {
		add("incompatible-source-location", "the installed source tree is not the canonical verified cache location")
	}
	return blockers
}

// ReviewFullSetupUpgrade authenticates one newer signed full release and
// returns a read-only frozen plan for replacing the same verified current
// account installation while retaining its known-good signed generation.
func ReviewFullSetupUpgrade(ctx context.Context, request FullSetupRequest) (FullSetupTransitionPlan, error) {
	plan, prepared, err := reviewFullSetupUpgrade(ctx, request, installtrust.ReleasePublicKey(), fullSetupToolLookup(request.Home))
	if prepared != nil {
		prepared.close()
	}
	return plan, err
}

// ConfirmFullSetupUpgrade requires the exact reviewed digest, takes the
// existing account lock, revalidates the frozen plan, retains the prior
// verified generation, then runs the existing signed installer once.
func ConfirmFullSetupUpgrade(ctx context.Context, request FullSetupRequest, reviewSHA256 string) (FullSetupTransitionOutcome, error) {
	return confirmFullSetupUpgrade(ctx, request, reviewSHA256, installtrust.ReleasePublicKey(), fullSetupToolLookup(request.Home))
}

func reviewFullSetupUpgrade(ctx context.Context, request FullSetupRequest, anchor []byte, lookPath func(string) (string, error)) (FullSetupTransitionPlan, *preparedFullSetup, error) {
	prepared, err := prepareFullSetup(ctx, request, anchor)
	if err != nil {
		return FullSetupTransitionPlan{}, nil, err
	}
	targetPlan, err := baseFullSetupPlan(prepared, lookPath)
	if err != nil {
		prepared.close()
		return FullSetupTransitionPlan{}, nil, err
	}
	plan := FullSetupTransitionPlan{
		SchemaVersion: FullSetupTransitionSchemaVersion, Operation: fullSetupOpUpgrade,
		Supported: prepared.supported, Release: targetPlan.Release, Target: targetPlan.Target,
		Account: targetPlan.Account, Profile: targetPlan.Profile, Location: targetPlan.Location,
		Selection: targetPlan.Selection, Acquisition: targetPlan.Acquisition, Footprint: targetPlan.Footprint,
		ApprovalBoundaries: targetPlan.ApprovalBoundaries, State: "ready",
	}
	if !prepared.supported {
		plan.State = "blocked"
		plan.Blockers = []FullSetupBlocker{{Code: "unsupported-target", Owner: "releaseinstall", Recoverable: false, Detail: fmt.Sprintf("the target %s/%s is not in the supported release matrix; no files were changed", prepared.target.OS, prepared.target.Arch)}}
		plan.ReviewSHA256, err = fullSetupTransitionDigest(plan)
		if err != nil {
			prepared.close()
			return FullSetupTransitionPlan{}, nil, err
		}
		return plan, prepared, nil
	}
	readiness, proof, blockers, err := fullSetupTransitionBaseBlockers(ctx, prepared.home, prepared.target, lookPath, anchor)
	if err != nil {
		prepared.close()
		return FullSetupTransitionPlan{}, nil, err
	}
	if blocker := fullSetupGoPrerequisite(prepared.goMinimum, targetPlan); blocker != nil {
		blockers = append(blockers, *blocker)
	}
	add := func(code, detail string) {
		blockers = append(blockers, FullSetupBlocker{Code: code, Owner: "releaseinstall", Recoverable: false, Detail: detail})
	}
	if readiness.State != "ready" || !readiness.Ready || !readiness.FullHost {
		add("current-installation-not-ready", "the current full installation must be verified ready with all required profile dependencies before an upgrade")
	}
	if !targetPlan.Selection.RunSetup {
		blockers = append(blockers, FullSetupBlocker{
			Code: "upgrade-requires-setup", Owner: "releaseinstall", Recoverable: true,
			Detail: "An upgrade must finish setting up the new release. Include setup and review again.",
		})
	}
	if proof != nil && fullSetupTransitionReleased(targetPlan.Release, proof) {
		add("not-an-upgrade", "choose a different, newer exact signed release; ordinary full setup keeps repairing the current release")
	}
	receipt, found, receiptErr := ReadReceipt(prepared.home)
	if receiptErr != nil {
		prepared.close()
		return FullSetupTransitionPlan{}, nil, receiptErr
	}
	if found {
		plan.From = fullSetupTransitionRelease(proof)
		if proof != nil {
			blockers = append(blockers, fullSetupCurrentRestriction(prepared.home, proof, receipt)...)
			addIf := func(ok bool, code, detail string) {
				if !ok {
					add(code, detail)
				}
			}
			addIf(proof.Identity.Version != "" && semver.Compare(targetPlan.Release.Version, proof.Identity.Version) > 0, "not-an-upgrade", "the selected release must be a newer semantic version than the verified installed release")
			addIf(targetPlan.Profile.Name == proof.Identity.Profile, "incompatible-profile", "the selected profile must match the verified installed profile")
			addIf(targetPlan.Target == proof.Identity.Target, "incompatible-target", "the selected target must match the verified installed target")
			addIf(filepath.Clean(targetPlan.Location.InstallDir) == filepath.Clean(receipt.InstallDir), "incompatible-location", "the selected install location must match the verified installed location")
			addIf(targetPlan.Location.SourceIsCache && prepared.request.SourceDir == "", "incompatible-source-location", "upgrade installs only to the canonical cached source location")
		}
	}
	if len(blockers) == 0 && proof != nil {
		currentRecord, _, captureErr := captureFullSetupGeneration(ctx, prepared.home, anchor, prepared.target, lookPath, false)
		if captureErr != nil {
			add("current-installation-not-verified", captureErr.Error())
		} else {
			plan.CurrentGeneration = fullSetupGenerationRefFromRecord(currentRecord)
			plan.RetainedGeneration = plan.CurrentGeneration
			if err := addFullSetupVolume(&plan.Footprint, fullSetupGenerationRoot(prepared.home), "retained known-good signed generation", currentRecord.TotalBytes, uint64(len(currentRecord.Files)+8)); err != nil {
				add("retention-footprint-unavailable", err.Error())
			}
			targetProof, targetProofErr := fullSetupPreparedProof(prepared, targetPlan)
			if targetProofErr != nil {
				add("target-proof-unavailable", targetProofErr.Error())
			} else if err := fullSetupTargetDestinationsAvailable(prepared.home, targetPlan, receipt, targetProof, currentRecord.Files); err != nil {
				add("destination-occupied", err.Error())
			}
		}
		if receipt.SourceRoot != "" {
			if filepath.Clean(targetPlan.Location.SourceDir) != filepath.Clean(receipt.SourceRoot) {
				if _, err := os.Lstat(targetPlan.Location.SourceDir); err == nil {
					add("existing-source-tree", "the selected release source location already exists and is not this verified installation; keep it separate")
				} else if !errors.Is(err, os.ErrNotExist) {
					return FullSetupTransitionPlan{}, nil, err
				}
			}
		}
		if within(targetPlan.Location.InstallDir, targetPlan.Location.SourceDir) || within(targetPlan.Location.SourceDir, targetPlan.Location.InstallDir) {
			add("overlapping-locations", "the selected install and source locations overlap")
		}
	}
	if len(blockers) > 0 {
		plan.State = "blocked"
		plan.Blockers = blockers
		plan.Dependencies = targetPlan.Dependencies
		plan.Footprint = targetPlan.Footprint
		plan.ReviewSHA256, err = fullSetupTransitionDigest(plan)
		if err != nil {
			prepared.close()
			return FullSetupTransitionPlan{}, nil, err
		}
		return plan, prepared, nil
	}
	plan.Dependencies = targetPlan.Dependencies
	if err := fullSetupTransitionPlanFits(plan); err != nil {
		plan.State = "blocked"
		plan.Blockers = []FullSetupBlocker{{Code: "insufficient-space", Owner: "releaseinstall", Recoverable: true, Detail: err.Error()}}
		plan.ReviewSHA256, err = fullSetupTransitionDigest(plan)
		if err != nil {
			prepared.close()
			return FullSetupTransitionPlan{}, nil, err
		}
		return plan, prepared, nil
	}
	plan.ReviewSHA256, err = fullSetupTransitionDigest(plan)
	if err != nil {
		prepared.close()
		return FullSetupTransitionPlan{}, nil, err
	}
	return plan, prepared, nil
}

func fullSetupTransitionPlanFits(plan FullSetupTransitionPlan) error {
	for _, volume := range plan.Footprint.Volumes {
		required := volume.PeakBytes + volume.ReserveBytes
		if volume.FreeBytes < required {
			where := strings.Join(volume.Uses, " and ")
			if volume.Drive != "" {
				where += " on " + volume.Drive
			}
			return fmt.Errorf("free %d more bytes for %s. This needs %d bytes free including a %d-byte reserve. %d bytes are available", required-volume.FreeBytes, where, required, volume.ReserveBytes, volume.FreeBytes)
		}
	}
	return nil
}

func fullSetupTargetDestinationsAvailable(home string, targetPlan FullSetupPlan, receipt Receipt, targetProof *fullSetupProof, knownCurrent []FullSetupGenerationFile) error {
	if targetPlan.Location.InstallDir != receipt.InstallDir {
		return errors.New("target install location does not match the current installation")
	}
	if targetProof == nil {
		return errors.New("target release proof is unavailable")
	}
	current := map[string]bool{}
	for _, file := range knownCurrent {
		current[filepath.Clean(file.Path)] = true
	}
	targetFiles, err := fullSetupProofExpectedFiles(home, targetPlan.Target, targetPlan.Location.InstallDir, filepath.Join(targetPlan.Location.InstallDir, func() string {
		cli, _, _ := publicbundle.Paths(targetPlan.Target, false)
		return cli
	}()), targetProof)
	if err != nil {
		return err
	}
	for _, file := range targetFiles {
		clean := filepath.Clean(file.Path)
		if current[clean] {
			continue
		}
		if _, err := os.Lstat(clean); err == nil {
			return fmt.Errorf("the selected release needs %s but an unrelated file already exists there", clean)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func confirmFullSetupUpgrade(ctx context.Context, request FullSetupRequest, reviewSHA256 string, anchor []byte, lookPath func(string) (string, error)) (FullSetupTransitionOutcome, error) {
	reviewSHA256 = strings.TrimSpace(strings.ToLower(reviewSHA256))
	if !isHexSHA256(reviewSHA256) {
		return FullSetupTransitionOutcome{}, errors.New("a valid reviewed full setup transition digest is required")
	}
	normalized, _, _, _, home, _, err := normalizeFullSetupRequest(request)
	if err != nil {
		return FullSetupTransitionOutcome{}, err
	}
	unlock, err := runtimeLock(ctx, home)
	if err != nil {
		return FullSetupTransitionOutcome{}, err
	}
	defer unlock()
	plan, prepared, err := reviewFullSetupUpgrade(ctx, normalized, anchor, lookPath)
	if err != nil {
		return FullSetupTransitionOutcome{}, err
	}
	defer prepared.close()
	if plan.ReviewSHA256 != reviewSHA256 {
		return FullSetupTransitionOutcome{Plan: plan}, errors.New("the reviewed full setup transition, location, release or cost changed. Review the new plan")
	}
	if len(plan.Blockers) > 0 {
		return FullSetupTransitionOutcome{Plan: plan}, errors.New("full setup upgrade is blocked: " + fullSetupBlockerDetails(plan.Blockers))
	}
	targetPlan := fullSetupPlanForTransition(plan)
	if _, err := persistFullSetupGeneration(ctx, home, anchor, plan.Target, lookPath); err != nil {
		return FullSetupTransitionOutcome{Plan: plan}, err
	}
	targetProofFiles, err := fullSetupPreparedProofFiles(prepared, plan.Selection)
	if err != nil {
		return FullSetupTransitionOutcome{Plan: plan}, err
	}
	targetProofDigest, err := publishFullSetupTransitionEvidence(home, targetProofFiles)
	if err != nil {
		return FullSetupTransitionOutcome{Plan: plan}, err
	}
	publishedProof, _, proofErr := readSignedProofForTarget(fullSetupTransitionEvidenceDir(home), anchor, prepared.target)
	if proofErr != nil || !fullSetupTransitionReleased(plan.Release, publishedProof) ||
		targetProofDigest != fullSetupTransitionMarkerEvidenceDigest(fullSetupTransitionEvidenceDir(home), prepared.target, anchor) {
		return FullSetupTransitionOutcome{Plan: plan}, errors.Join(proofErr, errors.New("the published transition target proof does not match the reviewed release"))
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found {
		return FullSetupTransitionOutcome{Plan: plan}, errors.Join(err, errors.New("the current full installation has no receipt"))
	}
	marker := fullSetupTransitionMarker{
		SchemaVersion: fullSetupTransitionSchemaVersion, Operation: fullSetupOpUpgrade,
		ReviewSHA256: plan.ReviewSHA256, From: plan.From, To: plan.Release,
		Retained: plan.RetainedGeneration, CurrentGeneration: plan.CurrentGeneration,
		Target: plan.Target, Profile: plan.Profile.Name, InstallDir: plan.Location.InstallDir,
		SourceRootFrom: receipt.SourceRoot, SourceRootTo: plan.Location.SourceDir,
		TargetEvidenceDigest: targetProofDigest,
	}
	if err := writeFullSetupTransitionMarker(home, marker); err != nil {
		return FullSetupTransitionOutcome{Plan: plan}, err
	}
	options := prepared.installOptions(targetPlan)
	result, installErr := Install(ctx, options)
	requestErr := ctx.Err()
	outcome := FullSetupTransitionOutcome{Plan: plan, Result: result, ReceiptPath: result.ReceiptPath}
	finalizationBudget := fullSetupLocalFinalizationBudget(targetPlan, prepared)
	if request.testLocalFinalizationBudget != 0 {
		finalizationBudget = request.testLocalFinalizationBudget
	}
	finalizeCtx, cancelFinalize := fullSetupLocalFinalizationContext(ctx, finalizationBudget)
	defer cancelFinalize()
	if installErr != nil {
		var evidenceErr error
		if result.ReceiptPath != "" {
			// The signed target files and receipt were committed before the
			// upgrade stopped. Record local evidence so ownership and removal
			// stay verifiable while the transition marker preserves rollback.
			evidenceErr = writeFullSetupEvidence(finalizeCtx, home, prepared, targetPlan, anchor, false)
		}
		readiness, verifyErr := verifyFullSetupForTargetWithAnchor(finalizeCtx, home, lookPath, anchor, true, prepared.target)
		if verifyErr == nil {
			outcome.Verification = readiness
		}
		outcome.Message = "The upgrade did not finish. Review rollback to restore the previous verified release."
		if requestErr != nil {
			outcome.Message += " The request was interrupted after the signed files were committed; setup is not ready."
		}
		if evidenceErr != nil {
			outcome.Message += " The signed offline verification evidence could not be recorded; review rollback to the retained generation."
		}
		returnErr := installErr
		if requestErr != nil && !errors.Is(installErr, requestErr) {
			returnErr = errors.Join(installErr, requestErr)
		}
		if evidenceErr != nil {
			return outcome, errors.Join(returnErr, evidenceErr)
		}
		return outcome, returnErr
	}
	setupCompleted := result.SetupRan && result.SetupExitCode == 0
	if err := writeFullSetupEvidence(finalizeCtx, home, prepared, targetPlan, anchor, setupCompleted); err != nil {
		outcome.Message = "The upgraded files were installed but their signed offline verification evidence could not be recorded. Review rollback to the retained generation."
		return outcome, err
	}
	readiness, verifyErr := verifyFullSetupForTargetWithAnchor(finalizeCtx, home, lookPath, anchor, true, prepared.target)
	if verifyErr == nil {
		outcome.Verification = readiness
	}
	if verifyErr != nil {
		return outcome, verifyErr
	}
	if !readiness.Ready || !readiness.FullHost {
		outcome.Message = "The selected release is installed but is not ready with all required dependencies. Review rollback to the retained verified generation or repair it."
		return outcome, errors.New("the upgraded full setup is not ready: " + readiness.Message)
	}
	if _, err := persistFullSetupGeneration(finalizeCtx, home, anchor, prepared.target, lookPath); err != nil {
		outcome.Message = "The upgraded installation is ready but its retained generation could not be recorded. Review rollback remains available."
		return outcome, err
	}
	if err := finalizeCtx.Err(); err != nil {
		outcome.Message = "The upgraded installation is ready but local finalization stopped after its deadline. Review rollback remains available."
		return outcome, err
	}
	if err := writeFullSetupTransitionRecord(home, fullSetupTransitionRecord{
		SchemaVersion:         fullSetupTransitionSchemaVersion,
		CurrentManifestSHA256: plan.Release.ManifestSHA256, RetainedManifestSHA256: plan.From.ManifestSHA256,
	}); err != nil {
		outcome.Message = "The upgraded installation is ready but the transition record could not be written. Review rollback remains available."
		return outcome, err
	}
	if err := finalizeCtx.Err(); err != nil {
		outcome.Message = "The upgraded installation is ready but local finalization stopped after its deadline. Review rollback remains available."
		return outcome, err
	}
	if err := clearFullSetupTransitionMarker(home); err != nil {
		outcome.Message = "The upgraded installation is ready but the temporary transition record could not be cleared. Review rollback or retry."
		return outcome, err
	}
	finalReadiness, err := verifyFullSetupForTargetWithAnchor(finalizeCtx, home, lookPath, anchor, false, prepared.target)
	if err != nil {
		return outcome, err
	}
	outcome.Verification = finalReadiness
	if !finalReadiness.Ready || !finalReadiness.FullHost {
		outcome.Message = "The upgraded full setup verification did not report ready. Review rollback to the retained verified generation."
		return outcome, errors.New("the upgraded full setup did not verify ready: " + finalReadiness.Message)
	}
	warnings := pruneFullSetupGenerations(finalizeCtx, home, anchor, prepared.target, plan.Release.ManifestSHA256, plan.From.ManifestSHA256)
	outcome.Complete = true
	outcome.Message = "Upgraded the verified full local Vrooli host to the reviewed signed release and retained its previous known-good generation."
	if len(warnings) > 0 {
		outcome.Message += " Preserved uncertain retained generation state: " + strings.Join(warnings, "; ")
	}
	if requestErr != nil {
		outcome.Message += " The request was interrupted after the signed files were committed; setup is not ready."
		return outcome, requestErr
	}
	return outcome, nil
}

func fullSetupBlockerDetails(blockers []FullSetupBlocker) string {
	details := make([]string, 0, len(blockers))
	for _, blocker := range blockers {
		details = append(details, blocker.Code+": "+blocker.Detail)
	}
	return strings.Join(details, "; ")
}

func fullSetupPlanForTransition(plan FullSetupTransitionPlan) FullSetupPlan {
	return FullSetupPlan{
		SchemaVersion: FullSetupSchemaVersion, Operation: fullSetupOperation, Supported: plan.Supported,
		Release: plan.Release, Target: plan.Target, Account: plan.Account, Profile: plan.Profile,
		Location: plan.Location, Selection: plan.Selection, Acquisition: plan.Acquisition,
		Footprint: plan.Footprint, Dependencies: plan.Dependencies,
		ApprovalBoundaries: plan.ApprovalBoundaries,
		Removal: FullSetupRemoval{
			Owner: "cliinstall ownership ledger and CLI uninstall", SeparateApproval: true, KeepsAppData: true,
			Detail: "Removal is reviewed separately through the existing installation ownership ledger; this operation removes nothing and keeps app data. Minimal runtime removal stays on its own owner and refuses source installations.",
		},
	}
}
