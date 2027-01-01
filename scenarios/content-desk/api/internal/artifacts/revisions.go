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
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/vrooli/packages/proto/contracts/publication"
)

func checkRevision(ctx context.Context, tx *sql.Tx, draft Draft, g RevisionGuard) error {
	if g.RevisionID == "" || g.BodySHA256 == "" || g.Key == "" || len(g.Key) > 200 {
		return errors.New("a current revision, digest and operation key are required")
	}
	var currentID, currentBody string
	if err := tx.QueryRowContext(ctx, `SELECT id,body FROM draft_revisions WHERE draft_id=? ORDER BY created_at DESC,id DESC LIMIT 1`, draft.ID).Scan(&currentID, &currentBody); err != nil {
		return err
	}
	if currentID != g.RevisionID || currentBody != draft.Body || g.BodySHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(currentBody))) {
		return errors.New("the source revision changed. Open the current draft before returning edits")
	}
	return nil
}

func withdrawApproval(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM draft_release_targets WHERE draft_id=?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM draft_approvals WHERE draft_id=?`, id)
	return err
}

// writeRevision is shared by body edits, agent handbacks and media adoption.
// The revision guard therefore also catches an attachment-only change.
func writeRevision(ctx context.Context, tx *sql.Tx, draft *Draft) (string, error) {
	if draft.Status == DraftPublished || draft.Status == DraftAbandoned {
		return "", errors.New("a terminal draft cannot be revised")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	revision := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `UPDATE drafts SET body=?,updated_at=? WHERE id=?`, draft.Body, now, draft.ID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO draft_revisions(id,draft_id,body,actor_kind,capacity,created_at) VALUES(?,?,?,?,'author',?)`, revision, draft.ID, draft.Body, provenance.FromContext(ctx).Actor, now); err != nil {
		return "", err
	}
	if err := snapshotContext(ctx, tx, *draft, revision); err != nil {
		return "", err
	}
	if err := withdrawApproval(ctx, tx, draft.ID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE review_runs SET invalidated_at=? WHERE draft_id=? AND invalidated_at=''`, now, draft.ID); err != nil {
		return "", err
	}
	if draft.Status == DraftReviewed || draft.Status == DraftApproved || draft.Status == DraftChecking {
		next, err := TransitionDraft(DraftState{Status: draft.Status}, DraftBlock)
		if err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE drafts SET status=? WHERE id=? AND status=?`, next.Status, draft.ID, draft.Status); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_events(id,draft_id,event,from_status,to_status,occurred_at) VALUES(?,?,?,?,?,?)`, uuid.NewString(), draft.ID, DraftBlock, draft.Status, next.Status, now); err != nil {
			return "", err
		}
		draft.Status = next.Status
	}
	return revision, nil
}

func snapshotContext(ctx context.Context, tx *sql.Tx, draft Draft, revision string) error {
	media, err := listAttachments(ctx, tx, draft.ID)
	if err != nil {
		return err
	}

	data, err := json.Marshal(media)
	if err != nil {
		return err
	}
	creative, err := json.Marshal(draft.Creative)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO draft_revision_context(revision_id,attachments_json,creative_json) VALUES(?,?,?)`, revision, string(data), string(creative))
	return err
}

func (a Attachment) validate() error {
	if a.Pin.MediaType == "text/vtt" && !publication.ValidCaptionLanguage(a.Language) {
		return errors.New("a caption track needs its language tag")
	}
	if a.Pin.MediaType != "text/vtt" && a.Language != "" {
		return errors.New("caption language belongs to a WebVTT track")
	}
	if a.DraftID == "" || a.AssetID == "" || strings.TrimSpace(a.Role) == "" || strings.TrimSpace(a.AspectRatio) == "" || strings.TrimSpace(a.AltText) == "" || a.Position < 0 {
		return errors.New("attachment requires draft, asset, role, aspect ratio, alt text and non-negative position")
	}
	return nil
}

func saveMediaSlot(ctx context.Context, tx *sql.Tx, draft *Draft, a *Attachment, replace bool) error {
	if err := a.validate(); err != nil {
		return err
	}
	a.ID = uuid.NewString()
	a.CreatedAt = time.Now().UTC()
	if replace {
		// Preserve the earlier selection on its immutable revision. The
		// editable slot retains its stable id and receives a new pin.
		err := tx.QueryRowContext(ctx, `SELECT id FROM draft_attachments WHERE draft_id=? AND position=?`, draft.ID, a.Position).Scan(&a.ID)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO draft_attachments(id,draft_id,asset_id,role,aspect_ratio,alt_text,position,created_at)
        VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET asset_id=excluded.asset_id,role=excluded.role,aspect_ratio=excluded.aspect_ratio,alt_text=excluded.alt_text,created_at=excluded.created_at`,
		a.ID, draft.ID, a.AssetID, a.Role, a.AspectRatio, a.AltText, a.Position, a.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	pin, err := json.Marshal(attachmentPin{AssetPin: a.Pin, Language: a.Language})
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_attachment_pins(attachment_id,pin_json) VALUES(?,?) ON CONFLICT(attachment_id) DO UPDATE SET pin_json=excluded.pin_json`, a.ID, string(pin)); err != nil {
		return err
	}
	return nil
}
