package commerce

import (
	"database/sql"
	"fmt"
	"landing-page-business-suite-api/internal/logx"
)

const seedTierLimitSQL = `INSERT INTO subscription_tier_limits (tier_id, limit_type, limit_key, limit_value, app_bundle_key)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tier_id, limit_type, limit_key, app_bundle_key) DO NOTHING`

// A new paid tier needs an account ceiling for cross-app wallet debits.
// Only the startup that creates the bundle row can initialize it. Existing
// tiers and operator-defined global meters stay untouched. This adds no funds.
const seedPaidCreditSQL = `WITH created AS (` + seedTierLimitSQL + `
 RETURNING tier_id,limit_type,limit_key,limit_value
)
INSERT INTO subscription_tier_limits (tier_id,limit_type,limit_key,limit_value)
SELECT tier_id,limit_type,limit_key,limit_value FROM created c
WHERE NOT EXISTS (SELECT 1 FROM subscription_tier_limits t
 WHERE t.tier_id=c.tier_id AND t.limit_key=c.limit_key AND t.app_bundle_key IS NULL)`

// SeedTierLimitsDefaults seeds default subscription tier limits for the cost-based credit system.
func SeedTierLimitsDefaults(db interface {
	Exec(string, ...any) (sql.Result, error)
}) error {
	bundleKey := "business_suite"
	tierLimits := []struct {
		tierID       string
		limitType    string
		limitKey     string
		limitValue   int64
		appBundleKey *string
	}{
		{"free", "cost_based", "ai_credits", 0, &bundleKey},
		{"solo", "cost_based", "ai_credits", 500000000, &bundleKey},
		{"pro", "cost_based", "ai_credits", 2000000000, &bundleKey},
		{"studio", "cost_based", "ai_credits", 10000000000, &bundleKey},
		{"business", "cost_based", "ai_credits", -1, &bundleKey},
		{"free", "count_based", "workflow_executions", 0, &bundleKey},
		{"solo", "count_based", "workflow_executions", 100, &bundleKey},
		{"pro", "count_based", "workflow_executions", 1000, &bundleKey},
		{"studio", "count_based", "workflow_executions", 5000, &bundleKey},
		{"business", "count_based", "workflow_executions", -1, &bundleKey},
		{"free", "count_based", "voice_minutes", 0, &bundleKey},
		{"solo", "count_based", "voice_minutes", 60, &bundleKey},
		{"pro", "count_based", "voice_minutes", 600, &bundleKey},
		{"studio", "count_based", "voice_minutes", 3000, &bundleKey},
		{"business", "count_based", "voice_minutes", -1, &bundleKey},
		{"free", "count_based", "compute_minutes", 0, &bundleKey},
		{"solo", "count_based", "compute_minutes", 60, &bundleKey},
		{"pro", "count_based", "compute_minutes", 600, &bundleKey},
		{"studio", "count_based", "compute_minutes", 3000, &bundleKey},
		{"business", "count_based", "compute_minutes", -1, &bundleKey},
	}
	for _, limit := range tierLimits {
		statement := seedTierLimitSQL
		if limit.limitType == "cost_based" && limit.limitKey == "ai_credits" && limit.limitValue != 0 {
			statement = seedPaidCreditSQL
		}
		if _, err := db.Exec(statement, limit.tierID, limit.limitType, limit.limitKey, limit.limitValue, limit.appBundleKey); err != nil {
			return fmt.Errorf("seed tier limit %s/%s: %w", limit.tierID, limit.limitKey, err)
		}
	}
	logx.Info("tier_limits_seeded", map[string]interface{}{"level": "info", "count": len(tierLimits), "bundle_key": bundleKey})
	return nil
}
