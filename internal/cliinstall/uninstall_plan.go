package cliinstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
)

const (
	uninstallPlanParameterA = 16
	uninstallPlanParameterB = 2
	uninstallPlanParameterC = 3
	uninstallPlanParameterD = 4
)

func (s *uninstallService) Plan(request UninstallRequest) (UninstallPlan, error) {
	plan, err := s.resolveLeaving(request)
	if err != nil {
		return UninstallPlan{}, err
	}
	disk, err := snapshotPlanDisk(plan.Remove)
	if err != nil {
		return UninstallPlan{}, err
	}
	plan.Disk = disk
	id, err := newPlanID()
	if err != nil {
		return UninstallPlan{}, err
	}
	if strings.TrimSpace(request.PlanID) != "" {
		if !isPlanID(request.PlanID) {
			return UninstallPlan{}, &SafetyError{Code: "invalid_plan_id", Detail: "plan id contains unsafe characters"}
		}
		id = strings.TrimSpace(request.PlanID)
	}
	plan.ID = id
	plan.CreatedAt = s.now().UTC().Format(time.RFC3339)
	plan.PlanHash = ComputePlanHash(plan)
	path, err := s.planPath(id)
	if err != nil {
		return UninstallPlan{}, err
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return UninstallPlan{}, fmt.Errorf("encode uninstall plan: %w", err)
	}
	if err := config.WriteOwnedFile(path, append(data, '\n'), tuning.PermSecret); err != nil {
		return UninstallPlan{}, fmt.Errorf("write uninstall plan: %w", err)
	}
	return plan, nil
}

func diskSnapshotEligible(entry InstallEntry) bool {
	return !entry.Volatile && entry.Kind != EntryPackage && !isContainerEntry(entry.Kind)
}

func filesystemRemovalEntry(entry InstallEntry) bool {
	return entry.Kind != EntryPackage && !isContainerEntry(entry.Kind)
}

// snapshotPlanDisk freezes every eligible removal entry. When an ancestor and
// a separately snapshotted descendant overlap, the ancestor uses a disjoint
// fingerprint that excludes only those exact descendant subtrees, so removing
// an approved child never mutates the ancestor's expected digest. Retained,
// unknown, volatile, package and container paths are never excluded.
func snapshotPlanDisk(entries []InstallEntry) ([]DiskSnapshot, error) {
	existing := make(map[string]bool)
	var targets []string
	for _, entry := range entries {
		if !diskSnapshotEligible(entry) {
			continue
		}
		path := filepath.Clean(entry.Path)
		if existing[path] {
			continue
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("snapshot %s: %w", path, err)
		}
		existing[path] = true
		targets = append(targets, path)
	}
	disk := make([]DiskSnapshot, 0, len(targets))
	for _, entry := range entries {
		if !diskSnapshotEligible(entry) {
			continue
		}
		path := filepath.Clean(entry.Path)
		if !existing[path] {
			continue
		}
		exclusions := topmostPathsWithin(targets, path)
		var fingerprint string
		var exists bool
		var err error
		if len(exclusions) > 0 {
			fingerprint, exists, err = snapshotDisjointPath(path, exclusions)
			if exists {
				fingerprint = disjointFingerprintPrefix + fingerprint
			}
		} else {
			fingerprint, exists, err = snapshotPath(path)
		}
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		disk = append(disk, DiskSnapshot{Path: entry.Path, Exists: true, Fingerprint: fingerprint})
	}
	return disk, nil
}

// topmostPathsWithin returns the shallowest cleaned paths strictly beneath
// ancestor from paths, sorted deterministically. Skipping a topmost subtree
// covers all of its descendants without duplicate exclusions.
func topmostPathsWithin(paths []string, ancestor string) []string {
	ancestor = filepath.Clean(ancestor)
	var candidates []string
	for _, value := range paths {
		candidate := filepath.Clean(value)
		if pathStrictlyWithin(candidate, ancestor) {
			candidates = append(candidates, candidate)
		}
	}
	sort.Strings(candidates)
	top := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		nested := false
		for _, parent := range top {
			if pathStrictlyWithin(candidate, parent) {
				nested = true
				break
			}
		}
		if !nested {
			top = append(top, candidate)
		}
	}
	return top
}

// Preview resolves the same ownership decisions as Plan without freezing or
// writing a plan. It performs no content fingerprints and removes nothing.
func (s *uninstallService) Preview(request UninstallRequest) (UninstallPlan, error) {
	plan, err := s.resolveLeaving(request)
	if err != nil {
		return UninstallPlan{}, err
	}
	plan.PlanHash = ComputePlanHash(plan)
	return plan, nil
}

func (s *uninstallService) resolveLeaving(request UninstallRequest) (UninstallPlan, error) {
	if err := validatePlanRequest(request); err != nil {
		return UninstallPlan{}, err
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return UninstallPlan{}, err
	}
	record, err := LoadInstallRecord(s.home)
	if err != nil {
		return UninstallPlan{}, err
	}
	entries := filterEntries(record.Entries, request.Scope)
	remove, keep, cannotAttribute := classifyEntriesWith(entries, request.KeepData, s.protected, request.RunningHostPath)
	for _, entry := range remove {
		if err := validateEntry(entry, s.home); err != nil {
			return UninstallPlan{}, err
		}
	}
	sortEntries(remove)
	existing := remove[:0]
	var reclaimable uint64
	for _, entry := range remove {
		if entry.Kind != EntryPackage && !isContainerEntry(entry.Kind) {
			size, sizeErr := pathBytes(entry.Path)
			if sizeErr != nil {
				return UninstallPlan{}, sizeErr
			}
			reclaimable += size
		}
		if entry.Volatile || entry.Kind == EntryPackage || isContainerEntry(entry.Kind) {
			existing = append(existing, entry)
			continue
		}
		if _, statErr := os.Lstat(entry.Path); errors.Is(statErr, os.ErrNotExist) {
			continue
		} else if statErr != nil {
			return UninstallPlan{}, fmt.Errorf("measure %s: %w", entry.Path, statErr)
		}
		existing = append(existing, entry)
	}
	remove = existing
	retained, retainedBytes, err := s.retainedWork(remove, request.KeepData)
	if err != nil {
		return UninstallPlan{}, err
	}
	return UninstallPlan{
		Version:          planVersion,
		Target:           target,
		Scope:            request.Scope,
		RecordDigest:     digestRecord(record),
		Remove:           remove,
		Keep:             keep,
		CannotAttribute:  cannotAttribute,
		Retained:         retained,
		KeepData:         request.KeepData,
		ReclaimableBytes: reclaimable,
		RetainedBytes:    retainedBytes,
	}, nil
}

//nolint:gocyclo // uninstall applies ordered artifact ownership and rollback decisions across install records.
func (s *uninstallService) Apply(request UninstallRequest) (RemovalReceipt, error) {
	if request.Mode != UninstallApplyMode || !isPlanID(request.PlanID) {
		return RemovalReceipt{}, &SafetyError{Code: "plan_required", Detail: "--apply requires a valid plan id"}
	}
	if request.ExplicitlyApproved || strings.TrimSpace(request.ReviewVersion) != "" {
		return RemovalReceipt{}, &SafetyError{Code: "break_glass_required", Detail: "terminal apply requires a break-glass token, not managed approval"}
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return RemovalReceipt{}, err
	}
	if s.verify == nil || strings.TrimSpace(request.BreakGlass) == "" {
		return RemovalReceipt{}, &SafetyError{Code: "break_glass_required", Detail: "a valid uninstall break-glass token is required"}
	}
	path, err := s.planPath(request.PlanID)
	if err != nil {
		return RemovalReceipt{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RemovalReceipt{}, &SafetyError{Code: "plan_unavailable", Path: path, Detail: err.Error()}
	}
	var plan UninstallPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return RemovalReceipt{}, &SafetyError{Code: "plan_invalid", Path: path, Detail: err.Error()}
	}
	if err := s.verify(request.BreakGlass, request, plan, s.now()); err != nil {
		return RemovalReceipt{}, &SafetyError{Code: "break_glass_required", Detail: err.Error()}
	}
	if err := s.verifyFrozenPlan(plan, request, target, path); err != nil {
		return RemovalReceipt{}, err
	}
	return s.applyFrozenPlan(plan, request, target)
}

// ApplyApproved is the managed owner path's only mutation. It requires a
// separate explicit irreversible approval bound to the exact frozen plan the
// person reviewed. ReviewVersion excludes progress so a partial failure can be
// retried with the same approval, while any change to the observed state,
// ownership record or plan bytes makes the approval stale.
func (s *uninstallService) ApplyApproved(request UninstallRequest) (RemovalReceipt, error) {
	if request.Mode != UninstallApplyMode || !isPlanID(request.PlanID) {
		return RemovalReceipt{}, &SafetyError{Code: "plan_required", Detail: "managed apply requires a valid plan id"}
	}
	if !request.ExplicitlyApproved || strings.TrimSpace(request.ReviewVersion) == "" {
		return RemovalReceipt{}, &SafetyError{Code: "approval_required", Detail: "separate explicit approval bound to the reviewed plan is required"}
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return RemovalReceipt{}, err
	}
	path, err := s.planPath(request.PlanID)
	if err != nil {
		return RemovalReceipt{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RemovalReceipt{}, &SafetyError{Code: "plan_unavailable", Path: path, Detail: err.Error()}
	}
	var plan UninstallPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return RemovalReceipt{}, &SafetyError{Code: "plan_invalid", Path: path, Detail: err.Error()}
	}
	if strings.TrimSpace(request.ReviewVersion) != s.ReviewVersion(plan) {
		return RemovalReceipt{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "approval does not match the reviewed plan and observed state"}
	}
	if request.PlanHash != "" && request.PlanHash != plan.PlanHash {
		return RemovalReceipt{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "approved plan hash no longer matches"}
	}
	if err := s.verifyFrozenPlan(plan, request, target, path); err != nil {
		return RemovalReceipt{}, err
	}
	return s.applyFrozenPlan(plan, request, target)
}

// applyFrozenPlan executes the frozen entries with durable progress. The
// attempt is persisted before the first removal so an interrupted process can
// be recognized and resumed safely without discovering new targets.
func (s *uninstallService) applyFrozenPlan(plan UninstallPlan, request UninstallRequest, target string) (RemovalReceipt, error) {
	entries := plan.Remove
	resuming := planStarted(plan)
	attempt := RemovalAttempt{
		StartedAt: s.now().UTC().Format(time.RFC3339),
		Applied:   make([]RemovalReceiptEntry, 0),
	}
	plan.Attempts = append(plan.Attempts, attempt)
	attemptIndex := len(plan.Attempts) - 1
	if err := s.writeUninstallPlan(plan); err != nil {
		return removalReceipt(plan, target, request.AuthorizingUser), err
	}
	for _, entry := range entries {
		if receiptEntryApplied(plan.Applied, entry) {
			continue
		}
		verify := frozenRemovalVerifier(plan, entry, resuming)
		var removeErr error
		if verifier, ok := s.remover.(verifiedRemover); ok {
			removeErr = verifier.RemoveVerified(entry, verify)
		} else {
			if verify != nil {
				removeErr = verify()
			}
			if removeErr == nil {
				removeErr = s.remover.Remove(entry)
			}
		}
		if removeErr != nil {
			// An interrupted attempt may have removed the entry before its progress
			// write landed. Accept that effect only when the target is actually
			// absent now; an arbitrary fs.ErrNotExist from a remover is not enough.
			if resuming && filesystemRemovalEntry(entry) && errors.Is(removeErr, fs.ErrNotExist) {
				if _, statErr := os.Lstat(entry.Path); errors.Is(statErr, os.ErrNotExist) {
					removeErr = nil
				}
			}
			if removeErr != nil {
				plan.Attempts[attemptIndex].FinishedAt = s.now().UTC().Format(time.RFC3339)
				plan.Attempts[attemptIndex].Error = fmt.Sprintf("remove frozen entry %s: %v", entry.Path, removeErr)
				_ = s.writeUninstallPlan(plan)
				return removalReceipt(plan, target, request.AuthorizingUser), fmt.Errorf("remove frozen entry %s: %w", entry.Path, removeErr)
			}
		}
		removed := RemovalReceiptEntry{Scope: entry.Scope, Kind: entry.Kind, Path: entry.Path}
		plan.Applied = append(plan.Applied, removed)
		plan.Attempts[attemptIndex].Applied = append(plan.Attempts[attemptIndex].Applied, removed)
		if err := s.writeUninstallPlan(plan); err != nil {
			plan.Attempts[attemptIndex].FinishedAt = s.now().UTC().Format(time.RFC3339)
			plan.Attempts[attemptIndex].Error = "persist apply progress: " + err.Error()
			_ = s.writeUninstallPlan(plan)
			return removalReceipt(plan, target, request.AuthorizingUser), err
		}
	}
	plan.Attempts[attemptIndex].FinishedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.writeUninstallPlan(plan); err != nil {
		return removalReceipt(plan, target, request.AuthorizingUser), err
	}
	return removalReceipt(plan, target, request.AuthorizingUser), nil
}

// frozenRemovalVerifier re-validates one approved entry's exact frozen disk
// fingerprint under the subject lock. It shares verifyFrozenDiskSnapshot with
// the pre-apply check so both paths enforce the same topology and refusal rules.
func frozenRemovalVerifier(plan UninstallPlan, entry InstallEntry, resuming bool) func() error {
	expected, ok := frozenDiskSnapshotForPath(plan, entry.Path)
	if !ok {
		return nil
	}
	snapshot := expected
	return func() error {
		return verifyFrozenDiskSnapshot(plan, snapshot, resuming, true)
	}
}

// verifyFrozenPlanDisk is the pre-apply check over the frozen snapshots using
// the same per-snapshot verification as the under-lock path.
func verifyFrozenPlanDisk(plan UninstallPlan) error {
	resuming := planStarted(plan)
	for _, expected := range plan.Disk {
		if err := verifyFrozenDiskSnapshot(plan, expected, resuming, false); err != nil {
			return err
		}
	}
	return nil
}

// verifyFrozenDiskSnapshot is the single verification path for both pre-apply
// and under-lock predicates. Historical aggregate fingerprints are checked
// exactly and therefore refuse stale once an overlapping child removal changes
// the aggregate. Disjoint-encoded ancestor fingerprints omit only the exact
// separately snapshotted descendants and require every excluded subtree root to
// be absent, so approved child removals succeed while unapproved additions or
// switched files elsewhere in the ancestor still refuse.
func verifyFrozenDiskSnapshot(plan UninstallPlan, expected DiskSnapshot, resuming, requireExclusionsAbsent bool) error {
	if receiptEntryAppliedPath(plan.Applied, expected.Path) {
		return nil
	}
	if strings.HasPrefix(expected.Fingerprint, disjointFingerprintPrefix) {
		exclusions := disjointVerificationExclusions(plan, expected.Path)
		if len(exclusions) == 0 {
			return staleFrozenDisk(expected.Path)
		}
		if requireExclusionsAbsent {
			for _, excluded := range exclusions {
				if _, err := os.Lstat(excluded); err == nil {
					return staleFrozenDisk(excluded)
				} else if !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("inspect approved descendant %s: %w", excluded, err)
				}
			}
		}
		fingerprint, exists, err := snapshotDisjointPath(expected.Path, exclusions)
		if err != nil {
			return err
		}
		if !exists || !expected.Exists {
			if resuming && !exists && frozenRemoveHasPath(plan, expected.Path) {
				return nil
			}
			return staleFrozenDisk(expected.Path)
		}
		if disjointFingerprintPrefix+fingerprint != expected.Fingerprint {
			return staleFrozenDisk(expected.Path)
		}
		return nil
	}
	fingerprint, exists, err := snapshotPath(expected.Path)
	if err != nil {
		return err
	}
	if !exists || !expected.Exists {
		if resuming && !exists && frozenRemoveHasPath(plan, expected.Path) {
			return nil
		}
		return staleFrozenDisk(expected.Path)
	}
	if fingerprint != expected.Fingerprint {
		return staleFrozenDisk(expected.Path)
	}
	return nil
}

// disjointVerificationExclusions derives the exact separately snapshotted
// descendant subtrees from the frozen plan, filtering to eligible removal
// entries. Retained, unknown, volatile, package and container subtrees are
// never excluded.
func disjointVerificationExclusions(plan UninstallPlan, ancestor string) []string {
	paths := make([]string, 0, len(plan.Disk))
	for _, snapshot := range plan.Disk {
		entry, ok := frozenRemovalEntryForPath(plan, snapshot.Path)
		if !ok || !diskSnapshotEligible(entry) {
			continue
		}
		paths = append(paths, snapshot.Path)
	}
	return topmostPathsWithin(paths, ancestor)
}

func frozenRemovalEntryForPath(plan UninstallPlan, path string) (InstallEntry, bool) {
	clean := filepath.Clean(path)
	for _, entry := range plan.Remove {
		if filepath.Clean(entry.Path) == clean {
			return entry, true
		}
	}
	return InstallEntry{}, false
}

func frozenDiskSnapshotForPath(plan UninstallPlan, path string) (DiskSnapshot, bool) {
	clean := filepath.Clean(path)
	for _, snapshot := range plan.Disk {
		if filepath.Clean(snapshot.Path) == clean {
			return snapshot, true
		}
	}
	return DiskSnapshot{}, false
}

func staleFrozenDisk(path string) error {
	return &SafetyError{Code: "plan_stale", Path: path, Detail: "disk no longer matches frozen inventory"}
}

func pathStrictlyWithin(candidate, ancestor string) bool {
	rel, err := filepath.Rel(ancestor, candidate)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// IncompletePlan finds the newest frozen plan that was started and did not
// finish, so a person can verify and retry the same plan without planning new
// removal targets.
func (s *uninstallService) IncompletePlan() (UninstallPlan, bool, error) {
	entries, err := os.ReadDir(s.planDir)
	if errors.Is(err, os.ErrNotExist) {
		return UninstallPlan{}, false, nil
	}
	if err != nil {
		return UninstallPlan{}, false, fmt.Errorf("read uninstall plans: %w", err)
	}
	var chosen UninstallPlan
	found := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !isPlanID(id) {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.planDir, entry.Name()))
		if readErr != nil {
			continue
		}
		var plan UninstallPlan
		if json.Unmarshal(data, &plan) != nil || plan.ID != id || plan.Version != planVersion {
			continue
		}
		if !planStarted(plan) || planFinished(plan) {
			continue
		}
		if chosen.ID == "" || plan.CreatedAt > chosen.CreatedAt {
			chosen = plan
			found = true
		}
	}
	return chosen, found, nil
}

func planStarted(plan UninstallPlan) bool {
	return len(plan.Attempts) > 0 || len(plan.Applied) > 0
}

func planFinished(plan UninstallPlan) bool {
	return allRemovalEntriesApplied(plan) && !hasUnfinishedAttempt(plan)
}

func (s *uninstallService) ReviewVersion(plan UninstallPlan) string {
	return ReviewVersion(plan)
}

// Recheck verifies the reviewed plan against the live hostname, ownership
// record, frozen disk fingerprints and reviewed options. It removes nothing
// and never invokes the remover.
func (s *uninstallService) Recheck(request UninstallRequest) (UninstallPlan, error) {
	if request.Mode != UninstallRecheckMode || !isPlanID(request.PlanID) {
		return UninstallPlan{}, &SafetyError{Code: "plan_required", Detail: "recheck requires a valid plan id"}
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return UninstallPlan{}, err
	}
	path, err := s.planPath(request.PlanID)
	if err != nil {
		return UninstallPlan{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return UninstallPlan{}, &SafetyError{Code: "plan_unavailable", Path: path, Detail: err.Error()}
	}
	var plan UninstallPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return UninstallPlan{}, &SafetyError{Code: "plan_invalid", Path: path, Detail: err.Error()}
	}
	if err := s.verifyFrozenPlan(plan, request, target, path); err != nil {
		return UninstallPlan{}, err
	}
	return plan, nil
}

// verifyFrozenPlan is the single recheck shared by confirmation and apply. It
// refuses when the reviewed version, ownership record, disk fingerprints or
// reviewed options changed.
func (s *uninstallService) verifyFrozenPlan(plan UninstallPlan, request UninstallRequest, target, path string) error {
	if plan.ID != request.PlanID || plan.Version != planVersion || plan.Target != target {
		return &SafetyError{Code: "plan_stale", Path: path, Detail: "plan identity or target no longer matches"}
	}
	if plan.PlanHash == "" {
		plan.PlanHash = ComputePlanHash(plan)
	}
	if plan.PlanHash != ComputePlanHash(plan) {
		return &SafetyError{Code: "plan_stale", Path: path, Detail: "resolved artifact list hash changed"}
	}
	if request.Scope != "" && request.Scope != plan.Scope {
		return &SafetyError{Code: "plan_stale", Path: path, Detail: "requested scope differs from frozen plan"}
	}
	if request.KeepData != plan.KeepData {
		return &SafetyError{Code: "plan_stale", Path: path, Detail: "keep-data choice differs from frozen plan"}
	}
	record, err := LoadInstallRecord(s.home)
	if err != nil {
		return err
	}
	if digestRecord(record) != plan.RecordDigest {
		return &SafetyError{Code: "plan_stale", Path: mustInstallRecordPath(s.home), Detail: "install record changed since planning"}
	}
	for _, entry := range plan.Remove {
		if err := validateEntry(entry, s.home); err != nil {
			return err
		}
	}
	if err := verifyFrozenPlanDisk(plan); err != nil {
		return err
	}
	entries := filterEntries(record.Entries, plan.Scope)
	// The running host path is a transient request input, never stored in the
	// plan. Reclassifying with the live request still refuses a plan whose
	// frozen decisions no longer match what would be planned now.
	remove, keep, cannot := classifyEntriesWith(entries, plan.KeepData, s.protected, request.RunningHostPath)
	if !everyRemoveStillOwned(plan.Remove, remove) || !everyDecisionStillOwned(plan.Keep, keep) || !everyDecisionStillOwned(plan.CannotAttribute, cannot) {
		return &SafetyError{Code: "plan_stale", Path: path, Detail: "ownership changed since planning"}
	}
	return nil
}

func everyRemoveStillOwned(frozen, current []InstallEntry) bool {
	owned := make(map[string]bool, len(current))
	for _, entry := range current {
		owned[entryKey(entry)] = true
	}
	for _, entry := range frozen {
		if !owned[entryKey(entry)] {
			return false
		}
	}
	return true
}

func everyDecisionStillOwned(frozen, current []UninstallDecision) bool {
	owned := make(map[string]bool, len(current))
	for _, decision := range current {
		owned[decisionKey(decision)] = true
	}
	for _, decision := range frozen {
		if !owned[decisionKey(decision)] {
			return false
		}
	}
	return true
}

func entryKey(entry InstallEntry) string {
	return string(entry.Scope) + "\x00" + string(entry.Kind) + "\x00" + filepath.Clean(entry.Path)
}

func decisionKey(decision UninstallDecision) string {
	return entryKey(decision.InstallEntry) + "\x00" + decision.Reason
}

// Verify reads a frozen plan and observes the artifact classes that can be
// checked safely without granting any mutation capability. It never invokes
// the remover and never re-runs discovery.
func (s *uninstallService) Verify(request UninstallRequest) (UninstallVerification, error) {
	plan, err := s.loadVerificationPlan(request)
	if err != nil {
		return UninstallVerification{}, err
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return UninstallVerification{}, err
	}
	verification := UninstallVerification{
		PlanID: plan.ID, PlanHash: plan.PlanHash, Target: target, Scope: plan.Scope,
		VerifiedAt: s.now().UTC().Format(time.RFC3339), Complete: true,
		Removed:   append([]RemovalReceiptEntry(nil), plan.Applied...),
		Preserved: append([]UninstallDecision(nil), plan.Keep...), CannotAttribute: append([]UninstallDecision(nil), plan.CannotAttribute...),
		Retained:         append([]UninstallDecision(nil), plan.Retained...),
		ReclaimableBytes: plan.ReclaimableBytes, RetainedBytes: plan.RetainedBytes, KeepData: plan.KeepData,
	}
	seenRemoved := make(map[string]bool, len(verification.Removed))
	for _, item := range verification.Removed {
		seenRemoved[removalReceiptKey(item)] = true
	}
	for _, entry := range plan.Remove {
		observed := RemovalReceiptEntry{Scope: entry.Scope, Kind: entry.Kind, Path: entry.Path}
		key := removalReceiptKey(observed)
		if isContainerEntry(entry.Kind) || entry.Kind == EntryPackage {
			verification.NotChecked = append(verification.NotChecked, observed)
			verification.Complete = false
			continue
		}
		if _, err := os.Lstat(entry.Path); err == nil {
			verification.Remaining = append(verification.Remaining, observed)
			verification.Complete = false
		} else if !errors.Is(err, os.ErrNotExist) {
			verification.NotChecked = append(verification.NotChecked, observed)
			verification.Complete = false
		} else if !seenRemoved[key] {
			verification.Removed = append(verification.Removed, observed)
			seenRemoved[key] = true
		}
	}
	return verification, nil
}

// loadVerificationPlan authenticates one frozen plan for read-only
// observation without constructing a remover or trusting client-supplied
// paths. Observation uses only the frozen entries stored by the owner.
func (s *uninstallService) loadVerificationPlan(request UninstallRequest) (UninstallPlan, error) {
	if request.Mode != UninstallVerifyMode || !isPlanID(request.PlanID) {
		return UninstallPlan{}, &SafetyError{Code: "plan_required", Detail: "--verify requires a valid plan id"}
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return UninstallPlan{}, err
	}
	path, err := s.planPath(request.PlanID)
	if err != nil {
		return UninstallPlan{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return UninstallPlan{}, &SafetyError{Code: "plan_unavailable", Path: path, Detail: err.Error()}
	}
	var plan UninstallPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return UninstallPlan{}, &SafetyError{Code: "plan_invalid", Path: path, Detail: err.Error()}
	}
	if plan.ID != request.PlanID || plan.Version != planVersion || plan.Target != target || (request.Scope != "" && request.Scope != plan.Scope) {
		return UninstallPlan{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "plan identity, target, or scope no longer matches"}
	}
	if plan.PlanHash == "" || plan.PlanHash != ComputePlanHash(plan) {
		return UninstallPlan{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "resolved artifact list hash changed"}
	}
	if strings.TrimSpace(request.ReviewVersion) != "" && strings.TrimSpace(request.ReviewVersion) != s.ReviewVersion(plan) {
		return UninstallPlan{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "review version no longer matches the frozen plan"}
	}
	return plan, nil
}

func (s *uninstallService) writeUninstallPlan(plan UninstallPlan) error {
	path, err := s.planPath(plan.ID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("encode uninstall plan progress: %w", err)
	}
	return config.WriteOwnedFile(path, append(data, '\n'), tuning.PermSecret)
}

func removalReceiptKey(item RemovalReceiptEntry) string {
	return string(item.Scope) + "\x00" + string(item.Kind) + "\x00" + item.Path
}

func receiptEntryApplied(applied []RemovalReceiptEntry, entry InstallEntry) bool {
	for _, prior := range applied {
		if prior.Scope == entry.Scope && prior.Kind == entry.Kind && prior.Path == entry.Path {
			return true
		}
	}
	return false
}

func removalReceipt(plan UninstallPlan, target, authorizingUser string) RemovalReceipt {
	return RemovalReceipt{
		PlanID: plan.ID, PlanHash: plan.PlanHash, Target: target, Scope: plan.Scope,
		RemovedAt: time.Now().UTC().Format(time.RFC3339), AuthorizingUser: strings.TrimSpace(authorizingUser),
		Removed: append([]RemovalReceiptEntry(nil), plan.Applied...), Preserved: append([]UninstallDecision(nil), plan.Keep...),
		CannotAttribute: append([]UninstallDecision(nil), plan.CannotAttribute...), Retained: append([]UninstallDecision(nil), plan.Retained...),
		ReclaimableBytes: plan.ReclaimableBytes, RetainedBytes: plan.RetainedBytes, KeepData: plan.KeepData,
		Attempts: append([]RemovalAttempt(nil), plan.Attempts...),
	}
}

type SafetyError struct {
	Code   string
	Path   string
	Detail string
}

func (e *SafetyError) Error() string {
	parts := []string{e.Code}
	if e.Path != "" {
		parts = append(parts, e.Path)
	}
	if e.Detail != "" {
		parts = append(parts, e.Detail)
	}
	return strings.Join(parts, ": ")
}

func (s *uninstallService) confirmTarget(confirm string) (string, error) {
	hostname, err := s.hostname()
	if err != nil {
		return "", &SafetyError{Code: "target_unavailable", Detail: err.Error()}
	}
	target := strings.TrimSpace(confirm)
	if target == "" || !strings.EqualFold(target, strings.TrimSpace(hostname)) {
		return "", &SafetyError{Code: "target_mismatch", Detail: fmt.Sprintf("confirmed %q but live hostname is %q", target, hostname)}
	}
	return strings.TrimSpace(hostname), nil
}

func validatePlanRequest(request UninstallRequest) error {
	if request.Mode != UninstallPlanMode {
		return &SafetyError{Code: "plan_required", Detail: "--plan is required"}
	}
	if !validScope(request.Scope) {
		return &SafetyError{Code: "invalid_scope", Detail: fmt.Sprintf("scope %q must be agent, runtime, or all", request.Scope)}
	}
	if strings.TrimSpace(request.ConfirmTarget) == "" {
		return &SafetyError{Code: "target_required", Detail: "--confirm-target is required"}
	}
	if strings.TrimSpace(request.PlanID) != "" && !isPlanID(request.PlanID) {
		return &SafetyError{Code: "invalid_plan_id", Detail: "plan id contains unsafe characters"}
	}
	return nil
}

func validScope(scope InstallScope) bool {
	return scope == ScopeAgent || scope == ScopeRuntime || scope == ScopeAll
}

func filterEntries(entries []InstallEntry, scope InstallScope) []InstallEntry {
	out := make([]InstallEntry, 0, len(entries))
	for _, entry := range entries {
		if scope == ScopeAll || entry.Scope == scope {
			out = append(out, entry)
		}
	}
	return out
}

func isContainerEntry(kind InstallEntryKind) bool {
	switch kind {
	case EntryImage, EntryContainer, EntryVolume, EntryNetwork:
		return true
	default:
		return false
	}
}

// classifyEntries is the only ownership decision used by planning. It does
// not inspect the host and therefore cannot discover a new removal candidate.
// Explicit filesystem entries remain removable because their path itself is
// the ownership record. Packages require complete provenance evidence.
func classifyEntries(entries []InstallEntry) ([]InstallEntry, []UninstallDecision, []UninstallDecision) {
	return classifyEntriesWith(entries, false, nil, "")
}

func classifyEntriesWith(entries []InstallEntry, keepData bool, protected []string, runningHost string) ([]InstallEntry, []UninstallDecision, []UninstallDecision) {
	remove := make([]InstallEntry, 0, len(entries))
	keep := make([]UninstallDecision, 0)
	cannotAttribute := make([]UninstallDecision, 0)
	running := strings.TrimSpace(runningHost)
	for _, entry := range entries {
		if isContainerEntry(entry.Kind) {
			provenance := entry.Provenance
			if !provenance.Attributable || provenance.ObservedBefore == "" || provenance.ObservedBefore == ObservedUnknown || provenance.Action == "" {
				cannotAttribute = append(cannotAttribute, UninstallDecision{InstallEntry: entry, Reason: "container artifact provenance is incomplete"})
				continue
			}
			if provenance.Shared {
				keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: "container artifact is marked shared"})
				continue
			}
			if provenance.Action != ActionInstalled || provenance.ObservedBefore != ObservedAbsent {
				keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: "container artifact was not installed onto an absent host state"})
				continue
			}
			remove = append(remove, entry)
			continue
		}
		if entry.Kind != EntryPackage {
			if running != "" && pathsOverlap(entry.Path, running) {
				keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: "the running desktop host stays until it is closed"})
				continue
			}
			if keepData && overlapsAny(entry.Path, protected) {
				keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: "kept because the person chose to keep their work and keys"})
				continue
			}
			remove = append(remove, entry)
			continue
		}
		provenance := entry.Provenance
		if !provenance.Attributable || provenance.ObservedBefore == ObservedUnknown || strings.TrimSpace(string(provenance.Action)) == "" {
			cannotAttribute = append(cannotAttribute, UninstallDecision{InstallEntry: entry, Reason: "package provenance is incomplete or predates the current ledger version"})
			continue
		}
		if provenance.Action != ActionInstalled {
			keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: fmt.Sprintf("action was %s, not installed", provenance.Action)})
			continue
		}
		if provenance.ObservedBefore != ObservedAbsent {
			keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: fmt.Sprintf("package was %s before installation", provenance.ObservedBefore)})
			continue
		}
		if provenance.Shared {
			keep = append(keep, UninstallDecision{InstallEntry: entry, Reason: "package is marked shared"})
			continue
		}
		remove = append(remove, entry)
	}
	sort.Slice(keep, func(i, j int) bool { return decisionLess(keep[i], keep[j]) })
	sort.Slice(cannotAttribute, func(i, j int) bool { return decisionLess(cannotAttribute[i], cannotAttribute[j]) })
	return remove, keep, cannotAttribute
}

func pathsOverlap(a, b string) bool {
	a, b = filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if a == "" || b == "" || a == "." || b == "." {
		return false
	}
	return pathWithin(a, b) || pathWithin(b, a)
}

func pathWithin(path, root string) bool {
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

func overlapsAny(path string, roots []string) bool {
	for _, root := range roots {
		if pathsOverlap(path, root) {
			return true
		}
	}
	return false
}

// retainedWork lists the customer work folders that stay, with the bytes they
// hold. A folder overlapped by a frozen removal is not claimed as retained.
func (s *uninstallService) retainedWork(remove []InstallEntry, keepData bool) ([]UninstallDecision, uint64, error) {
	retained := make([]UninstallDecision, 0, len(s.protected))
	var total uint64
	for _, root := range s.protected {
		overlapped := false
		for _, entry := range remove {
			if entry.Kind != EntryPackage && !isContainerEntry(entry.Kind) && pathsOverlap(entry.Path, root) {
				overlapped = true
				break
			}
		}
		if overlapped {
			continue
		}
		size, err := pathBytes(root)
		if err != nil {
			return nil, 0, err
		}
		if size == 0 {
			if _, statErr := os.Lstat(root); errors.Is(statErr, os.ErrNotExist) {
				continue
			}
		}
		reason := "customer work stays because it was not recorded for removal"
		if keepData {
			reason = "customer work and keys stay because keep-data was chosen"
		}
		retained = append(retained, UninstallDecision{
			InstallEntry: InstallEntry{Kind: EntryDirectory, Path: root, Prefix: filepath.Dir(root)},
			Reason:       reason,
			Bytes:        size,
		})
		total += size
	}
	return retained, total, nil
}

func pathBytes(path string) (uint64, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("measure %s: %w", path, err)
	}
	if !info.IsDir() {
		if info.Mode().IsRegular() {
			return uint64(info.Size()), nil
		}
		return 0, nil
	}
	var total uint64
	err = filepath.Walk(path, func(current string, fileInfo os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current != path && fileInfo.Mode().IsRegular() {
			total += uint64(fileInfo.Size())
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("measure %s: %w", path, err)
	}
	return total, nil
}

func decisionLess(a, b UninstallDecision) bool {
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	return a.Reason < b.Reason
}

// sortEntries puts removal in a safe order: stop services first, then release
// container artifacts from the outside in, then host packages, then binaries,
// files and finally directories so children are gone before their folders.
func sortEntries(entries []InstallEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if removalRank(entries[i].Kind) != removalRank(entries[j].Kind) {
			return removalRank(entries[i].Kind) < removalRank(entries[j].Kind)
		}
		if scopeRank(entries[i].Scope) != scopeRank(entries[j].Scope) {
			return scopeRank(entries[i].Scope) < scopeRank(entries[j].Scope)
		}
		if depthI, depthJ := pathDepth(entries[i].Path), pathDepth(entries[j].Path); depthI != depthJ {
			return depthI > depthJ
		}
		if entries[i].Path != entries[j].Path {
			return entries[i].Path < entries[j].Path
		}
		return entries[i].Kind < entries[j].Kind
	})
}

func pathDepth(path string) int {
	clean := filepath.Clean(path)
	depth := 0
	for {
		parent := filepath.Dir(clean)
		if parent == clean {
			return depth
		}
		depth++
		clean = parent
	}
}

func removalRank(kind InstallEntryKind) int {
	switch kind {
	case EntryService:
		return 0
	case EntryNetwork:
		return 1
	case EntryContainer:
		return uninstallPlanParameterB
	case EntryVolume:
		return uninstallPlanParameterC
	case EntryImage:
		return uninstallPlanParameterD
	case EntryPackage:
		return 5
	case EntryBinary:
		return 6
	case EntryFile:
		return 7
	case EntryDirectory:
		return 8
	default:
		return 9
	}
}

func scopeRank(scope InstallScope) int {
	switch scope {
	case ScopeAgent:
		return 0
	case ScopeRuntime:
		return 1
	case ScopeAll:
		return 2
	default:
		return 3
	}
}
