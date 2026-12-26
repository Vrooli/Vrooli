package emailevents

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Event struct {
	Event       string            `json:"event"`
	Timestamp   int64             `json:"timestamp"`
	Email       string            `json:"email"`
	SGEventID   string            `json:"sg_event_id"`
	SGMessageID string            `json:"sg_message_id"`
	Response    string            `json:"response"`
	Reason      string            `json:"reason"`
	Status      string            `json:"status"`
	RequestID   string            `json:"lpbs_sign_in_request_id,omitempty"`
	CustomArgs  map[string]string `json:"custom_args"`
}

type Status struct {
	Provider, Delivery, Reason string
	Terminal                   bool
}

func MapStatus(event Event) Status {
	switch strings.ToLower(strings.TrimSpace(event.Event)) {
	case "delivered":
		return Status{"delivered", "delivered", "", true}
	case "bounce":
		return Status{"bounce", "rejected", bounceReason(event), true}
	case "dropped":
		return Status{"dropped", "rejected", "other", true}
	case "spamreport":
		return Status{"spamreport", "rejected", "spam", true}
	case "deferred":
		return Status{"deferred", "deferred", "other", false}
	case "processed":
		return Status{"processed", "pending", "", false}
	default:
		return Status{Provider: strings.ToLower(strings.TrimSpace(event.Event)), Delivery: "pending"}
	}
}

func bounceReason(event Event) string {
	code := strings.TrimSpace(event.Status)
	if len(code) >= 3 {
		switch code[:3] {
		case "550", "551", "553":
			return "invalid"
		case "552":
			return "mailbox_unavailable"
		case "421", "450", "451", "452":
			return "blocked"
		}
	}
	response := strings.ToLower(event.Response + " " + event.Reason)
	if strings.Contains(response, "spam") || strings.Contains(response, "blocked") {
		return "blocked"
	}
	if strings.Contains(response, "mailbox") || strings.Contains(response, "over quota") {
		return "mailbox_unavailable"
	}
	if strings.Contains(response, "invalid") || strings.Contains(response, "unknown user") {
		return "invalid"
	}
	return "other"
}

type Store interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}
type Repository struct{ DB Store }

// Correlate only canonical request IDs. Older senders put a dedupe key
// here, which is neither a UUID nor safe to retain as provider metadata.
func (e Event) requestID() string {
	id := strings.TrimSpace(e.RequestID)
	nested := strings.TrimSpace(e.CustomArgs["lpbs_sign_in_request_id"])
	if id == "" {
		id = nested
	} else if nested != "" && id != nested {
		return ""
	}
	value, err := uuid.Parse(id)
	if err != nil || value == uuid.Nil {
		return ""
	}
	return value.String()
}

func (r *Repository) Record(ctx context.Context, event Event, receivedAt time.Time) (bool, error) {
	if r == nil || r.DB == nil {
		return false, fmt.Errorf("email event store is unavailable")
	}
	event.SGEventID = strings.TrimSpace(event.SGEventID)
	if event.SGEventID == "" {
		return false, nil
	}
	status := MapStatus(event)
	requestID := event.requestID()
	recipient := strings.ToLower(strings.TrimSpace(event.Email))
	messageID := strings.TrimSpace(event.SGMessageID)
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Never commit a dedupe receipt without its dependent writes. Raw custom
	// arguments are unnecessary once the typed request ID has been extracted.
	result, err := tx.ExecContext(ctx, `INSERT INTO auth_email_events
 (sg_event_id,sg_message_id,sign_in_request_id,event,event_name,reason_class,occurred_at,event_timestamp,email,provider_status,received_at)
 VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$4,$5,to_timestamp($6),to_timestamp($6),$7,$8,$9)
 ON CONFLICT (sg_event_id) DO NOTHING`, event.SGEventID, messageID, requestID, event.Event, status.Reason, event.Timestamp, recipient, status.Provider, receivedAt.UTC())
	if err != nil {
		return false, fmt.Errorf("record email event: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if recipient != "" && (status.Terminal || status.Provider == "processed" || status.Provider == "deferred") {
		if err := project(ctx, tx, requestID, messageID, recipient, status, event.Timestamp); err != nil {
			return false, err
		}
	}
	if recipient != "" && status.Terminal && status.Delivery == "rejected" {
		_, err = tx.ExecContext(ctx, `INSERT INTO email_suppressions (recipient, reason, source_event_id) VALUES ($1,$2,$3)
 ON CONFLICT (recipient) DO UPDATE SET reason=EXCLUDED.reason, source_event_id=EXCLUDED.source_event_id, suppressed_at=NOW()
 WHERE email_suppressions.reason IS DISTINCT FROM 'spam'`, recipient, status.Reason, event.SGEventID)
		if err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// A signed delivery event proves submission, including when the final
// recipient rejected delivery. Leave uncertain attempts on other providers
// untouched. Lock in the same order as the worker (outbox, attempt, token).
func project(ctx context.Context, tx *sql.Tx, requestID, messageID, recipient string, status Status, stamp int64) error {
	if requestID == "" && messageID == "" {
		return nil
	}
	if requestID != "" && messageID != "" {
		_, err := tx.ExecContext(ctx, `WITH confirmed AS (
 UPDATE email_outbox o SET status='accepted',provider_message_id=$2,accepted_at=to_timestamp($4),settled_at=NOW(),
 updated_at=NOW(),lease_expires_at=NULL,last_error=NULL
 WHERE o.provider_id='sendgrid' AND o.status IN ('claimed','unknown')
 AND o.template_ref='auth.sign-in' AND o.template_data->>'auth_token_id'=$1 AND lower(o.recipient)=$3
 AND (o.provider_message_id IS NULL OR split_part(o.provider_message_id,'.',1)=split_part($2,'.',1))
 AND EXISTS (SELECT 1 FROM email_attempts a WHERE a.outbox_id=o.id AND a.provider_id=o.provider_id
 AND a.attempt_number=o.attempts AND a.outcome IN ('in_flight','unknown'))
 RETURNING o.id,o.attempts,o.provider_id)
 UPDATE email_attempts a SET outcome='accepted',finished_at=NOW(),provider_message_id=$2,diagnostic_code=NULL
 FROM confirmed c WHERE a.outbox_id=c.id AND a.attempt_number=c.attempts AND a.provider_id=c.provider_id`, requestID, messageID, recipient, stamp)
		if err != nil {
			return err
		}
	}
	// Complaints and negative terminal outcomes dominate older or weaker
	// updates. A delayed processed event cannot reverse delivery.
	_, err := tx.ExecContext(ctx, `UPDATE auth_tokens SET provider_status=$1,provider_status_at=to_timestamp($2),
 provider_reason_class=$3,delivery_status=$4,provider='sendgrid',
 provider_message_id=COALESCE(NULLIF(provider_message_id,''),NULLIF($6,''))
 WHERE lower(email)=$7 AND token_type='magic_link' AND (provider IS NULL OR provider='sendgrid')
 AND (($5<>'' AND id=NULLIF($5,'')::uuid) OR ($5='' AND $6<>'' AND split_part(provider_message_id,'.',1)=split_part($6,'.',1)))
 AND (NULLIF(provider_message_id,'') IS NULL OR $6='' OR split_part(provider_message_id,'.',1)=split_part($6,'.',1))
 AND NOT EXISTS (SELECT 1 FROM email_outbox o WHERE o.template_ref='auth.sign-in'
 AND o.template_data->>'auth_token_id'=auth_tokens.id::text AND o.provider_id IS DISTINCT FROM 'sendgrid')
 AND (provider_status IS NULL OR
 ($1='spamreport' AND provider_status<>'spamreport') OR
 ($1 IN ('bounce','dropped') AND provider_status NOT IN ('bounce','dropped','spamreport')) OR
 ($1='delivered' AND provider_status NOT IN ('delivered','bounce','dropped','spamreport')) OR
 (provider_status NOT IN ('delivered','bounce','dropped','spamreport') AND provider_status_at<=to_timestamp($2)))`,
		status.Provider, stamp, status.Reason, status.Delivery, requestID, messageID, recipient)
	return err
}
