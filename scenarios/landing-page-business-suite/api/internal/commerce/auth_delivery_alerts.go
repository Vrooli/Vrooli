package commerce

import (
	"context"

	"time"

	"landing-page-business-suite-api/internal/opsalert"
)

type AuthDeliveryAlertEvaluator struct {
	DB        PaymentAnomalyStore
	Transport *opsalert.Transport
	Now       func() time.Time
}

func (e *AuthDeliveryAlertEvaluator) Evaluate(ctx context.Context, webhookURL string, enabled bool) error {
	if e == nil || e.DB == nil || !enabled || webhookURL == "" {
		return nil
	}
	now := time.Now().UTC()
	if e.Now != nil {
		now = e.Now().UTC()
	}
	var total, failed int
	if err := e.DB.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE delivery_status = 'failed' OR provider_status IN ('bounce','dropped') OR (provider_status = 'deferred' AND provider_status_at < NOW() - INTERVAL '15 minutes')) FROM auth_tokens WHERE created_at >= NOW() - INTERVAL '30 minutes'`).Scan(&total, &failed); err != nil {
		return err
	}
	if total >= 3 && failed*2 >= total {
		return (OperatorAlerts{DB: e.DB}).Dispatch(ctx, e.Transport, webhookURL, now.Truncate(5*time.Minute), "sign_in_delivery_degraded", map[string]any{"total": total, "failed": failed, "at": now})
	}
	var sent int
	if err := e.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_tokens WHERE created_at >= NOW() - INTERVAL '6 hours' AND delivery_status IN ('sent','pending')`).Scan(&sent); err != nil {
		return err
	}
	if sent > 0 {
		var events int
		if err := e.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_email_events WHERE received_at >= NOW() - INTERVAL '6 hours'`).Scan(&events); err != nil {
			return err
		}
		if events == 0 {
			return (OperatorAlerts{DB: e.DB}).Dispatch(ctx, e.Transport, webhookURL, now.Truncate(5*time.Minute), "sign_in_delivery_webhook_silent", map[string]any{"sent": sent, "at": now})
		}
	}
	return nil
}
