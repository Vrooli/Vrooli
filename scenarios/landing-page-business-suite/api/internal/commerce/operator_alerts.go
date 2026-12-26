package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/opsalert"
)

// OperatorAlerts owns the shared alert log for sign-in, mail and credential checks.
type OperatorAlerts struct{ DB PaymentAnomalyStore }

func (a OperatorAlerts) Webhook(ctx context.Context) (string, bool, error) {
	if a.DB == nil {
		return "", false, errors.New("operator alert store unavailable")
	}
	var url string
	var enabled bool
	err := a.DB.QueryRowContext(ctx,
		`SELECT COALESCE(anomaly_webhook_url,''), COALESCE(anomaly_webhook_enabled,FALSE) FROM payment_settings WHERE id = 1`).
		Scan(&url, &enabled)
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(url), enabled, nil
}

// Dispatch claims a window without holding a database connection across HTTP.
// A later evaluation can retry a failed delivery or recover a lost worker.
// The database timestamp fences completion against a newer attempt.
func (a OperatorAlerts) Dispatch(ctx context.Context, transport *opsalert.Transport, url string, window time.Time, alertType string, details map[string]any) error {
	body, err := json.Marshal(map[string]any{"type": alertType, "scenario": "landing-page-business-suite", "details": details})
	if err != nil {
		return err
	}
	var claim time.Time
	err = a.DB.QueryRowContext(ctx, `
 INSERT INTO auth_alert_log (alert_type,details,window_start,dispatch_status,claimed_at)
 VALUES ($1,$2,$3,'pending',clock_timestamp())
 ON CONFLICT(alert_type,window_start) DO UPDATE
 SET details=EXCLUDED.details,dispatch_status='pending',dispatch_error=NULL,claimed_at=EXCLUDED.claimed_at
 WHERE auth_alert_log.dispatch_status='failed'
    OR (auth_alert_log.dispatch_status='skipped' AND $4)
    OR (auth_alert_log.dispatch_status='pending'
        AND (auth_alert_log.claimed_at IS NULL OR auth_alert_log.claimed_at < NOW()-INTERVAL '1 minute'))
 RETURNING claimed_at`, alertType, body, window, url != "").Scan(&claim)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	status := "sent"
	var detail any
	var deliveryErr error
	if url == "" {
		status, detail = "skipped", "no operator webhook is configured"
	} else {
		if transport == nil {
			transport = opsalert.New()
		}
		if transport.Send(ctx, url, body) != nil {
			status, detail = "failed", "transport_error"
			deliveryErr = errors.New("operator webhook delivery failed")
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	result, err := a.DB.ExecContext(finish, `
 UPDATE auth_alert_log SET dispatch_status=$1,dispatch_error=$2
 WHERE alert_type=$3 AND window_start=$4 AND claimed_at=$5 AND dispatch_status='pending'`, status, detail, alertType, window, claim)
	if err == nil {
		var n int64
		n, err = result.RowsAffected()
		if err == nil && n != 1 {
			err = errors.New("operator alert claim lost")
		}
	}
	return errors.Join(deliveryErr, err)
}
