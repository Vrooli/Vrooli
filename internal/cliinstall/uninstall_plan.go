package cliinstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	remove, keep, cannotAttribute := classifyEntries(entries)
	for _, entry := range remove {
		if err := validateEntry(entry, s.home); err != nil {
			return UninstallPlan{}, err
		}
	}
	sortEntries(remove)
	disk := make([]DiskSnapshot, 0, len(remove))
	existing := remove[:0]
	for _, entry := range remove {
		if entry.Volatile || entry.Kind == EntryPackage || isContainerEntry(entry.Kind) {
			existing = append(existing, entry)
			continue
		}
		fingerprint, exists, snapshotErr := snapshotPath(entry.Path)
		if snapshotErr != nil {
			return UninstallPlan{}, snapshotErr
		}
		if !exists {
			continue
		}
		existing = append(existing, entry)
		disk = append(disk, DiskSnapshot{Path: entry.Path, Exists: true, Fingerprint: fingerprint})
	}
	remove = existing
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
	now := s.now().UTC()
	plan := UninstallPlan{
		Version:         planVersion,
		ID:              id,
		CreatedAt:       now.Format(time.RFC3339),
		Target:          target,
		Scope:           request.Scope,
		RecordDigest:    digestRecord(record),
		Remove:          remove,
		Keep:            keep,
		CannotAttribute: cannotAttribute,
		Entries:         remove,
		Disk:            disk,
	}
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

//nolint:gocyclo // uninstall applies ordered artifact ownership and rollback decisions across install records.
func (s *uninstallService) Apply(request UninstallRequest) (RemovalReceipt, error) {
	if request.Mode != UninstallApplyMode || !isPlanID(request.PlanID) {
		return RemovalReceipt{}, &SafetyError{Code: "plan_required", Detail: "--apply requires a valid plan id"}
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return RemovalReceipt{}, err
	}
	if s.verify == nil || strings.TrimSpace(request.BreakGlass) == "" {
		return RemovalReceipt{}, &SafetyError{Code: "break_glass_required", Detail: "a valid uninstall break-glass token is required"}
	}

	if err := s.verify(request.BreakGlass, s.now()); err != nil {
		return RemovalReceipt{}, &SafetyError{Code: "break_glass_required", Detail: err.Error()}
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
	if s.boundVerify != nil {
		if err := s.boundVerify(request.BreakGlass, request, plan, s.now()); err != nil {
			return RemovalReceipt{}, &SafetyError{Code: "break_glass_required", Detail: err.Error()}
		}
	}
	if plan.ID != request.PlanID || plan.Version != planVersion || plan.Target != target {
		return RemovalReceipt{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "plan identity or target no longer matches"}
	}
	if plan.PlanHash == "" {
		plan.PlanHash = ComputePlanHash(plan)
	}
	if plan.PlanHash != ComputePlanHash(plan) {
		return RemovalReceipt{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "resolved artifact list hash changed"}
	}
	if request.Scope != "" && request.Scope != plan.Scope {
		return RemovalReceipt{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "requested scope differs from frozen plan"}
	}
	record, err := LoadInstallRecord(s.home)
	if err != nil {
		return RemovalReceipt{}, err
	}
	if digestRecord(record) != plan.RecordDigest {
		return RemovalReceipt{}, &SafetyError{Code: "plan_stale", Path: mustInstallRecordPath(s.home), Detail: "install record changed since planning"}
	}
	entries := plan.Remove
	if entries == nil {
		entries = plan.Entries
	}
	for _, entry := range entries {
		if err := validateEntry(entry, s.home); err != nil {
			return RemovalReceipt{}, err
		}
	}
	if err := verifyFrozenDisk(plan); err != nil {
		return RemovalReceipt{}, err
	}
	attempt := RemovalAttempt{StartedAt: s.now().UTC().Format(time.RFC3339), Applied: make([]RemovalReceiptEntry, 0)}
	for _, entry := range entries {
		if receiptEntryApplied(plan.Applied, entry) {
			continue
		}
		if err := s.remover.Remove(entry); err != nil {
			attempt.FinishedAt = s.now().UTC().Format(time.RFC3339)
			attempt.Error = fmt.Sprintf("remove frozen entry %s: %v", entry.Path, err)
			plan.Attempts = append(plan.Attempts, attempt)
			_ = s.writeUninstallPlan(plan)
			return removalReceipt(plan, target, request.AuthorizingUser), fmt.Errorf("remove frozen entry %s: %w", entry.Path, err)
		}
		removed := RemovalReceiptEntry{Scope: entry.Scope, Kind: entry.Kind, Path: entry.Path}
		plan.Applied = append(plan.Applied, removed)
		attempt.Applied = append(attempt.Applied, removed)

		if err := s.writeUninstallPlan(plan); err != nil {
			attempt.FinishedAt = s.now().UTC().Format(time.RFC3339)
			attempt.Error = "persist apply progress: " + err.Error()
			plan.Attempts = append(plan.Attempts, attempt)
			_ = s.writeUninstallPlan(plan)
			return removalReceipt(plan, target, request.AuthorizingUser), err
		}
	}
	attempt.FinishedAt = s.now().UTC().Format(time.RFC3339)
	plan.Attempts = append(plan.Attempts, attempt)
	if err := s.writeUninstallPlan(plan); err != nil {
		return removalReceipt(plan, target, request.AuthorizingUser), err
	}
	return removalReceipt(plan, target, request.AuthorizingUser), nil
}

// Verify reads a frozen plan and observes the artifact classes that can be
// checked safely without granting any mutation capability. It never invokes
// the remover and never re-runs discovery.
func (s *uninstallService) Verify(request UninstallRequest) (UninstallVerification, error) {
	if request.Mode != UninstallVerifyMode || !isPlanID(request.PlanID) {
		return UninstallVerification{}, &SafetyError{Code: "plan_required", Detail: "--verify requires a valid plan id"}
	}
	target, err := s.confirmTarget(request.ConfirmTarget)
	if err != nil {
		return UninstallVerification{}, err
	}
	path, err := s.planPath(request.PlanID)
	if err != nil {
		return UninstallVerification{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return UninstallVerification{}, &SafetyError{Code: "plan_unavailable", Path: path, Detail: err.Error()}
	}
	var plan UninstallPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return UninstallVerification{}, &SafetyError{Code: "plan_invalid", Path: path, Detail: err.Error()}
	}
	if plan.ID != request.PlanID || plan.Version != planVersion || plan.Target != target || (request.Scope != "" && request.Scope != plan.Scope) {
		return UninstallVerification{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "plan identity, target, or scope no longer matches"}
	}
	if plan.PlanHash == "" || plan.PlanHash != ComputePlanHash(plan) {
		return UninstallVerification{}, &SafetyError{Code: "plan_stale", Path: path, Detail: "resolved artifact list hash changed"}
	}
	verification := UninstallVerification{
		PlanID: plan.ID, PlanHash: plan.PlanHash, Target: target, Scope: plan.Scope,
		VerifiedAt: s.now().UTC().Format(time.RFC3339), Complete: true,
		Removed:   append([]RemovalReceiptEntry(nil), plan.Applied...),
		Preserved: append([]UninstallDecision(nil), plan.Keep...), CannotAttribute: append([]UninstallDecision(nil), plan.CannotAttribute...),
	}
	for _, entry := range plan.RemoveOrEntries() {
		observed := RemovalReceiptEntry{Scope: entry.Scope, Kind: entry.Kind, Path: entry.Path}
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
		}
	}
	return verification, nil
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
		CannotAttribute: append([]UninstallDecision(nil), plan.CannotAttribute...), Attempts: append([]RemovalAttempt(nil), plan.Attempts...),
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
	remove := make([]InstallEntry, 0, len(entries))
	keep := make([]UninstallDecision, 0)
	cannotAttribute := make([]UninstallDecision, 0)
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

func decisionLess(a, b UninstallDecision) bool {
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	return a.Reason < b.Reason
}

func sortEntries(entries []InstallEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if containerRemovalRank(entries[i].Kind) != containerRemovalRank(entries[j].Kind) {
			return containerRemovalRank(entries[i].Kind) < containerRemovalRank(entries[j].Kind)
		}
		if entries[i].Scope != entries[j].Scope {
			return entries[i].Scope < entries[j].Scope
		}
		if entries[i].Path != entries[j].Path {
			return entries[i].Path < entries[j].Path
		}
		return entries[i].Kind < entries[j].Kind
	})
}

func containerRemovalRank(kind InstallEntryKind) int {
	switch kind {
	case EntryNetwork:
		return 0
	case EntryContainer:
		return 1
	case EntryVolume:
		return uninstallPlanParameterB
	case EntryImage:
		return uninstallPlanParameterC
	default:
		return uninstallPlanParameterD
	}
}
