// Package retention contains the storage-manager-owned adapter for directory
// budgets declared in storage.entries. It delegates selection and cleanup to
// api-core/retention's builtin directory pruner; storage-manager only resolves
// the owner path and records whether the bounded operation completed.
package retention

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	coreStorage "github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/packages/artifactledger"
	"storage-manager/internal/authority"
	observations "storage-manager/internal/measurement"
	"storage-manager/internal/recoverylock"
)

// Enforcer applies directory budgets from the normalized owner inventory.
// Non-directory entries are intentionally left to their owner-specific
// retention manager; storage-manager must never guess how to prune a file or
// SQLite table it does not own.
type Enforcer struct {
	// Progress exposes entry identity and timing only. Partial counts never
	// enter the completed budget results or authorize a reclaim.
	Progress *Progress
	RepoRoot string
	Platform coreStorage.Platform
	// RecoveryLockPath serializes retention deletion with recovery and other
	// deleters. Tests may leave it nil; production supplies the host lock.
	RecoveryLockPath string
	// MeasureGate lets lifecycle shutdown interrupt pure observations. A
	// mutation already in progress must still drain under the outer fence.
	MeasureGate interface {
		RunCancelableNamed(context.Context, string, func(context.Context) error) error
	}
	// Ledger receives one removal receipt per pruned entry. A nil Ledger keeps
	// the pruner's default unrecorded os.RemoveAll, which is acceptable only in
	// tests: production wiring supplies one.
	Ledger *artifactledger.Ledger
	// BudgetEvent is optional because vrooli-events is an independently
	// deployable observer. A failed publisher must never fail cleanup.
	BudgetEvent func(context.Context, string, map[string]any) error
	// OverBudgetCycles is shared by the scheduler's successive Enforcer
	// values. A map keeps the adapter copyable while retaining the two-cycle
	// sustained-breach rule.
	OverBudgetCycles map[string]int
	// OwnerReclaim is the backstop for a non-regenerable entry that declares
	// reclaim.operation: after a sustained breach storage-manager asks the
	// owner to reclaim and re-measures. Nil disables the backstop.
	OwnerReclaim OwnerReclaimer
	// OwnerReclaimAttempts is shared across cycles like OverBudgetCycles and
	// spaces requests for one entry by OwnerReclaimInterval.
	OwnerReclaimAttempts map[string]time.Time
	OwnerReclaimInterval time.Duration
	Now                  func() time.Time
	// Scope is this instance's storage authority. The zero value follows
	// VROOLI_STORAGE_ROOT: a redirected instance measures every owner but
	// prunes only inside its tree and never asks a live owner to reclaim.
	Scope authority.Scope
	// customMeasureLimit is a test override; production uses the fixed bound.
	customMeasureLimit int
}

// A million entries gives the currently observed Go cache more than twice its
// measured entry count while preserving a fixed per-cycle traversal ceiling.
// The deadline and incomplete result remain authoritative on slower hosts.
const customMeasureMaxEntries = 1000000

// Five seconds proved too short even for staging directories under build
// load. The entry limit still applies and quiescing interrupts the scan.
const customMeasureTimeout = 45 * time.Second

// Result records the outcome for one owner entry. A successful result means
// the builtin provider measured and reconciled the directory, including the
// no-op case where it was already within its ceiling.
//
// A refused result means the entry was deliberately not pruned. A complete
// measurement can still drive a budget alarm; an incomplete measurement is
// explicitly unknown and cannot establish a breach or an enforcement receipt.
type Result struct {
	SingleLinkBytes *int64 `json:"single_link_allocated_bytes,omitempty"`
	DurationMS      int64  `json:"duration_ms,omitempty"`
	Owner           string `json:"owner"`
	Entry           string `json:"entry,omitempty"`
	Deleted         int    `json:"deleted,omitempty"`
	Freed           int64  `json:"freed_bytes,omitempty"`
	Error           string `json:"error,omitempty"`
	Refused         bool   `json:"refused,omitempty"`
	Reason          string `json:"reason,omitempty"`
	UsedBytes       int64  `json:"used_bytes"`
	OverBytes       int64  `json:"over_bytes,omitempty"`
	BudgetBytes     int64  `json:"budget_bytes,omitempty"`
	Incomplete      bool   `json:"incomplete,omitempty"`
	// Locations lists every place the entry's bytes were measured.
	Locations []LocationMeasurement `json:"locations,omitempty"`
	// OwnerReclaim is set when this cycle asked the owner to reclaim.
	OwnerReclaim *OwnerReclaimOutcome `json:"owner_reclaim,omitempty"`
	// Escalated means the owner could not be asked, failed, or is still over
	// budget after a repeated request: an operator must act.
	Escalated bool `json:"escalated,omitempty"`
	// EntryResults preserves the outcome for every budgeted entry. The other
	// fields remain an owner-level rollup for compatibility with existing
	// consumers that only need the governance state.
	EntryResults []Result `json:"entry_results,omitempty"`
}

type budgetPruner interface {
	Measure(context.Context) (coreRetention.Usage, error)
	Prune(context.Context, coreRetention.Budget) (coreRetention.Result, error)
}

// Enforce applies every supported storage-entry budget and returns successful
// owner IDs. A failure is returned immediately: retention status must not call
// an owner governed when one of its declared directories could not be checked.
func (e Enforcer) Enforce(ctx context.Context, inventory coreStorage.OwnerInventory) (map[string]Result, error) {
	platform := e.Platform
	if platform == "" {
		platform = coreStorage.Platform(runtime.GOOS)
	}
	// Resolving this first, and failing the whole cycle when it cannot be
	// resolved, is the point. A retention pass that cannot enumerate what it
	// must not delete has no business deleting anything, and the previous
	// version returned an empty set on error -- which read as "nothing is
	// protected" rather than "protection is unavailable".
	protectedRoots, err := protectedRuntimeRoots(e.RepoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve protected runtime roots: %w", err)
	}
	results := make(map[string]Result)
	for _, owner := range inventory.Owners {
		hasCustom := false
		for _, entry := range owner.StorageEntries {
			if entry.Budget == nil || (entry.Kind != "dir" && entry.Kind != "file") {
				if entry.Reclaim != nil && entry.Reclaim.Pruner == "custom" {
					e.clearBudgetBreach(owner.ID, entry.Name)
				}
				continue
			}
			started := time.Now()
			e.Progress.begin(owner.ID, entry.Name, started)
			finish := func(result Result) {
				result.DurationMS = time.Since(started).Milliseconds()
				if !result.Incomplete && result.Error == "" && len(result.Locations) > 0 {
					allocation := newAllocation()
					for _, location := range result.Locations {
						if !location.Exists {
							continue
						}
						if location.SingleLinkBytes == nil || allocation == nil {
							allocation = nil
							break
						}
						*allocation += *location.SingleLinkBytes
					}
					result.SingleLinkBytes = allocation
				}
				e.Progress.finish(result)
				addResult(results, owner.ID, result)
			}
			custom := entry.Reclaim != nil && entry.Reclaim.Pruner == "custom"
			if custom {
				hasCustom = true
			}
			path, err := coreStorage.ResolveOwnerStoragePath(e.RepoRoot, owner, entry, platform, coreStorage.PlatformSeams{})
			if err != nil {
				if custom {
					e.clearBudgetBreach(owner.ID, entry.Name)
				}
				var notApplicable *coreStorage.NotApplicable
				if errors.As(err, &notApplicable) {
					continue
				}
				finish(Result{Owner: owner.ID, Entry: entry.Name, Error: fmt.Errorf("resolve storage path: %w", err).Error()})
				continue
			}
			budget := coreRetention.Budget{Name: entry.Name}
			if strings.TrimSpace(entry.Budget.MaxBytes) != "" {
				budget.MaxBytes, err = coreRetention.ParseBytes(entry.Budget.MaxBytes)
				if err != nil {
					if custom {
						e.clearBudgetBreach(owner.ID, entry.Name)
					}
					finish(Result{Owner: owner.ID, Entry: entry.Name, Error: fmt.Errorf("parse max_bytes: %w", err).Error()})
					continue
				}
			}
			if strings.TrimSpace(entry.Budget.MaxAge) != "" {
				budget.MaxAge, err = coreRetention.ParseAge(entry.Budget.MaxAge)
				if err != nil {
					if custom {
						e.clearBudgetBreach(owner.ID, entry.Name)
					}
					finish(Result{Owner: owner.ID, Entry: entry.Name, Error: fmt.Errorf("parse max_age: %w", err).Error()})
					continue
				}
			}
			if !custom && entry.Regenerable && observations.Pattern(entry.Path, platform) {
				// Even regenerable declarations do not authorize generic pruning
				// of each concrete match. Limit pattern handling to accounting.
				m, err := e.observe(ctx, owner, entry, platform)
				if err != nil {
					finish(Result{Owner: owner.ID, Entry: entry.Name, Refused: true, Incomplete: true, Error: err.Error()})
					continue
				}
				over := overBytes(m.Bytes, budget.MaxBytes)
				cycles := e.recordBudgetBreach(ctx, owner.ID, entry.Name, m.Bytes, budget.MaxBytes, over > 0, true)
				finish(Result{Owner: owner.ID, Entry: entry.Name, Refused: true, Reason: "wildcard budgets measure only", UsedBytes: m.Bytes, BudgetBytes: budget.MaxBytes, OverBytes: over, Locations: m.Locations, Escalated: over > 0 && cycles >= 2})
				continue
			}
			if custom {
				limit := e.customMeasureLimit
				if limit <= 0 {
					limit = customMeasureMaxEntries
				}
				measureCtx, cancel := context.WithTimeout(ctx, customMeasureTimeout)
				measurement, measureErr := e.observeLimit(measureCtx, owner, entry, platform, limit)
				cancel()
				if measureErr != nil {
					e.clearBudgetBreach(owner.ID, entry.Name)
					finish(Result{Owner: owner.ID, Entry: entry.Name, Refused: true, Incomplete: true, Reason: "custom retention measurement incomplete; generic pruning was not attempted", Error: fmt.Errorf("measure custom retention entry: %w", measureErr).Error()})
					continue
				}
				over := overBytes(measurement.Bytes, budget.MaxBytes)
				cycles := e.recordBudgetBreach(ctx, owner.ID, entry.Name, measurement.Bytes, budget.MaxBytes, over > 0, entry.Regenerable)
				finish(Result{
					Owner: owner.ID, Entry: entry.Name, Refused: true,
					Reason:    "custom retention requires owner handling; generic pruning was not attempted",
					UsedBytes: measurement.Bytes, BudgetBytes: budget.MaxBytes, OverBytes: over,
					Locations: measurement.Locations, Escalated: over > 0 && cycles >= 2,
				})
				continue
			}
			// Pruning deletes files. For an entry its owner declared it cannot
			// rebuild, the deleted bytes are the only copy, so a budget here is
			// an accountability signal and never a licence to destroy. Measure
			// every location and report; a sustained breach asks the owner.
			// Measuring deletes nothing, so it runs before the protected-path
			// refusal below; that refusal guards pruning, not accounting.
			if !entry.Regenerable {
				finish(e.alarmOnly(ctx, owner, entry, budget, platform))
				continue
			}
			// Contract-protected runtime-home entries are control-plane
			// substrate shared by every scenario and resource. An owner may
			// declare a budget over one -- by mistake, or because it
			// contributes a few files to a shared directory and named the whole
			// directory -- and that declaration must never become a licence to
			// prune it. Refusing here catches the ancestor case too: a budget on
			// ~/.vrooli would otherwise remove ~/.vrooli/bin as one top-level
			// entry.
			if coreRetention.ProtectedPathOverlap(path, protectedRoots) {
				finish(Result{
					Owner: owner.ID, Entry: entry.Name, Refused: true,
					Reason: "path overlaps a contract-protected runtime-home entry, which is never retention-managed",
				})
				continue
			}
			// A redirected instance (a test-genie isolated run, a desktop
			// bundle) is not the host's storage authority. Resources and
			// safeguards still resolve to native host directories, so their
			// budgets are measured here but never enforced.
			if err := e.Scope.CheckPath(path); err != nil {
				finish(Result{
					Owner: owner.ID, Entry: entry.Name, Refused: true,
					Reason: err.Error(),
				})
				continue
			}
			var pruner budgetPruner
			if entry.Kind == "dir" {
				pruner, err = coreRetention.NewDirectoryPruner(coreRetention.DirectoryConfig{
					Path:              path,
					ProtectedRoots:    protectedRoots,
					MaxDeleteFraction: MaxDeleteFraction,
					RemoveHook:        e.recordRemoval(owner.ID, entry.Name),
				})
			} else {
				pruner, err = coreRetention.NewFilePruner(coreRetention.FileConfig{Path: path, ProtectedRoots: protectedRoots})
			}
			if err != nil {
				finish(Result{Owner: owner.ID, Entry: entry.Name, Error: fmt.Errorf("build provider: %w", err).Error()})
				continue
			}
			out, err := e.pruneLocked(ctx, pruner, budget)
			if err != nil {
				finish(Result{Owner: owner.ID, Entry: entry.Name, Error: fmt.Errorf("enforce: %w", err).Error()})
				continue
			}
			if out.Refused {
				finish(Result{
					Owner: owner.ID, Entry: entry.Name, Refused: true,
					Reason: out.RefusedReason, UsedBytes: out.Before.Bytes,
					OverBytes: overBytes(out.Before.Bytes, budget.MaxBytes),
				})
				continue
			}
			over := budget.MaxBytes > 0 && out.After.Bytes > budget.MaxBytes
			cycles := e.recordBudgetBreach(ctx, owner.ID, entry.Name, out.After.Bytes, budget.MaxBytes, over, entry.Regenerable)
			result := Result{
				Owner: owner.ID, Entry: entry.Name, Deleted: int(out.Deleted), Freed: out.FreedBytes,
				UsedBytes: out.After.Bytes, BudgetBytes: budget.MaxBytes, OverBytes: overBytes(out.After.Bytes, budget.MaxBytes), Incomplete: out.Incomplete,
			}
			if out.Incomplete {
				result.Reason = "retention incomplete; protected entries or traversal/deletion budget may prevent reconciliation"
			}
			if over && cycles >= 2 && out.FreedBytes == 0 {
				result.Escalated = true
				result.Reason = "retention made no progress while the declared byte budget remains exceeded"
			}
			finish(result)
		}
		// An owner-wide receipt must be written by the custom owner, not by a partial generic sweep.
		if hasCustom {
			continue
		}
		var ownerErr error
		if result, ok := results[owner.ID]; ok && result.Error != "" {
			ownerErr = errors.New(result.Error)
		} else if ok && result.Incomplete {
			ownerErr = errors.New("retention reconciliation incomplete")
		}
		if err := coreRetention.RecordEnforcementReceipt(owner.ID, time.Now().UTC(), ownerErr); err != nil {
			results[owner.ID] = Result{Owner: owner.ID, Error: fmt.Errorf("record enforcement receipt: %w", err).Error()}
		}
	}
	return results, nil
}

func (e Enforcer) clearBudgetBreach(owner, entry string) {
	if e.OverBudgetCycles != nil {
		delete(e.OverBudgetCycles, owner+"/"+entry)
	}
}

// recordBudgetBreach returns how many consecutive cycles the entry has been
// over budget; zero when breach memory is not wired.
func (e Enforcer) recordBudgetBreach(ctx context.Context, owner, entry string, measured, budget int64, overage bool, regenerable bool) int {
	if e.OverBudgetCycles == nil {
		return 0
	}
	key := owner + "/" + entry
	if !overage {
		e.OverBudgetCycles[key] = 0
		return 0
	}
	e.OverBudgetCycles[key]++
	cycles := e.OverBudgetCycles[key]
	if cycles != 2 || e.BudgetEvent == nil {
		return cycles
	}
	_ = e.BudgetEvent(ctx, "storage.budget.exceeded", map[string]any{
		"owner": owner, "entry": entry, "measured_bytes": measured,
		"budget_bytes": budget, "cycles_over": 2, "regenerable": regenerable,
	})
	return cycles
}

// Serialize each selection and its deletion, including ledger hooks. A
// read-only traversal of a research tree can take longer than a recovery
// cycle and must not monopolize the host deletion lock.
func (e Enforcer) pruneLocked(ctx context.Context, p budgetPruner, budget coreRetention.Budget) (coreRetention.Result, error) {
	release, err := recoverylock.Acquire(e.RecoveryLockPath)
	if err != nil {
		return coreRetention.Result{}, fmt.Errorf("acquire retention recovery lock: %w", err)
	}
	defer release()
	return p.Prune(ctx, budget)
}

func (e Enforcer) observe(ctx context.Context, owner coreStorage.OwnerManifest, entry coreStorage.StorageEntry, platform coreStorage.Platform) (EntryMeasurement, error) {
	return e.observeLimit(ctx, owner, entry, platform, 0)
}

func (e Enforcer) observeLimit(ctx context.Context, owner coreStorage.OwnerManifest, entry coreStorage.StorageEntry, platform coreStorage.Platform, limit int) (EntryMeasurement, error) {
	measure := func(scan context.Context) (EntryMeasurement, error) {
		if limit > 0 {
			return measureEntryBounded(scan, e.RepoRoot, owner, entry, platform, limit)
		}
		return measureEntryContext(scan, e.RepoRoot, owner, entry, platform)
	}
	if e.MeasureGate == nil {
		return measure(ctx)
	}
	var measurement EntryMeasurement
	started := false
	err := e.MeasureGate.RunCancelableNamed(ctx, "storage-retention.measure/"+owner.ID+"/"+entry.Name, func(scan context.Context) error {
		started = true
		var err error
		measurement, err = measure(scan)
		return err
	})
	if err != nil {
		return EntryMeasurement{}, err
	}
	if !started {
		return EntryMeasurement{}, context.Canceled
	}
	return measurement, nil
}

// alarmOnly measures a non-regenerable entry at every location that holds its
// bytes and never prunes it. A sustained breach asks the owner to reclaim when
// the entry declares reclaim.operation; a failed request, or a breach that
// persists after a repeated request, is escalated.
func (e Enforcer) alarmOnly(ctx context.Context, owner coreStorage.OwnerManifest, entry coreStorage.StorageEntry, budget coreRetention.Budget, platform coreStorage.Platform) Result {
	// Entries with a reclaim operation keep selection, the owner call and
	// its readback together under one lock.
	if entry.Reclaim != nil && strings.TrimSpace(entry.Reclaim.Operation) != "" && e.OwnerReclaim != nil {
		release, err := recoverylock.Acquire(e.RecoveryLockPath)
		if err != nil {
			return Result{Owner: owner.ID, Entry: entry.Name, Refused: true, Incomplete: true, Error: err.Error()}
		}
		defer release()
	}
	measurement, err := e.observe(ctx, owner, entry, platform)
	if err != nil {
		return Result{Owner: owner.ID, Entry: entry.Name, Refused: true, Incomplete: true, Error: fmt.Errorf("measure non-regenerable entry: %w", err).Error()}
	}
	result := Result{
		Owner: owner.ID, Entry: entry.Name, Refused: true, UsedBytes: measurement.Bytes,
		BudgetBytes: budget.MaxBytes, OverBytes: overBytes(measurement.Bytes, budget.MaxBytes), Locations: measurement.Locations,
		Reason: "entry is declared regenerable=false; budgets on non-regenerable data alarm but never prune",
	}
	key := owner.ID + "/" + entry.Name
	over := result.OverBytes > 0
	cycles := e.recordBudgetBreach(ctx, owner.ID, entry.Name, measurement.Bytes, budget.MaxBytes, over, entry.Regenerable)
	if !over && e.OwnerReclaimAttempts != nil {
		delete(e.OwnerReclaimAttempts, key)
	}
	if observations.Pattern(entry.Path, platform) || !over || cycles < 2 || entry.Reclaim == nil || strings.TrimSpace(entry.Reclaim.Operation) == "" || e.OwnerReclaim == nil {
		return result
	}
	// Reclaim runs in the live owner, so a redirected instance never asks.
	if e.Scope.CheckHostAction("owner reclaim") != nil {
		return result
	}
	repeated, due := e.ownerReclaimDue(key)
	if !due {
		return result
	}
	outcome := OwnerReclaimOutcome{Operation: entry.Reclaim.Operation, RequestedAt: e.now(), BeforeBytes: measurement.Bytes, AfterBytes: measurement.Bytes, BudgetBytes: budget.MaxBytes}
	if owner.Kind != coreStorage.OwnerScenario {
		outcome.Error = "owner reclaim requires a scenario owner with an API"
	} else {
		receipt, reclaimErr := e.OwnerReclaim.Reclaim(ctx, owner.ID, entry.Reclaim.Operation)
		outcome.Receipt = receipt
		if reclaimErr != nil {
			outcome.Error = reclaimErr.Error()
		}
	}
	if after, measureErr := MeasureEntry(e.RepoRoot, owner, entry, platform); measureErr == nil {
		outcome.AfterBytes = after.Bytes
		result.UsedBytes, result.Locations, result.OverBytes = after.Bytes, after.Locations, overBytes(after.Bytes, budget.MaxBytes)
	}
	outcome.StillOver = overBytes(outcome.AfterBytes, budget.MaxBytes) > 0
	result.OwnerReclaim = &outcome
	// An owner may reclaim asynchronously, so the first request is not judged
	// by an immediate re-measure. A second request an interval later that
	// finds the breach still standing is.
	if outcome.Error != "" || (repeated && outcome.StillOver) {
		result.Escalated = true
		if e.BudgetEvent != nil {
			_ = e.BudgetEvent(ctx, "storage.budget.owner_reclaim_insufficient", map[string]any{
				"owner": owner.ID, "entry": entry.Name, "operation": outcome.Operation,
				"before_bytes": outcome.BeforeBytes, "after_bytes": outcome.AfterBytes,
				"budget_bytes": budget.MaxBytes, "error": outcome.Error,
			})
		}
	}
	return result
}

// ownerReclaimDue reports whether a request for key may be sent now, and
// whether an earlier request for the same breach already went out.
func (e Enforcer) ownerReclaimDue(key string) (repeated, due bool) {
	if e.OwnerReclaimAttempts == nil {
		return false, true
	}
	interval := e.OwnerReclaimInterval
	if interval <= 0 {
		interval = DefaultOwnerReclaimInterval
	}
	now := e.now()
	last, had := e.OwnerReclaimAttempts[key]
	if had && now.Sub(last) < interval {
		return true, false
	}
	e.OwnerReclaimAttempts[key] = now
	return had, true
}

func (e Enforcer) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

// protectedRuntimeRoots returns every runtime-home entry the repository
// contract marks protected, resolved against the invoking user's home.
//
// Two properties matter here, and the previous implementation had neither.
//
// It fails closed. Every failure path used to return an empty slice, which is
// indistinguishable at the call site from "this host has nothing to protect".
// The caller now cannot proceed without a resolved set.
//
// It resolves from the repository root the Enforcer was constructed with,
// rather than re-deriving one from the process environment and working
// directory. That asymmetry was the real hazard: the target path resolves from
// $HOME alone and needs no repository, while the protection needed to locate a
// contract on disk. A storage-manager process started outside a checkout, or
// with a working directory that had been deleted under it, therefore kept
// targeting ~/.vrooli/bin while silently losing every guard on it. One
// authority for both, or they drift again.
func protectedRuntimeRoots(repoRoot string) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	contract, err := repocontract.LoadDefault(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("load repo contract from %s: %w", repoRoot, err)
	}
	entries, err := contract.RuntimeHomeEntries(home)
	if err != nil {
		return nil, fmt.Errorf("resolve runtime-home entries: %w", err)
	}
	roots := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.Protected {
			continue
		}
		roots = append(roots, entry.AbsPath)
	}
	if len(roots) == 0 {
		// The canonical contract marks several entries protected. None at all
		// means a contract this build does not understand, and guessing is the
		// wrong direction when the guess authorizes deletion.
		return nil, fmt.Errorf("repo contract at %s declares no protected runtime-home entries", repoRoot)
	}
	return coreRetention.NormalizeProtectedRoots(roots)
}

// ProtectedRuntimeRoots exposes the repository-contract protection set to
// other storage-manager orchestration boundaries. Retention and cleanup plans
// must share one contract-derived set; otherwise a provider preview could
// surface a path that the retention adapter correctly refuses later.
func ProtectedRuntimeRoots(repoRoot string) ([]string, error) {
	return protectedRuntimeRoots(repoRoot)
}

func addResult(results map[string]Result, ownerID string, entryResult Result) {
	rollup, exists := results[ownerID]
	if !exists {
		rollup = Result{Owner: ownerID, Entry: entryResult.Entry}
	}
	rollup.Deleted += entryResult.Deleted
	rollup.Freed += entryResult.Freed
	rollup.UsedBytes += entryResult.UsedBytes
	rollup.OverBytes += entryResult.OverBytes
	rollup.Refused = rollup.Refused || entryResult.Refused
	rollup.Escalated = rollup.Escalated || entryResult.Escalated
	rollup.Incomplete = rollup.Incomplete || entryResult.Incomplete
	// A refusal that reaches the owner level with no reason is the shape this
	// package exists to avoid: an operator sees "refused" and cannot act on it.
	// First reason wins; the per-entry detail stays in EntryResults.
	if rollup.Reason == "" {
		rollup.Reason = entryResult.Reason
	}
	if entryResult.Error != "" {
		if rollup.Error == "" {
			rollup.Error = entryResult.Error
		} else {
			rollup.Error += "; " + entryResult.Error
		}
	}
	rollup.EntryResults = append(rollup.EntryResults, entryResult)
	results[ownerID] = rollup
}

// MaxDeleteFraction bounds how much of a directory one unattended retention
// cycle may remove.
//
// 0.90 leaves ordinary retention untouched: a budget doing its job trims a
// tail, and trimming a tail does not remove nine entries in ten. It catches the
// shape that is never legitimate -- a ceiling so far below the steady-state
// size that oldest-first pruning walks the whole directory. That shape has a
// single cause worth acting on, a wrong declaration, and the right response to
// a wrong declaration is an alarm a human reads, not a directory that empties
// itself every cycle until someone notices.
const MaxDeleteFraction = 0.90

// removalPredicate is the rule recorded on every receipt this adapter writes.
const removalPredicate = "declared storage-entry budget exceeded; oldest top-level entries pruned to the ceiling"

// recordRemoval returns the pruner's removal wrapper, bracketing each deletion
// with a durable receipt.
//
// Retention deleted with no record of any kind. That is the blind spot that
// makes "what emptied this directory" unanswerable after the fact: the bytes
// are gone, and so is every trace of which rule decided they should be. A
// receipt turns that into one grep.
//
// The deletion itself stays inside the pruner. This adapter decides only
// whether a removal is permitted and what is recorded about it, which is also
// what keeps storage-manager free of its own cleanup side effects
// ([REQ:CLN-P0-002]).
//
// Record rather than Guard: Guard's lock file lands beside its subject, which
// for bulk retention would mean one lock file per victim inside the very
// directory being pruned, each becoming an entry the next cycle must account
// for. Exclusion here comes from the retention scheduler, which runs one cycle
// at a time.
//
// A ledger that cannot record fails the removal rather than proceeding without
// it. Recording is cheap and local, so an error means the state directory is
// unwritable -- and deleting while unable to record is exactly the mode this
// seam exists to prevent.
func (e Enforcer) recordRemoval(ownerID, entryName string) func(string, func() error) error {
	if e.Ledger == nil {
		return nil
	}
	component := "storage-manager.retention.Enforcer[" + ownerID + "/" + entryName + "]"
	return func(path string, remove func() error) error {
		err := e.Ledger.Record(artifactledger.Removal{
			Path:      path,
			Kind:      "retention-entry",
			Component: component,
			Predicate: removalPredicate,
		}, remove)
		if errors.Is(err, fs.ErrNotExist) {
			// Already gone is the outcome pruning wanted.
			return nil
		}
		return err
	}
}

// overBytes reports how far used exceeds ceiling, or zero when it does not.
func overBytes(used, ceiling int64) int64 {
	if ceiling <= 0 || used <= ceiling {
		return 0
	}
	return used - ceiling
}
