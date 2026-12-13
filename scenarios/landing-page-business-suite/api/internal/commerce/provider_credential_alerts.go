package commerce

import (
	"context"
	"database/sql"
	"time"
)

// ProviderCredentialAlertStore is the commerce-owned persistence boundary for
// provider verification alerts and their operator destination.
type ProviderCredentialAlertStore interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type ProviderCredentialAlert struct {
	DB ProviderCredentialAlertStore
}

// Record inserts an alert once per type and time window. inserted is false
// when an alert for that window already exists.
func (a ProviderCredentialAlert) Record(ctx context.Context, alertType string, window time.Time, body []byte) (bool, error) {
	if a.DB == nil {
		return false, nil
	}
	result, err := a.DB.ExecContext(ctx,
		`INSERT INTO auth_alert_log (alert_type, window_start, details, dispatch_status, created_at)
		 VALUES ($1,$3,$2,'pending',NOW()) ON CONFLICT (alert_type, window_start) DO NOTHING`,
		alertType, body, window)
	if err != nil {
		return false, err
	}
	rows, _ := result.RowsAffected()
	return rows > 0, nil
}

func (a ProviderCredentialAlert) Webhook(ctx context.Context) (string, bool) {
	if a.DB == nil {
		return "", false
	}
	var url string
	var enabled bool
	err := a.DB.QueryRowContext(ctx,
		`SELECT COALESCE(anomaly_webhook_url,''), COALESCE(anomaly_webhook_enabled,FALSE) FROM payment_settings WHERE id = 1`).
		Scan(&url, &enabled)
	if err != nil {
		return "", false
	}
	return url, enabled
}

func (a ProviderCredentialAlert) SetDispatchStatus(ctx context.Context, alertType string, window time.Time, status string, detail any) error {
	if a.DB == nil {
		return nil
	}
	_, err := a.DB.ExecContext(ctx,
		`UPDATE auth_alert_log SET dispatch_status=$1, dispatch_error=$2 WHERE alert_type=$3 AND window_start=$4`,
		status, detail, alertType, window)
	return err
}
