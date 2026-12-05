package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/operatordecision"
	"notification-hub/internal/dbvalue"
)

// Decision subjects: one open decision per situation.
//
// An ask that carries a SubjectKey is about an ongoing situation (a blocked
// backup, a mode left on). The hub keeps at most one open ask per
// (source, source_event_type, subject_key), enforced by a partial unique index,
// so a producer that re-sends its decision updates the one the operator already
// sees instead of stacking new ones. The rules are documented in
// docs/concepts/INTEGRATIONS.md ("Decision subjects").

// Outcomes of AskDecision for an ask with a subject key.
const (
	// AskCreated: no open decision existed; a new one was created and delivered.
	AskCreated = "created"
	// AskReasserted: the open decision already said this; nothing was delivered
	// and the hub recorded that the producer still needs it.
	AskReasserted = "reasserted"
	// AskUpdated: the open decision kept its answer menu and took the request's
	// text, correlation and deadline as a new revision. No new push.
	AskUpdated = "updated"
	// AskReplaced: the answer menu changed, so the open decision closed as
	// withdrawn and a new one was created and delivered.
	AskReplaced = "replaced"
	// AskSuppressed: the operator dismissed a decision with these exact terms.
	AskSuppressed = "suppressed"
	// AskReturned: the operator answered (or the default applied) moments ago,
	// so the producer gets that decision back instead of a duplicate.
	AskReturned = "returned"
	// AskStale: the request was asserted before the subject's last withdrawal.
	AskStale = "stale"
)

const (
	// AskReplacedReason is shown on a decision a newer version replaced.
	AskReplacedReason = "Replaced by a newer version of this decision"
	// answerGrace is how long an identical request returns the answered or
	// defaulted decision, so a producer that has not yet processed the answer
	// does not open a second one.
	answerGrace = 15 * time.Minute
	// neverDeliveredExpiry is how long after its deadline an undelivered
	// default-bearing ask stays open before it expires.
	neverDeliveredExpiry = 7 * 24 * time.Hour
	// subjectTimeLayout is fixed width, so these timestamps order as strings.
	subjectTimeLayout = "2006-01-02T15:04:05.000000000Z"
	// maxRetainedRevisions bounds the revision history kept per ask.
	maxRetainedRevisions = 50
	// maxRetainedEventIDs bounds the earlier event ids kept per ask.
	maxRetainedEventIDs = 200
	maxSubjectAttempts  = 4
)

// ErrAskStale reports a request asserted before its subject's last withdrawal.
var ErrAskStale = errors.New("decision request was asserted before the subject's last withdrawal")

// AskResult is what AskDecision did with a request.
type AskResult struct {
	Ask          AskRecord
	Notification Notification
	// Outcome is one of the Ask* outcomes above for an ask with a subject key,
	// and empty for an ask without one.
	Outcome string
	// Warnings are packet problems the producer should fix; the ask was still
	// accepted. See PacketWarning.
	Warnings []PacketWarning
	// packet is the packet the ask was stored with, for the packet check.
	packet *AskSpec
}

// AskRevision is one earlier version of an updated ask.
type AskRevision struct {
	Revision             int
	EventID              string
	Title                string
	Question             string
	RecommendationReason string
	ContextURL           string
	BigPicture           string
	TechnicalDetails     string
	Options              []AskOption
	Correlation          map[string]string
	Deadline             string
	RevisedAt            string
	PresentationChanges  []string
}

func normalizeSubject(spec *AskSpec) error {
	spec.SubjectKey = strings.TrimSpace(spec.SubjectKey)
	if spec.SubjectKey != "" && !operatordecision.SubjectKeyRule.MatchString(spec.SubjectKey) {
		return fmt.Errorf("%w: subject_key must be 1-128 letters, digits, '.', '_', ':', '/', '@' or '-', starting with a letter or digit", ErrInvalidArgument)
	}
	if spec.ReassertWithin != 0 {
		if spec.SubjectKey == "" {
			return fmt.Errorf("%w: reassert_within_seconds needs a subject_key", ErrInvalidArgument)
		}
		if spec.ReassertWithin < operatordecision.MinReassertWithin || spec.ReassertWithin > operatordecision.MaxReassertWithin {
			return fmt.Errorf("%w: reassert_within_seconds must be between %d and %d", ErrInvalidArgument, int(operatordecision.MinReassertWithin/time.Second), int(operatordecision.MaxReassertWithin/time.Second))
		}
	}
	return nil
}

func subjectTime(t time.Time) string { return t.UTC().Format(subjectTimeLayout) }

// assertedTime is the producer's assertion time, never later than now and now
// when the producer gave none.
func assertedTime(asserted, now time.Time) time.Time {
	if asserted.IsZero() || asserted.After(now) {
		return now
	}
	return asserted.UTC()
}

type askRowEncoding struct{ allowed, options, correlation, questions string }

// encodeAskRow renders the JSON columns of an ask row.
func encodeAskRow(spec AskSpec) (askRowEncoding, error) {
	allowed := make([]string, 0, len(spec.Options))
	for _, option := range spec.Options {
		allowed = append(allowed, option.Key)
	}
	allowedJSON, _ := json.Marshal(allowed)
	optionsJSON, _ := json.Marshal(spec.Options)
	correlationJSON, err := encodeCorrelation(spec)
	if err != nil {
		return askRowEncoding{}, err
	}
	return askRowEncoding{allowed: string(allowedJSON), options: string(optionsJSON), correlation: correlationJSON, questions: encodeQuestions(spec.Questions)}, nil
}

func encodeCorrelation(spec AskSpec) (string, error) {
	correlation := make(map[string]string, len(spec.Correlation)+1)
	for key, value := range spec.Correlation {
		correlation[key] = value
	}
	if _, exists := correlation[providerDecisionCorrelationKey]; exists {
		return "", fmt.Errorf("%w: correlation uses a reserved provider decision key", ErrInvalidArgument)
	}
	if spec.ProviderDecisionContext != nil {
		encoded, err := encodeProviderDecisionContext(spec.ProviderDecisionContext)
		if err != nil {
			return "", err
		}
		correlation[providerDecisionCorrelationKey] = encoded
	}
	if len(correlation) == 0 {
		return "", nil
	}
	encoded, _ := json.Marshal(correlation)
	if len(encoded) > maxAskCorrelationLen {
		return "", fmt.Errorf("%w: correlation exceeds %d bytes", ErrInvalidArgument, maxAskCorrelationLen)
	}
	return string(encoded), nil
}

// insertAskTx writes one ask row. asserted is "" for an ask without a subject.
func insertAskTx(ctx context.Context, tx dbTx, id, notificationID string, spec AskSpec, enc askRowEncoding, now, asserted string) error {
	templateData, _ := json.Marshal(spec.TemplateData)
	deadline := ""
	if !spec.Deadline.IsZero() {
		deadline = storedTime(spec.Deadline)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO asks (id, notification_id, question, allowed_answers, deadline, state, reason, created_at, updated_at, options_json, recommended, recommendation_reason, default_answer, reversible, urgency, context_url, big_picture, technical_details, source, source_event_type, requester_ref, correlation_json, subject_key, last_asserted_at, reassert_within_seconds, current_event_id, questions_json, accepts_context_requests, created_by, created_conversation, created_subject, sender, packet, kind, template_name, template_data_json, decision_family, decision_cause, decision_kind, answer_window) VALUES (?, ?, ?, ?, ?, 'pending', '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, notificationID, spec.Question, enc.allowed, deadline, now, now, enc.options, spec.Recommended, strings.TrimSpace(spec.RecommendationReason), spec.DefaultAnswer, dbvalue.BoolInt(spec.Reversible), spec.Urgency, strings.TrimSpace(spec.ContextURL), spec.BigPicture, spec.TechnicalDetails, spec.Source, strings.TrimSpace(spec.SourceEventType), spec.IdempotencyKey, enc.correlation,
		spec.SubjectKey, asserted, int(spec.ReassertWithin/time.Second), spec.IdempotencyKey, enc.questions, dbvalue.BoolInt(spec.AcceptsContextRequests), spec.CreatedBy, spec.CreatedConversation, spec.CreatedSubject, spec.Sender, spec.Packet, spec.Kind, spec.TemplateName, string(templateData), spec.DecisionFamily, spec.DecisionCause, spec.DecisionKind, effectiveAnswerWindow(spec.AnswerWindow, spec.ProviderDecisionContext))
	return err
}

// requestLifecycleGateTx serializes an event-sourced request with a withdrawal
// that named its event id. Agent Manager's withdrawable requests reserve their
// ref; every other event-sourced request only checks it. Direct asks (no
// source event type) have no lifecycle ledger.
func (s *Service) requestLifecycleGateTx(ctx context.Context, tx dbTx, spec AskSpec) error {
	if spec.SourceEventType == "" || spec.IdempotencyKey == "" {
		return nil
	}
	var withdrawn bool
	var err error
	if spec.Source == "agent-manager" && withdrawableDecision(spec.SourceEventType) {
		withdrawn, err = reserveDecisionRequestTx(ctx, tx, spec.Source, spec.IdempotencyKey, spec.SourceEventType, storedTime(s.clock.Now()))
	} else {
		withdrawn, err = checkDecisionRequestLifecycleTx(ctx, tx, spec.Source, spec.IdempotencyKey, spec.SourceEventType)
	}
	if err != nil {
		return err
	}
	if withdrawn {
		return ErrAskWithdrawn
	}
	return nil
}

// beginWriteTx opens a transaction that holds the database write lock from its
// first statement. These transactions read the subject's state and then write
// it; under SQLite's deferred locking two of them can both read and then fail
// to upgrade (SQLITE_BUSY_SNAPSHOT) instead of waiting their turn. A statement
// that writes no rows still takes the lock, so the later reads see the state
// the write will be based on.
func (s *Service) beginWriteTx(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE decision_subject_withdrawals SET updated_at = updated_at WHERE 0`); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s *Service) askSubject(ctx context.Context, spec AskSpec, pushSource string) (AskResult, error) {
	return retrySubject(ctx, func() (AskResult, bool, error) {
		return s.askSubjectOnce(ctx, spec, pushSource)
	})
}

// retrySubject is the shared bounded retry policy for keyed request and
// withdrawal writes. The callback owns the domain-specific retry decision;
// this helper owns attempt limits, backoff, and cancellation.
func retrySubject[T any](ctx context.Context, operation func() (T, bool, error)) (T, error) {
	var lastErr error
	var zero T
	for attempt := 0; attempt < maxSubjectAttempts; attempt++ {
		result, retry, err := operation()
		if !retry {
			return result, err
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 10 * time.Millisecond):
		}
	}
	return zero, lastErr
}

// retryableSubjectError reports a lost race: a concurrent request for the same
// subject (or event) won the unique index, or the database was busy. The next
// attempt re-reads the winner and applies the rules to it.
func retryableSubjectError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint") || strings.Contains(text, "database is locked") || strings.Contains(text, "sqlite_busy")
}

const askSubjectWhere = ` WHERE a.source = ? AND a.source_event_type = ? AND a.subject_key = ?`

func openSubjectAskTx(ctx context.Context, tx dbTx, source, eventType, subject string) (AskRecord, error) {
	return scanAsk(tx.QueryRowContext(ctx, askSelect+askSubjectWhere+` AND a.state IN ('pending','escalated') LIMIT 1`, source, eventType, subject))
}

func latestSubjectAskTx(ctx context.Context, tx dbTx, source, eventType, subject string) (AskRecord, error) {
	return scanAsk(tx.QueryRowContext(ctx, askSelect+askSubjectWhere+` ORDER BY a.created_at DESC, a.id DESC LIMIT 1`, source, eventType, subject))
}

// latestDirectSubjectAskFromOtherSourceTx is used only for an exact-key
// continuity read by a verified source owner. It never crosses into
// event-sourced asks and callers must still prove SeesByKey before using the
// result.
func latestDirectSubjectAskFromOtherSourceTx(ctx context.Context, tx dbTx, recipient, source, subject string) (AskRecord, error) {
	const where = ` WHERE a.notification_id IN (SELECT id FROM notifications WHERE requested_by = ?) AND a.source <> ? AND a.source_event_type = '' AND a.subject_key = ?`
	ask, err := scanAsk(tx.QueryRowContext(ctx, askSelect+where+` AND a.state IN ('pending','escalated') ORDER BY a.created_at DESC, a.id DESC LIMIT 1`, recipient, source, subject))
	if errors.Is(err, ErrNotFound) {
		return scanAsk(tx.QueryRowContext(ctx, askSelect+where+` ORDER BY a.created_at DESC, a.id DESC LIMIT 1`, recipient, source, subject))
	}
	return ask, err
}

// askByEventIDTx finds the ask an event id belongs to: its current requester_ref
// (the latest revision's event) or an id it carried before.
func askByEventIDTx(ctx context.Context, tx dbTx, source, eventType, eventID string) (AskRecord, error) {
	if eventID == "" {
		return AskRecord{}, ErrNotFound
	}
	return scanAsk(tx.QueryRowContext(ctx, askSelect+` WHERE a.source = ? AND a.source_event_type = ? AND (a.requester_ref = ? OR EXISTS (SELECT 1 FROM ask_event_ids r WHERE r.ask_id = a.id AND r.event_id = ?)) ORDER BY a.created_at DESC, a.id DESC LIMIT 1`, source, eventType, eventID, eventID))
}

// askByRequestKeyTx finds the ask a request's idempotency key already names, if
// the request is a redelivery of it.
//
// An event's id is delivered at least once, in any order, so every id the ask
// has carried still names it. A direct request (no event type) is retried by the
// sender, and only ever as the latest request it made: its key is a replay only
// when it is the key of the subject's latest ask, as that ask last applied it.
// An agent that revises A to B and back to A sends A's key again; A is not the
// last applied request any more, so the revision is applied.
func askByRequestKeyTx(ctx context.Context, tx dbTx, spec AskSpec) (AskRecord, error) {
	if spec.SourceEventType != "" {
		return askByEventIDTx(ctx, tx, spec.Source, spec.SourceEventType, spec.IdempotencyKey)
	}
	if spec.IdempotencyKey == "" {
		return AskRecord{}, ErrNotFound
	}
	latest, err := latestSubjectAskTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
	if err != nil {
		return AskRecord{}, err
	}
	if latest.RequesterRef != spec.IdempotencyKey {
		return AskRecord{}, ErrNotFound
	}
	return latest, nil
}

func subjectWithdrawalAssertedTx(ctx context.Context, tx dbTx, source, eventType, subject string) (time.Time, bool, error) {
	var asserted string
	err := tx.QueryRowContext(ctx, `SELECT asserted_at FROM decision_subject_withdrawals WHERE source = ? AND source_event_type = ? AND subject_key = ?`, source, eventType, subject).Scan(&asserted)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	parsed, parseErr := time.Parse(time.RFC3339Nano, asserted)
	if parseErr != nil {
		return time.Time{}, false, nil
	}
	return parsed, true, nil
}

// sameSubjectMenu reports whether a request offers the operator the same
// choice: recipient, answer keys in order, recommendation, default,
// reversibility, urgency, sensitivity and provider binding. Option labels are
// text, not menu.
func sameSubjectMenu(existing AskRecord, n Notification, spec AskSpec) bool {
	if existing.Recipient != spec.Recipient || existing.Recommended != spec.Recommended ||
		existing.DefaultAnswer != spec.DefaultAnswer || existing.Reversible != spec.Reversible ||
		existing.Urgency != spec.Urgency || n.Urgency != spec.Urgency || n.SensitivityLabel != spec.SensitivityLabel ||
		len(existing.Options) != len(spec.Options) ||
		!sameProviderDecisionContext(existing.ProviderDecisionContext, spec.ProviderDecisionContext) {
		return false
	}
	for index := range existing.Options {
		if existing.Options[index].Key != spec.Options[index].Key {
			return false
		}
	}
	return true
}

// sameSubjectContent reports whether a request says the same thing: title,
// question, reasons, links, explanations, option labels, correlation and answer
// window. The window is updated in place rather than replacing the ask: it
// governs only a late answer, so a producer that starts declaring it does not
// push its open decisions to the operator again.
func sameSubjectContent(existing AskRecord, n Notification, spec AskSpec) bool {
	if len(existing.Options) != len(spec.Options) {
		return false
	}
	for index := range existing.Options {
		if existing.Options[index].Label != spec.Options[index].Label {
			return false
		}
	}
	return n.Title == spec.Title && existing.Question == spec.Question &&
		existing.Kind == spec.Kind && sameSubjectTemplate(existing, spec) &&
		existing.RecommendationReason == strings.TrimSpace(spec.RecommendationReason) &&
		existing.ContextURL == strings.TrimSpace(spec.ContextURL) &&
		existing.BigPicture == spec.BigPicture && existing.TechnicalDetails == spec.TechnicalDetails &&
		sameQuestions(existing.Questions, spec.Questions) &&
		existing.AcceptsContextRequests == spec.AcceptsContextRequests &&
		existing.AttachmentsDigest == attachmentDigest(spec.Attachments) && existing.Packet == spec.Packet &&
		existing.DecisionFamily == spec.DecisionFamily && existing.DecisionCause == spec.DecisionCause && existing.DecisionKind == spec.DecisionKind &&
		existing.AnswerWindow == spec.AnswerWindow &&
		sameCorrelation(existing.Correlation, spec.Correlation)
}

func sameSubjectTemplate(open AskRecord, spec AskSpec) bool {
	if open.TemplateName != spec.TemplateName {
		return false
	}
	if open.TemplateName == "" {
		return true
	}
	before, _ := json.Marshal(open.TemplateData)
	after, _ := json.Marshal(spec.TemplateData)
	return bytes.Equal(before, after)
}

func explainerHash(attachments []AskAttachment) string {
	for _, attachment := range attachments {
		if attachment.Role == AttachmentRoleExplainer {
			return attachment.SHA256
		}
	}
	return ""
}

// sealedPacket is the packet askSubjectTx stored a request with, and what
// sealing it reported.
type sealedPacket struct {
	spec     AskSpec
	warnings []PacketWarning
	done     bool
}

func (s *Service) askSubjectOnce(ctx context.Context, spec AskSpec, pushSource string) (AskResult, bool, error) {
	var sealed sealedPacket
	result, retry, err := s.askSubjectTx(ctx, spec, pushSource, &sealed)
	if err == nil && sealed.done {
		result.Warnings = append(result.Warnings, sealed.warnings...)
		result.packet = &sealed.spec
	}
	return result, retry, err
}

// askSubjectTx is one attempt at a keyed request, in one write transaction. The
// open ask and its packet are read, merged with what the request sends and
// written under the same lock, so concurrent revisions cannot merge against a
// packet the other has already changed.
func (s *Service) askSubjectTx(ctx context.Context, spec AskSpec, pushSource string, sealed *sealedPacket) (AskResult, bool, error) {
	tx, err := s.beginWriteTx(ctx)
	if err != nil {
		return AskResult{}, retryableSubjectError(err), err
	}
	defer tx.Rollback()
	// The Hub's own time is read once the write lock is held, so requests that
	// state no assertion time are ordered by the order they commit in. Read
	// before the lock, a request that waited for it would carry an earlier time
	// than the one it follows and lose to it as "stale".
	now := s.clock.Now().UTC()
	asserted := assertedTime(spec.AssertedAt, now)
	fail := func(err error) (AskResult, bool, error) { return AskResult{}, retryableSubjectError(err), err }

	if err := s.requestLifecycleGateTx(ctx, tx, spec); err != nil {
		return AskResult{}, false, err
	}
	open, openErr := openSubjectAskTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
	if openErr != nil && !errors.Is(openErr, ErrNotFound) {
		return fail(openErr)
	}
	// Direct subject keys identify existing decisions, not authority to change
	// them across owners. Check before reading or merging the stored packet,
	// including settled decisions used for replay and suppression.
	if spec.RevisionAudience != nil && spec.SourceEventType == "" {
		target := open
		if errors.Is(openErr, ErrNotFound) {
			target, err = latestSubjectAskTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return fail(err)
			}
			if errors.Is(err, ErrNotFound) && spec.RevisionAudience.DirectSubjectSource != "" {
				target, err = latestDirectSubjectAskFromOtherSourceTx(ctx, tx, spec.Recipient, spec.Source, spec.SubjectKey)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return fail(err)
				}
				if err == nil {
					if !s.mayReviseDirectAsk(ctx, tx, spec, target) {
						return AskResult{}, false, ErrNotFound
					}
					if target.State != AskPending {
						return AskResult{}, false, fmt.Errorf("%w: the exact ask is %s", ErrAskResolved, target.State)
					}
					open, openErr = target, nil
				}
			}
		}
		if target.ID != "" && !s.mayReviseDirectAsk(ctx, tx, spec, target) {
			return AskResult{}, false, ErrNotFound
		}
	}
	var openAsk *AskRecord
	var current []AskAttachment
	if openErr == nil {
		openAsk = &open
		if current, err = loadAttachmentsFrom(ctx, tx, open.ID); err != nil {
			return fail(err)
		}
	}
	var sealErr error
	if sealed.spec, sealed.warnings, sealErr = sealAsk(ctx, spec, openAsk, current, s.ReadAttachmentBlob); sealErr != nil {
		if openAsk == nil && errors.Is(sealErr, ErrInvalidArgument) {
			sealErr = s.explainNoOpenAskTx(ctx, tx, spec, sealErr)
		}
		return AskResult{}, false, sealErr
	}
	sealed.done = true
	spec = sealed.spec
	// A redelivered event (or one of an earlier revision) changes nothing: the
	// ask already moved past it.
	replay, err := replayedSubjectRequestTx(ctx, tx, spec)
	if err != nil || replay != nil {
		if err != nil {
			return fail(err)
		}
		// The response of a retry was stored by the request it repeats; the ask
		// has no open question left to hold it again, and saying so would mislead.
		sealed.warnings = withoutWarning(sealed.warnings, WarnContextResponseUnused)
		return *replay, false, nil
	}
	withdrawnAt, hasWithdrawal, err := subjectWithdrawalAssertedTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
	if err != nil {
		return fail(err)
	}
	if hasWithdrawal && withdrawnAt.After(asserted) {
		return AskResult{Outcome: AskStale}, false, nil
	}
	if openErr == nil {
		return s.applyToOpenSubjectAsk(ctx, tx, open, spec, pushSource, now, asserted)
	}
	// A native consent subject identifies one immutable authorization request.
	// Updating its presentation must never reopen a card the operator closed.
	if spec.Source == nativeConsentSource && spec.SourceEventType == nativeConsentDecisionType {
		last, err := latestSubjectAskTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
		if err == nil {
			n, err := notificationByIDTx(ctx, tx, last.NotificationID)
			if err != nil {
				return fail(err)
			}
			return AskResult{Ask: last, Notification: n, Outcome: AskSuppressed}, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return fail(err)
		}
	}
	// No open decision. The subject's latest decision decides whether an
	// identical request is suppressed, answered a moment ago, or new.
	settled, err := settledSubjectResultTx(ctx, tx, spec, now)
	if err != nil || settled != nil {
		if err != nil {
			return fail(err)
		}
		return *settled, false, nil
	}
	if err := checkRelatedConflictTx(ctx, tx, spec); err != nil {
		return fail(err)
	}
	return s.createSubjectAsk(ctx, tx, nil, spec, pushSource, now, asserted, AskCreated)
}

func (s *Service) mayReviseDirectAsk(ctx context.Context, db dbTx, spec AskSpec, target AskRecord) bool {
	if spec.RevisionAudience == nil || spec.SourceEventType != "" {
		return true
	}
	audience := *spec.RevisionAudience
	if !spec.VerifiedProducer && audience.empty() {
		return target.Open() && target.CreatedBy == "" && target.CreatedSubject == "" &&
			target.CreatedConversation == "" && target.Recipient == spec.Recipient
	}
	return audience.SeesByKey(target) || s.hasSourceAttestationTx(ctx, db, target, audience)
}

func (s *Service) hasSourceAttestationTx(ctx context.Context, tx dbTx, ask AskRecord, audience AskAudience) bool {
	if audience.DirectSubjectSource != "portfolio-steward" || ask.SourceEventType != "" || !validPortfolioSubjectKey(ask.SubjectKey) || ask.Recipient == "" {
		return false
	}
	var one int
	return tx.QueryRowContext(ctx, `SELECT 1 FROM ask_source_attestations WHERE ask_id=? AND source=? AND recipient=?`, ask.ID, audience.DirectSubjectSource, ask.Recipient).Scan(&one) == nil
}

// explainNoOpenAskTx says why a revision found nothing to revise. The usual cause
// is a race the sender cannot see: the operator answered, or the ask closed,
// between the sender's last look and this request. The error names what became
// of the ask, so the sender reads the answer instead of guessing.
func (s *Service) explainNoOpenAskTx(ctx context.Context, tx dbTx, spec AskSpec, cause error) error {
	if !spec.Keep.Question && !spec.Keep.Options {
		return cause
	}
	last, err := latestSubjectAskTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
	if err != nil || !s.mayReviseDirectAsk(ctx, tx, spec, last) {
		return cause
	}
	what := "was " + last.State
	switch last.State {
	case AskAnswered:
		what = fmt.Sprintf("was answered %q", last.Answer)
	case AskDefaulted:
		what = fmt.Sprintf("closed when its default %q applied", last.Answer)
	case AskExpired:
		what = "expired without an answer"
	case AskWithdrawn:
		what = "was withdrawn"
	}
	return fmt.Errorf("%w: your revision was not applied: the ask with the subject key %q %s, so no open ask is left to revise. Read it with `conversations get --subject-key %s`; to ask again, send the whole ask with its question and answers", ErrInvalidArgument, spec.SubjectKey, what, spec.SubjectKey)
}

// replayedSubjectRequestTx recognizes a request that is a redelivery of one an
// ask already applied (askByRequestKeyTx says which requests count). It returns
// that ask unchanged, ErrAskWithdrawn when the ask was closed, or nil when the
// request is new. Reusing a key for different terms, or for an ask of another
// subject or type, is a conflict.
func replayedSubjectRequestTx(ctx context.Context, tx dbTx, spec AskSpec) (*AskResult, error) {
	replay, err := askByRequestKeyTx(ctx, tx, spec)
	if errors.Is(err, ErrNotFound) {
		held, holdErr := askByRequesterTx(ctx, tx, spec.Source, spec.IdempotencyKey)
		switch {
		case errors.Is(holdErr, ErrNotFound):
			return nil, nil
		case holdErr != nil:
			return nil, holdErr
		case spec.SourceEventType == "" && held.SubjectKey == spec.SubjectKey:
			// A direct request's key exists only so that a retry is recognised, and a
			// retry is always of the latest request. A key an earlier request of this
			// subject used is a request returning to earlier terms, not a retry.
			return nil, nil
		}
		return nil, ErrAskIdentityConflict
	}
	if err != nil {
		return nil, err
	}
	if replay.SubjectKey != spec.SubjectKey {
		return nil, ErrAskIdentityConflict
	}
	if replay.State == AskWithdrawn {
		return nil, ErrAskWithdrawn
	}
	n, err := notificationByIDTx(ctx, tx, replay.NotificationID)
	if err != nil {
		return nil, err
	}
	// The same id for different terms is a client bug, not a redelivery. An
	// earlier revision's id legitimately differs from the current terms.
	if spec.IdempotencyKey == replay.RequesterRef && !(sameSubjectMenu(replay, n, spec) && sameSubjectContent(replay, n, spec)) {
		return nil, ErrAskIdentityConflict
	}
	return &AskResult{Ask: replay, Notification: n, Outcome: AskReasserted}, nil
}

// settledSubjectResultTx answers a request that finds no open decision but
// repeats the subject's latest closed one: dismissed terms stay dismissed, and
// a decision answered or defaulted under answerGrace ago is handed back. It
// returns nil when the request deserves a new decision.
func settledSubjectResultTx(ctx context.Context, tx dbTx, spec AskSpec, now time.Time) (*AskResult, error) {
	last, err := latestSubjectAskTx(ctx, tx, spec.Source, spec.SourceEventType, spec.SubjectKey)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	n, err := notificationByIDTx(ctx, tx, last.NotificationID)
	if err != nil {
		return nil, err
	}
	if !sameSubjectMenu(last, n, spec) || !sameSubjectContent(last, n, spec) {
		return nil, nil
	}
	switch last.State {
	case AskDismissed:
		return &AskResult{Ask: last, Notification: n, Outcome: AskSuppressed}, nil
	case AskAnswered, AskDefaulted:
		if resolved, parseErr := time.Parse(time.RFC3339Nano, last.ResolvedAt); parseErr == nil && now.Sub(resolved) < answerGrace {
			return &AskResult{Ask: last, Notification: n, Outcome: AskReturned}, nil
		}
	}
	return nil, nil
}

// createSubjectAsk inserts the notification and ask in tx, first closing the
// ask it replaces (so the unique open-subject index admits the new one).
func (s *Service) createSubjectAsk(ctx context.Context, tx *sql.Tx, replaced *AskRecord, spec AskSpec, pushSource string, now, asserted time.Time, outcome string) (AskResult, bool, error) {
	n, created, err := s.persistNotificationUsing(ctx, tx, SendInput{RequestedBy: spec.Recipient, Title: spec.Title, Body: spec.Body, Urgency: spec.Urgency, SensitivityLabel: spec.SensitivityLabel, IdempotencyKey: spec.IdempotencyKey})
	if err != nil {
		return AskResult{}, retryableSubjectError(err), err
	}
	if !created {
		// The notification identity is taken by something that is not this
		// subject's ask.
		return AskResult{}, false, ErrAskIdentityConflict
	}
	enc, err := encodeAskRow(spec)
	if err != nil {
		return AskResult{}, false, err
	}
	id := uuid.NewString()
	nowText := storedTime(now)
	kept := ""
	if replaced != nil {
		// The replacement is the same requester's decision; it keeps the name the
		// operator knew it by.
		kept = replaced.Sender
		if _, err := tx.ExecContext(ctx, `UPDATE asks SET state='withdrawn', reason=?, resolved_at=?, resolution_published_at='', superseded_by_ask_id=?, updated_at=? WHERE id=? AND state IN ('pending','escalated')`, AskReplacedReason, nowText, id, nowText, replaced.ID); err != nil {
			return AskResult{}, retryableSubjectError(err), err
		}
		// The replacement answers the questions the operator asked of the ask it
		// replaces (the new ask is the revision), and the operator finds them,
		// with the answer, on the ask they now see.
		if err := addressContextRequestsTx(ctx, tx, replaced.ID, replaced.RevisionCount+1, spec.ContextResponse, nowText); err != nil {
			return AskResult{}, retryableSubjectError(err), err
		}
	}
	spec.Sender, _ = senderOf(spec, kept)
	if err := insertAskTx(ctx, tx, id, n.ID, spec, enc, nowText, subjectTime(asserted)); err != nil {
		return AskResult{}, retryableSubjectError(err), fmt.Errorf("persist ask: %w", err)
	}
	if replaced != nil {
		if err := carryContextRequestsTx(ctx, tx, replaced.ID, id, nowText); err != nil {
			return AskResult{}, retryableSubjectError(err), err
		}
	}
	if err := insertAttachmentsTx(ctx, tx, id, spec.Attachments); err != nil {
		return AskResult{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return AskResult{}, retryableSubjectError(err), err
	}
	s.observeCatalog(ctx, n, nowText)
	if replaced != nil {
		s.kickResolutions(ctx)
	}
	if pushSource == "" {
		s.dispatch(ctx, n.ID)
	} else {
		s.dispatchDirect(ctx, n.ID, pushSource)
	}
	record, err := s.GetAsk(ctx, id)
	return AskResult{Ask: record, Notification: n, Outcome: outcome}, false, err
}

func (s *Service) applyToOpenSubjectAsk(ctx context.Context, tx *sql.Tx, open AskRecord, spec AskSpec, pushSource string, now, asserted time.Time) (AskResult, bool, error) {
	n, err := notificationByIDTx(ctx, tx, open.NotificationID)
	if err != nil {
		return AskResult{}, retryableSubjectError(err), err
	}
	if lastAsserted, parseErr := time.Parse(time.RFC3339Nano, open.LastAssertedAt); parseErr == nil && asserted.Before(lastAsserted) {
		// A re-send the producer dated before its latest confirmation arrived
		// late; it must not roll the decision back. A request with no
		// assertion time is dated by the Hub, whose clock can step back: it
		// follows the confirmation it arrived after, so it is never late.
		if !spec.AssertedAt.IsZero() {
			return AskResult{Ask: open, Notification: n, Outcome: AskReasserted}, false, nil
		}
		asserted = lastAsserted
	}
	sameMenu := sameSubjectMenu(open, n, spec)
	if open.Source == nativeConsentSource && open.SourceEventType == nativeConsentDecisionType &&
		(!sameMenu || open.ContextURL != spec.ContextURL || open.Correlation["authorization_id"] != spec.Correlation["authorization_id"] ||
			(spec.DeadlineSpecified && open.Deadline != storedTime(spec.Deadline))) {
		return AskResult{}, false, fmt.Errorf("%w: a native consent revision must preserve the original request", ErrAskIdentityConflict)
	}
	if !sameMenu {
		if spec.RetainDefault {
			return AskResult{}, false, fmt.Errorf("%w: retaining a default requires the same answer terms", ErrAskIdentityConflict)
		}
		return s.createSubjectAsk(ctx, tx, &open, spec, pushSource, now, asserted, AskReplaced)
	}
	// An explicit deadline from the producer applies; without one the ask keeps
	// its own, and an escalated ask owns its deadline outright.
	deadline := open.Deadline
	if spec.DeadlineSpecified && open.State == AskPending {
		deadline = storedTime(spec.Deadline)
	}
	outcome := AskReasserted
	switch {
	case sameSubjectContent(open, n, spec) && spec.ContextResponse != "":
		// The request changes no term, only answers the operator's question: the
		// ask is re-asserted and the questions are marked answered.
		outcome = AskUpdated
		if err = reassertSubjectAskTx(ctx, tx, open, spec, deadline, now, asserted); err == nil {
			err = addressContextRequestsTx(ctx, tx, open.ID, open.RevisionCount, spec.ContextResponse, storedTime(now))
		}
	case sameSubjectContent(open, n, spec):
		err = reassertSubjectAskTx(ctx, tx, open, spec, deadline, now, asserted)
	default:
		outcome = AskUpdated
		err = updateSubjectAskTx(ctx, tx, open, n, spec, deadline, now, asserted)
	}
	// A sender the request names renames the ask; one it leaves out keeps it.
	renamed := err == nil && spec.Sender != "" && spec.Sender != open.Sender
	if renamed {
		_, err = tx.ExecContext(ctx, `UPDATE asks SET sender = ? WHERE id = ? AND state IN ('pending','escalated')`, spec.Sender, open.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return AskResult{}, retryableSubjectError(err), err
	}
	if outcome == AskUpdated || renamed {
		s.askChanges.notify()
	}
	record, err := s.GetAsk(ctx, open.ID)
	if err != nil {
		return AskResult{}, false, err
	}
	// The updated text is on the notification, which the result reports.
	current, _, err := s.Get(ctx, n.ID)
	return AskResult{Ask: record, Notification: current, Outcome: outcome}, false, err
}

// reassertSubjectAskTx records that the producer still needs an unchanged
// decision (and any explicit new deadline). Nothing is delivered.
func reassertSubjectAskTx(ctx context.Context, tx dbTx, open AskRecord, spec AskSpec, deadline string, now, asserted time.Time) error {
	if err := retireEventIDTx(ctx, tx, open, spec.IdempotencyKey, storedTime(now)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE asks SET last_asserted_at=?, reassert_within_seconds=?, requester_ref=?, current_event_id=?, deadline=? WHERE id=? AND state IN ('pending','escalated')`,
		subjectTime(asserted), int(spec.ReassertWithin/time.Second), spec.IdempotencyKey, spec.IdempotencyKey, deadline, open.ID)
	return err
}

// retireEventIDTx moves the ask's requester_ref to the latest revision's event
// id: the previous id stays matchable (redeliveries, withdrawals) in
// ask_event_ids, bounded to the newest maxRetainedEventIDs.
func retireEventIDTx(ctx context.Context, tx dbTx, open AskRecord, latest, nowText string) error {
	if latest == open.RequesterRef {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ask_event_ids (ask_id, event_id, retired_at) VALUES (?, ?, ?)`, open.ID, open.RequesterRef, nowText); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM ask_event_ids WHERE ask_id = ? AND rowid NOT IN (SELECT rowid FROM ask_event_ids WHERE ask_id = ? ORDER BY rowid DESC LIMIT ?)`, open.ID, open.ID, maxRetainedEventIDs)
	return err
}

// updateSubjectAskTx makes the request the ask's new revision: the previous
// revision is kept, the ask takes the new text, correlation and deadline, and
// the notification the inbox shows takes the new title and body. The
// notification is never re-dispatched, so there is no new push.
func updateSubjectAskTx(ctx context.Context, tx *sql.Tx, open AskRecord, n Notification, spec AskSpec, deadline string, now, asserted time.Time) error {
	nowText := storedTime(now)
	explainerChanged := !sameSubjectTemplate(open, spec)
	if !explainerChanged && open.AttachmentsDigest != attachmentDigest(spec.Attachments) {
		before, err := loadAttachmentsFrom(ctx, tx, open.ID)
		if err != nil {
			return err
		}
		explainerChanged = explainerHash(before) != explainerHash(spec.Attachments)
	}
	changes := presentationChangeLabels(open, spec.DecisionKind, spec.DecisionFamily, spec.DecisionCause, explainerChanged)
	if err := insertRevisionTx(ctx, tx, open, n, nowText, changes); err != nil {
		return err
	}
	if err := retireEventIDTx(ctx, tx, open, spec.IdempotencyKey, nowText); err != nil {
		return err
	}
	enc, err := encodeAskRow(spec)
	if err != nil {
		return err
	}
	templateData, _ := json.Marshal(spec.TemplateData)
	if _, err := tx.ExecContext(ctx, `UPDATE asks SET question=?, recommendation_reason=?, context_url=?, big_picture=?, technical_details=?, options_json=?, questions_json=?, accepts_context_requests=?, correlation_json=?, packet=?, deadline=?, kind=?, template_name=?, template_data_json=?, decision_family=?, decision_cause=?, decision_kind=?, answer_window=?, quality_grade='', quality_report='', revision_count=revision_count+1, requester_ref=?, current_event_id=?, last_asserted_at=?, reassert_within_seconds=?, updated_at=? WHERE id=? AND state IN ('pending','escalated')`,
		spec.Question, strings.TrimSpace(spec.RecommendationReason), strings.TrimSpace(spec.ContextURL), spec.BigPicture, spec.TechnicalDetails, enc.options, enc.questions, dbvalue.BoolInt(spec.AcceptsContextRequests), enc.correlation, spec.Packet, deadline, spec.Kind, spec.TemplateName, string(templateData), spec.DecisionFamily, spec.DecisionCause, spec.DecisionKind, effectiveAnswerWindow(spec.AnswerWindow, spec.ProviderDecisionContext), spec.IdempotencyKey, spec.IdempotencyKey, subjectTime(asserted), int(spec.ReassertWithin/time.Second), nowText, open.ID); err != nil {
		return err
	}
	// The revision answers every context request still open.
	if err := addressContextRequestsTx(ctx, tx, open.ID, open.RevisionCount+1, spec.ContextResponse, nowText); err != nil {
		return err
	}
	if err := replaceAttachmentsTx(ctx, tx, open.ID, spec.Attachments); err != nil {
		return err
	}
	body := spec.Body
	if body == renderAskBody(spec) {
		// A generated body names the deadline, which is the ask's, not the
		// request's, when the request gave none.
		effective := spec
		if parsed, parseErr := time.Parse(time.RFC3339Nano, deadline); parseErr == nil {
			effective.Deadline = parsed
		}
		body = renderAskBody(effective)
	}
	_, err = tx.ExecContext(ctx, `UPDATE notifications SET title=?, body=?, updated_at=? WHERE id=?`, spec.Title, body, nowText, n.ID)
	return err
}

// insertRevisionTx keeps the content an in-place update is about to replace.
func insertRevisionTx(ctx context.Context, tx dbTx, open AskRecord, n Notification, now string, changes []string) error {
	eventID := open.CurrentEventID
	if eventID == "" {
		eventID = open.RequesterRef
	}
	optionsJSON, _ := json.Marshal(open.Options)
	correlationJSON := ""
	if len(open.Correlation) > 0 {
		encoded, _ := json.Marshal(open.Correlation)
		correlationJSON = string(encoded)
	}
	revision := open.RevisionCount + 1
	var presentationJSON string
	if len(changes) > 0 {
		encoded, _ := json.Marshal(changes)
		presentationJSON = string(encoded)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ask_revisions (ask_id, revision, event_id, title, question, recommendation_reason, context_url, big_picture, technical_details, options_json, correlation_json, deadline, revised_at, presentation_changes_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		open.ID, revision, eventID, n.Title, open.Question, open.RecommendationReason, open.ContextURL, open.BigPicture, open.TechnicalDetails, string(optionsJSON), correlationJSON, open.Deadline, now, presentationJSON); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM ask_revisions WHERE ask_id = ? AND revision <= ?`, open.ID, revision-maxRetainedRevisions)
	return err
}

// ListAskRevisions returns the earlier versions of an updated ask, newest first.
func (s *Service) ListAskRevisions(ctx context.Context, askID string) ([]AskRevision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT revision, event_id, title, question, recommendation_reason, context_url, big_picture, technical_details, options_json, correlation_json, deadline, revised_at, presentation_changes_json FROM ask_revisions WHERE ask_id = ? ORDER BY revision DESC`, strings.TrimSpace(askID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AskRevision
	for rows.Next() {
		var item AskRevision
		var optionsJSON, correlationJSON, presentationJSON string
		if err := rows.Scan(&item.Revision, &item.EventID, &item.Title, &item.Question, &item.RecommendationReason, &item.ContextURL, &item.BigPicture, &item.TechnicalDetails, &optionsJSON, &correlationJSON, &item.Deadline, &item.RevisedAt, &presentationJSON); err != nil {
			return nil, err
		}
		if strings.TrimSpace(optionsJSON) != "" {
			_ = json.Unmarshal([]byte(optionsJSON), &item.Options)
		}
		if strings.TrimSpace(correlationJSON) != "" {
			_ = json.Unmarshal([]byte(correlationJSON), &item.Correlation)
		}
		_ = json.Unmarshal([]byte(presentationJSON), &item.PresentationChanges)
		out = append(out, item)
	}
	return out, rows.Err()
}

// SubjectWithdrawal closes the open decision of a producer. It names the
// decision by SubjectKey or RequesterRef (an event id of any revision).
type SubjectWithdrawal struct {
	Source          string
	SourceEventType string
	SubjectKey      string
	RequesterRef    string
	// Reason is shown to the operator on the closed decision.
	Reason string
	// AssertedAt is when the producer saw the decision was no longer needed;
	// zero means now.
	AssertedAt time.Time
}

const maxWithdrawalReasonBytes = operatordecision.MaxWithdrawalReason

// normalized returns the withdrawal with trimmed fields, or an
// ErrInvalidArgument naming what is wrong with it.
func (in SubjectWithdrawal) normalized() (SubjectWithdrawal, error) {
	in.Source = strings.TrimSpace(in.Source)
	in.SourceEventType = strings.TrimSpace(in.SourceEventType)
	in.SubjectKey = strings.TrimSpace(in.SubjectKey)
	in.RequesterRef = strings.TrimSpace(in.RequesterRef)
	in.Reason = strings.TrimSpace(in.Reason)
	switch {
	case in.Source == "" || !strings.HasSuffix(in.SourceEventType, operatordecision.DecisionRequestedSuffix):
		return in, fmt.Errorf("%w: a withdrawal needs its source and the request event type it closes", ErrInvalidArgument)
	case in.SubjectKey == "" && in.RequesterRef == "":
		return in, fmt.Errorf("%w: a withdrawal needs a subject_key or a requester_ref", ErrInvalidArgument)
	case in.SubjectKey != "" && !operatordecision.SubjectKeyRule.MatchString(in.SubjectKey):
		return in, fmt.Errorf("%w: subject_key is invalid", ErrInvalidArgument)
	case len(in.RequesterRef) > 128:
		return in, fmt.Errorf("%w: requester_ref exceeds 128 bytes", ErrInvalidArgument)
	case in.Reason == "" || !utf8.ValidString(in.Reason) || len(in.Reason) > maxWithdrawalReasonBytes:
		return in, fmt.Errorf("%w: a withdrawal reason of 1-%d bytes is required", ErrInvalidArgument, maxWithdrawalReasonBytes)
	}
	return in, nil
}

// WithdrawDecisionSubject closes the producer's own open decision with the
// producer's reason. It is not an answer: no answers row is written, and a
// decision that is not open keeps its outcome. A withdrawal that names a
// subject is remembered, so a request asserted before it is ignored; one that
// names an event id no ask has seen yet is remembered by that id.
//
// It reports whether an open decision was closed.
func (s *Service) WithdrawDecisionSubject(ctx context.Context, in SubjectWithdrawal) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("ask service is unavailable")
	}
	in, err := in.normalized()
	if err != nil {
		return false, err
	}
	now := s.clock.Now().UTC()
	in.AssertedAt = assertedTime(in.AssertedAt, now)
	nowText := storedTime(now)

	return retrySubject(ctx, func() (bool, bool, error) {
		changed, err := s.withdrawSubjectOnce(ctx, in, nowText)
		return changed, retryableSubjectError(err), err
	})
}

// withdrawalTargetTx finds the ask a withdrawal names: the open ask of the
// subject, else the ask any of whose revisions an event id opened. A replaced
// decision's successor carries the situation forward, so a producer closing by
// the id it first used closes what replaced it.
func withdrawalTargetTx(ctx context.Context, tx dbTx, in SubjectWithdrawal) (AskRecord, bool, error) {
	if in.SubjectKey != "" {
		ask, err := openSubjectAskTx(ctx, tx, in.Source, in.SourceEventType, in.SubjectKey)
		if err == nil {
			return ask, true, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return AskRecord{}, false, err
		}
	}
	if in.RequesterRef == "" {
		return AskRecord{}, false, nil
	}
	target, err := askByEventIDTx(ctx, tx, in.Source, in.SourceEventType, in.RequesterRef)
	if errors.Is(err, ErrNotFound) {
		return AskRecord{}, false, nil
	}
	if err != nil {
		return AskRecord{}, false, err
	}
	for hops := 0; target.SupersededByAskID != "" && hops < 10; hops++ {
		next, err := scanAsk(tx.QueryRowContext(ctx, askSelect+` WHERE a.id = ?`, target.SupersededByAskID))
		if errors.Is(err, ErrNotFound) {
			break
		}
		if err != nil {
			return AskRecord{}, false, err
		}
		target = next
	}
	return target, true, nil
}

// rememberSubjectWithdrawalTx keeps the latest withdrawal a producer asserted
// for a subject; a request asserted earlier is stale.
func rememberSubjectWithdrawalTx(ctx context.Context, tx dbTx, in SubjectWithdrawal, subject, nowText string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO decision_subject_withdrawals (source, source_event_type, subject_key, asserted_at, reason, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(source, source_event_type, subject_key) DO UPDATE SET
		  reason = CASE WHEN excluded.asserted_at > decision_subject_withdrawals.asserted_at THEN excluded.reason ELSE decision_subject_withdrawals.reason END,
		  asserted_at = CASE WHEN excluded.asserted_at > decision_subject_withdrawals.asserted_at THEN excluded.asserted_at ELSE decision_subject_withdrawals.asserted_at END,
		  updated_at = excluded.updated_at`,
		in.Source, in.SourceEventType, subject, subjectTime(in.AssertedAt), in.Reason, nowText)
	return err
}

// rememberWithdrawnRequestTx records that the request an event id names was
// withdrawn before it arrived, so its delivery creates nothing.
func rememberWithdrawnRequestTx(ctx context.Context, tx dbTx, in SubjectWithdrawal, nowText string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO decision_request_lifecycle (source, requester_ref, source_event_type, state, reason, created_at, updated_at) VALUES (?, ?, ?, 'withdrawn', ?, ?, ?) ON CONFLICT(source, requester_ref) DO NOTHING`, in.Source, in.RequesterRef, in.SourceEventType, in.Reason, nowText, nowText); err != nil {
		return err
	}
	var lifecycleType string
	if err := tx.QueryRowContext(ctx, `SELECT source_event_type FROM decision_request_lifecycle WHERE source=? AND requester_ref=?`, in.Source, in.RequesterRef).Scan(&lifecycleType); err != nil {
		return err
	}
	if lifecycleType != in.SourceEventType {
		return ErrAskIdentityConflict
	}
	return nil
}

func (s *Service) withdrawSubjectOnce(ctx context.Context, in SubjectWithdrawal, nowText string) (bool, error) {
	tx, err := s.beginWriteTx(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	target, found, err := withdrawalTargetTx(ctx, tx, in)
	if err != nil {
		return false, err
	}
	// A confirmation the producer made after this withdrawal was asserted (the
	// events arrived out of order) keeps the decision open.
	if found && target.Open() {
		if lastAsserted, parseErr := time.Parse(time.RFC3339Nano, target.LastAssertedAt); parseErr == nil && in.AssertedAt.Before(lastAsserted) {
			return false, tx.Commit()
		}
	}
	subject := in.SubjectKey
	if subject == "" && found {
		subject = target.SubjectKey
	}
	if subject != "" {
		if err := rememberSubjectWithdrawalTx(ctx, tx, in, subject, nowText); err != nil {
			return false, err
		}
	}
	if !found && in.RequesterRef != "" {
		if err := rememberWithdrawnRequestTx(ctx, tx, in, nowText); err != nil {
			return false, err
		}
	}
	if !found || !target.Open() {
		// Nothing to close, or an answered, defaulted, expired, dismissed or
		// already withdrawn decision whose outcome stands.
		return false, tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE asks SET state='withdrawn', reason=?, resolved_at=?, resolution_published_at='', updated_at=? WHERE id=? AND state IN ('pending','escalated')`, in.Reason, nowText, nowText, target.ID)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if changed == 1 {
		s.kickResolutions(ctx)
		return true, nil
	}
	return false, nil
}

// WithdrawDirectSubject closes the open direct ask for a subject key, the way
// WithdrawAsk closes one by id. Naming the key is a capability for a
// reader of the same owner (AskAudience.HoldsKey), so a reader outside the ask's
// audience that does not hold it is told the key has no ask. source is the source
// the requester's asks are stored under (identity.Producer.AskSource). A subject whose
// latest ask is already withdrawn returns it; one with no ask is not found.
func (s *Service) WithdrawDirectSubject(ctx context.Context, source, subject, reason string, audience AskAudience) (AskRecord, error) {
	source = strings.TrimSpace(source)
	subject = strings.TrimSpace(subject)
	reason = strings.TrimSpace(reason)
	if source == "" || !operatordecision.SubjectKeyRule.MatchString(subject) {
		return AskRecord{}, fmt.Errorf("%w: subject_key is invalid", ErrInvalidArgument)
	}
	if reason == "" || len(reason) > 2_000 {
		return AskRecord{}, fmt.Errorf("%w: a withdrawal reason of 1-2000 bytes is required", ErrInvalidArgument)
	}
	return retrySubject(ctx, func() (AskRecord, bool, error) {
		record, err := s.withdrawDirectSubjectOnce(ctx, source, subject, reason, audience)
		return record, retryableSubjectError(err), err
	})
}

func (s *Service) withdrawDirectSubjectOnce(ctx context.Context, source, subject, reason string, audience AskAudience) (AskRecord, error) {
	now := s.clock.Now().UTC()
	nowText := storedTime(now)
	tx, err := s.beginWriteTx(ctx)
	if err != nil {
		return AskRecord{}, err
	}
	defer tx.Rollback()
	open, err := openSubjectAskTx(ctx, tx, source, "", subject)
	if errors.Is(err, ErrNotFound) {
		last, lastErr := latestSubjectAskTx(ctx, tx, source, "", subject)
		if lastErr != nil {
			return AskRecord{}, lastErr
		}
		if !audience.SeesByKey(last) {
			return AskRecord{}, ErrNotFound
		}
		if last.State == AskWithdrawn {
			return last, nil
		}
		return AskRecord{}, fmt.Errorf("%w: ask is already %s", ErrAskResolved, last.State)
	}
	if err != nil {
		return AskRecord{}, err
	}
	if !audience.SeesByKey(open) {
		return AskRecord{}, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO decision_subject_withdrawals (source, source_event_type, subject_key, asserted_at, reason, updated_at) VALUES (?, '', ?, ?, ?, ?)
		ON CONFLICT(source, source_event_type, subject_key) DO UPDATE SET asserted_at = excluded.asserted_at, reason = excluded.reason, updated_at = excluded.updated_at`,
		source, subject, subjectTime(now), reason, nowText); err != nil {
		return AskRecord{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE asks SET state='withdrawn', reason=?, resolved_at=?, resolution_published_at='', updated_at=? WHERE id=? AND state IN ('pending','escalated')`, reason, nowText, nowText, open.ID)
	if err != nil {
		return AskRecord{}, err
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return AskRecord{}, fmt.Errorf("%w: ask changed while withdrawing", ErrAskResolved)
	}
	if err := tx.Commit(); err != nil {
		return AskRecord{}, err
	}
	s.kickResolutions(ctx)
	return s.GetAsk(ctx, open.ID)
}

// closeLapsedSubjects closes every open ask whose producer promised to
// re-send it (reassert_within_seconds) and has not for that long.
func (s *Service) closeLapsedSubjects(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id, source, last_asserted_at, created_at, reassert_within_seconds FROM asks WHERE state IN ('pending','escalated') AND reassert_within_seconds > 0`)
	if err != nil {
		return err
	}
	type lapsed struct {
		id, source, assertedAt string
		since                  time.Time
	}
	now := s.clock.Now().UTC()
	var due []lapsed
	for rows.Next() {
		var id, source, assertedAt, createdAt string
		var window int
		if err := rows.Scan(&id, &source, &assertedAt, &createdAt, &window); err != nil {
			rows.Close()
			return err
		}
		since, parseErr := time.Parse(time.RFC3339Nano, assertedAt)
		if parseErr != nil {
			if since, parseErr = time.Parse(time.RFC3339Nano, createdAt); parseErr != nil {
				continue
			}
		}
		if now.Sub(since) >= time.Duration(window)*time.Second {
			due = append(due, lapsed{id: id, source: source, assertedAt: assertedAt, since: since})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	nowText := storedTime(now)
	for _, item := range due {
		reason := fmt.Sprintf("No longer confirmed by %s since %s", item.source, item.since.UTC().Format("Jan 2 15:04 MST"))
		// last_asserted_at is part of the guard: a re-send that lands while the
		// sweep runs keeps the decision open.
		result, err := s.db.ExecContext(ctx, `UPDATE asks SET state='withdrawn', reason=?, resolved_at=?, resolution_published_at='', updated_at=? WHERE id=? AND state IN ('pending','escalated') AND last_asserted_at=?`, reason, nowText, nowText, item.id, item.assertedAt)
		if err != nil {
			return err
		}
		if changed, _ := result.RowsAffected(); changed == 1 {
			s.kickResolutions(ctx)
		}
	}
	return nil
}
