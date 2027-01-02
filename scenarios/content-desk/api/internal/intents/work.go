package intents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// WorkIntent is owner-native editorial preparation/review work. It is kept
// separate from PublicationIntent (desired provider date) and Channel Manager
// release state. No field represents an accepted Planner allocation.
type WorkIntent struct {
	ID                     string        `json:"id"`
	DraftID                string        `json:"draft_id"`
	Revision               int64         `json:"revision"`
	SourceRevisionID       string        `json:"source_revision_id"`
	SemanticType           string        `json:"semantic_type"`
	WantedByDate           string        `json:"wanted_by_date,omitempty"`
	TimeZone               string        `json:"time_zone,omitempty"`
	RemainingEffortMinutes *int32        `json:"remaining_effort_minutes,omitempty"`
	PortfolioRef           *PortfolioRef `json:"portfolio_ref,omitempty"`
	Status                 string        `json:"status"`
	Tombstone              bool          `json:"tombstone"`
	PrivacyClass           string        `json:"privacy_class"`
	OwnerRoute             string        `json:"owner_route"`
	CompletionMeaning      string        `json:"completion_meaning"`
	ObservedAt             time.Time     `json:"observed_at"`
}

// WorkIntentProjection is the cross-owner allowlisted representation. The
// durable source keeps private planning metadata in WorkIntent, but it is
// never serialized into this projection.
type WorkIntentProjection struct {
	ID                string    `json:"id"`
	Revision          int64     `json:"revision"`
	SourceRevisionID  string    `json:"source_revision_id"`
	DraftID           string    `json:"draft_id"`
	SemanticType      string    `json:"semantic_type"`
	Status            string    `json:"status"`
	Tombstone         bool      `json:"tombstone"`
	WantedByDate      string    `json:"wanted_by_date,omitempty"`
	TimeZone          string    `json:"time_zone,omitempty"`
	ObservedAt        time.Time `json:"observed_at"`
	OwnerRoute        string    `json:"owner_route"`
	CompletionMeaning string    `json:"completion_meaning"`
}

func ProjectWorkIntent(x WorkIntent) WorkIntentProjection {
	return WorkIntentProjection{
		ID: x.ID, Revision: x.Revision, SourceRevisionID: x.SourceRevisionID,
		DraftID: x.DraftID, SemanticType: x.SemanticType, Status: x.Status,
		Tombstone: x.Tombstone, WantedByDate: x.WantedByDate, TimeZone: x.TimeZone,
		ObservedAt: x.ObservedAt, OwnerRoute: x.OwnerRoute, CompletionMeaning: x.CompletionMeaning,
	}
}

type PortfolioRef struct {
	LineID      string `json:"line_id"`
	MilestoneID string `json:"milestone_id"`
}

// WorkIntentEnvelope is the source-owned versioned read contract consumed by
// Portfolio. A failed read is returned as an error; it is never encoded as an
// empty complete snapshot.
type WorkIntentEnvelope struct {
	Contract       string                 `json:"contract"`
	Version        int                    `json:"version"`
	SourceID       string                 `json:"source_id"`
	SourceRevision string                 `json:"source_revision"`
	ObservedAt     time.Time              `json:"observed_at"`
	Freshness      string                 `json:"freshness"`
	Completeness   string                 `json:"completeness"`
	Items          []WorkIntentProjection `json:"items"`
}

type WorkIntentInput struct {
	ID                     string
	DraftID                string
	ExpectedWorkRevision   int64
	ExpectedSourceRevision string
	SemanticType           string
	WantedByDate           string
	TimeZone               string
	RemainingEffortMinutes *int32
	PortfolioRef           *PortfolioRef
	IdempotencyKey         string
}

type WorkIntentService interface {
	SaveWorkIntent(context.Context, WorkIntentInput) (WorkIntent, error)
	WithdrawWorkIntent(context.Context, string, int64, string) (WorkIntent, error)
	WorkIntentSnapshot(context.Context) (WorkIntentEnvelope, error)
}

type workIntentSource interface {
	CurrentRevision(context.Context, string) (CurrentRevision, error)
}

type workIntentService struct {
	db        SQLExecutor
	revisions workIntentSource
	clock     func() time.Time
}

func NewWorkIntentService(db SQLExecutor, revisions interface {
	CurrentRevision(context.Context, string) (CurrentRevision, error)
}) WorkIntentService {
	return &workIntentService{db: db, revisions: revisions, clock: func() time.Time { return time.Now().UTC() }}
}

func (s *workIntentService) SaveWorkIntent(ctx context.Context, in WorkIntentInput) (WorkIntent, error) {
	in.ID = strings.TrimSpace(in.ID)
	in.DraftID = strings.TrimSpace(in.DraftID)
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	if in.DraftID == "" || in.ExpectedSourceRevision == "" || in.IdempotencyKey == "" {
		return WorkIntent{}, errors.New("draft id, expected source revision, and idempotency key are required")
	}
	if in.ExpectedWorkRevision < 0 {
		return WorkIntent{}, errors.New("expected work revision cannot be negative")
	}
	if !validSemanticType(in.SemanticType) {
		return WorkIntent{}, errors.New("semantic type must be prepare, review, approve, or prepare-assets")
	}
	if in.WantedByDate == "" && in.TimeZone != "" {
		return WorkIntent{}, errors.New("time zone requires a wanted-by date")
	}
	if in.WantedByDate != "" {
		if _, err := time.Parse("2006-01-02", in.WantedByDate); err != nil {
			return WorkIntent{}, errors.New("wanted-by date must be YYYY-MM-DD")
		}
		if _, err := time.LoadLocation(in.TimeZone); err != nil {
			return WorkIntent{}, errors.New("wanted-by date requires a valid IANA time zone")
		}
	}
	if in.RemainingEffortMinutes != nil && *in.RemainingEffortMinutes < 0 {
		return WorkIntent{}, errors.New("remaining effort cannot be negative")
	}
	if err := validatePortfolioRef(in.PortfolioRef); err != nil {
		return WorkIntent{}, err
	}
	requestFingerprint, err := fingerprint(in)
	if err != nil {
		return WorkIntent{}, err
	}
	if prior, found, err := s.workOperation(ctx, in.IdempotencyKey); err != nil {
		return WorkIntent{}, err
	} else if found {
		if prior.fingerprint != requestFingerprint {
			return WorkIntent{}, errors.New("idempotency key was reused with different work-intent details")
		}
		return s.workRevision(ctx, prior.revisionID)
	}
	if s.revisions == nil {
		return WorkIntent{}, errors.New("draft revision source is unavailable")
	}
	current, err := s.revisions.CurrentRevision(ctx, in.DraftID)
	if err != nil {
		return WorkIntent{}, fmt.Errorf("read current draft revision: %w", err)
	}
	if current.RevisionID != in.ExpectedSourceRevision {
		return WorkIntent{}, errors.New("draft revision changed; refresh before saving work")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return s.recoverWork(ctx, in.IdempotencyKey, requestFingerprint, err)
	}
	defer tx.Rollback()
	var txRevision string
	err = tx.QueryRowContext(ctx, `SELECT r.id FROM draft_revisions r JOIN drafts d ON d.id=r.draft_id AND d.body=r.body WHERE r.draft_id=? ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, in.DraftID).Scan(&txRevision)
	if err != nil {
		return WorkIntent{}, fmt.Errorf("read current draft revision in work-intent transaction: %w", err)
	}
	if txRevision != in.ExpectedSourceRevision {
		return WorkIntent{}, errors.New("draft revision changed; refresh before saving work")
	}
	now := s.clock()
	itemID := in.ID
	var old WorkIntent
	newItem := itemID == ""
	if newItem {
		itemID = uuid.NewString()
	} else {
		old, err = scanWorkIntent(ctx, tx, itemID)
		if errors.Is(err, sql.ErrNoRows) && in.ExpectedWorkRevision == 0 {
			newItem = true
		} else if err != nil {
			return WorkIntent{}, err
		} else if old.DraftID != in.DraftID {
			return WorkIntent{}, errors.New("work intent draft identity cannot change")
		} else if old.Status == "withdrawn" {
			return WorkIntent{}, errors.New("withdrawn work intent is terminal")
		} else if old.Revision != in.ExpectedWorkRevision {
			return WorkIntent{}, errors.New("work intent changed; refresh before saving")
		}
	}
	if newItem && in.ExpectedWorkRevision != 0 {
		return WorkIntent{}, errors.New("new work intent must start at revision zero")
	}
	version := int64(1)
	if !newItem {
		version = old.Revision + 1
	}
	item := WorkIntent{ID: itemID, DraftID: in.DraftID, Revision: version, SourceRevisionID: current.RevisionID, SemanticType: in.SemanticType, WantedByDate: in.WantedByDate, TimeZone: in.TimeZone, RemainingEffortMinutes: in.RemainingEffortMinutes, PortfolioRef: in.PortfolioRef, Status: "open", PrivacyClass: "internal_project_metadata", OwnerRoute: workIntentOwnerRoute(itemID), CompletionMeaning: completionMeaning(in.SemanticType), ObservedAt: now}
	refJSON, _ := json.Marshal(item.PortfolioRef)
	effort := any(nil)
	if item.RemainingEffortMinutes != nil {
		effort = *item.RemainingEffortMinutes
	}
	if newItem {
		_, err = tx.ExecContext(ctx, `INSERT INTO marketing_work_intents (id,draft_id,revision,source_revision_id,semantic_type,wanted_by_date,time_zone,remaining_effort_minutes,portfolio_ref_json,status,tombstone,observed_at) VALUES (?,?,?,?,?,?,?,?,?,'open',0,?)`, item.ID, item.DraftID, item.Revision, item.SourceRevisionID, item.SemanticType, item.WantedByDate, item.TimeZone, effort, string(refJSON), now.Format(time.RFC3339Nano))
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx, `UPDATE marketing_work_intents SET revision=?,source_revision_id=?,semantic_type=?,wanted_by_date=?,time_zone=?,remaining_effort_minutes=?,portfolio_ref_json=?,status='open',tombstone=0,observed_at=? WHERE id=? AND revision=? AND tombstone=0`, item.Revision, item.SourceRevisionID, item.SemanticType, item.WantedByDate, item.TimeZone, effort, string(refJSON), now.Format(time.RFC3339Nano), item.ID, in.ExpectedWorkRevision)
		if err == nil {
			if n, e := result.RowsAffected(); e != nil {
				err = e
			} else if n != 1 {
				err = errors.New("work intent changed; refresh before saving")
			}
		}
	}
	if err != nil {
		return s.recoverWork(ctx, in.IdempotencyKey, requestFingerprint, err)
	}
	revID := uuid.NewString()
	if err = insertWorkRevision(ctx, tx, item, revID); err != nil {
		return s.recoverWork(ctx, in.IdempotencyKey, requestFingerprint, err)
	}
	if err = insertWorkOperation(ctx, tx, in.IdempotencyKey, requestFingerprint, revID, now); err != nil {
		return s.recoverWork(ctx, in.IdempotencyKey, requestFingerprint, err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE marketing_work_intent_state SET source_revision=source_revision+1 WHERE id=1`); err != nil {
		return WorkIntent{}, err
	}
	if err = tx.Commit(); err != nil {
		return s.recoverWork(ctx, in.IdempotencyKey, requestFingerprint, err)
	}
	return item, nil
}

func (s *workIntentService) WithdrawWorkIntent(ctx context.Context, id string, expectedRevision int64, key string) (WorkIntent, error) {
	id, key = strings.TrimSpace(id), strings.TrimSpace(key)
	if id == "" || key == "" || expectedRevision < 1 {
		return WorkIntent{}, errors.New("work id, positive expected revision, and idempotency key are required")
	}
	fp := digest([]byte(fmt.Sprintf("withdraw\x00%s\x00%d", id, expectedRevision)))
	if prior, found, err := s.workOperation(ctx, key); err != nil {
		return WorkIntent{}, err
	} else if found {
		if prior.fingerprint != fp {
			return WorkIntent{}, errors.New("idempotency key was reused with different work-intent details")
		}
		return s.workRevision(ctx, prior.revisionID)
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return s.recoverWork(ctx, key, fp, err)
	}
	defer tx.Rollback()
	item, err := scanWorkIntent(ctx, tx, id)
	if err != nil {
		return WorkIntent{}, err
	}
	if item.Revision != expectedRevision {
		return WorkIntent{}, errors.New("work intent changed; refresh before withdrawal")
	}
	if item.Status == "withdrawn" {
		return item, nil
	}
	item.Revision++
	item.Status = "withdrawn"
	item.Tombstone = true
	item.ObservedAt = s.clock()
	if _, err = tx.ExecContext(ctx, `UPDATE marketing_work_intents SET revision=?,status='withdrawn',tombstone=1,observed_at=? WHERE id=? AND revision=? AND tombstone=0`, item.Revision, item.ObservedAt.Format(time.RFC3339Nano), id, expectedRevision); err != nil {
		return WorkIntent{}, err
	}
	revID := uuid.NewString()
	if err = insertWorkRevision(ctx, tx, item, revID); err != nil {
		return WorkIntent{}, err
	}
	if err = insertWorkOperation(ctx, tx, key, fp, revID, item.ObservedAt); err != nil {
		return s.recoverWork(ctx, key, fp, err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE marketing_work_intent_state SET source_revision=source_revision+1 WHERE id=1`); err != nil {
		return WorkIntent{}, err
	}
	if err = tx.Commit(); err != nil {
		return s.recoverWork(ctx, key, fp, err)
	}
	return item, nil
}

func (s *workIntentService) WorkIntentSnapshot(ctx context.Context) (WorkIntentEnvelope, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return WorkIntentEnvelope{}, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id,draft_id,revision,source_revision_id,semantic_type,wanted_by_date,time_zone,remaining_effort_minutes,portfolio_ref_json,status,tombstone,observed_at FROM marketing_work_intents ORDER BY id`)
	if err != nil {
		return WorkIntentEnvelope{}, err
	}
	defer rows.Close()
	items := make([]WorkIntentProjection, 0)
	for rows.Next() {
		item, err := scanWorkIntentRows(rows)
		if err != nil {
			return WorkIntentEnvelope{}, err
		}
		items = append(items, ProjectWorkIntent(item))
	}
	if err = rows.Err(); err != nil {
		return WorkIntentEnvelope{}, err
	}
	if err = rows.Close(); err != nil {
		return WorkIntentEnvelope{}, err
	}
	var sourceRev int64
	if err = tx.QueryRowContext(ctx, `SELECT source_revision FROM marketing_work_intent_state WHERE id=1`).Scan(&sourceRev); err != nil {
		return WorkIntentEnvelope{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorkIntentEnvelope{}, err
	}
	return WorkIntentEnvelope{Contract: "marketing.work-intent", Version: 1, SourceID: "content-desk", SourceRevision: fmt.Sprintf("%d", sourceRev), ObservedAt: s.clock(), Freshness: "fresh", Completeness: "complete", Items: items}, nil
}

type rowScanner interface{ Scan(...any) error }

func scanWorkIntentRows(row rowScanner) (WorkIntent, error) {
	var item WorkIntent
	var effort sql.NullInt64
	var refJSON string
	var tombstone int
	var observed string
	if err := row.Scan(&item.ID, &item.DraftID, &item.Revision, &item.SourceRevisionID, &item.SemanticType, &item.WantedByDate, &item.TimeZone, &effort, &refJSON, &item.Status, &tombstone, &observed); err != nil {
		return WorkIntent{}, err
	}
	if effort.Valid {
		v := int32(effort.Int64)
		item.RemainingEffortMinutes = &v
	}
	if refJSON != "" && refJSON != "null" {
		var ref PortfolioRef
		if err := json.Unmarshal([]byte(refJSON), &ref); err != nil {
			return WorkIntent{}, err
		}
		item.PortfolioRef = &ref
	}
	var err error
	item.ObservedAt, err = time.Parse(time.RFC3339Nano, observed)
	if err != nil {
		return WorkIntent{}, err
	}
	item.Tombstone = tombstone != 0
	item.PrivacyClass = "internal_project_metadata"
	item.OwnerRoute = workIntentOwnerRoute(item.ID)
	item.CompletionMeaning = completionMeaning(item.SemanticType)
	return item, nil
}

func workIntentOwnerRoute(id string) string {
	return "/content?workIntentId=" + url.QueryEscape(id)
}

func scanWorkIntent(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (WorkIntent, error) {
	return scanWorkIntentRows(q.QueryRowContext(ctx, `SELECT id,draft_id,revision,source_revision_id,semantic_type,wanted_by_date,time_zone,remaining_effort_minutes,portfolio_ref_json,status,tombstone,observed_at FROM marketing_work_intents WHERE id=?`, id))
}
func insertWorkRevision(ctx context.Context, tx *sql.Tx, item WorkIntent, revID string) error {
	refJSON, _ := json.Marshal(item.PortfolioRef)
	effort := any(nil)
	if item.RemainingEffortMinutes != nil {
		effort = *item.RemainingEffortMinutes
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO marketing_work_intent_revisions (id,intent_id,revision,source_revision_id,semantic_type,wanted_by_date,time_zone,remaining_effort_minutes,portfolio_ref_json,status,tombstone,observed_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, revID, item.ID, item.Revision, item.SourceRevisionID, item.SemanticType, item.WantedByDate, item.TimeZone, effort, string(refJSON), item.Status, boolInt(item.Tombstone), item.ObservedAt.Format(time.RFC3339Nano))
	return err
}
func insertWorkOperation(ctx context.Context, tx *sql.Tx, key, fp, revision string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO marketing_work_intent_operations (idempotency_key,request_fingerprint,intent_revision_id,created_at) VALUES (?,?,?,?)`, key, fp, revision, now.Format(time.RFC3339Nano))
	return err
}
func (s *workIntentService) workOperation(ctx context.Context, key string) (workOperation, bool, error) {
	var x workOperation
	err := s.db.QueryRowContext(ctx, `SELECT request_fingerprint,intent_revision_id FROM marketing_work_intent_operations WHERE idempotency_key=?`, key).Scan(&x.fingerprint, &x.revisionID)
	if errors.Is(err, sql.ErrNoRows) {
		return workOperation{}, false, nil
	}
	if err != nil {
		return workOperation{}, false, err
	}
	return x, true, nil
}

type workOperation struct{ fingerprint, revisionID string }

func (s *workIntentService) workRevision(ctx context.Context, id string) (WorkIntent, error) {
	return scanWorkIntentRows(s.db.QueryRowContext(ctx, `SELECT i.id,i.draft_id,r.revision,r.source_revision_id,r.semantic_type,r.wanted_by_date,r.time_zone,r.remaining_effort_minutes,r.portfolio_ref_json,r.status,r.tombstone,r.observed_at FROM marketing_work_intent_revisions r JOIN marketing_work_intents i ON i.id=r.intent_id WHERE r.id=?`, id))
}
func (s *workIntentService) recoverWork(ctx context.Context, key, fp string, cause error) (WorkIntent, error) {
	prior, found, err := s.workOperation(ctx, key)
	if err != nil {
		return WorkIntent{}, err
	}
	if !found {
		return WorkIntent{}, cause
	}
	if prior.fingerprint != fp {
		return WorkIntent{}, errors.New("idempotency key was reused with different work-intent details")
	}
	return s.workRevision(ctx, prior.revisionID)
}
func (s *workIntentService) begin(ctx context.Context) (*sql.Tx, error) {
	b, ok := s.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return nil, errors.New("transactional storage is required for work intents")
	}
	return b.BeginTx(ctx, nil)
}
func fingerprint(in WorkIntentInput) (string, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	return digest(b), nil
}
func validSemanticType(v string) bool {
	switch v {
	case "prepare", "review", "approve", "prepare-assets":
		return true
	}
	return false
}
func completionMeaning(v string) string {
	switch v {
	case "prepare":
		return "Required editorial preparation is recorded on the exact draft revision."
	case "review":
		return "A review receipt is recorded for the exact draft revision."
	case "approve":
		return "An operator approval receipt is recorded for the exact draft revision."
	case "prepare-assets":
		return "Required media references are attached to the exact draft revision."
	}
	return ""
}
func validatePortfolioRef(ref *PortfolioRef) error {
	if ref == nil {
		return nil
	}
	if strings.TrimSpace(ref.LineID) == "" || strings.TrimSpace(ref.MilestoneID) == "" {
		return errors.New("Portfolio references require both line and milestone ids")
	}
	if strings.ContainsAny(ref.LineID+ref.MilestoneID, "/\\\x00") {
		return errors.New("Portfolio reference ids must be plain ids")
	}
	return nil
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
