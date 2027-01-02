package commerce

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

var (
	ErrUsageOperationConflict = errors.New("usage operation already exists without matching terms")
	ErrUsagePersistence       = errors.New("usage persistence unavailable")
)

// RecordUsage and RecordUsageBatch admit only verified global count meters.
// Reports without an operation key are intentionally separate observations.
func (s *UsageService) RecordUsage(ctx context.Context, req UsageReportRequest) error {
	return s.RecordUsageBatch(ctx, []UsageReportRequest{req})
}

// RecordUsageBatch commits each operation receipt and all monthly increments
// together. A conflicting item cannot leave partial increments on a retry.
func (s *UsageService) RecordUsageBatch(ctx context.Context, requests []UsageReportRequest) error {
	if len(requests) == 0 {
		return errors.New("usage batch must contain a report")
	}
	reports := make([]NormalizedUsageReport, len(requests))
	for i, req := range requests {
		report, err := NormalizeUsageReport(req)
		if err != nil {
			return err
		}
		if err := s.ValidateDirectUsage(ctx, report.UsageReportRequest); err != nil {
			return err
		}
		if req.OperationID != nil && *req.OperationID != "" {
			// A UUID has several spellings but a single database identity.
			id := *req.OperationID
			if parsed, err := uuid.Parse(id); err == nil {
				id = parsed.String()
			} else if s.dialect != "sqlite" {
				return errors.New("operation_id must be a UUID")
			}
			report.OperationID = &id
		}
		reports[i] = report
	}
	period := getCurrentBillingPeriod()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUsagePersistence, err)
	}
	defer tx.Rollback()

	inserted := reports[:0]
	for _, report := range reports {
		fresh, err := recordDirectUsage(ctx, tx, report, period)
		if err != nil {
			if errors.Is(err, ErrUsageOperationConflict) {
				return err
			}
			return fmt.Errorf("%w: %w", ErrUsagePersistence, err)
		}
		if fresh {
			inserted = append(inserted, report)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ErrUsagePersistence, err)
	}
	for _, report := range inserted {
		s.log("usage_recorded", map[string]interface{}{
			"level": "debug", "user_identity": report.UserIdentity,
			"limit_key": report.LimitKey, "amount": report.Amount,
			"app_bundle_key": report.AppBundleKey, "is_byok": report.IsBYOK,
			"operation": report.Operation, "operation_id": report.OperationID,
		})
	}
	return nil
}

func recordDirectUsage(ctx context.Context, tx *sql.Tx, report NormalizedUsageReport, period string) (bool, error) {
	var id any
	if report.OperationID != nil && *report.OperationID != "" {
		id = *report.OperationID
		fresh, err := claimDirectUsage(ctx, tx, report.UsageReportRequest, period)
		if err != nil || !fresh {
			return false, err
		}
	}

	// Preserve the original operation marker on pre-receipt summaries. A
	// later operation must not erase evidence of an unresolved historical one.
	// The non-null empty scope serializes concurrent global counts.
	_, err := tx.ExecContext(ctx, `
		INSERT INTO usage_records (user_identity, billing_period, limit_key, usage_amount, app_bundle_key, operation_id, last_operation_at)
		VALUES ($1,$2,$3,$4,'',$5,CURRENT_TIMESTAMP)
		ON CONFLICT (user_identity, billing_period, limit_key, app_bundle_key)
		DO UPDATE SET
		  usage_amount = usage_records.usage_amount + excluded.usage_amount,
		  operation_id = COALESCE(usage_records.operation_id, excluded.operation_id),
		  last_operation_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP`,
		report.UserIdentity, period, report.LimitKey, report.Amount, id)
	return err == nil, err
}

func claimDirectUsage(ctx context.Context, tx *sql.Tx, req UsageReportRequest, period string) (bool, error) {
	// Canonical authenticated input includes the requested amount, BYOK flag
	// and metadata. Tier and the server clock are not client operation terms.
	body, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(*req.OperationID)))
	terms := fmt.Sprintf("%x", sha256.Sum256(body))
	result, err := tx.ExecContext(ctx, `INSERT INTO direct_usage_receipts (operation_sha256, terms_sha256, billing_period)
		VALUES ($1,$2,$3) ON CONFLICT (operation_sha256) DO NOTHING`, key, terms, period)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		var prior string
		if err := tx.QueryRowContext(ctx, "SELECT terms_sha256 FROM direct_usage_receipts WHERE operation_sha256=$1", key).Scan(&prior); err != nil {
			return false, err
		}
		if prior != terms {
			return false, ErrUsageOperationConflict
		}
		return false, nil
	}
	// A legacy monthly total is insufficient to confirm the original units.
	// Roll back this claim, retain the marker and require operator review.
	var legacy bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM usage_records WHERE operation_id=$1)", *req.OperationID).Scan(&legacy); err != nil {
		return false, err
	}
	if legacy {
		return false, ErrUsageOperationConflict
	}
	return true, nil
}
