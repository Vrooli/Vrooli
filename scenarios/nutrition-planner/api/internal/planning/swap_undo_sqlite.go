package planning

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/vrooli/api-core/database"
)

var (
	ErrUndoNotFound = errors.New("plan swap receipt was not found")
	ErrUndoConflict = errors.New("affected plan state changed; review a new replacement")
)

// SwapUndoRepository persists inverse scoped changes alongside reviewed swaps.
// The transaction executor supplied to each guard fences cross-domain evidence.
type SwapUndoRepository interface {
	ApplyWithUndo(ctx context.Context, workspaceID string, expected int64, raw, evidence string, guard func(context.Context, database.SQLExecutor) error) (revision int64, undoID string, err error)
	UndoIDForRevision(ctx context.Context, workspaceID string, appliedRevision int64) (string, error)
	LatestUndo(ctx context.Context, workspaceID, fromDate, toDate string) (UndoSummary, error)
	ReviewUndo(ctx context.Context, workspaceID, undoID string) (UndoTransition, error)
	Undo(ctx context.Context, workspaceID, undoID string, guard func(context.Context, database.SQLExecutor, UndoTransition) error) (int64, error)
}

var _ SwapUndoRepository = (*sqliteRepository)(nil)

type UndoSummary struct {
	ID              string
	AppliedRevision int64
	Scope           []MealSlotKey
}

type UndoTransition struct {
	UndoSummary
	CurrentRevision int64
	Current         Draft
	Restored        Draft
	Evidence        string
}

type undoSnapshot struct {
	Scope []MealSlotKey `json:"scope"`
	Prior Draft         `json:"prior"`
}

type undoReceipt struct {
	applied  int64
	undone   sql.NullInt64
	snapshot undoSnapshot
	evidence string
}

func (r *sqliteRepository) ApplyWithUndo(ctx context.Context, workspaceID string, expected int64, raw, evidence string, guard func(context.Context, database.SQLExecutor) error) (int64, string, error) {
	return r.apply(ctx, workspaceID, expected, raw, guard, &evidence)
}

func (r *sqliteRepository) UndoIDForRevision(ctx context.Context, workspaceID string, appliedRevision int64) (string, error) {
	return undoIDForRevision(ctx, r.db, workspaceID, appliedRevision)
}

func undoIDForRevision(ctx context.Context, q rowQuerier, workspaceID string, appliedRevision int64) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT undo_id FROM plan_swap_undo WHERE workspace_id=? AND applied_revision=?`, workspaceID, appliedRevision).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (r *sqliteRepository) LatestUndo(ctx context.Context, workspaceID, fromDate, toDate string) (UndoSummary, error) {
	var result UndoSummary
	var raw string
	err := r.db.QueryRowContext(ctx, `
		SELECT undo_id, applied_revision, snapshot_json
		FROM plan_swap_undo
		WHERE workspace_id=? AND undone_revision IS NULL
		  AND EXISTS (
		    SELECT 1 FROM json_each(snapshot_json,'$.scope') AS slot
		    WHERE (?='' OR slot.value->>'Date'>=?) AND (?='' OR slot.value->>'Date'<=?)
		  )
		ORDER BY applied_revision DESC LIMIT 1
	`, workspaceID, fromDate, fromDate, toDate, toDate).Scan(&result.ID, &result.AppliedRevision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return UndoSummary{}, nil
	}
	if err != nil {
		return UndoSummary{}, err
	}
	var snapshot undoSnapshot
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return UndoSummary{}, err
	}
	result.Scope = snapshot.Scope
	return result, nil
}

func writeUndoReceipt(ctx context.Context, tx *sql.Tx, workspaceID string, appliedRevision int64, before Draft, scope []MealSlotKey, evidence string) (string, error) {
	prior := before.WithoutImpactReferences()
	prior.Occurrences = nil
	prior.Unresolved = nil
	for _, meal := range before.Occurrences {
		if slices.Contains(scope, meal.Key()) {
			prior.Occurrences = append(prior.Occurrences, meal)
		}
	}
	for _, gap := range before.Unresolved {
		if slices.Contains(scope, planGapKey(gap)) {
			prior.Unresolved = append(prior.Unresolved, gap)
		}
	}
	raw, err := json.Marshal(undoSnapshot{Scope: scope, Prior: prior})
	if err != nil {
		return "", err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(random[:])
	if _, err := tx.ExecContext(ctx, `INSERT INTO plan_swap_undo(workspace_id,undo_id,applied_revision,snapshot_json,evidence) VALUES(?,?,?,?,?)`, workspaceID, id, appliedRevision, string(raw), evidence); err != nil {
		return "", err
	}
	return id, nil
}

func readUndoReceipt(ctx context.Context, q rowQuerier, workspaceID, undoID string) (undoReceipt, error) {
	var receipt undoReceipt
	var raw string
	err := q.QueryRowContext(ctx, `SELECT applied_revision,undone_revision,snapshot_json,evidence FROM plan_swap_undo WHERE workspace_id=? AND undo_id=?`, workspaceID, undoID).Scan(&receipt.applied, &receipt.undone, &raw, &receipt.evidence)
	if errors.Is(err, sql.ErrNoRows) {
		return undoReceipt{}, ErrUndoNotFound
	}
	if err != nil {
		return undoReceipt{}, err
	}
	if err := json.Unmarshal([]byte(raw), &receipt.snapshot); err != nil {
		return undoReceipt{}, fmt.Errorf("decode plan swap receipt: %w", err)
	}
	return receipt, nil
}

func (r *sqliteRepository) ReviewUndo(ctx context.Context, workspaceID, undoID string) (UndoTransition, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return UndoTransition{}, err
	}
	defer tx.Rollback()
	receipt, err := readUndoReceipt(ctx, tx, workspaceID, undoID)
	if err != nil {
		return UndoTransition{}, err
	}
	if receipt.undone.Valid {
		return UndoTransition{}, ErrUndoConflict
	}
	transition, _, err := prepareUndo(ctx, tx, workspaceID, undoID, receipt)
	return transition, err
}

func (r *sqliteRepository) Undo(ctx context.Context, workspaceID, undoID string, guard func(context.Context, database.SQLExecutor, UndoTransition) error) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	receipt, err := readUndoReceipt(ctx, tx, workspaceID, undoID)
	if err != nil {
		return 0, err
	}
	if receipt.undone.Valid {
		return receipt.undone.Int64, nil
	}
	transition, change, err := prepareUndo(ctx, tx, workspaceID, undoID, receipt)
	if err != nil {
		return 0, err
	}
	if err := r.writePlanChange(ctx, tx, workspaceID, transition.CurrentRevision, transition.Current, transition.Restored, change, func(ctx context.Context, q database.SQLExecutor) error {
		if guard != nil {
			return guard(ctx, q, transition)
		}
		return nil
	}); err != nil {
		return 0, err
	}
	next := transition.CurrentRevision + 1
	if _, err := tx.ExecContext(ctx, `UPDATE plan_swap_undo SET undone_revision=? WHERE workspace_id=? AND undo_id=?`, next, workspaceID, undoID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return next, nil
}

func prepareUndo(ctx context.Context, q rowQuerier, workspaceID, undoID string, receipt undoReceipt) (UndoTransition, planChange, error) {
	current, revision, err := readDraft(ctx, q, workspaceID)
	if err != nil {
		return UndoTransition{}, planChange{}, err
	}
	scope := receipt.snapshot.Scope
	for _, key := range scope {
		var changedAt int64
		err := q.QueryRowContext(ctx, `SELECT revision FROM plan_slot_revisions WHERE workspace_id=? AND date=? AND slot_name=?`, workspaceID, key.Date, key.Slot).Scan(&changedAt)
		if errors.Is(err, sql.ErrNoRows) || err == nil && changedAt != receipt.applied {
			return UndoTransition{}, planChange{}, ErrUndoConflict
		}
		if err != nil {
			return UndoTransition{}, planChange{}, err
		}
	}
	prior := receipt.snapshot.Prior
	restored := current
	if revision == receipt.applied {
		restored = prior
	}
	restored.Occurrences = slices.DeleteFunc(slices.Clone(current.Occurrences), func(meal Occurrence) bool {
		return slices.Contains(scope, meal.Key())
	})
	restored.Occurrences = append(restored.Occurrences, prior.Occurrences...)
	restored.Unresolved = slices.DeleteFunc(slices.Clone(current.Unresolved), func(gap Unresolved) bool {
		return slices.Contains(scope, planGapKey(gap))
	})
	restored.Unresolved = append(restored.Unresolved, prior.Unresolved...)
	canonicalizeDraft(&restored)
	change, err := describePlanChange(current, restored)
	if err != nil {
		return UndoTransition{}, planChange{}, fmt.Errorf("%w: %v", ErrUndoConflict, err)
	}
	if len(change.changed) == 0 {
		return UndoTransition{}, planChange{}, ErrUndoConflict
	}
	return UndoTransition{
		UndoSummary:     UndoSummary{ID: undoID, AppliedRevision: receipt.applied, Scope: scope},
		CurrentRevision: revision,
		Current:         current,
		Restored:        restored,
		Evidence:        receipt.evidence,
	}, change, nil
}
