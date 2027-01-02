package artifacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/packages/proto/contracts/publication"
)

type StudioReturn struct {
	ID, DraftID, ProjectID, CampaignID, BaseRevisionID string
	Candidate                                          Attachment
	Brief, ParentReturnID, AssetStatus                 string
	ReturnedAt                                         time.Time
	Disposition, RevisionID, Correction                string
}

type Companion struct {
	ReturnID string
	Pin      AssetPin
}
type StudioDecision struct {
	Companions                                        []Companion
	ID, DraftID, Disposition, Correction, Fingerprint string
	Guard                                             RevisionGuard
	Pin                                               AssetPin
}

type StudioRepository interface {
	RecordReturn(context.Context, StudioReturn, RevisionGuard, string) (StudioReturn, error)
	DecideReturn(context.Context, StudioDecision) (StudioReturn, error)
	ListReturns(context.Context, string) ([]StudioReturn, error)
	GetReturn(context.Context, string, string) (StudioReturn, error)
	ReplayReturn(context.Context, string, string, bool) (StudioReturn, bool, error)
}

const returnJoins = ` FROM draft_studio_returns r
 LEFT JOIN draft_studio_companions c ON c.return_id=r.id
 LEFT JOIN draft_studio_decisions d ON d.return_id=COALESCE(c.principal_id,r.id)`
const returnSelect = `SELECT r.candidate_json,COALESCE(d.disposition,'pending'),COALESCE(d.revision_id,''),COALESCE(d.correction,''),COALESCE(rc.attachments_json,'[]')` +
	returnJoins + ` LEFT JOIN draft_revision_context rc ON rc.revision_id=d.revision_id`

type rowScanner interface{ Scan(...any) error }

func scanReturn(row rowScanner) (StudioReturn, error) {
	var data, disposition, revision, correction, snapshot string
	var take StudioReturn
	if err := row.Scan(&data, &disposition, &revision, &correction, &snapshot); err != nil {
		return take, err
	}
	if err := json.Unmarshal([]byte(data), &take); err != nil {
		return take, err
	}
	take.Disposition, take.RevisionID, take.Correction = disposition, revision, correction
	if disposition == "adopted" {
		var slots []Attachment
		if err := json.Unmarshal([]byte(snapshot), &slots); err != nil {
			return take, err
		}
		for _, a := range slots {
			if a.AssetID == take.Candidate.AssetID && a.Position == take.Candidate.Position && a.Pin.ContentSHA256 == take.Candidate.Pin.ContentSHA256 {
				take.Candidate = a
				take.AssetStatus = "released"
				return take, nil
			}
		}
		return take, errors.New("saved decision is missing its selected media")
	}
	return take, nil
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r *sqliteRepository) ReplayReturn(ctx context.Context, key, fingerprint string, decision bool) (StudioReturn, bool, error) {
	return replayReturn(ctx, r.db, key, fingerprint, decision)
}

func replayReturn(ctx context.Context, q rowQuerier, key, fingerprint string, decision bool) (StudioReturn, bool, error) {
	if strings.TrimSpace(key) == "" || len(key) > 200 || fingerprint == "" {
		return StudioReturn{}, false, errors.New("a unique operation key is required")
	}
	query := `SELECT id,fingerprint FROM draft_studio_returns WHERE operation_key=?`
	if decision {
		query = `SELECT return_id,fingerprint FROM draft_studio_decisions WHERE operation_key=?`
	}
	var id, saved string
	err := q.QueryRowContext(ctx, query, key).Scan(&id, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		return StudioReturn{}, false, nil
	}
	if err != nil {
		return StudioReturn{}, false, err
	}
	if saved != fingerprint {
		return StudioReturn{}, false, errors.New("studio operation key reused with different inputs")
	}
	take, err := scanReturn(q.QueryRowContext(ctx, returnSelect+" WHERE r.id=?", id))
	return take, true, err
}

func (r *sqliteRepository) RecordReturn(ctx context.Context, take StudioReturn, g RevisionGuard, fingerprint string) (StudioReturn, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return StudioReturn{}, err
	}
	defer tx.Rollback()
	if prior, ok, err := replayReturn(ctx, tx, g.Key, fingerprint, false); err != nil || ok {
		return prior, err
	}
	draft, err := scanDraft(ctx, tx, take.DraftID)
	if err != nil {
		return StudioReturn{}, err
	}
	if take.ProjectID != draft.ProjectID || take.CampaignID != draft.CampaignID || take.Candidate.DraftID != draft.ID {
		return StudioReturn{}, errors.New("studio return does not belong to this campaign and project")
	}
	if err = take.Candidate.validate(); err != nil {
		return StudioReturn{}, err
	}
	if err = checkRevision(ctx, tx, draft, g); err != nil {
		return StudioReturn{}, err
	}
	if draft.Status == DraftPublished || draft.Status == DraftAbandoned {
		return StudioReturn{}, errors.New("terminal drafts do not accept studio returns")
	}
	if take.ParentReturnID != "" {
		parent, err := scanReturn(tx.QueryRowContext(ctx, returnSelect+" WHERE r.id=? AND r.draft_id=?", take.ParentReturnID, draft.ID))
		if err != nil || parent.Candidate.Position != take.Candidate.Position {
			return StudioReturn{}, errors.New("previous take belongs to another draft or slot")
		}
	}
	take.ID = uuid.NewString()
	take.BaseRevisionID = g.RevisionID
	take.ReturnedAt = time.Now().UTC()
	data, err := json.Marshal(take)
	if err != nil {
		return StudioReturn{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_studio_returns(id,draft_id,base_revision_id,candidate_json,operation_key,fingerprint,created_at) VALUES(?,?,?,?,?,?,?)`, take.ID, draft.ID, g.RevisionID, string(data), g.Key, fingerprint, take.ReturnedAt.Format(time.RFC3339Nano)); err != nil {
		return StudioReturn{}, err
	}
	take.Disposition = "pending"
	return take, tx.Commit()
}

func (r *sqliteRepository) GetReturn(ctx context.Context, draftID, id string) (StudioReturn, error) {
	return scanReturn(r.db.QueryRowContext(ctx, returnSelect+" WHERE r.id=? AND r.draft_id=?", id, draftID))
}

func (r *sqliteRepository) ListReturns(ctx context.Context, draftID string) ([]StudioReturn, error) {
	rows, err := r.db.QueryContext(ctx, returnSelect+" WHERE r.draft_id=? ORDER BY r.created_at DESC,r.id DESC", draftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []StudioReturn
	for rows.Next() {
		take, err := scanReturn(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, take)
	}
	return items, rows.Err()
}

// DecideReturn checks the base and changes the attachment, revision, applicable
// approvals and immutable decision in one transaction. No producer RPC runs
// inside the transaction or during an idempotent replay.
func (r *sqliteRepository) DecideReturn(ctx context.Context, d StudioDecision) (StudioReturn, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return StudioReturn{}, err
	}
	defer tx.Rollback()
	if prior, ok, err := replayReturn(ctx, tx, d.Guard.Key, d.Fingerprint, true); err != nil || ok {
		return prior, err
	}
	take, err := scanReturn(tx.QueryRowContext(ctx, returnSelect+" WHERE r.id=? AND r.draft_id=?", d.ID, d.DraftID))
	if err != nil {
		return StudioReturn{}, err
	}
	if take.Disposition != "pending" || take.BaseRevisionID != d.Guard.RevisionID {
		return StudioReturn{}, errors.New("take already decided or has a different source revision")
	}
	draft, err := scanDraft(ctx, tx, d.DraftID)
	if err != nil {
		return StudioReturn{}, err
	}
	if take.ProjectID != draft.ProjectID || take.CampaignID != draft.CampaignID {
		return StudioReturn{}, errors.New("studio return context changed")
	}
	switch d.Disposition {
	case "declined":
		if strings.TrimSpace(d.Correction) == "" || len(d.Companions) > 0 {
			return StudioReturn{}, errors.New("record what should change in this take alone")
		}
		var body string
		if err = tx.QueryRowContext(ctx, `SELECT body FROM draft_revisions WHERE draft_id=? AND id=?`, draft.ID, take.BaseRevisionID).Scan(&body); err != nil {
			return StudioReturn{}, err
		}
		if d.Guard.BodySHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(body))) {
			return StudioReturn{}, errors.New("the selected source digest changed")
		}
	case "adopted":
		if err = checkRevision(ctx, tx, draft, d.Guard); err != nil {
			return StudioReturn{}, err
		}
		if err = selectReturnSlot(ctx, tx, &draft, &take, d.Pin); err != nil {
			return StudioReturn{}, err
		}
		positions := map[int]bool{take.Candidate.Position: true}
		for _, side := range d.Companions {
			item, err := scanReturn(tx.QueryRowContext(ctx, returnSelect+" WHERE r.id=? AND r.draft_id=?", side.ReturnID, d.DraftID))
			if err != nil {
				return StudioReturn{}, err
			}
			a := item.Candidate
			if positions[a.Position] || item.Disposition != "pending" || item.BaseRevisionID != take.BaseRevisionID || item.CampaignID != take.CampaignID || item.ProjectID != take.ProjectID ||
				!strings.HasPrefix(d.Pin.MediaType, "video/") || side.Pin.ProducerVersion == "" || side.Pin.ProducerVersion != d.Pin.ProducerVersion || side.Pin.ProducingScenario != d.Pin.ProducingScenario ||
				(side.Pin.MediaType != "text/vtt" && !strings.HasPrefix(side.Pin.MediaType, "image/")) {
				return StudioReturn{}, errors.New("companion must match this cut, draft revision and a distinct slot")
			}
			positions[a.Position] = true
			if err = selectReturnSlot(ctx, tx, &draft, &item, side.Pin); err != nil {
				return StudioReturn{}, err
			}
		}
		if len(d.Companions) > 0 {
			slots, err := listAttachments(ctx, tx, draft.ID)
			if err != nil {
				return StudioReturn{}, err
			}
			if err = CheckVideoPackage(slots); err != nil {
				return StudioReturn{}, err
			}
		}
		if take.RevisionID, err = writeRevision(ctx, tx, &draft); err != nil {
			return StudioReturn{}, err
		}
	default:
		return StudioReturn{}, errors.New("choose adopted or declined")
	}
	take.Disposition, take.Correction = d.Disposition, d.Correction
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_studio_decisions(return_id,disposition,revision_id,correction,operation_key,fingerprint,created_at) VALUES(?,?,?,?,?,?,?)`, take.ID, d.Disposition, nullable(take.RevisionID), d.Correction, d.Guard.Key, d.Fingerprint, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return StudioReturn{}, err
	}
	for _, side := range d.Companions {
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_studio_companions(return_id,principal_id) VALUES(?,?)`, side.ReturnID, take.ID); err != nil {
			return StudioReturn{}, err
		}
	}
	return take, tx.Commit()
}

func selectReturnSlot(ctx context.Context, tx *sql.Tx, draft *Draft, take *StudioReturn, pin AssetPin) error {
	a := &take.Candidate
	// Only first issuance may postdate the saved comparison.
	if a.Pin.ReleaseVersion == "" {
		a.Pin.ReleaseVersion, a.Pin.RightsRef = pin.ReleaseVersion, pin.RightsRef
	}
	if a.Pin != pin || pin.RightsRef == "" || pin.ReleaseVersion == "" || pin.ContentSHA256 == "" || pin.ByteLength <= 0 {
		return errors.New("asset release or content changed since the comparison")
	}
	take.AssetStatus = "released"
	return saveMediaSlot(ctx, tx, draft, a, true)
}

// CheckVideoPackage shares the delivery owner's orientation, language and
// version constraints for both adoption and the destination preview.
func CheckVideoPackage(items []Attachment) error {
	media := make([]publication.Media, len(items))
	for i, item := range items {
		media[i] = publication.Media{Role: item.Role, Language: item.Language, MediaType: item.Pin.MediaType, ProducingScenario: item.Pin.ProducingScenario, ProducerVersion: item.Pin.ProducerVersion}
	}
	return publication.CheckVideoPackage(media)
}
