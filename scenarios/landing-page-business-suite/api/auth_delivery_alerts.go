package main

import (
	"context"
	"errors"
	"time"

	maildns "github.com/vrooli/vrooli/packages/maildns-go"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/logx"
	"landing-page-business-suite-api/internal/opsalert"
)

func (s *Server) startAuthDeliveryAlerts() func() {
	evaluator := &commerce.AuthDeliveryAlertEvaluator{DB: s.db, Transport: opsalert.New()}
	ctx, cancel := context.WithCancel(context.Background())
	ticker := time.NewTicker(5 * time.Minute)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				url, enabled, err := (commerce.OperatorAlerts{DB: s.db}).Webhook(ctx)
				if err != nil {
					logx.Error("operator_alert_settings_unavailable", nil)
					continue
				}
				if !enabled || url == "" {
					continue
				}
				if err := evaluator.Evaluate(ctx, url, true); err != nil {
					logx.Error("auth_delivery_alert_failed", nil)
				}
				if err := s.evaluateEmailDeliveryAlerts(ctx, url); err != nil {
					logx.Error("email_delivery_alert_failed", nil)
				}
			}
		}
	}()
	return cancel
}

// evaluateEmailDeliveryAlerts turns durable delivery state into actionable,
// six-hour-bucketed operator alerts. It never includes credentials, tokens, or
// message bodies in the alert payload.
func (s *Server) evaluateEmailDeliveryAlerts(ctx context.Context, webhookURL string) error {
	if s == nil || s.db == nil || s.routedDB == nil || webhookURL == "" {
		return nil
	}
	transport := opsalert.New()
	var failures []error
	send := func(kind string, details map[string]any) {
		if err := s.dispatchEmailDeliveryAlert(ctx, transport, webhookURL, kind, details); err != nil {
			failures = append(failures, err)
		}
	}
	var unavailable, expired int
	err := s.db.QueryRowContext(ctx, `
 SELECT COUNT(*) FILTER (WHERE priority>=80 AND status='retry' AND last_error='no eligible provider' AND updated_at>=NOW()-INTERVAL '30 minutes'),
        COUNT(*) FILTER (WHERE purpose='signin' AND status IN ('pending','retry','unknown','expired') AND expires_at<=NOW())
 FROM email_outbox WHERE updated_at>=NOW()-INTERVAL '6 hours'`).Scan(&unavailable, &expired)
	if err != nil {
		failures = append(failures, err)
	} else {
		if unavailable > 0 {
			send("email_no_eligible_route", map[string]any{"messages": unavailable})
		}
		if expired > 0 {
			send("email_signin_older_than_token", map[string]any{"messages": expired})
		}
	}
	rows, err := s.routedDB.QueryContext(ctx, `SELECT provider_id, window_key, used_count, ceiling FROM email_quota_windows WHERE ceiling > 0 AND used_count::numeric / ceiling >= 0.8 AND window_ends_at > NOW()`)
	if err != nil {
		failures = append(failures, err)
	} else {
		var quotas []map[string]any
		for rows.Next() {
			var provider, window string
			var used, ceiling int
			if err := rows.Scan(&provider, &window, &used, &ceiling); err != nil {
				failures = append(failures, err)
				continue
			}
			quotas = append(quotas, map[string]any{"provider": provider, "window": window, "used": used, "ceiling": ceiling})
		}
		if err := rows.Err(); err != nil {
			failures = append(failures, err)
		}
		rows.Close()
		if len(quotas) > 0 {
			send("email_provider_quota_high", map[string]any{"windows": quotas})
		}
	}
	if s.mailDNSService != nil {
		providers, err := emaildelivery.LoadProviders(ctx, s.routedDB)
		if err != nil {
			failures = append(failures, err)
		}
		var unauthorized []map[string]any
		for _, provider := range providers {
			requirements := providerMailDNSRequirements(provider)
			if !provider.Enabled || len(requirements) == 0 {
				continue
			}
			report := s.mailDNSService.Verify(ctx, senderDomain(), requirements)
			for _, verdict := range report.Providers {
				if verdict.Status == maildns.Fail {
					unauthorized = append(unauthorized, map[string]any{"provider": provider.ID, "record": verdict.Record})
				}
			}
		}
		if len(unauthorized) > 0 {
			send("email_provider_dns_unauthorized", map[string]any{"records": unauthorized})
		}
	}
	return errors.Join(failures...)
}
func (s *Server) dispatchEmailDeliveryAlert(ctx context.Context, transport *opsalert.Transport, webhookURL, alertType string, details map[string]any) error {
	return (commerce.OperatorAlerts{DB: s.db}).Dispatch(ctx, transport, webhookURL, time.Now().UTC().Truncate(providerAlertWindow), alertType, details)
}
