package artifacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/provenance"
)

type CreativeContext struct {
	Title, DestinationURL, SourceWorkID, Disclosure, BrandID, BrandVersion string
}

type Draft struct {
	Creative                                                                              CreativeContext
	ID, CampaignID, PostTypeID, Body, Channel, Format, Lane, SKU, ScenarioName, ProjectID string
	OneOff                                                                                bool
	Status                                                                                DraftStatus
}

// CurrentRevision is an artifact's effective body plus the editorial authority
// that still applies to exactly that body. A consumer must never act on a
// revision invalidated by a later body change or a superseding review, so
// invalidated, superseded or withdrawn evidence resolves to "none" (an empty
// field) instead of to the prior evidence.
type CurrentRevision struct {
	DraftID    string
	Status     DraftStatus
	Body       string
	RevisionID string
	ActorKind  string
	Capacity   string
	CreatedAt  time.Time

	ReviewRunID string
	ReviewAt    time.Time

	ApprovalActorKind string
	ApprovalCapacity  string
	ApprovedAt        time.Time
}

// StoredRevision is an immutable historical wording snapshot. It carries no
// review, approval, or release authority; callers must not infer those from it.
type StoredRevision struct {
	Creative                                       CreativeContext
	Attachments                                    []Attachment
	DraftID, RevisionID, Body, ActorKind, Capacity string
	CreatedAt                                      time.Time
}

func (r CurrentRevision) HasStoredRevision() bool     { return r.RevisionID != "" }
func (r CurrentRevision) HasApplicableReview() bool   { return r.ReviewRunID != "" }
func (r CurrentRevision) HasApplicableApproval() bool { return r.ApprovalActorKind != "" }

type EventRecord struct {
	ID, DraftID          string
	Event                DraftEvent
	FromStatus, ToStatus DraftStatus
	OccurredAt           time.Time
}

// ReleaseOutcome is the credential-free completion evidence received from
// Channel Manager. Its ReceiptID is the durable idempotency boundary.
type ReleaseOutcome struct {
	DraftRevisionID, ObservationID, EvidenceSource, PackageDigest, AttemptID, FirstCommentStatus string
	ObservedAt                                                                                   time.Time
	ReceiptID, DraftID, Status, PlatformPostID, PublishedURL                                     string
	PublishedAt                                                                                  time.Time
}

type ReleaseTarget struct {
	Decision                      *ReleaseDecision
	IdentityID, Lane, Eligibility string
	CheckedAt                     time.Time
}

// Attachment is a non-byte reference to one released Asset Studio asset.
type AssetPin struct {
	ContentSHA256, ReleaseVersion, RightsRef, Disclosure, MediaType string
	ProducingScenario, ProducerVersion                              string
	Width, Height                                                   int32
	ByteLength                                                      int64
	AIGenerated                                                     bool
}

type attachmentPin struct {
	AssetPin
	Language string `json:",omitempty"`
}
type Attachment struct {
	Language                                         string `json:",omitempty"`
	Pin                                              AssetPin
	ID, DraftID, AssetID, Role, AspectRatio, AltText string
	Position                                         int
	CreatedAt                                        time.Time
}
type AgentCommission struct {
	ID, DraftID, Action, TaskID, RunID, Status string
	CreatedAt                                  time.Time
}

type ApprovalError struct{ Blockers []string }

func (e *ApprovalError) Error() string { return fmt.Sprintf("draft approval blocked: %v", e.Blockers) }

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type Repository interface {
	StudioRepository
	ReleaseRepository
	Create(context.Context, Draft) (Draft, error)
	List(context.Context) ([]Draft, error)
	Get(context.Context, string) (Draft, error)
	GetCurrentRevision(context.Context, string) (CurrentRevision, error)
	GetStoredRevision(context.Context, string, string) (StoredRevision, error)
	Transition(context.Context, string, DraftEvent) (Draft, error)
	Approve(context.Context, string) (Draft, error)
	ApproveExact(context.Context, string, string, string, *ReleaseTarget) (Draft, error)
	UpdateBody(context.Context, string, string) (Draft, error)
	UpdateBodyExact(context.Context, string, string, RevisionGuard) (Draft, string, error)
	GetReleaseTarget(context.Context, string) (ReleaseTarget, bool, error)
	RevalidateForRelease(context.Context, string) (ReleaseState, error)
	RecordReleaseOutcome(context.Context, ReleaseOutcome) (Draft, string, error)
	Attach(context.Context, Attachment) (Attachment, error)
	AttachExact(context.Context, Attachment, RevisionGuard) (Attachment, error)
	ListAttachments(context.Context, string) ([]Attachment, error)
	RecordAgentCommission(context.Context, AgentCommission) (AgentCommission, error)
	GetAgentCommission(context.Context, string) (AgentCommission, error)
	RecordAgentAdoption(context.Context, string, string, string) error
	Events(context.Context, string) ([]EventRecord, error)
}

func (r *sqliteRepository) GetAgentCommission(ctx context.Context, id string) (AgentCommission, error) {
	var commission AgentCommission
	var created string
	err := r.db.QueryRowContext(ctx, `SELECT id, draft_id, action, task_id, run_id, status, created_at FROM draft_agent_commissions WHERE id = ?`, id).Scan(&commission.ID, &commission.DraftID, &commission.Action, &commission.TaskID, &commission.RunID, &commission.Status, &created)
	if err != nil {
		return AgentCommission{}, err
	}
	commission.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	return commission, err
}

func (r *sqliteRepository) RecordAgentAdoption(ctx context.Context, commissionID, draftID, runID string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO draft_agent_adoptions (commission_id, draft_id, run_id, adopted_at) VALUES (?, ?, ?, ?)`, commissionID, draftID, runID, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (r *sqliteRepository) RecordAgentCommission(ctx context.Context, commission AgentCommission) (AgentCommission, error) {
	if commission.DraftID == "" || commission.Action == "" || commission.TaskID == "" || commission.RunID == "" || commission.Status == "" {
		return AgentCommission{}, fmt.Errorf("agent commission requires draft, action, task, run, and status")
	}
	if commission.Action != "draft" && commission.Action != "evidence-hunt" && commission.Action != "review" {
		return AgentCommission{}, fmt.Errorf("unsupported agent action %q", commission.Action)
	}
	if commission.ID == "" {
		commission.ID = uuid.NewString()
	}
	if commission.CreatedAt.IsZero() {
		commission.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO draft_agent_commissions (id, draft_id, action, task_id, run_id, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, commission.ID, commission.DraftID, commission.Action, commission.TaskID, commission.RunID, commission.Status, commission.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return AgentCommission{}, err
	}
	return commission, nil
}

func (r *sqliteRepository) Attach(ctx context.Context, attachment Attachment) (Attachment, error) {
	return r.AttachExact(ctx, attachment, RevisionGuard{})
}
func (r *sqliteRepository) AttachExact(ctx context.Context, attachment Attachment, g RevisionGuard) (Attachment, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Attachment{}, err
	}
	defer tx.Rollback()
	draft, err := scanDraft(ctx, tx, attachment.DraftID)
	if err != nil {
		return Attachment{}, err
	}
	switch draft.Status {
	case DraftRequested, DraftDrafting, DraftDrafted, DraftBlocked:
	default:
		return Attachment{}, fmt.Errorf("draft %q must be editable before adding an attachment", draft.ID)
	}
	if g != (RevisionGuard{}) {
		if err = checkRevision(ctx, tx, draft, g); err != nil {
			return Attachment{}, err
		}
	}
	if err = saveMediaSlot(ctx, tx, &draft, &attachment, false); err != nil {
		return Attachment{}, err
	}
	if _, err = writeRevision(ctx, tx, &draft); err != nil {
		return Attachment{}, err
	}
	return attachment, tx.Commit()
}

func (r *sqliteRepository) ListAttachments(ctx context.Context, draftID string) ([]Attachment, error) {
	return listAttachments(ctx, r.db, draftID)
}

func listAttachments(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, draftID string) ([]Attachment, error) {
	rows, err := db.QueryContext(ctx, `SELECT a.id,a.draft_id,a.asset_id,a.role,a.aspect_ratio,a.alt_text,a.position,a.created_at,COALESCE(p.pin_json,'{}')
    FROM draft_attachments a LEFT JOIN draft_attachment_pins p ON p.attachment_id=a.id
    WHERE a.draft_id=? ORDER BY a.position,a.id`, draftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var attachments []Attachment
	for rows.Next() {
		var attachment Attachment
		var createdAt, pin string
		if err := rows.Scan(&attachment.ID, &attachment.DraftID, &attachment.AssetID, &attachment.Role, &attachment.AspectRatio, &attachment.AltText, &attachment.Position, &createdAt, &pin); err != nil {
			return nil, err
		}
		var saved attachmentPin
		if err = json.Unmarshal([]byte(pin), &saved); err != nil {
			return nil, err
		}
		attachment.Pin, attachment.Language = saved.AssetPin, saved.Language
		if attachment.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
			return nil, err
		}
		attachments = append(attachments, attachment)
	}
	return attachments, rows.Err()
}

// GetReleaseTarget returns the Channel Manager identity/lane and eligibility
// recorded when the draft was approved for a specific channel. The second
// result is false when no target was recorded, which is distinct from an
// ineligible target: a release submission for a targetless approval must still
// name its own identity and lane.
func (r *sqliteRepository) GetReleaseTarget(ctx context.Context, draftID string) (ReleaseTarget, bool, error) {
	return getReleaseTarget(ctx, r.db, draftID)
}

func getReleaseTarget(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, draftID string) (ReleaseTarget, bool, error) {
	var target ReleaseTarget
	var checked string
	err := db.QueryRowContext(ctx, `SELECT identity_id, lane, eligibility, checked_at FROM draft_release_targets WHERE draft_id = ?`, draftID).Scan(&target.IdentityID, &target.Lane, &target.Eligibility, &checked)
	if errors.Is(err, sql.ErrNoRows) {
		return ReleaseTarget{}, false, nil
	}
	if err != nil {
		return ReleaseTarget{}, false, err
	}
	if target.CheckedAt, err = time.Parse(time.RFC3339Nano, checked); err != nil {
		return ReleaseTarget{}, false, err
	}
	return target, true, nil
}

// advanceDraftToPublished applies the publish transition under a compare-and-set
// and appends the lifecycle event in the caller's transaction. It fails when the
// draft is no longer in the state that was read, which turns a concurrent
// duplicate into a refusal rather than a second publication.
func advanceDraftToPublished(ctx context.Context, tx *sql.Tx, draft Draft, publishedAt time.Time) (Draft, error) {
	next, err := TransitionDraft(DraftState{Status: draft.Status}, DraftPublish)
	if err != nil {
		return Draft{}, err
	}
	now := publishedAt.UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE drafts SET status = ?, updated_at = ? WHERE id = ? AND status = ?`, next.Status, now, draft.ID, draft.Status)
	if err != nil {
		return Draft{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Draft{}, err
	}
	if affected != 1 {
		return Draft{}, fmt.Errorf("draft %q changed concurrently; release outcome not recorded", draft.ID)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO draft_events (id, draft_id, event, from_status, to_status, occurred_at) VALUES (?, ?, ?, ?, ?, ?)`, uuid.NewString(), draft.ID, DraftPublish, draft.Status, next.Status, now); err != nil {
		return Draft{}, err
	}
	draft.Status = next.Status
	return draft, nil
}

const draftSelect = `SELECT d.id,d.campaign_id,d.post_type_id,d.body,d.status,d.lane,d.sku,d.scenario_name,
    COALESCE(s.channel,''),COALESCE(s.format,''),COALESCE(pr.project_id,''),
    EXISTS(SELECT 1 FROM draft_intake_modes im WHERE im.draft_id=d.id AND im.mode='one_off'),
    COALESCE(rc.creative_json,'{}')
    FROM drafts d LEFT JOIN draft_slots s ON s.draft_id=d.id LEFT JOIN draft_project_refs pr ON pr.draft_id=d.id
    LEFT JOIN draft_revision_context rc ON rc.revision_id=(SELECT id FROM draft_revisions WHERE draft_id=d.id ORDER BY created_at DESC,id DESC LIMIT 1)`

func draftRow(row rowScanner) (Draft, error) {
	var d Draft
	var raw string
	if err := row.Scan(&d.ID, &d.CampaignID, &d.PostTypeID, &d.Body, &d.Status, &d.Lane, &d.SKU, &d.ScenarioName, &d.Channel, &d.Format, &d.ProjectID, &d.OneOff, &raw); err != nil {
		return d, err
	}
	err := json.Unmarshal([]byte(raw), &d.Creative)
	return d, err
}
func scanDraft(ctx context.Context, q rowQuerier, id string) (Draft, error) {
	return draftRow(q.QueryRowContext(ctx, draftSelect+" WHERE d.id=?", id))
}

// RevalidateForRelease uses the same source snapshot as the read-only
// comparison. A failed evidence check also withdraws current authority.
func (r *sqliteRepository) RevalidateForRelease(ctx context.Context, id string) (ReleaseState, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return ReleaseState{}, err
	}
	defer tx.Rollback()
	state, err := releaseStateTx(ctx, tx, id, "")
	if err != nil {
		return ReleaseState{}, err
	}
	draft := state.Draft
	if state.Scope != "production" {
		return ReleaseState{}, fmt.Errorf("%s campaign cannot be approved or released", state.Scope)
	}
	if draft.Status != DraftApproved {
		return ReleaseState{}, fmt.Errorf("draft %q is %s, only approved drafts may be released", id, draft.Status)
	}
	if !state.Current.HasStoredRevision() {
		return ReleaseState{}, fmt.Errorf("draft %q has no stored revision matching the approved wording", id)
	}
	if state.Unverified == 0 {
		if target, recorded, err := getReleaseTarget(ctx, tx, id); err != nil {
			return ReleaseState{}, err
		} else if recorded {
			state.Target = &target
		}
		return state, tx.Commit()
	}
	next, err := TransitionDraft(DraftState{Status: draft.Status}, DraftBlock)
	if err != nil {
		return ReleaseState{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `UPDATE drafts SET status = ?, updated_at = ? WHERE id = ? AND status = ?`, next.Status, now, draft.ID, draft.Status); err != nil {
		return ReleaseState{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_events (id, draft_id, event, from_status, to_status, occurred_at) VALUES (?, ?, ?, ?, ?, ?)`, uuid.NewString(), draft.ID, DraftBlock, draft.Status, next.Status, now); err != nil {
		return ReleaseState{}, err
	}
	if err = withdrawApproval(ctx, tx, id); err != nil {
		return ReleaseState{}, err
	}
	if err = tx.Commit(); err != nil {
		return ReleaseState{}, err
	}
	return ReleaseState{}, fmt.Errorf("draft %q was blocked because cited evidence is no longer verified", draft.ID)
}

// UpdateBody creates an immutable revision owned by the current provenance
// actor. Published and abandoned drafts are terminal editorial records.
//
// A body change is a new artifact revision. The review that passed and the
// operator approval describe the prior body, not this one, so UpdateBody
// withdraws the approval and invalidates every live review run for the draft
// in every non-terminal status. A reviewed or approved draft is also returned
// to blocked, so it must be re-checked and re-reviewed before it can be
// approved or released again. Review invalidation and status change share the
// revision transaction, so a crash cannot leave stale authority attached to a
// revised body.
func (r *sqliteRepository) UpdateBody(ctx context.Context, id, body string) (Draft, error) {
	draft, _, err := r.updateBody(ctx, id, body, nil)
	return draft, err
}

type RevisionGuard struct {
	Creative                    *CreativeContext
	RevisionID, BodySHA256, Key string
}

func (r *sqliteRepository) UpdateBodyExact(ctx context.Context, id, body string, guard RevisionGuard) (Draft, string, error) {
	if id == "" || guard.RevisionID == "" || guard.BodySHA256 == "" || guard.Key == "" || len(guard.Key) > 200 || strings.TrimSpace(body) == "" {
		return Draft{}, "", errors.New("a draft, current revision, digest, request key and body are required")
	}
	return r.updateBody(ctx, id, body, &guard)
}

func (r *sqliteRepository) updateBody(ctx context.Context, id, body string, guard *RevisionGuard) (Draft, string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, "", err
	}
	defer func() { _ = tx.Rollback() }()
	draft, err := scanDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, "", err
	}
	var revision string
	var fingerprint string
	if guard != nil {
		basis := []string{id, guard.RevisionID, guard.BodySHA256, body}
		if guard.Creative != nil {
			raw, err := json.Marshal(guard.Creative)
			if err != nil {
				return Draft{}, "", err
			}
			basis = append(basis, string(raw))
		}
		data, _ := json.Marshal(basis)
		fingerprint = fmt.Sprintf("%x", sha256.Sum256(data))
		var saved string
		err = tx.QueryRowContext(ctx, `SELECT fingerprint,revision_id FROM draft_body_operations WHERE operation_key=?`, guard.Key).Scan(&saved, &revision)
		if err == nil {
			if saved != fingerprint {
				return Draft{}, "", errors.New("the request key was already used with another revision")
			}
			return Draft{ID: id, Body: body}, revision, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Draft{}, "", err
		}
		if err = checkRevision(ctx, tx, draft, *guard); err != nil {
			return Draft{}, "", err
		}
	}
	if draft.Status == DraftPublished || draft.Status == DraftAbandoned {
		return Draft{}, "", fmt.Errorf("terminal draft %q cannot be revised", id)
	}
	creative := draft.Creative
	if guard != nil && guard.Creative != nil {
		creative = *guard.Creative
	}
	if body == draft.Body && draft.Creative == creative {
		// A no-op cannot create a new revision with an old approval.
		err = tx.QueryRowContext(ctx, `SELECT id FROM draft_revisions WHERE draft_id=? AND body=? ORDER BY created_at DESC,id DESC LIMIT 1`, id, body).Scan(&revision)
		if err != nil && err != sql.ErrNoRows {
			return Draft{}, "", err
		}
	}
	if revision == "" {
		draft.Creative = creative
		draft.Body = body
		revision, err = writeRevision(ctx, tx, &draft)
		if err != nil {
			return Draft{}, "", err
		}
	}
	if guard != nil {
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_body_operations(operation_key,fingerprint,revision_id) VALUES(?,?,?)`, guard.Key, fingerprint, revision); err != nil {
			return Draft{}, "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return Draft{}, "", err
	}
	draft.Body = body
	return draft, revision, nil
}

func (r *sqliteRepository) Approve(ctx context.Context, id string) (Draft, error) {
	return r.approve(ctx, id, nil, nil)
}

// ApproveExact performs the same human-only approval gate as Approve, but it
// atomically refuses to record approval if the selected revision or wording
// changed after the operator saw it.
func (r *sqliteRepository) ApproveExact(ctx context.Context, id, expectedRevisionID, expectedBody string, target *ReleaseTarget) (Draft, error) {
	return r.approve(ctx, id, &CurrentRevision{RevisionID: expectedRevisionID, Body: expectedBody}, target)
}

func requireProductionCampaign(ctx context.Context, tx *sql.Tx, id string) error {
	if id == "" {
		return nil
	} // standalone drafts have no campaign
	var scope string
	if err := tx.QueryRowContext(ctx, `SELECT work_scope FROM campaign_work_scopes WHERE campaign_id=?`, id).Scan(&scope); err != nil {
		return fmt.Errorf("read campaign scope: %w", err)
	}
	if scope != "production" {
		return fmt.Errorf("%s campaign cannot be approved or released", scope)
	}
	return nil
}

func (r *sqliteRepository) approve(ctx context.Context, id string, expected *CurrentRevision, target *ReleaseTarget) (Draft, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, err
	}
	defer func() { _ = tx.Rollback() }()
	draft, err := scanDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, err
	}
	if err := requireProductionCampaign(ctx, tx, draft.CampaignID); err != nil {
		return Draft{}, err
	}
	if expected != nil {
		var revisionID, revisionBody string
		err := tx.QueryRowContext(ctx, `SELECT id, body FROM draft_revisions WHERE draft_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`, id).Scan(&revisionID, &revisionBody)
		if err != nil && err != sql.ErrNoRows {
			return Draft{}, err
		}
		if err == sql.ErrNoRows || revisionBody != draft.Body {
			revisionID = "" // Legacy/current unledgered text is guarded by its exact body.
		}
		if revisionID != expected.RevisionID || draft.Body != expected.Body {
			return Draft{}, fmt.Errorf("draft content changed; refresh the exact wording before approving")
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT c.id FROM claim_citations cc JOIN claims c ON c.id = cc.claim_id WHERE cc.draft_id = ? AND c.verification_status <> 'verified' ORDER BY c.id`, id)
	if err != nil {
		return Draft{}, err
	}
	var unverified []string
	for rows.Next() {
		var claimID string
		if err := rows.Scan(&claimID); err != nil {
			rows.Close()
			return Draft{}, err
		}
		unverified = append(unverified, claimID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Draft{}, err
	}
	rows.Close()
	var active int
	if draft.OneOff && draft.CampaignID == "" {
		active = 1 // one-off retains the normal review and human approval gates
	} else if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM post_types WHERE id = ? AND status = 'active'`, draft.PostTypeID).Scan(&active); err != nil {
		return Draft{}, err
	}
	var currentRevisionID, currentRevisionBody string
	err = tx.QueryRowContext(ctx, `SELECT id,body FROM draft_revisions WHERE draft_id = ? ORDER BY created_at DESC,id DESC LIMIT 1`, id).Scan(&currentRevisionID, &currentRevisionBody)
	if err != nil && err != sql.ErrNoRows {
		return Draft{}, err
	}
	if err == sql.ErrNoRows || currentRevisionBody != draft.Body {
		currentRevisionID = ""
	}
	bodyDigest := sha256.Sum256([]byte(draft.Body))
	var passed int
	// Only a passed review that still applies to the current body counts.
	// Invalidated runs were performed before a revision; superseded runs were
	// replaced by a later review. Either must be re-earned before approval.
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM review_runs rr JOIN review_run_basis rb ON rb.run_id=rr.id WHERE rr.draft_id=? AND rr.outcome='passed' AND rr.invalidated_at='' AND rb.source_revision_id=? AND rb.body_sha256=? AND rr.id NOT IN (SELECT superseded_run_id FROM review_supersessions)`, id, currentRevisionID, hex.EncodeToString(bodyDigest[:])).Scan(&passed); err != nil {
		return Draft{}, err
	}
	placement := target != nil && target.Decision != nil
	verdict := EvaluateApproval(ctx, ApprovalInput{DraftStatus: draft.Status, Placement: placement, UnverifiedClaimIDs: unverified, PostTypeActive: active > 0, ReviewPassed: passed > 0})
	if !verdict.Allowed {
		return Draft{}, &ApprovalError{Blockers: verdict.Blockers}
	}
	if target != nil && target.Decision != nil {
		if err := verifyDecisionTx(ctx, tx, id, *target); err != nil {
			return Draft{}, err
		}
	}
	// A destination decision may follow an operator's wording approval.
	// Preserve the original actor, date and editorial transition in that case.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	actor := provenance.FromContext(ctx)
	if draft.Status != DraftApproved {
		next, err := TransitionDraft(DraftState{Status: draft.Status}, DraftApprove)
		if err != nil {
			return Draft{}, err
		}

		if _, err := tx.ExecContext(ctx, `UPDATE drafts SET status = ?, updated_at = ? WHERE id = ?`, next.Status, now, id); err != nil {
			return Draft{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO draft_events (id, draft_id, event, from_status, to_status, occurred_at) VALUES (?, ?, ?, ?, ?, ?)`, uuid.NewString(), id, DraftApprove, draft.Status, next.Status, now); err != nil {
			return Draft{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO draft_approvals (draft_id, actor_kind, capacity, approved_at) VALUES (?, ?, ?, ?)`, id, actor.Actor, "operator", now); err != nil {
			return Draft{}, err
		}
		draft.Status = next.Status
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM draft_release_targets WHERE draft_id = ?`, id); err != nil {
		return Draft{}, err
	}
	if target != nil {
		if target.IdentityID == "" || target.Lane == "" || target.Eligibility != "eligible" {
			return Draft{}, fmt.Errorf("approval target requires an eligible identity and lane")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO draft_release_targets(draft_id, identity_id, lane, eligibility, checked_at)
			VALUES (?, ?, ?, ?, ?)`, id, target.IdentityID, target.Lane, target.Eligibility, now); err != nil {
			return Draft{}, err
		}
	}
	if target != nil && target.Decision != nil {
		decision := target.Decision
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_release_decisions(id,draft_id,revision_id,package_digest,package_json,actor,approved_at) VALUES(?,?,?,?,?,?,?)`,
			decision.ID, draft.ID, currentRevisionID, decision.Digest, decision.Package.Canonical(), actor.Actor, now); err != nil {
			return Draft{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Draft{}, err
	}
	return draft, nil
}

type sqliteRepository struct{ db SQLExecutor }

func draftCreateFingerprint(draft Draft) (string, error) {
	basis, err := json.Marshal(struct {
		CampaignID, PostTypeID, Body, Channel, Format, Lane, SKU, ScenarioName, ProjectID string
		OneOff                                                                            bool
	}{draft.CampaignID, draft.PostTypeID, draft.Body, draft.Channel, draft.Format, draft.Lane, draft.SKU, draft.ScenarioName, draft.ProjectID, draft.OneOff})
	if err != nil {
		return "", fmt.Errorf("encode draft-create request: %w", err)
	}
	if draft.Creative != (CreativeContext{}) {
		metadata, err := json.Marshal(draft.Creative)
		if err != nil {
			return "", err
		}
		basis = append(basis, metadata...)
	}
	digest := sha256.Sum256(basis)
	return hex.EncodeToString(digest[:]), nil
}

func NewSQLiteRepository(db SQLExecutor) Repository { return &sqliteRepository{db: db} }

func (r *sqliteRepository) Create(ctx context.Context, draft Draft) (Draft, error) {
	return r.create(ctx, draft, "")
}

// CreateIdempotent binds a create operation key to its exact payload and
// returns the same durable draft on replay after an uncertain client response.
func (r *sqliteRepository) CreateIdempotent(ctx context.Context, draft Draft, key string) (Draft, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return Draft{}, fmt.Errorf("idempotency key is required")
	}
	return r.create(ctx, draft, key)
}

func (r *sqliteRepository) create(ctx context.Context, draft Draft, idempotencyKey string) (Draft, error) {
	if draft.ID == "" {
		draft.ID = uuid.NewString()
	}
	if draft.Status == "" {
		draft.Status = DraftRequested
	}
	if draft.Status != DraftRequested {
		return Draft{}, fmt.Errorf("new draft must start requested")
	}
	if draft.ProjectID == "" {
		draft.ProjectID = "unassigned"
	}
	if draft.Channel == "" || draft.Format == "" {
		return Draft{}, fmt.Errorf("new draft requires channel and format")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if idempotencyKey != "" {
		fingerprint, err := draftCreateFingerprint(draft)
		if err != nil {
			return Draft{}, err
		}
		var priorFingerprint, priorDraftID string
		err = tx.QueryRowContext(ctx, `SELECT request_fingerprint, draft_id FROM draft_create_operations WHERE idempotency_key = ?`, idempotencyKey).Scan(&priorFingerprint, &priorDraftID)
		if err == nil {
			if priorFingerprint != fingerprint {
				return Draft{}, fmt.Errorf("idempotency key was reused with a different draft-create request")
			}
			return scanDraft(ctx, tx, priorDraftID)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Draft{}, fmt.Errorf("read prior draft-create operation: %w", err)
		}
	}
	if draft.ProjectID != "unassigned" {
		var activeProjectExists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE id = ? AND status = 'active'`, draft.ProjectID).Scan(&activeProjectExists); err != nil {
			return Draft{}, fmt.Errorf("validate draft project: %w", err)
		}
		if activeProjectExists != 1 {
			return Draft{}, fmt.Errorf("project %q is not registered", draft.ProjectID)
		}
	}
	if draft.CampaignID == "" {
		if strings.TrimSpace(draft.Body) == "" {
			return Draft{}, fmt.Errorf("campaign-free draft requires post text")
		}
		if draft.OneOff {
			if draft.PostTypeID != "" || draft.Format != "text" {
				return Draft{}, fmt.Errorf("one-off drafts require no native post type and text format")
			}
		} else {
			var activePostTypeExists int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM post_types WHERE id = ? AND status = 'active'`, draft.PostTypeID).Scan(&activePostTypeExists); err != nil {
				return Draft{}, fmt.Errorf("validate active post type: %w", err)
			}
			if activePostTypeExists != 1 {
				return Draft{}, fmt.Errorf("campaign-free draft requires an active post type")
			}
		}
	} else if draft.OneOff {
		return Draft{}, fmt.Errorf("one-off drafts cannot belong to a campaign")
	}
	if !draft.OneOff {
		var postTypeExists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM post_types WHERE id = ?`, draft.PostTypeID).Scan(&postTypeExists); err != nil {
			return Draft{}, fmt.Errorf("validate post type: %w", err)
		}
		if postTypeExists != 1 {
			return Draft{}, fmt.Errorf("post type %q is not registered", draft.PostTypeID)
		}
	}
	if draft.CampaignID != "" {
		reserved, err := tx.ExecContext(ctx, `UPDATE campaign_slots SET reserved = reserved + 1 WHERE campaign_id = ? AND channel = ? AND format = ? AND reserved < capacity`, draft.CampaignID, draft.Channel, draft.Format)
		if err != nil {
			return Draft{}, fmt.Errorf("reserve campaign slot: %w", err)
		}
		count, err := reserved.RowsAffected()
		if err != nil {
			return Draft{}, err
		}
		if count != 1 {
			return Draft{}, fmt.Errorf("campaign artifact slot is unavailable")
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO drafts (id, campaign_id, post_type_id, lane, sku, scenario_name, body, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, draft.ID, draft.CampaignID, draft.PostTypeID, draft.Lane, draft.SKU, draft.ScenarioName, draft.Body, draft.Status, now, now)
	if err != nil {
		return Draft{}, fmt.Errorf("create draft: %w", err)
	}
	actor := provenance.FromContext(ctx)
	initialRevision := uuid.NewString()
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_revisions (id, draft_id, body, actor_kind, capacity, created_at) VALUES (?, ?, ?, ?, ?, ?)`, initialRevision, draft.ID, draft.Body, actor.Actor, "author", now); err != nil {
		return Draft{}, fmt.Errorf("record initial draft revision: %w", err)
	}
	if draft.Creative != (CreativeContext{}) {
		if err = snapshotContext(ctx, tx, draft, initialRevision); err != nil {
			return Draft{}, err
		}
	}
	if draft.OneOff {
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_intake_modes (draft_id, mode) VALUES (?, 'one_off')`, draft.ID); err != nil {
			return Draft{}, fmt.Errorf("record one-off intake mode: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_slots (draft_id, campaign_id, channel, format) VALUES (?, ?, ?, ?)`, draft.ID, draft.CampaignID, draft.Channel, draft.Format); err != nil {
		return Draft{}, fmt.Errorf("record draft slot: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_project_refs (draft_id, project_id) VALUES (?, ?)`, draft.ID, draft.ProjectID); err != nil {
		return Draft{}, fmt.Errorf("assign draft project: %w", err)
	}
	if idempotencyKey != "" {
		fingerprint, err := draftCreateFingerprint(draft)
		if err != nil {
			return Draft{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_create_operations (idempotency_key, request_fingerprint, draft_id, created_at) VALUES (?, ?, ?, ?)`, idempotencyKey, fingerprint, draft.ID, now); err != nil {
			return Draft{}, fmt.Errorf("record draft-create operation: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return Draft{}, err
	}
	return draft, nil
}

func (r *sqliteRepository) List(ctx context.Context) ([]Draft, error) {
	rows, err := r.db.QueryContext(ctx, draftSelect+" ORDER BY d.updated_at DESC,d.id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var drafts []Draft
	for rows.Next() {
		draft, err := draftRow(rows)
		if err != nil {
			return nil, err
		}
		drafts = append(drafts, draft)
	}
	return drafts, rows.Err()
}

func (r *sqliteRepository) Get(ctx context.Context, id string) (Draft, error) {
	return scanDraft(ctx, r.db, id)
}

// GetCurrentRevision resolves the artifact's effective body and the review and
// operator-approval authority that still applies to it. The latest stored
// revision is selected only when its body matches the live draft; otherwise
// the live draft body is authoritative. A review that was invalidated or
// superseded, or an approval withdrawn by a revision, returns as absent.
func (r *sqliteRepository) GetCurrentRevision(ctx context.Context, id string) (CurrentRevision, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CurrentRevision{}, err
	}
	defer tx.Rollback()
	return readCurrentRevision(ctx, tx, id)
}
func readCurrentRevision(ctx context.Context, q rowQuerier, id string) (CurrentRevision, error) {
	var current CurrentRevision
	var draftBody, draftCreated string
	if err := q.QueryRowContext(ctx, `SELECT id, status, body, created_at FROM drafts WHERE id = ?`, id).Scan(&current.DraftID, &current.Status, &draftBody, &draftCreated); err != nil {
		return CurrentRevision{}, err
	}
	current.Body = draftBody
	if parsed, err := time.Parse(time.RFC3339Nano, draftCreated); err == nil {
		current.CreatedAt = parsed
	}
	var revID, revBody, revActor, revCapacity, revCreated string
	err := q.QueryRowContext(ctx, `SELECT id, body, actor_kind, capacity, created_at FROM draft_revisions WHERE draft_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`, id).Scan(&revID, &revBody, &revActor, &revCapacity, &revCreated)
	switch {
	case err == nil && revBody == draftBody:
		current.RevisionID = revID
		current.ActorKind = revActor
		current.Capacity = revCapacity
		if parsed, err := time.Parse(time.RFC3339Nano, revCreated); err == nil {
			current.CreatedAt = parsed
		}
	case err != nil && err != sql.ErrNoRows:
		return CurrentRevision{}, err
	}
	var runID, outcome, runCreated string
	bodyDigest := sha256.Sum256([]byte(draftBody))
	err = q.QueryRowContext(ctx, `SELECT rr.id,rr.outcome,rr.created_at FROM review_runs rr JOIN review_run_basis rb ON rb.run_id=rr.id WHERE rr.draft_id=? AND rr.invalidated_at='' AND rb.source_revision_id=? AND rb.body_sha256=? AND rr.id NOT IN (SELECT superseded_run_id FROM review_supersessions) ORDER BY rr.created_at DESC,rr.id DESC LIMIT 1`, id, current.RevisionID, hex.EncodeToString(bodyDigest[:])).Scan(&runID, &outcome, &runCreated)
	switch {
	case err == nil:
		if outcome == "passed" {
			current.ReviewRunID = runID
			if parsed, err := time.Parse(time.RFC3339Nano, runCreated); err == nil {
				current.ReviewAt = parsed
			}
		}
	case err != sql.ErrNoRows:
		return CurrentRevision{}, err
	}
	var approvalActor, approvalCapacity, approvedAt string
	err = q.QueryRowContext(ctx, `SELECT actor_kind, capacity, approved_at FROM draft_approvals WHERE draft_id = ?`, id).Scan(&approvalActor, &approvalCapacity, &approvedAt)
	switch {
	case err == nil:
		current.ApprovalActorKind = approvalActor
		current.ApprovalCapacity = approvalCapacity
		if parsed, err := time.Parse(time.RFC3339Nano, approvedAt); err == nil {
			current.ApprovedAt = parsed
		}
	case err != sql.ErrNoRows:
		return CurrentRevision{}, err
	}
	return current, nil
}

func (r *sqliteRepository) GetStoredRevision(ctx context.Context, draftID, revisionID string) (StoredRevision, error) {
	var stored StoredRevision
	var created string
	err := r.db.QueryRowContext(ctx, `SELECT draft_id,id,body,actor_kind,capacity,created_at FROM draft_revisions WHERE draft_id = ? AND id = ?`, draftID, revisionID).Scan(&stored.DraftID, &stored.RevisionID, &stored.Body, &stored.ActorKind, &stored.Capacity, &created)
	if err != nil {
		return StoredRevision{}, err
	}
	if parsed, err := time.Parse(time.RFC3339Nano, created); err == nil {
		stored.CreatedAt = parsed
	}
	var media, creative string
	err = r.db.QueryRowContext(ctx, `SELECT attachments_json,creative_json FROM draft_revision_context WHERE revision_id=?`, revisionID).Scan(&media, &creative)
	if err == nil {
		err = json.Unmarshal([]byte(creative), &stored.Creative)
	}
	if err == nil {
		err = json.Unmarshal([]byte(media), &stored.Attachments)
	}
	if err != nil && err != sql.ErrNoRows {
		return StoredRevision{}, err
	}
	return stored, nil
}

func (r *sqliteRepository) Transition(ctx context.Context, id string, event DraftEvent) (Draft, error) {
	if event == DraftApprove {
		return Draft{}, fmt.Errorf("approve requires the approval gate")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, err
	}
	defer func() { _ = tx.Rollback() }()
	draft, err := scanDraft(ctx, tx, id)
	if err != nil {
		return Draft{}, err
	}
	if event == DraftPublish {
		if err := requireProductionCampaign(ctx, tx, draft.CampaignID); err != nil {
			return Draft{}, err
		}
		return Draft{}, errors.New("publication requires a verified release receipt")
	}
	next, err := TransitionDraft(DraftState{Status: draft.Status}, event)
	if err != nil {
		return Draft{}, err
	}
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE drafts SET status = ?, updated_at = ? WHERE id = ? AND status = ?`, next.Status, now.Format(time.RFC3339Nano), id, draft.Status)
	if err != nil {
		return Draft{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return Draft{}, fmt.Errorf("transition draft %q conflicted", id)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO draft_events (id, draft_id, event, from_status, to_status, occurred_at) VALUES (?, ?, ?, ?, ?, ?)`, uuid.NewString(), id, event, draft.Status, next.Status, now.Format(time.RFC3339Nano)); err != nil {
		return Draft{}, err
	}
	if event == DraftBlock || event == DraftAbandon {
		if err = withdrawApproval(ctx, tx, draft.ID); err != nil {
			return Draft{}, err
		}
	}
	if event == DraftAbandon {
		result, err := tx.ExecContext(ctx, `UPDATE draft_slots SET released_at = ? WHERE draft_id = ? AND released_at IS NULL`, now.Format(time.RFC3339Nano), id)
		if err != nil {
			return Draft{}, err
		}
		if released, err := result.RowsAffected(); err != nil {
			return Draft{}, err
		} else if released == 1 {
			if draft.CampaignID != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE campaign_slots SET reserved = reserved - 1 WHERE campaign_id = ? AND channel = ? AND format = ? AND reserved > 0`, draft.CampaignID, draft.Channel, draft.Format); err != nil {
					return Draft{}, err
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return Draft{}, err
	}
	draft.Status = next.Status
	return draft, nil
}

func (r *sqliteRepository) Events(ctx context.Context, draftID string) ([]EventRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, draft_id, event, from_status, to_status, occurred_at FROM draft_events WHERE draft_id = ? ORDER BY occurred_at, id`, draftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []EventRecord
	for rows.Next() {
		var event EventRecord
		var occurred string
		if err := rows.Scan(&event.ID, &event.DraftID, &event.Event, &event.FromStatus, &event.ToStatus, &occurred); err != nil {
			return nil, err
		}
		if event.OccurredAt, err = time.Parse(time.RFC3339Nano, occurred); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
