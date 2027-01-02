package work

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/calendar"
	"personal-planner/internal/estimates"
)

// Create records owner work without a day. It backs CreateWorkItem and keeps
// that RPC's receipt semantics; new clients use Capture.
func (s *Store) Create(ctx context.Context, in CreateInput) (WorkItem, error) {
	title, err := normalizeTitle(in.Title)
	if err != nil {
		return WorkItem{}, err
	}
	if err := errors.Join(validateDescription(in.Description), validateEffortMinutes(in.RemainingMinutes), validateIdempotencyKey(in.IdempotencyKey, false)); err != nil {
		return WorkItem{}, err
	}
	now := s.clock.Now().UTC()
	item := WorkItem{ID: s.newID(), Title: title, Description: in.Description, RemainingMinutes: in.RemainingMinutes,
		OriginalEstimateMinutes: in.RemainingMinutes, SourceLabel: in.SourceLabel, Status: StatusOpen, Triage: TriageInbox,
		Revision: 1, CreatedAt: now, UpdatedAt: now}
	if in.IdempotencyKey == "" {
		return item, insertWorkItem(ctx, s.db, item)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkItem{}, fmt.Errorf("begin work item create: %w", err)
	}
	defer tx.Rollback()
	receipt, err := json.Marshal(item)
	if err != nil {
		return WorkItem{}, fmt.Errorf("encode work item create receipt: %w", err)
	}
	// Claim the key before reading so concurrent transactions resolve through
	// the unique index without a read-to-write lock upgrade.
	result, err := tx.ExecContext(ctx, `INSERT INTO work_item_create_receipts (idempotency_key,result_json) VALUES (?,?) ON CONFLICT (idempotency_key) DO NOTHING`, in.IdempotencyKey, string(receipt))
	if err != nil {
		return WorkItem{}, fmt.Errorf("claim work item create key: %w", err)
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return WorkItem{}, fmt.Errorf("check work item create key: %w", err)
	}
	if claimed == 0 {
		return readWorkItemCreateReceipt(ctx, tx, item, in.IdempotencyKey)
	}
	if err := refuseErasedKey(ctx, tx, in.IdempotencyKey); err != nil {
		return WorkItem{}, err
	}
	if err := insertWorkItem(ctx, tx, item); err != nil {
		return WorkItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkItem{}, fmt.Errorf("commit work item create: %w", err)
	}
	return item, nil
}

func refuseErasedKey(ctx context.Context, tx *sql.Tx, key string) error {
	var erased bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM deleted_work_create_keys WHERE key_digest=?)`,
		lifecycleDigest(key)).Scan(&erased); err != nil {
		return err
	}
	if erased {
		return ErrCreateConflict{}
	}
	return nil
}

func insertWorkItem(ctx context.Context, db database.SchemaExecer, item WorkItem) error {
	_, err := db.ExecContext(ctx, `INSERT INTO work_items (id,title,description,remaining_minutes,original_estimate_minutes,status,
		source_label,kind,due_date,goal_id,triage_decision,origin_ref,revision,created_at,updated_at) VALUES (?,?,?,?,?,'open',?,?,?,?,?,?,1,?,?)`,
		item.ID, item.Title, item.Description, item.RemainingMinutes, item.RemainingMinutes, item.SourceLabel,
		string(item.Kind), item.DueDate, item.GoalID, string(item.Decision), item.OriginRef,
		item.CreatedAt.Format(time.RFC3339Nano), item.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("insert work item %q: %w", item.ID, err)
	}
	return nil
}

func readWorkItemCreateReceipt(ctx context.Context, tx *sql.Tx, item WorkItem, key string) (WorkItem, error) {
	var receipt string
	if err := tx.QueryRowContext(ctx, `SELECT result_json FROM work_item_create_receipts WHERE idempotency_key=?`, key).Scan(&receipt); err != nil {
		return WorkItem{}, fmt.Errorf("read work item create receipt: %w", err)
	}
	var original WorkItem
	if err := json.Unmarshal([]byte(receipt), &original); err != nil {
		return WorkItem{}, fmt.Errorf("decode work item create receipt: %w", err)
	}
	if original.Title != item.Title || original.Description != item.Description || original.RemainingMinutes != item.RemainingMinutes || original.SourceLabel != item.SourceLabel {
		return WorkItem{}, ErrCreateConflict{}
	}
	// A replay returns the original result, never later edits.
	if original.Status == "" {
		// Older create receipts predate the status projection; creation
		// always wrote open, even when the item was completed later.
		original.Status = StatusOpen
	}
	if original.Revision == 0 {
		// Receipts written before revisions and triage describe a new item.
		original.Revision, original.Triage = 1, TriageInbox
	}
	return original, nil
}

// Placement is an optional day for new or triaged work. A nil start reserves
// the work date-only ("any time" on that day).
type Placement struct {
	LocalDate    string `json:"localDate"`
	StartMinutes *int   `json:"startMinutes,omitempty"`
}

type CaptureInput struct {
	Title, Description string
	RemainingMinutes   int
	Kind               Kind
	DueDate, GoalID    string
	Placement          *Placement
	IdempotencyKey     string
	// Set by composing read models (Inbox) that turn an outside record into
	// Planner work; empty for owner captures.
	SourceLabel, OriginRef string
	// EstimateFromSource marks an estimate another app published (or a
	// default) rather than one the owner typed; only typed estimates are
	// padded by the owner's per-kind padding.
	EstimateFromSource bool
	// FileUnderGoal records the owner's decision to take the work out of the
	// Inbox into GoalID's backlog. A plain capture with a goal stays in the
	// Inbox under that goal.
	FileUnderGoal bool
}

type Reservation struct {
	AllocationID    string `json:"allocationId"`
	LocalDate       string `json:"localDate"`
	StartMinutes    *int   `json:"startMinutes,omitempty"`
	DurationMinutes int    `json:"durationMinutes"`
}

type CaptureResult struct {
	Item        WorkItem     `json:"item"`
	Reservation *Reservation `json:"reservation,omitempty"`
	UndoToken   string       `json:"undoToken"`
}

type captureUndo struct {
	Allocations []string `json:"allocations"`
	KeyDigest   string   `json:"keyDigest"`
}

func (s *Store) Capture(ctx context.Context, in CaptureInput) (CaptureResult, error) {
	var out CaptureResult
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = s.CaptureTx(ctx, tx, in)
		return err
	})
	if err != nil {
		return CaptureResult{}, err
	}
	out.Item, err = loadItem(ctx, s.db, out.Item.ID)
	return out, err
}

// CaptureTx creates work and its optional reservation inside the caller's
// schedule-writer transaction. A replayed key returns the first result.
func (s *Store) CaptureTx(ctx context.Context, tx *sql.Tx, in CaptureInput) (CaptureResult, error) {
	title, err := normalizeTitle(in.Title)
	if err != nil {
		return CaptureResult{}, err
	}
	in.Title = title
	if err := errors.Join(validateDescription(in.Description), validateEffortMinutes(in.RemainingMinutes), validateKind(in.Kind),
		validateOptionalDate("due_date", in.DueDate), validatePlacement(in.Placement, in.RemainingMinutes),
		validateIdempotencyKey(in.IdempotencyKey, true)); err != nil {
		return CaptureResult{}, err
	}
	request, err := json.Marshal(in)
	if err != nil {
		return CaptureResult{}, err
	}
	digest := sha256.Sum256(request)
	requestDigest := hex.EncodeToString(digest[:])
	var priorDigest, priorResult string
	err = tx.QueryRowContext(ctx, `SELECT request_digest,result_json FROM work_capture_receipts WHERE idempotency_key=?`, in.IdempotencyKey).Scan(&priorDigest, &priorResult)
	switch {
	case err == nil:
		if priorDigest != requestDigest {
			return CaptureResult{}, ErrCreateConflict{}
		}
		var replay CaptureResult
		if err := json.Unmarshal([]byte(priorResult), &replay); err != nil {
			return CaptureResult{}, err
		}
		if current, err := loadItem(ctx, tx, replay.Item.ID); err == nil {
			replay.Item = current
		}
		return replay, nil
	case !errors.Is(err, sql.ErrNoRows):
		return CaptureResult{}, err
	}
	if err := refuseErasedKey(ctx, tx, in.IdempotencyKey); err != nil {
		return CaptureResult{}, err
	}
	if !in.EstimateFromSource {
		if in.RemainingMinutes, err = s.padEstimate(ctx, tx, in.Kind, in.RemainingMinutes); err != nil {
			return CaptureResult{}, err
		}
		if err := validatePlacement(in.Placement, in.RemainingMinutes); err != nil {
			return CaptureResult{}, err
		}
	}
	if in.GoalID != "" {
		if err := goalExists(ctx, tx, in.GoalID); err != nil {
			return CaptureResult{}, err
		}
	} else if in.FileUnderGoal {
		return CaptureResult{}, ErrInvalidWorkItem{"goal_id", "required"}
	}
	now := s.clock.Now().UTC()
	item := WorkItem{ID: s.newID(), Title: in.Title, Description: in.Description, RemainingMinutes: in.RemainingMinutes,
		SourceLabel: in.SourceLabel, Kind: in.Kind, DueDate: in.DueDate, GoalID: in.GoalID, OriginRef: in.OriginRef,
		CreatedAt: now, UpdatedAt: now}
	if in.FileUnderGoal {
		item.Decision = DecisionGoal
	}
	if err := insertWorkItem(ctx, tx, item); err != nil {
		return CaptureResult{}, err
	}
	if in.GoalID != "" {
		if err := s.recordEvent(ctx, tx, item.ID, eventGoalChanged, goalChange{GoalID: in.GoalID}); err != nil {
			return CaptureResult{}, err
		}
	}
	result := CaptureResult{}
	undo := captureUndo{KeyDigest: lifecycleDigest(in.IdempotencyKey)}
	if in.Placement != nil {
		reservation, err := s.reserve(ctx, tx, item.ID, *in.Placement, in.RemainingMinutes)
		if err != nil {
			return CaptureResult{}, err
		}
		result.Reservation = &reservation
		undo.Allocations = []string{reservation.AllocationID}
	}
	if result.Item, err = loadItem(ctx, tx, item.ID); err != nil {
		return CaptureResult{}, err
	}
	if result.UndoToken, err = s.saveUndo(ctx, tx, item.ID, commandCapture, undo); err != nil {
		return CaptureResult{}, err
	}
	stored, err := json.Marshal(result)
	if err != nil {
		return CaptureResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_capture_receipts(idempotency_key,request_digest,result_json,work_item_id) VALUES(?,?,?,?)`,
		in.IdempotencyKey, requestDigest, string(stored), item.ID); err != nil {
		return CaptureResult{}, err
	}
	return result, nil
}

// reserve accepts one native reservation for work through Calendar's rules.
func (s *Store) reserve(ctx context.Context, tx *sql.Tx, workID string, at Placement, minutes int) (Reservation, error) {
	allocation := calendar.Allocation{WorkItemID: workID, LocalDate: at.LocalDate, DurationMinutes: minutes, Dated: at.StartMinutes == nil}
	if at.StartMinutes != nil {
		allocation.StartMinutes = *at.StartMinutes
	}
	accepted, err := calendar.AcceptWorkSlot(ctx, tx, s.clock, allocation)
	if err != nil {
		return Reservation{}, ErrPlacement{err}
	}
	out := Reservation{AllocationID: accepted.ID, LocalDate: accepted.LocalDate, DurationMinutes: accepted.DurationMinutes}
	if !accepted.Dated {
		start := accepted.StartMinutes
		out.StartMinutes = &start
	}
	return out, nil
}

// padEstimate applies the owner's padding for this kind of work to an
// estimate they typed. It leaves the estimate unchanged while padding is off.
func (s *Store) padEstimate(ctx context.Context, tx *sql.Tx, kind Kind, minutes int) (int, error) {
	if minutes <= 0 {
		return minutes, nil
	}
	now, err := s.localNowOn(ctx, tx)
	if err != nil {
		return 0, err
	}
	padded, _, err := estimates.Pad(ctx, tx, s.clock, now.Location(), string(kind), int64(minutes))
	if err != nil {
		return 0, fmt.Errorf("pad estimate: %w", err)
	}
	return int(padded), nil
}
