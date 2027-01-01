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
)

// ReleasePackage is a value snapshot, independent of display labels, transfer
// URLs and transient permission checks. The v1 encoding uses JSON in this
// declared order, with UTF-8 string values, integer dimensions and no maps.
type ReleasePackage struct {
	SourceWorkID, BrandID                                                 string
	Schema                                                                string
	DraftID, RevisionID, ProjectID, CampaignID, Channel, FormatKind, Body string
	ReviewRunID, ClaimsDigest, EditorialPackageID, EditorialPackageDigest string
	Intent                                                                ReleaseIntent
	IdentityRevision, PlatformID                                          string
	Attachments                                                           []Attachment
}

type ReleaseIntent struct {
	IdentityID, Lane, Destination, Route, Visibility, DestinationURL string
	ScheduledAt, ExpiresAt, TimeZone                                 string
	Disclosure, FirstComment, BrandVersion, Title                    string
}

type ReleaseDecision struct {
	ID, Digest, ApprovedAt string
	Package                ReleasePackage
}

type ReleaseState struct {
	Target                                                                                               *ReleaseTarget
	Draft                                                                                                Draft
	Current                                                                                              CurrentRevision
	Scope, ClaimsDigest, EditorialPackageID, EditorialPackageDigest                                      string
	Unverified, PendingTakes                                                                             int
	Attachments                                                                                          []Attachment
	Decision                                                                                             ReleaseDecision
	HandoffKey, ReceiptID, ObservationStatus, EvidenceSource, ObservedAt, ReceiptRevision, ReceiptDigest string
}

type ReleaseRepository interface {
	PriorSubmission(context.Context, string, string) (ReleaseDecision, bool, error)
	ReleaseState(context.Context, string, string) (ReleaseState, error)
	BeginSubmission(context.Context, ReleaseDecision, string) error
	SaveReceipt(context.Context, string, string, string) error
}

func (p ReleasePackage) Canonical() string {
	data, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(data)
}
func (p ReleasePackage) Digest() string {
	data := p.Canonical()
	if data == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
}

func (s ReleaseState) Package(i ReleaseIntent, identityRevision, platformID string) ReleasePackage {
	format := "text"
	if s.Draft.Format == "image" || s.Draft.Format == "video" {
		format = s.Draft.Format
	}
	for _, a := range s.Attachments {
		if strings.HasPrefix(a.Pin.MediaType, "video/") {
			format = "video"
			break
		}
		if strings.HasPrefix(a.Pin.MediaType, "image/") && format != "video" {
			format = "image"
		}
	}
	return ReleasePackage{
		Schema: "content-desk/release/v1", SourceWorkID: s.Draft.Creative.SourceWorkID, BrandID: s.Draft.Creative.BrandID, DraftID: s.Draft.ID, RevisionID: s.Current.RevisionID,
		ProjectID: s.Draft.ProjectID, CampaignID: s.Draft.CampaignID, Channel: s.Draft.Channel, FormatKind: format, Body: s.Draft.Body,
		ReviewRunID: s.Current.ReviewRunID, ClaimsDigest: s.ClaimsDigest,
		EditorialPackageID: s.EditorialPackageID, EditorialPackageDigest: s.EditorialPackageDigest,
		Intent: i, IdentityRevision: identityRevision, PlatformID: platformID, Attachments: s.Attachments,
	}
}

func (s ReleaseState) CurrentDecision() bool {
	d := s.Decision
	if d.ID == "" || d.Digest == "" || d.Package.Digest() != d.Digest || !s.Current.HasApplicableApproval() ||
		!s.Current.HasApplicableReview() || s.Draft.Status != DraftApproved || s.Scope != "production" || s.Unverified != 0 {
		return false
	}
	return s.Package(d.Package.Intent, d.Package.IdentityRevision, d.Package.PlatformID).Digest() == d.Digest
}

func (r *sqliteRepository) ReleaseState(ctx context.Context, id, editorialID string) (ReleaseState, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ReleaseState{}, err
	}
	defer tx.Rollback()
	return releaseStateTx(ctx, tx, id, editorialID)
}

func releaseStateTx(ctx context.Context, tx *sql.Tx, id, editorialID string) (ReleaseState, error) {
	var state ReleaseState
	var err error
	state.Draft, err = scanDraft(ctx, tx, id)
	if err != nil {
		return state, err
	}
	state.Current, err = readCurrentRevision(ctx, tx, id)
	if err != nil {
		return state, err
	}
	state.Scope = "production"
	if state.Draft.CampaignID != "" {
		if err = tx.QueryRowContext(ctx, `SELECT work_scope FROM campaign_work_scopes WHERE campaign_id=?`, state.Draft.CampaignID).Scan(&state.Scope); err != nil {
			return state, err
		}
	}
	if state.Attachments, err = listAttachments(ctx, tx, id); err != nil {
		return state, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*)`+returnJoins+`
        WHERE r.draft_id=? AND r.base_revision_id=? AND d.return_id IS NULL`, id, state.Current.RevisionID).Scan(&state.PendingTakes); err != nil {
		return state, err
	}
	if state.ClaimsDigest, state.Unverified, err = claimBasis(ctx, tx, id); err != nil {
		return state, err
	}
	var data string
	d := &state.Decision
	err = tx.QueryRowContext(ctx, `SELECT d.id,d.package_digest,d.package_json,d.approved_at FROM draft_release_decisions d
        JOIN draft_approvals a ON a.draft_id=d.draft_id AND a.approved_at<=d.approved_at
        JOIN draft_release_targets t ON t.draft_id=d.draft_id AND t.checked_at=d.approved_at
        WHERE d.draft_id=? AND d.revision_id=? AND t.eligibility='eligible' AND t.identity_id=json_extract(d.package_json,'$.Intent.IdentityID') AND t.lane=json_extract(d.package_json,'$.Intent.Lane')`, id, state.Current.RevisionID).Scan(&d.ID, &d.Digest, &data, &d.ApprovedAt)
	if err == nil {
		if err = json.Unmarshal([]byte(data), &d.Package); err != nil {
			return state, err
		}
		if editorialID == "" {
			editorialID = d.Package.EditorialPackageID
		}
	} else if err != sql.ErrNoRows {
		return state, err
	}
	// Without an explicit selection, show the current wording snapshot. A prior
	// decision always retains its original wording package, even after a re-read.
	err = tx.QueryRowContext(ctx, `SELECT id,package_sha256 FROM editorial_review_packages
 WHERE (?='' OR id=?) AND draft_id=? AND source_revision_id=? AND body=? AND scope='destination_unbound_wording'
 ORDER BY created_at DESC, id DESC LIMIT 1`,
		editorialID, editorialID, id, state.Current.RevisionID, state.Draft.Body).Scan(&state.EditorialPackageID, &state.EditorialPackageDigest)
	if err != nil && err != sql.ErrNoRows {
		return state, err
	}
	// Report the actual handoff even after an edit made the decision stale.
	err = tx.QueryRowContext(ctx, `SELECT s.operation_key,COALESCE(s.receipt_id,''),d.revision_id,d.package_digest,
        COALESCE(o.evidence_json,''),COALESCE(o.observed_at,'')
        FROM draft_release_submissions s JOIN draft_release_decisions d ON s.decision_id=d.id
        LEFT JOIN draft_release_observations o ON s.receipt_id=o.receipt_id
        WHERE d.draft_id=? ORDER BY s.created_at DESC,o.observed_at DESC,o.rowid DESC LIMIT 1`, id).Scan(
		&state.HandoffKey, &state.ReceiptID, &state.ReceiptRevision, &state.ReceiptDigest, &data, &state.ObservedAt)
	if err == nil && data != "" {
		var o ReleaseOutcome
		if err = json.Unmarshal([]byte(data), &o); err != nil {
			return state, err
		}
		state.EvidenceSource, state.ObservationStatus = o.EvidenceSource, o.Status
	} else if err != nil && err != sql.ErrNoRows {
		return state, err
	}
	return state, nil
}

func claimBasis(ctx context.Context, tx *sql.Tx, id string) (string, int, error) {
	// Replacing the evidence for an otherwise unchanged verified claim is
	// consequential. Mere re-check timestamps and local display labels are not.
	rows, err := tx.QueryContext(ctx, `SELECT cc.claim_id,cc.span_start,cc.span_end,c.kind,c.statement,c.verification_status,c.qualification,
 COALESCE(e.kind,''),COALESCE(e.reference,''),COALESCE(e.command,''),COALESCE(e.expected_result,''),COALESCE(e.last_result,'')
 FROM claim_citations cc JOIN claims c ON cc.claim_id=c.id LEFT JOIN claim_evidence e ON e.claim_id=c.id
 WHERE cc.draft_id=? ORDER BY cc.claim_id,cc.span_start,cc.span_end,e.id`, id)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	h := sha256.New()
	lastUnverified := ""
	total := 0
	for rows.Next() {
		var claim, kind, statement, status, qualification, evidence, reference, command, expected, actual string
		var start, end int
		if err = rows.Scan(&claim, &start, &end, &kind, &statement, &status, &qualification, &evidence, &reference, &command, &expected, &actual); err != nil {
			return "", 0, err
		}
		if status != "verified" && claim != lastUnverified {
			lastUnverified = claim
			total++
		}
		if err = json.NewEncoder(h).Encode([]any{claim, start, end, kind, statement, status, qualification, evidence, reference, command, expected, actual}); err != nil {
			return "", 0, err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), total, rows.Err()
}

func verifyDecisionTx(ctx context.Context, tx *sql.Tx, id string, target ReleaseTarget) error {
	d := target.Decision
	pkg := d.Package
	s, err := releaseStateTx(ctx, tx, id, pkg.EditorialPackageID)
	if err != nil {
		return err
	}
	if d.ID == "" || d.Digest == "" || d.Digest != pkg.Digest() || pkg.Intent.IdentityID != target.IdentityID || pkg.Intent.Lane != target.Lane ||
		s.EditorialPackageID == "" || s.EditorialPackageDigest == "" || s.Package(pkg.Intent, pkg.IdentityRevision, pkg.PlatformID).Digest() != d.Digest {
		return errors.New("preview changed before approval, inspect the current release package")
	}
	if s.Draft.Status == DraftApproved && (!s.Current.HasApplicableApproval() || s.Decision.ID != "") {
		return errors.New("a separate placement requires an existing wording approval and no active release decision")
	}
	if s.HandoffKey != "" {
		return errors.New("reconcile the prior release before creating a replacement")
	}
	return nil
}

func (r *sqliteRepository) BeginSubmission(ctx context.Context, d ReleaseDecision, key string) error {
	if strings.TrimSpace(key) == "" || d.ID == "" {
		return errors.New("a decision and explicit handoff key are required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	s, err := releaseStateTx(ctx, tx, d.Package.DraftID, d.Package.EditorialPackageID)
	if err != nil {
		return err
	}
	if !s.CurrentDecision() || s.Decision.ID != d.ID || s.Decision.Digest != d.Digest {
		return errors.New("approval changed before submission")
	}
	if s.HandoffKey != "" {
		if s.HandoffKey != key || s.ReceiptDigest != d.Digest {
			return errors.New("reconcile the existing handoff using its original key")
		}
		return nil
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_release_submissions(decision_id,operation_key,created_at) VALUES(?,?,?)`, d.ID, key, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *sqliteRepository) SaveReceipt(ctx context.Context, decision, key, receiptID string) error {
	if receiptID == "" {
		return errors.New("missing receipt id")
	}
	result, err := r.db.ExecContext(ctx, `UPDATE draft_release_submissions SET receipt_id=? WHERE decision_id=? AND operation_key=? AND (receipt_id IS NULL OR receipt_id=?)`, receiptID, decision, key, receiptID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("conflicting release receipt")
	}
	return nil
}

// A peer may have accepted the original submission before the local caller
// lost its response. Lookup is specific to the original draft and request.
// Channel Manager must re-resolve authority if no matching receipt exists.
func (r *sqliteRepository) PriorSubmission(ctx context.Context, draftID, key string) (ReleaseDecision, bool, error) {
	var d ReleaseDecision
	var data string
	err := r.db.QueryRowContext(ctx, `SELECT d.id,d.package_digest,d.package_json,d.approved_at FROM draft_release_submissions s JOIN draft_release_decisions d ON s.decision_id=d.id WHERE s.operation_key=? AND d.draft_id=?`, key, draftID).Scan(&d.ID, &d.Digest, &data, &d.ApprovedAt)
	if err == sql.ErrNoRows {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	if err = json.Unmarshal([]byte(data), &d.Package); err != nil {
		return d, false, err
	}
	if d.Package.Digest() != d.Digest {
		return d, false, errors.New("saved release digest changed")
	}
	return d, true, nil
}
