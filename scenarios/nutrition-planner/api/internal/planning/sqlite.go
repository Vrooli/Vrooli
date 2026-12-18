package planning

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type Repository interface {
	Apply(context.Context, string, int64, string) (int64, error)
	AppliedRevision(context.Context, string, int64, string) (int64, bool, error)
	Get(context.Context, string) (int64, string, error)
	// GetSnapshot reads the saved plan and date-scoped prep history together.
	GetSnapshot(context.Context, string, string, string) (SavedPlanSnapshot, error)
	ShoppingPlan(context.Context, string) (int64, Draft, *Draft, error)
}

// GuardedApplyRepository checks a cross-domain precondition under the same
// write transaction as the plan change. The guard must use the supplied
// executor for its reads so another writer cannot intervene before commit.
type GuardedApplyRepository interface {
	ApplyWithGuard(context.Context, string, int64, string, func(context.Context, database.SQLExecutor) error) (int64, error)
}

type sqliteRepository struct {
	db           SQLExecutor
	clock        schedule.Clock
	prepHandoffs bool
}

func NewSQLiteRepository(db SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock}
}

// NewSQLiteHandoffRepository uses the recipe and workspace repositories to
// retain prep withdrawals in the transaction that edits a saved plan.
func NewSQLiteHandoffRepository(db SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock, prepHandoffs: true}
}

type ErrStaleInputs struct {
	WorkspaceID      string
	Expected, Actual int64
}

func (e ErrStaleInputs) Error() string {
	return fmt.Sprintf("plan inputs are stale for workspace %q: expected revision %d, actual %d", e.WorkspaceID, e.Expected, e.Actual)
}

func (r *sqliteRepository) Get(ctx context.Context, id string) (int64, string, error) {
	snapshot, err := r.GetSnapshot(ctx, id, "", "")
	return snapshot.Revision, snapshot.Raw, err
}

type SavedPlanSnapshot struct {
	Revision    int64
	Raw         string
	UpdatedAt   time.Time
	Withdrawals []PrepWithdrawal
}

func (r *sqliteRepository) GetSnapshot(ctx context.Context, id, from, to string) (SavedPlanSnapshot, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SavedPlanSnapshot{}, err
	}
	defer tx.Rollback()
	var stored string
	draft, revision, err := readDraftSnapshot(ctx, tx, id, &stored)
	if err != nil {
		return SavedPlanSnapshot{}, err
	}
	snapshot := SavedPlanSnapshot{Revision: revision}
	if revision != 0 {
		encoded, err := json.Marshal(draft)
		if err != nil {
			return SavedPlanSnapshot{}, err
		}
		snapshot.Raw = string(encoded)
		// Older imports can carry an unparseable timestamp. Reading the
		// meals still works, but such a snapshot cannot back a handoff.
		snapshot.UpdatedAt, _ = time.Parse(time.RFC3339Nano, stored)
	}
	if from != "" {
		snapshot.Withdrawals, err = readPrepWithdrawals(ctx, tx, id, from, to)
	}
	return snapshot, err
}

func (r *sqliteRepository) Apply(ctx context.Context, id string, expected int64, raw string) (int64, error) {
	return r.ApplyWithGuard(ctx, id, expected, raw, nil)
}

func (r *sqliteRepository) ApplyWithGuard(ctx context.Context, id string, expected int64, raw string, guard func(context.Context, database.SQLExecutor) error) (int64, error) {
	revision, _, err := r.apply(ctx, id, expected, raw, guard, nil)
	return revision, err
}

func (r *sqliteRepository) apply(ctx context.Context, id string, expected int64, raw string, guard func(context.Context, database.SQLExecutor) error, undoEvidence *string) (int64, string, error) {
	var draft Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return 0, "", fmt.Errorf("invalid plan draft: %w", err)
	}
	canonicalizeDraft(&draft)
	if err := ValidateHouseholdQuantities(draft.Occurrences); err != nil {
		return 0, "", err
	}
	payloadHash, err := draftPayloadHash(draft)
	if err != nil {
		return 0, "", err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	var receiptRevision int64
	err = tx.QueryRowContext(ctx, `SELECT applied_revision FROM plan_apply_receipts WHERE workspace_id=? AND expected_revision=? AND payload_hash=?`, id, expected, payloadHash).Scan(&receiptRevision)
	if err == nil {
		if undoEvidence == nil {
			return receiptRevision, "", tx.Commit()
		}
		undoID, err := undoIDForRevision(ctx, tx, id, receiptRevision)
		if err != nil {
			return 0, "", err
		}
		return receiptRevision, undoID, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	current, actual, err := readDraft(ctx, tx, id)
	if err != nil {
		return 0, "", err
	}
	if actual != expected {
		return 0, "", ErrStaleInputs{id, expected, actual}
	}
	after, err := mergePlanRange(current, draft)
	if err != nil {
		return 0, "", err
	}
	change, err := describePlanChange(current, after)
	if err != nil {
		return 0, "", err
	}
	if undoEvidence != nil && len(change.changed) == 0 {
		return 0, "", errors.New("a swap undo requires a changed meal or gap")
	}
	if err := r.writePlanChange(ctx, tx, id, actual, current, after, change, guard); err != nil {
		return 0, "", err
	}
	next := expected + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO plan_apply_receipts(workspace_id,expected_revision,payload_hash,applied_revision) VALUES(?,?,?,?)`, id, expected, payloadHash, next); err != nil {
		return 0, "", err
	}
	var undoID string
	if undoEvidence != nil {
		undoID, err = writeUndoReceipt(ctx, tx, id, next, current, change.affected, *undoEvidence)
		if err != nil {
			return 0, "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, "", err
	}
	return next, undoID, nil
}

func (r *sqliteRepository) writePlanChange(ctx context.Context, tx *sql.Tx, id string, revision int64, before, draft Draft, change planChange, guard func(context.Context, database.SQLExecutor) error) error {
	next := revision + 1
	updated := r.clock.Now().UTC().Format(time.RFC3339Nano)
	metadataJSON, err := marshalPlanMetadata(draft)
	if err != nil {
		return err
	}
	unresolvedJSON, err := json.Marshal(draft.Unresolved)
	if err != nil {
		return err
	}
	if revision == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO plan_state(workspace_id,revision,metadata_json,unresolved_json,updated_at) VALUES(?,?,?,?,?)`, id, next, string(metadataJSON), string(unresolvedJSON), updated)
	} else {
		result, updateErr := tx.ExecContext(ctx, `UPDATE plan_state SET revision=?,metadata_json=?,unresolved_json=?,updated_at=? WHERE workspace_id=? AND revision=?`, next, string(metadataJSON), string(unresolvedJSON), updated, id, revision)
		if updateErr != nil {
			return updateErr
		}
		count, countErr := result.RowsAffected()
		if countErr != nil {
			return countErr
		}
		if count != 1 {
			return ErrStaleInputs{id, revision, revision}
		}
	}
	if err != nil {
		return err
	}
	if guard != nil {
		if err := guard(ctx, tx); err != nil {
			return err
		}
	}
	if r.prepHandoffs {
		if err := writePrepWithdrawals(ctx, tx, id, next, before, change); err != nil {
			return err
		}
	}
	occurrences := make([]Occurrence, 0, len(change.changed))
	for _, key := range change.changed {
		if _, err := tx.ExecContext(ctx, `DELETE FROM plan_leftover_links WHERE workspace_id=? AND date=? AND slot_name=?`, id, key.Date, key.Slot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM plan_occurrences WHERE workspace_id=? AND date=? AND slot_name=?`, id, key.Date, key.Slot); err != nil {
			return err
		}
		if occurrence, ok := change.after[key]; ok {
			occurrences = append(occurrences, occurrence)
		}
	}
	if err := writeOccurrences(ctx, tx, id, occurrences); err != nil {
		return err
	}
	if err := writeLeftoverLinks(ctx, tx, id, occurrences); err != nil {
		return err
	}
	for _, key := range change.affected {
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_slot_revisions(workspace_id,date,slot_name,revision) VALUES(?,?,?,?) ON CONFLICT(workspace_id,date,slot_name) DO UPDATE SET revision=excluded.revision`, id, key.Date, key.Slot, next); err != nil {
			return err
		}
	}
	return writePriorDemand(ctx, tx, id, revision, before, draft)
}

func marshalPlanMetadata(draft Draft) ([]byte, error) {
	metadata := draft.WithoutImpactReferences()
	metadata.Occurrences = nil
	metadata.Unresolved = nil
	return json.Marshal(metadata)
}

func draftPayloadHash(draft Draft) (string, error) {
	canonical, err := json.Marshal(draft)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(canonical)), nil
}

// AppliedRevision reports the committed revision for an exact prior request.
// It deliberately does not infer a retry from the current plan revision: the
// receipt must match the workspace, expected revision, and canonical payload.
func (r *sqliteRepository) AppliedRevision(ctx context.Context, id string, expected int64, raw string) (int64, bool, error) {
	var draft Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		// Receipt lookup is an optimization for already-validated requests, not
		// request validation. Let the handler preserve its normal stale/argument
		// error ordering for malformed drafts.
		return 0, false, nil
	}
	canonicalizeDraft(&draft)
	payloadHash, err := draftPayloadHash(draft)
	if err != nil {
		return 0, false, err
	}
	var revision int64
	err = r.db.QueryRowContext(ctx, `SELECT applied_revision FROM plan_apply_receipts WHERE workspace_id=? AND expected_revision=? AND payload_hash=?`, id, expected, payloadHash).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return revision, true, nil
}

func canonicalizeDraft(draft *Draft) {
	for i := range draft.Occurrences {
		if draft.Occurrences[i].SlotName == "" {
			draft.Occurrences[i].SlotName = "meal"
		}
	}
	sort.SliceStable(draft.Occurrences, func(i, j int) bool {
		if draft.Occurrences[i].Date == draft.Occurrences[j].Date {
			return draft.Occurrences[i].SlotName < draft.Occurrences[j].SlotName
		}
		return draft.Occurrences[i].Date < draft.Occurrences[j].Date
	})
	for i := range draft.Unresolved {
		sort.Strings(draft.Unresolved[i].CandidateIDs)
	}
	sort.SliceStable(draft.Unresolved, func(i, j int) bool {
		if draft.Unresolved[i].Date == draft.Unresolved[j].Date {
			if draft.Unresolved[i].SlotName == draft.Unresolved[j].SlotName {
				return draft.Unresolved[i].Code < draft.Unresolved[j].Code
			}
			return draft.Unresolved[i].SlotName < draft.Unresolved[j].SlotName
		}
		return draft.Unresolved[i].Date < draft.Unresolved[j].Date
	})
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readDraft(ctx context.Context, q rowQuerier, id string) (Draft, int64, error) {
	var ignored string
	return readDraftSnapshot(ctx, q, id, &ignored)
}

func readDraftSnapshot(ctx context.Context, q rowQuerier, id string, updatedAt *string) (Draft, int64, error) {
	var revision int64
	var metadataJSON, unresolvedJSON string
	err := q.QueryRowContext(ctx, `SELECT revision,metadata_json,unresolved_json,updated_at FROM plan_state WHERE workspace_id=?`, id).Scan(&revision, &metadataJSON, &unresolvedJSON, updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, 0, nil
	}
	if err != nil {
		return Draft{}, 0, err
	}
	var draft Draft
	if err := json.Unmarshal([]byte(metadataJSON), &draft); err != nil {
		return Draft{}, 0, fmt.Errorf("decode plan metadata for workspace %q: %w", id, err)
	}
	draft = draft.WithoutImpactReferences()
	if err := json.Unmarshal([]byte(unresolvedJSON), &draft.Unresolved); err != nil {
		return Draft{}, 0, fmt.Errorf("decode unresolved plan slots for workspace %q: %w", id, err)
	}
	rows, err := q.QueryContext(ctx, `SELECT o.date,o.slot_name,o.mode,o.quantity,o.household_quantity,o.recipe_id,o.recipe_revision,o.recipe_name,o.reason,o.locked,o.user_selected,COALESCE(l.source_date,''),COALESCE(l.source_slot_name,'')
        FROM plan_occurrences o LEFT JOIN plan_leftover_links l ON l.workspace_id=o.workspace_id AND l.date=o.date AND l.slot_name=o.slot_name
        WHERE o.workspace_id=? ORDER BY o.date,o.slot_name`, id)
	if err != nil {
		return Draft{}, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var occurrence Occurrence
		var locked int
		if err := rows.Scan(&occurrence.Date, &occurrence.SlotName, &occurrence.Mode, &occurrence.Quantity, &occurrence.HouseholdQuantity, &occurrence.RecipeID, &occurrence.RecipeRevision, &occurrence.RecipeName, &occurrence.Reason, &locked, &occurrence.UserSelected, &occurrence.LeftoverSourceDate, &occurrence.LeftoverSourceSlot); err != nil {
			return Draft{}, 0, err
		}
		occurrence.Locked = locked != 0
		draft.Occurrences = append(draft.Occurrences, occurrence)
	}
	if err := rows.Err(); err != nil {
		return Draft{}, 0, err
	}
	if draft.Occurrences == nil {
		draft.Occurrences = []Occurrence{}
	}
	return draft, revision, nil
}

// ReadPlanTx returns the normalized plan from an existing transaction so
// restore and checkpoint code can share the planning persistence contract.
func ReadPlanTx(ctx context.Context, tx *sql.Tx, workspaceID string) (int64, string, error) {
	draft, revision, err := readDraft(ctx, tx, workspaceID)
	if err != nil || revision == 0 {
		return revision, "", err
	}
	encoded, err := json.Marshal(draft)
	return revision, string(encoded), err
}

// ReadPlanRevisionTx lets related domains fence writes in their transaction.
func ReadPlanRevisionTx(ctx context.Context, tx *sql.Tx, workspaceID string) (int64, error) {
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT revision FROM plan_state WHERE workspace_id=?`, workspaceID).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}

// ReplacePlanTx replaces a complete workspace plan within the caller's
// transaction. Workspace restore and initialization can write a complete
// snapshot; normal edits use Apply
// so range preservation, conflict checks, and idempotency receipts are kept.
func ReplacePlanTx(ctx context.Context, tx *sql.Tx, workspaceID string, revision int64, raw, updatedAt string) error {
	var draft Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return fmt.Errorf("invalid restored plan: %w", err)
	}
	canonicalizeDraft(&draft)
	if err := ValidateHouseholdQuantities(draft.Occurrences); err != nil {
		return err
	}
	if _, err := BatchYields(draft.Occurrences); err != nil {
		return err
	}
	metadataJSON, err := marshalPlanMetadata(draft)
	if err != nil {
		return err
	}
	unresolvedJSON, err := json.Marshal(draft.Unresolved)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO plan_state(workspace_id,revision,metadata_json,unresolved_json,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET revision=excluded.revision,metadata_json=excluded.metadata_json,unresolved_json=excluded.unresolved_json,updated_at=excluded.updated_at`, workspaceID, revision, string(metadataJSON), string(unresolvedJSON), updatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_occurrences WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	if err := writeOccurrences(ctx, tx, workspaceID, draft.Occurrences); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_leftover_links WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	if err := writeLeftoverLinks(ctx, tx, workspaceID, draft.Occurrences); err != nil {
		return err
	}
	return clearPlanReceipts(ctx, tx, workspaceID)
}

// DeletePlanTx removes the normalized state during an explicit workspace
// restore that contains no plan.
func DeletePlanTx(ctx context.Context, tx *sql.Tx, workspaceID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_leftover_links WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_occurrences WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	if err := clearPlanReceipts(ctx, tx, workspaceID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM plan_state WHERE workspace_id=?`, workspaceID)
	return err
}

func clearPlanReceipts(ctx context.Context, tx *sql.Tx, workspaceID string) error {
	for _, statement := range []string{
		`DELETE FROM plan_apply_receipts WHERE workspace_id=?`,
		`DELETE FROM plan_swap_undo WHERE workspace_id=?`,
		`DELETE FROM plan_slot_revisions WHERE workspace_id=?`,
		`DELETE FROM plan_prior_demand WHERE workspace_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, workspaceID); err != nil {
			return err
		}
	}
	return nil
}

func writeOccurrences(ctx context.Context, tx *sql.Tx, workspaceID string, occurrences []Occurrence) error {
	for _, occurrence := range occurrences {
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_occurrences(workspace_id,date,slot_name,mode,quantity,household_quantity,recipe_id,recipe_revision,recipe_name,reason,locked,user_selected) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, workspaceID, occurrence.Date, occurrence.Key().Slot, occurrence.Mode, occurrence.Quantity, occurrence.HouseholdQuantity, occurrence.RecipeID, occurrence.RecipeRevision, occurrence.RecipeName, occurrence.Reason, occurrence.Locked, occurrence.UserSelected); err != nil {
			return err
		}
	}
	return nil
}

func writeLeftoverLinks(ctx context.Context, tx *sql.Tx, workspaceID string, occurrences []Occurrence) error {
	for _, occurrence := range occurrences {
		if occurrence.LeftoverSource() == (MealSlotKey{}) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_leftover_links(workspace_id,date,slot_name,source_date,source_slot_name) VALUES(?,?,?,?,?)`, workspaceID, occurrence.Date, occurrence.SlotName, occurrence.LeftoverSourceDate, occurrence.LeftoverSourceSlot); err != nil {
			return err
		}
	}
	return nil
}
