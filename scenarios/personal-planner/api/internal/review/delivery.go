package review

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/estimates"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

const (
	noticeAttempts = 6
	noticeLease    = 45 * time.Second
	noticeTimeout  = 12 * time.Second
)

// DeliverySetup describes whether this deployment has the sender credential.
type DeliverySetup string

const (
	DeliveryReady                DeliverySetup = "ready"
	DeliverySetupRequired        DeliverySetup = "setup_required"
	DeliveryAuthorityUnavailable DeliverySetup = "authority_unavailable"
)

// DeliveryState is whether reminders can reach the owner's phone through
// Notification Hub, in the order the checks apply.
type DeliveryState string

const (
	DeliveryStateNotLinked            DeliveryState = "not_linked"
	DeliveryStateNotConfigured        DeliveryState = "not_configured"
	DeliveryStateAuthorityUnavailable DeliveryState = "authority_unavailable"
	DeliveryStateSenderNotAuthorized  DeliveryState = "sender_not_authorized"
	DeliveryStateFailing              DeliveryState = "failing"
	DeliveryStateReady                DeliveryState = "ready"
)

// Delivery is the honest phone delivery state for Settings.
type Delivery struct {
	State DeliveryState
	// LastAcceptedAt is when the Hub last accepted a reminder; zero if never.
	LastAcceptedAt time.Time
	// PhoneAllowed is true when phone choices can be saved (a linked owner).
	PhoneAllowed bool
}

// ReadDelivery reports the delivery state. linked is whether the caller is
// the verified owner of a bound workspace; setup is nil when the deployment
// has no Planner link for notices.
func ReadDelivery(ctx context.Context, db SQLExecutor, setup func() DeliverySetup, linked bool) (Delivery, error) {
	delivery := Delivery{PhoneAllowed: linked}
	var accepted int64
	var failing bool
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT MAX(accepted_at) FROM reminder_delivery_jobs),0),
		COALESCE((SELECT state='unresolved' OR (state='pending' AND last_error<>'') FROM reminder_delivery_jobs
			WHERE state<>'expired' OR last_error<>'' ORDER BY rowid DESC LIMIT 1),0)`).Scan(&accepted, &failing)
	if err != nil {
		return Delivery{}, err
	}
	if accepted > 0 {
		delivery.LastAcceptedAt = time.Unix(accepted, 0).UTC()
	}
	switch {
	case !linked:
		delivery.State = DeliveryStateNotLinked
	case setup == nil:
		delivery.State = DeliveryStateNotConfigured
	default:
		switch setup() {
		case DeliveryAuthorityUnavailable:
			delivery.State = DeliveryStateAuthorityUnavailable
		case DeliverySetupRequired:
			delivery.State = DeliveryStateSenderNotAuthorized
		default:
			delivery.State = DeliveryStateReady
			if failing {
				delivery.State = DeliveryStateFailing
			}
		}
	}
	return delivery, nil
}

// AppRemindersCovered reports whether the Planner reminds the owner about
// time app asked for, so the app need not send its own reminder: phone
// delivery is ready and named, reminders are on, time apps ask for goes to
// the phone, and the owner has not muted app.
func AppRemindersCovered(ctx context.Context, db SQLExecutor, workspaceKey, app string, setup func() DeliverySetup) (bool, error) {
	if setup == nil || setup() != DeliveryReady {
		return false, nil
	}
	settings, err := ReadSettings(ctx, db)
	if err != nil || !settings.ToPhone(CategoryAppTime) || settings.AppMuted(app) {
		return false, err
	}
	recipient, err := readRecipient(ctx, db)
	if err != nil || recipient == "" || workspaceaccess.PartitionKey("bound", "", recipient) != workspaceKey {
		return false, err
	}
	delivery, err := ReadDelivery(ctx, db, setup, true)
	return err == nil && delivery.State == DeliveryStateReady, err
}

type NoticeSender interface {
	// Send may be repeated only with identical scope and notice ID. The owner
	// must commit and deduplicate the request before returning its acceptance ID.
	Send(context.Context, string, Notice) (string, error)
}

// Dispatcher sends the phone reminders of each workspace to Notification Hub.
type Dispatcher struct {
	Clock schedule.Clock
	Hub   NoticeSender
	Sources
}

// DueReminders lists the reminders due now for the owner, for the open app;
// workspaceKey only keeps their IDs equal to the phone notices'.
func DueReminders(ctx context.Context, db database.SQLTxExecutor, sources Sources, clock schedule.Clock, workspaceKey, owner string) ([]Notice, error) {
	settings, err := ReadSettings(ctx, db)
	if err != nil {
		return nil, err
	}
	location, err := workspace.ReadTimezone(ctx, db, owner)
	if err != nil {
		return nil, err
	}
	return dueNotices(ctx, db, sources, workspaceKey, owner, clock.Now().In(location), settings)
}

// phoneNotices are the due notices whose category goes to the phone.
func (d Dispatcher) phoneNotices(ctx context.Context, db database.SQLTxExecutor, workspaceKey, recipient string, now time.Time, settings Settings) ([]Notice, error) {
	due, err := dueNotices(ctx, db, d.Sources, workspaceKey, recipient, now, settings)
	if err != nil {
		return nil, err
	}
	out := due[:0]
	for _, notice := range due {
		if settings.ToPhone(notice.Category) {
			out = append(out, notice)
		}
	}
	return out, nil
}

func (d Dispatcher) Dispatch(ctx context.Context, db *database.RoutedDB, workspaceKey string) error {
	if database.IsTestMode(ctx) || d.Hub == nil {
		return nil
	}
	now := d.Clock.Now()
	if _, err := db.ExecContext(ctx, `UPDATE reminder_delivery_jobs
		SET state=CASE WHEN last_error<>'' OR lease_token<>'' THEN 'unresolved' ELSE 'expired' END,lease_until=0,lease_token=''
		WHERE state='pending' AND expires_at<=? AND lease_until<=?`, now.Unix(), now.Unix()); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM reminder_delivery_jobs WHERE expires_at < ?`, now.Add(-7*24*time.Hour).Unix()); err != nil {
		return err
	}
	settings, err := ReadSettings(ctx, db)
	if err != nil || !settings.AnyPhone() {
		return err
	}
	recipient, err := readRecipient(ctx, db)
	if err != nil || recipient == "" || workspaceaccess.PartitionKey("bound", "", recipient) != workspaceKey {
		return err
	}
	if d.Setup != nil && d.Setup() != DeliveryReady {
		return nil
	}
	// Workspace routing uses the partition key. Saved profiles and native
	// events use the canonical owner subject from this verified binding.
	location, err := workspace.ReadTimezone(ctx, db, recipient)
	if err != nil {
		return err
	}
	notices, err := d.phoneNotices(ctx, db, workspaceKey, recipient, now.In(location), settings)
	if err != nil {
		return err
	}
	// A bounded pass avoids head-of-line blocking when the optional owner is down.
	// Grouped daily facts and stable ordering keep large workspaces predictable.
	attempted := 0
	for _, notice := range notices {
		if attempted == 4 {
			break
		}
		claimed, err := d.dispatchNotice(ctx, db, workspaceKey, recipient, notice)
		if err != nil {
			return err
		}
		if claimed {
			attempted++
		}
	}
	return nil
}

func (d Dispatcher) dispatchNotice(ctx context.Context, db *database.RoutedDB, workspaceKey, recipient string, notice Notice) (bool, error) {
	now := d.Clock.Now()
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO reminder_delivery_jobs(id,kind,expires_at,next_attempt_at) VALUES (?,?,?,?)`,
		notice.ID, notice.Category, notice.ExpiresAt.Unix(), now.Unix()); err != nil {
		return false, err
	}

	lease := uuid.NewString()
	var attempts int
	var expiresUnix int64
	err := db.QueryRowContext(ctx, `UPDATE reminder_delivery_jobs
		SET lease_until=?,lease_token=?,attempts=attempts+1
		WHERE id=? AND state='pending' AND expires_at>? AND next_attempt_at<=? AND lease_until<=?
		RETURNING attempts,expires_at`, now.Add(noticeLease).Unix(), lease, notice.ID, now.Unix(), now.Unix(), now.Unix()).Scan(&attempts, &expiresUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	state, fault, hubID := "pending", "", ""
	settings, err := ReadSettings(ctx, db)
	if err != nil {
		return true, err
	}
	currentRecipient, err := readRecipient(ctx, db)
	if err != nil {
		return true, err
	}
	location, err := workspace.ReadTimezone(ctx, db, recipient)
	if err != nil {
		return true, err
	}
	now = d.Clock.Now().In(location)
	if currentRecipient == recipient {
		facts, err := d.phoneNotices(ctx, db, workspaceKey, recipient, now, settings)
		if err != nil {
			return true, err
		}
		for _, current := range facts {
			if current.ID != notice.ID {
				continue
			}
			if attempts > noticeAttempts {
				state, fault = "unresolved", "retry_budget"
				break
			}
			frozenExpiry := time.Unix(expiresUnix, 0)
			if current.ExpiresAt.Before(frozenExpiry) {
				state, fault = "unresolved", "window_shortened"
				break
			}
			current.ExpiresAt = frozenExpiry
			if !now.Before(current.ExpiresAt) {
				break
			}
			sendCtx, cancel := context.WithTimeout(ctx, noticeTimeout)
			hubID, err = d.Hub.Send(sendCtx, recipient, current)
			cancel()
			if err == nil && hubID != "" {
				state = "accepted"
			} else {
				hubID, fault = "", "hub_acceptance_unconfirmed"
				if attempts == noticeAttempts {
					state = "unresolved"
				}
			}
			break
		}
	}
	// An edit, opt-out or quiet window invalidated the lease before send.
	// Keep the stable identity available if the fact becomes relevant again.
	if state == "pending" && fault == "" {
		_, err := db.ExecContext(ctx, `UPDATE reminder_delivery_jobs
			SET attempts=attempts-1,lease_until=0,lease_token=''
			WHERE id=? AND lease_token=?`, notice.ID, lease)
		return false, err
	}
	next := now
	if fault != "" {
		next = next.Add(time.Duration(1<<min(attempts, 5)) * 15 * time.Second)
	}
	var acceptedAt int64
	if state == "accepted" {
		acceptedAt = now.Unix()
	}
	_, err = db.ExecContext(ctx, `UPDATE reminder_delivery_jobs
		SET state=?,last_error=?,hub_id=?,attempts=?,next_attempt_at=?,accepted_at=?,lease_until=0,lease_token=''
		WHERE id=? AND lease_token=?`, state, fault, hubID, attempts, next.Unix(), acceptedAt, notice.ID, lease)
	return true, err
}

// reviewedWeek is the week whose top three the weekly review chooses: the
// week the day after the review belongs to. A review on the last day of the
// week plans the next week; one on any other day plans the current week.
func reviewedWeek(ctx context.Context, db database.SQLExecutor, ownerSubject string, day time.Time) (string, error) {
	var weekStart string
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT week_start FROM actor_planning_profiles WHERE owner_subject=? LIMIT 1),'monday')`, ownerSubject).Scan(&weekStart)
	if err != nil {
		return "", fmt.Errorf("read week start: %w", err)
	}
	first := time.Monday
	if weekStart == "sunday" {
		first = time.Sunday
	}
	return estimates.WeekStartOf(day.AddDate(0, 0, 1), first).Format(time.DateOnly), nil
}

// isoWeekday is 1 (Monday) .. 7 (Sunday).
func isoWeekday(day time.Time) int {
	if day.Weekday() == time.Sunday {
		return 7
	}
	return int(day.Weekday())
}
