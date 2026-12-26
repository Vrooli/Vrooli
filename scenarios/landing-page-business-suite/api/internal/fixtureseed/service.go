// Package fixtureseed owns local-development fixture writes to commerce and
// identity tables so handlers can keep the complete seed transaction atomic.
package fixtureseed

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/vrooli/api-core/database"
)

var (
	ErrDatabaseUnavailable = errors.New("fixture database unavailable")
	ErrUser                = errors.New("seed fixture user failed")
	ErrSubscription        = errors.New("seed fixture subscription failed")
	ErrWallet              = errors.New("seed fixture wallet failed")
	ErrTierLimit           = errors.New("seed fixture tier limit failed")
	ErrWorkflowLimit       = errors.New("seed fixture workflow limit failed")
	ErrCommit              = errors.New("commit fixture seed failed")
)

type SeedRequest struct {
	Email          string
	Tier           string
	CreditBalance  int64
	BundleKey      string
	LeaseBundleKey string
}

type Service struct {
	db *database.RoutedDB
}

func New(db *database.RoutedDB) *Service { return &Service{db: db} }

func SubscriptionID(email string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "fixture_" + hex.EncodeToString(digest[:16])
}

// Balance returns zero for an account without a fixture wallet, matching the
// local fixture endpoint's established read behavior.
func (s *Service) Balance(ctx context.Context, email string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrDatabaseUnavailable
	}
	var balance int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(balance_credits, 0) FROM credit_wallets WHERE customer_email = $1`, email).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return balance, nil
}

// ZeroBalance resets the fixture wallet while preserving the historical
// timestamp update performed by the endpoint.
func (s *Service) ZeroBalance(ctx context.Context, email string) error {
	if s == nil || s.db == nil {
		return ErrDatabaseUnavailable
	}
	_, err := s.db.ExecContext(ctx, `UPDATE credit_wallets SET balance_credits = 0, updated_at = NOW() WHERE customer_email = $1`, email)
	return err
}

func (s *Service) Seed(ctx context.Context, request SeedRequest) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrDatabaseUnavailable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", errors.Join(ErrDatabaseUnavailable, err)
	}
	defer func() { _ = tx.Rollback() }()
	var userID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO users (email, email_verified, updated_at, last_login_at)
		VALUES ($1, TRUE, NOW(), NOW())
		ON CONFLICT (email) DO UPDATE SET email_verified = TRUE, updated_at = NOW()
		RETURNING id`, request.Email).Scan(&userID); err != nil {
		return "", errors.Join(ErrUser, err)
	}
	fixtureID := SubscriptionID(request.Email)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status, plan_tier, price_id, bundle_key, created_at, updated_at)
		VALUES ($1, $2, $3, 'active', $4, $5, $6, NOW(), NOW())
		ON CONFLICT (subscription_id) DO UPDATE SET customer_email = EXCLUDED.customer_email, status = 'active', plan_tier = EXCLUDED.plan_tier, bundle_key = EXCLUDED.bundle_key, updated_at = NOW()`,
		fixtureID, userID, request.Email, request.Tier, "fixture_"+request.Tier, request.BundleKey); err != nil {
		return "", errors.Join(ErrSubscription, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO credit_wallets (customer_email, balance_credits, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (customer_email) DO UPDATE SET balance_credits = EXCLUDED.balance_credits, updated_at = NOW()`, request.Email, request.CreditBalance); err != nil {
		return "", errors.Join(ErrWallet, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO subscription_tier_limits (tier_id, limit_type, limit_key, limit_value, app_bundle_key, reset_period)
		VALUES ($1, 'cost_based', 'ai_credits', $2, $3, 'monthly')
		ON CONFLICT (tier_id, limit_type, limit_key, app_bundle_key) DO UPDATE SET limit_value = EXCLUDED.limit_value, updated_at = NOW()`,
		request.Tier, request.CreditBalance, request.BundleKey); err != nil {
		return "", errors.Join(ErrTierLimit, err)
	}
	workflowLimit := int64(0)
	if request.Tier != "free" {
		workflowLimit = 100
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO subscription_tier_limits (tier_id, limit_type, limit_key, limit_value, app_bundle_key, reset_period)
		VALUES ($1, 'count_based', 'workflow_executions', $2, $3, 'monthly')
		ON CONFLICT (tier_id, limit_type, limit_key, app_bundle_key) DO UPDATE SET limit_value = EXCLUDED.limit_value, updated_at = NOW()`,
		request.Tier, workflowLimit, request.LeaseBundleKey); err != nil {
		return "", errors.Join(ErrWorkflowLimit, err)
	}
	if err := tx.Commit(); err != nil {
		return "", errors.Join(ErrCommit, err)
	}
	return fixtureID, nil
}
