package artifacts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
)

// RecordReleaseOutcome preserves observations against the original handoff,
// including late evidence for a superseded source. Only a complete receipt
// for the still-applicable decision can advance the current draft.
func (r *sqliteRepository) RecordReleaseOutcome(ctx context.Context, o ReleaseOutcome) (Draft, string, error) {
	link, err := url.Parse(o.PublishedURL)
	if err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil ||
		o.ReceiptID == "" || o.DraftID == "" || o.DraftRevisionID == "" || o.ObservationID == "" ||
		o.PlatformPostID == "" || o.PackageDigest == "" || o.AttemptID == "" || o.EvidenceSource == "" ||
		o.PublishedAt.IsZero() || o.ObservedAt.IsZero() || o.ObservedAt.Before(o.PublishedAt) {
		return Draft{}, "", errors.New("release evidence requires the exact submitted revision, attempt, observation, source, post, HTTPS URL and timestamps")
	}
	if o.Status != "published" && o.Status != "partial" {
		return Draft{}, "", errors.New("release evidence must be published or partial")
	}
	o.PublishedAt, o.ObservedAt = o.PublishedAt.UTC(), o.ObservedAt.UTC()
	payload, err := json.Marshal(o)
	if err != nil {
		return Draft{}, "", err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, "", err
	}
	defer tx.Rollback()
	var decision, approved, packageJSON string
	err = tx.QueryRowContext(ctx, `SELECT d.id,d.approved_at,d.package_json FROM draft_release_decisions d
        JOIN draft_release_submissions s ON s.decision_id=d.id
        WHERE s.receipt_id=? AND d.draft_id=? AND d.revision_id=? AND d.package_digest=?`, o.ReceiptID, o.DraftID, o.DraftRevisionID, o.PackageDigest).Scan(&decision, &approved, &packageJSON)
	if err == sql.ErrNoRows {
		return Draft{}, "", errors.New("no matched submission, reconcile the original handoff before delivering this observation")
	}
	if err != nil {
		return Draft{}, "", err
	}
	var pkg ReleasePackage
	if err = json.Unmarshal([]byte(packageJSON), &pkg); err != nil {
		return Draft{}, "", err
	}
	if pkg.Digest() != o.PackageDigest || pkg.DraftID != o.DraftID || pkg.RevisionID != o.DraftRevisionID {
		return Draft{}, "", errors.New("stored release package does not match the observation")
	}
	if o.Status == "published" && pkg.Intent.FirstComment != "" && o.FirstCommentStatus != "published" {
		return Draft{}, "", errors.New("the approved first comment has no completed observation")
	}
	draft, err := scanDraft(ctx, tx, o.DraftID)
	if err != nil {
		return Draft{}, "", err
	}
	var saved, recordID string
	err = tx.QueryRowContext(ctx, `SELECT evidence_json,record_id FROM draft_release_observations WHERE observation_id=?`, o.ObservationID).Scan(&saved, &recordID)
	if err == nil {
		if saved != string(payload) {
			return Draft{}, "", errors.New("observation id reused with contradictory evidence")
		}
		return draft, recordID, nil
	}
	if err != sql.ErrNoRows {
		return Draft{}, "", err
	}
	key := "channel-manager:" + o.ReceiptID
	var priorDraft, priorURL, priorPost, publishedAt string
	err = tx.QueryRowContext(ctx, `SELECT id,COALESCE(draft_id,''),published_url,platform_post_id,published_at FROM ledger_publish_records WHERE import_key=?`, key).Scan(&recordID, &priorDraft, &priorURL, &priorPost, &publishedAt)
	switch err {
	case nil:
		at, parseErr := time.Parse(time.RFC3339Nano, publishedAt)
		if parseErr != nil || !at.Equal(o.PublishedAt) || priorDraft != draft.ID || priorURL != o.PublishedURL || priorPost != o.PlatformPostID {
			return Draft{}, "", errors.New("receipt refers to conflicting publication evidence")
		}
	case sql.ErrNoRows:
		recordID = uuid.NewString()
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_publish_records(id,import_key,draft_id,series_id,channel,audience,published_url,platform_post_id,source_kind,published_at,payload_json)
            VALUES(?,?,?,NULL,?,'',?,?,'channel-manager',?,?)`, recordID, key, draft.ID, draft.Channel, o.PublishedURL, o.PlatformPostID, o.PublishedAt.Format(time.RFC3339Nano), string(payload)); err != nil {
			return Draft{}, "", err
		}
	default:
		return Draft{}, "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_release_observations(observation_id,receipt_id,decision_id,record_id,evidence_json,observed_at) VALUES(?,?,?,?,?,?)`,
		o.ObservationID, o.ReceiptID, decision, recordID, string(payload), o.ObservedAt.Format(time.RFC3339Nano)); err != nil {
		return Draft{}, "", fmt.Errorf("store release observation: %w", err)
	}
	if o.Status == "published" && draft.Status == DraftApproved {
		current, err := readCurrentRevision(ctx, tx, draft.ID)
		if err != nil {
			return Draft{}, "", err
		}
		if current.RevisionID == o.DraftRevisionID && current.ApprovedAt.Format(time.RFC3339Nano) == approved {
			if draft, err = advanceDraftToPublished(ctx, tx, draft, o.PublishedAt); err != nil {
				return Draft{}, "", err
			}
		}
	}
	return draft, recordID, tx.Commit()
}
