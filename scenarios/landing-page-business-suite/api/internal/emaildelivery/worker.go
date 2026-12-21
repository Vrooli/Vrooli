package emaildelivery

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

// A malformed reference must never abort an entire batch of expired mail.
// Use the same nullable UUID projection at claim, cleanup and settlement.
const authTokenIDSQL = `CASE WHEN template_data->>'auth_token_id' ~* '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                       THEN (template_data->>'auth_token_id')::uuid END`

type OutcomeKind string

const (
	OutcomeAccepted  OutcomeKind = "accepted"
	OutcomeTemporary OutcomeKind = "temporary"
	OutcomePermanent OutcomeKind = "permanent"
	OutcomeUnknown   OutcomeKind = "unknown"
)

type Outcome struct {
	Kind                      OutcomeKind
	RetryAt                   time.Time
	ProviderMessageID, Detail string
}
type Adapter interface {
	Send(context.Context, Provider, Message) Outcome
}

type Worker struct {
	DB interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	}
	Router   Router
	Adapters map[string]Adapter
	// AdapterFor resolves transports for providers added to the registry
	// without requiring a code change for every provider ID.
	AdapterFor func(Provider) Adapter
	Now        func() time.Time
	OnRetry    func(consecutiveFailures int, delay time.Duration)
}

// Run drains the durable outbox until the owning process is stopped. The
// worker deliberately has no hidden goroutine or global singleton: callers own
// lifecycle, cancellation, and error reporting.
func (w Worker) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = time.Second
	}
	failures := 0
	for ctx.Err() == nil {
		processed, err := w.ProcessOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		delay := interval
		if err != nil {
			// Return to queue selection after a failure. A submission may have
			// succeeded, so never repeat the failed adapter call directly.
			failures++
			for i := 1; i < failures && delay < time.Minute; i++ {
				delay *= 2
			}
			if delay > time.Minute {
				delay = time.Minute
			}
			if w.OnRetry != nil {
				w.OnRetry(failures, delay)
			}
		} else {
			failures = 0
			if processed {
				continue
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

// ProcessOnce claims and records the attempt in a short transaction, commits,
// performs the network call, and settles afterward. Unknown outcomes remain
// bound to the selected provider and are never submitted to another provider.
func (w Worker) ProcessOnce(ctx context.Context) (bool, error) {
	now := w.clock()
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	// A lost worker may have submitted the message before it disappeared.
	// Preserve the original provider and reservation until evidence arrives.
	if _, err := tx.ExecContext(ctx, `WITH lost AS (
 UPDATE email_outbox SET status='unknown', lease_expires_at=NULL,
 last_error='claim_expired',updated_at=NOW()
 WHERE status='claimed' AND lease_expires_at <= $1
 RETURNING id,attempts,provider_id)
 UPDATE email_attempts a SET outcome='unknown',diagnostic_code='claim_expired',finished_at=NOW()
 FROM lost WHERE a.outbox_id=lost.id AND a.attempt_number=lost.attempts
 AND a.provider_id=lost.provider_id AND a.outcome='in_flight'`, now); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `WITH closed AS (
 UPDATE email_outbox o SET
 status=CASE WHEN expires_at <= $1 THEN 'expired' ELSE 'suppressed' END,
 last_error=CASE WHEN expires_at <= $1 THEN 'message_expired' ELSE 'recipient_suppressed' END,
 settled_at=NOW(), updated_at=NOW()
 WHERE o.status IN ('pending','retry') AND (expires_at <= $1 OR
 EXISTS (SELECT 1 FROM email_suppressions s WHERE s.recipient=o.recipient))
 RETURNING template_ref,template_data,last_error)
 UPDATE auth_tokens t SET delivery_status='failed', delivery_error=c.last_error
 FROM closed c WHERE c.template_ref='auth.sign-in' AND t.provider_status IS NULL
 AND t.id=`+authTokenIDSQL+``, now); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	// Each priority point buys one second of head start, capped at 100s.
	// Age from availability so a deferred retry cannot jump the queue
	// using its original request time. Workers share the same ordering.
	rows, err := tx.QueryContext(ctx, `SELECT id, purpose, recipient, sender, subject, text_body, html_body, template_ref, template_data, idempotency_key, priority, attempts, provider_id, expires_at FROM email_outbox
 WHERE status IN ('pending','retry') AND available_at <= $1 AND (expires_at IS NULL OR expires_at > $1)
 ORDER BY available_at - LEAST(100, GREATEST(0, priority)) * interval '1 second', requested_at, id
 FOR UPDATE SKIP LOCKED LIMIT 1`, now)
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			_ = tx.Rollback()
			return false, err
		}
		// Expiration and suppression may have settled the last queued messages.
		return false, tx.Commit()
	}
	var id string
	var purpose Purpose
	var message Message
	var templateData []byte
	var idempotencyKey string
	var attempts int
	var previous sql.NullString
	var expires sql.NullTime
	if err := rows.Scan(&id, &purpose, &message.Recipient, &message.Sender, &message.Subject, &message.TextBody, &message.HTMLBody, &message.TemplateRef, &templateData, &idempotencyKey, &message.Priority, &attempts, &previous, &expires); err != nil {
		rows.Close()
		_ = tx.Rollback()
		return false, err
	}
	rows.Close()
	message.Purpose, message.DedupeKey = purpose, id
	message.TemplateData = templateData
	message.IdempotencyKey = idempotencyKey
	if expires.Valid {
		message.ExpiresAt = &expires.Time
	}
	// An earlier email may already have completed this sign-in. Check the
	// selected generation before reserving quota, including on provider retries.
	if message.TemplateRef == "auth.sign-in" {
		result, err := tx.ExecContext(ctx, `
      UPDATE email_outbox o SET status='expired', last_error='challenge_unavailable',
             settled_at=NOW(),updated_at=NOW()
      WHERE o.id=$1 AND NOT EXISTS (
          SELECT 1 FROM auth_tokens t
          WHERE t.id = `+authTokenIDSQL+`
            AND t.used_at IS NULL AND t.expires_at > $2
      )`, id, now)
		if err != nil {
			_ = tx.Rollback()
			return false, err
		}
		closed, err := result.RowsAffected()
		if err != nil {
			_ = tx.Rollback()
			return false, err
		}
		if closed > 0 {
			return true, tx.Commit()
		}
	}
	providers, err := LoadProviders(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	// A rate-limited retry stays with the same provider. Re-evaluate
	// eligibility even for that provider before reserving more quota.
	if previous.Valid {
		eligible := providers[:0]
		for _, provider := range providers {
			if provider.ID == previous.String {
				eligible = append(eligible, provider)
			}
		}
		providers = eligible
	}
	decision := w.Router.Select(ctx, purpose, providers)
	if decision.Chosen == nil {
		_, err = tx.ExecContext(ctx, `UPDATE email_outbox SET status='retry', last_error='no eligible provider', available_at=$2, updated_at=NOW() WHERE id=$1`, id, now.Add(retryDelay(attempts)))
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
		return true, err
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT before_quota"); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	reserved, err := reserveQuota(ctx, tx, *decision.Chosen, now)
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if !reserved {
		// Undo partial reservations without releasing the outbox row lock.
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT before_quota"); err != nil {
			_ = tx.Rollback()
			return false, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE email_outbox SET status='retry', last_error='quota window is exhausted', available_at=$2, updated_at=NOW() WHERE id=$1`, id, now.Add(retryDelay(attempts))); err != nil {
			_ = tx.Rollback()
			return false, err
		}
		return true, tx.Commit()
	}
	adapter := w.Adapters[decision.Chosen.ID]
	if adapter == nil && w.AdapterFor != nil {
		adapter = w.AdapterFor(*decision.Chosen)
	}
	if adapter == nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("no adapter for provider %s", decision.Chosen.ID)
	}
	_, err = tx.ExecContext(ctx, `UPDATE email_outbox SET status='claimed', provider_id=$2, attempts=attempts+1, lease_expires_at=$3, updated_at=NOW() WHERE id=$1`, id, decision.Chosen.ID, now.Add(5*time.Minute))
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO email_attempts (outbox_id, provider_id, attempt_number, idempotency_key, outcome, started_at) SELECT $1, $2, attempts, $3 || ':' || attempts, 'in_flight', NOW() FROM email_outbox WHERE id=$1`, id, decision.Chosen.ID, id)
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	clock := w.clock()
	if expires.Valid && !clock.Before(expires.Time) {
		return true, w.settle(ctx, id, decision.Chosen.ID, attempts+1, Outcome{Kind: outcomeExpired})
	}
	remaining := now.Add(5 * time.Minute).Sub(clock)
	if remaining <= 0 {
		return true, nil
	}
	if expires.Valid && expires.Time.Sub(clock) < remaining {
		remaining = expires.Time.Sub(clock)
	}
	sendCtx, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()
	outcome := adapter.Send(sendCtx, *decision.Chosen, message)
	return true, w.settle(ctx, id, decision.Chosen.ID, attempts+1, outcome)
}

func (w Worker) clock() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

const outcomeExpired OutcomeKind = "expired"

// Settlement owns a single generation. A recovered lease or newer claim must
// never have its status, circuit or customer-facing delivery state overwritten.
func (w Worker) settle(ctx context.Context, id, provider string, attempt int, outcome Outcome) error {
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := w.clock()
	status := "unknown"
	diagnostic := "acceptance_unknown"
	switch outcome.Kind {
	case OutcomeAccepted:
		status, diagnostic = "accepted", ""
	case OutcomePermanent:
		status, diagnostic = "failed", "provider_rejected"
	case OutcomeTemporary:
		status, diagnostic = "retry", "temporary_rejection"
		if attempt >= 6 {
			status, diagnostic = "failed", "retry_limit"
		}
	case outcomeExpired:
		status, diagnostic = "expired", "message_expired"
	default:
		outcome.Kind = OutcomeUnknown
	}
	retryAt := now.Add(retryDelay(attempt))
	if outcome.RetryAt.After(retryAt) {
		retryAt = outcome.RetryAt
	}
	// Only bounded classifications are persisted. Provider errors can contain
	// recipient addresses, message content and credential-bearing URLs.
	result, err := tx.ExecContext(ctx, `UPDATE email_outbox SET status=$4,
 lease_expires_at=NULL,last_error=NULLIF($5,''),
 provider_message_id=NULLIF($6,''),updated_at=NOW(),
 accepted_at=CASE WHEN $4='accepted' THEN NOW() END,
 settled_at=CASE WHEN $4 IN ('accepted','failed','expired') THEN NOW() END,
 available_at=CASE WHEN $4='retry' THEN $7 ELSE available_at END
 WHERE id=$1 AND provider_id=$2 AND attempts=$3 AND status='claimed' AND lease_expires_at>$8`,
		id, provider, attempt, status, diagnostic, outcome.ProviderMessageID, retryAt, now)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	result, err = tx.ExecContext(ctx, `UPDATE email_attempts SET outcome=$4, diagnostic_code=NULLIF($5,''), provider_message_id=NULLIF($6,''), finished_at=NOW()
 WHERE outbox_id=$1 AND provider_id=$2 AND attempt_number=$3 AND outcome='in_flight'`, id, provider, attempt, string(outcome.Kind), diagnostic, outcome.ProviderMessageID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("email attempt missing during settlement")
	}
	if err := recordCircuitOutcome(ctx, tx, provider, outcome.Kind); err != nil {
		return err
	}
	if status == "accepted" || status == "failed" || status == "expired" {
		delivery := "failed"
		if status == "accepted" {
			delivery = "sent"
		}
		if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET delivery_status=CASE WHEN provider_status IS NULL THEN $2 ELSE delivery_status END, provider=$3, provider_message_id=$4, delivery_error=NULLIF($5,'') WHERE id = (SELECT `+authTokenIDSQL+` FROM email_outbox WHERE id=$1 AND template_ref='auth.sign-in')`, id, delivery, provider, outcome.ProviderMessageID, diagnostic); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func reserveQuota(ctx context.Context, tx *sql.Tx, provider Provider, now time.Time) (bool, error) {
	periods := make([]string, 0, len(provider.PublishedLimits))
	for period := range provider.PublishedLimits {
		periods = append(periods, period)
	}
	sort.Strings(periods)
	for _, period := range periods {
		ceiling := provider.PublishedLimits[period]
		if ceiling <= 0 {
			continue
		}
		start, end, err := quotaWindow(period, now.UTC())
		if err != nil {
			return false, err
		}
		// Serialize the reset and reservation on the unique provider/window
		// row. A stale clock must never move an active window backwards.
		var used int
		if err := tx.QueryRowContext(ctx, `INSERT INTO email_quota_windows AS q
 (provider_id,window_key,window_started_at,window_ends_at,used_count,ceiling)
 VALUES ($1,$2,$3,$4,1,$5)
 ON CONFLICT (provider_id,window_key) DO UPDATE SET
 window_started_at=EXCLUDED.window_started_at,window_ends_at=EXCLUDED.window_ends_at,
 ceiling=EXCLUDED.ceiling,
 used_count=CASE WHEN q.window_started_at<EXCLUDED.window_started_at THEN 1 ELSE q.used_count+1 END
 WHERE q.window_started_at<EXCLUDED.window_started_at OR
 (q.window_started_at=EXCLUDED.window_started_at AND q.used_count<EXCLUDED.ceiling)
 RETURNING used_count`, provider.ID, period, start, end, ceiling).Scan(&used); err != nil {
			if err == sql.ErrNoRows {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}

func quotaWindow(period string, now time.Time) (time.Time, time.Time, error) {
	switch period {
	case "day":
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		return start, start.Add(24 * time.Hour), nil
	case "month":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 1, 0), nil
	default:
		return time.Time{}, time.Time{}, fmt.Errorf("unsupported quota period %q", period)
	}
}

func recordCircuitOutcome(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, providerID string, outcome OutcomeKind) error {
	if outcome == OutcomeAccepted {
		_, err := db.ExecContext(ctx, `INSERT INTO email_provider_circuits (provider_id, consecutive_failures, open_until, updated_at) VALUES ($1,0,NULL,NOW()) ON CONFLICT (provider_id) DO UPDATE SET consecutive_failures=0, open_until=NULL, updated_at=NOW()`, providerID)
		return err
	}
	if outcome != OutcomeTemporary && outcome != OutcomeUnknown {
		return nil
	}
	_, err := db.ExecContext(ctx, `INSERT INTO email_provider_circuits (provider_id, consecutive_failures, open_until, updated_at) VALUES ($1,1,NULL,NOW()) ON CONFLICT (provider_id) DO UPDATE SET consecutive_failures=email_provider_circuits.consecutive_failures+1, open_until=CASE WHEN email_provider_circuits.consecutive_failures+1 >= 3 THEN NOW()+INTERVAL '5 minutes' ELSE email_provider_circuits.open_until END, updated_at=NOW()`, providerID)
	return err
}

func retryDelay(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	delays := []time.Duration{
		5 * time.Second,
		30 * time.Second,
		2 * time.Minute,
		10 * time.Minute,
		30 * time.Minute,
	}
	if attempts > len(delays) {
		return delays[len(delays)-1]
	}
	return delays[attempts-1]
}
