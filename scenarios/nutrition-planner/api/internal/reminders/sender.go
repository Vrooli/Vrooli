package reminders

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/eventbus"
)

//go:embed schema.sql
var schemaSQL string

// Schema returns the reminder tables.
func Schema() string { return schemaSQL }

const (
	// A reminder first seen later than this after its time is skipped: a
	// stale "time to cook" helps nobody.
	MaxAge = 30 * time.Minute
	// Receipts older than this can no longer block a duplicate.
	receiptRetention = 7 * 24 * time.Hour
	errorTextLimit   = 300
)

// SQLExecutor is the subset of the scenario database the store needs.
type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Publisher is the Vrooli Events client seam.
type Publisher interface {
	PublishDomainEvent(ctx context.Context, event eventbus.DomainEvent) error
}

// DeliveryState summarizes whether reminders are reaching Notification Hub.
type DeliveryState string

const (
	DeliveryNotTried    DeliveryState = "not_tried"
	DeliveryReady       DeliveryState = "ready"
	DeliveryRefused     DeliveryState = "refused"
	DeliveryUnreachable DeliveryState = "unreachable"
)

// Delivery is the last outcome of sending a reminder.
type Delivery struct {
	State         DeliveryState
	LastSentAt    time.Time
	LastAttemptAt time.Time
	LastError     string
}

// Store keeps preferences, send receipts and the delivery outcome.
type Store struct{ db SQLExecutor }

func NewStore(db SQLExecutor) Store { return Store{db: db} }

// Preferences returns every category's preference, defaults filled in.
func (s Store) Preferences(ctx context.Context, workspaceID string) (map[string]Preference, error) {
	result := Defaults()
	rows, err := s.db.QueryContext(ctx, `SELECT category,enabled,lead_minutes FROM meal_reminder_preferences WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pref Preference
		if err := rows.Scan(&pref.Key, &pref.Enabled, &pref.LeadMinutes); err != nil {
			return nil, err
		}
		if _, ok := CategoryByKey(pref.Key); ok {
			result[pref.Key] = pref
		}
	}
	return result, rows.Err()
}

// ErrInvalidPreference rejects an unknown category or lead time.
var ErrInvalidPreference = errors.New("reminder category must be a declared key and lead time between 0 and 240 minutes")

// SavePreferences stores the given categories; others keep their values.
func (s Store) SavePreferences(ctx context.Context, workspaceID string, prefs []Preference) error {
	for _, pref := range prefs {
		if _, ok := CategoryByKey(pref.Key); !ok || pref.LeadMinutes < 0 || pref.LeadMinutes > MaxLeadMinutes {
			return ErrInvalidPreference
		}
	}
	for _, pref := range prefs {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO meal_reminder_preferences(workspace_id,category,enabled,lead_minutes) VALUES (?,?,?,?)
			ON CONFLICT(workspace_id,category) DO UPDATE SET enabled=excluded.enabled, lead_minutes=excluded.lead_minutes`,
			workspaceID, pref.Key, pref.Enabled, pref.LeadMinutes); err != nil {
			return err
		}
	}
	return nil
}

// Delivery reads the last send outcome.
func (s Store) Delivery(ctx context.Context, workspaceID string) (Delivery, error) {
	result := Delivery{State: DeliveryNotTried}
	var state, sent, attempted string
	err := s.db.QueryRowContext(ctx, `SELECT state,last_sent_at,last_attempt_at,last_error FROM meal_reminder_delivery WHERE workspace_id=?`,
		workspaceID).Scan(&state, &sent, &attempted, &result.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.State = DeliveryState(state)
	result.LastSentAt, _ = time.Parse(time.RFC3339Nano, sent)
	result.LastAttemptAt, _ = time.Parse(time.RFC3339Nano, attempted)
	return result, nil
}

func (s Store) recordAttempt(ctx context.Context, workspaceID string, state DeliveryState, failure error, now time.Time) error {
	text, sent := "", ""
	if failure != nil {
		text = strings.Join(strings.Fields(failure.Error()), " ")
		if len(text) > errorTextLimit {
			text = text[:errorTextLimit] + "…"
		}
	} else {
		sent = stamp(now)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO meal_reminder_delivery(workspace_id,state,last_sent_at,last_attempt_at,last_error) VALUES (?,?,?,?,?)
		ON CONFLICT(workspace_id) DO UPDATE SET state=excluded.state, last_attempt_at=excluded.last_attempt_at, last_error=excluded.last_error,
		last_sent_at=CASE WHEN excluded.last_sent_at<>'' THEN excluded.last_sent_at ELSE meal_reminder_delivery.last_sent_at END`,
		workspaceID, string(state), sent, stamp(now), text)
	return err
}

// claim records that a reminder was sent. Only the first claim wins.
func (s Store) claim(ctx context.Context, workspaceID, subject string, now time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO meal_reminder_receipts(subject,workspace_id,created_at) VALUES (?,?,?) ON CONFLICT(subject) DO NOTHING`,
		subject, workspaceID, stamp(now))
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}

func (s Store) release(ctx context.Context, subject string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM meal_reminder_receipts WHERE subject=?`, subject)
	return err
}

func (s Store) prune(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM meal_reminder_receipts WHERE created_at < ?`, stamp(now.Add(-receiptRetention)))
	return err
}

// Sender publishes due reminders once each.
type Sender struct {
	Store     Store
	Publisher Publisher
}

// Send publishes every reminder whose time has come within MaxAge and that
// was not sent before. A failed publish releases its claim for the next
// pass; the stable event id lets Vrooli Events drop a duplicate if the
// publish actually landed. The outcome is recorded for Settings.
func (s Sender) Send(ctx context.Context, workspaceID string, due []Due, now time.Time) (int, error) {
	if err := s.Store.prune(ctx, now); err != nil {
		return 0, err
	}
	sent := 0
	for _, item := range due {
		if item.At.After(now) || now.Sub(item.At) > MaxAge {
			continue
		}
		if s.Publisher == nil || !enabled(s.Publisher) {
			return sent, s.Store.recordAttempt(ctx, workspaceID, DeliveryUnreachable, errors.New("the Vrooli Events service is not running or not discoverable"), now)
		}
		claimed, err := s.Store.claim(ctx, workspaceID, item.Subject, now)
		if err != nil {
			return sent, err
		}
		if !claimed {
			continue
		}
		if err := s.Publisher.PublishDomainEvent(ctx, event(item)); err != nil {
			if releaseErr := s.Store.release(ctx, item.Subject); releaseErr != nil {
				return sent, releaseErr
			}
			return sent, s.Store.recordAttempt(ctx, workspaceID, classify(err), err, now)
		}
		sent++
		if err := s.Store.recordAttempt(ctx, workspaceID, DeliveryReady, nil, now); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

func enabled(publisher Publisher) bool {
	if switchable, ok := publisher.(interface{ Enabled() bool }); ok {
		return switchable.Enabled()
	}
	return true
}

// classify separates a refused identity (the cross-app grant is missing)
// from an unreachable service.
func classify(err error) DeliveryState {
	text := err.Error()
	for _, refused := range []string{"401", "403", "Unauthorized", "Forbidden"} {
		if strings.Contains(text, refused) {
			return DeliveryRefused
		}
	}
	return DeliveryUnreachable
}

func event(item Due) eventbus.DomainEvent {
	payload := map[string]any{
		"title":       item.Title,
		"body":        item.Body,
		"category":    item.Category.Key,
		"urgency":     "normal",
		"sensitivity": "private",
		"dedupe_key":  item.Subject,
		"correlation": stringMap(item.Ref),
	}
	if item.URL != "" {
		payload["context_url"] = item.URL
	}
	return eventbus.DomainEvent{Source: Source, EventType: item.Category.EventType, Occurred: item.At.UTC(), Payload: payload}
}

func stringMap(values map[string]any) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = fmt.Sprint(value)
	}
	return result
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
