package config

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"compute-manager/internal/envreader"
)

type Config struct {
	LPBSBaseURL   string
	BridgeBaseURL string
	// BridgeToken stands in for the person's session on a computer without one.
	BridgeToken string
	// PretendProviders sends each named provider's calls to a pretend one on
	// this computer, for a rehearsal that rents nothing.
	PretendProviders     map[string]string
	ReconcileInterval    time.Duration
	ExpiryInterval       time.Duration
	MonthlySpendCapMinor int64
	TenantCeilingMinutes int64
	MoneyLedgerBaseURL   string
	MoneyLedgerBookID    string
	MoneyLedgerAccountID string
}

func Load() (Config, error) {
	return LoadWith(envreader.System{})
}

func LoadWith(env envreader.Reader) (Config, error) {
	if env == nil {
		env = envreader.System{}
	}
	c := Config{
		LPBSBaseURL:          env.Getenv("COMPUTE_MANAGER_LPBS_BASE_URL"),
		BridgeBaseURL:        env.Getenv("COMPUTE_MANAGER_BRIDGE_BASE_URL"),
		BridgeToken:          strings.TrimSpace(env.Getenv("VROOLI_BRIDGE_API_TOKEN")),
		ReconcileInterval:    15 * time.Minute,
		ExpiryInterval:       time.Minute,
		MonthlySpendCapMinor: 709,
		TenantCeilingMinutes: 1440,
		MoneyLedgerBaseURL:   env.Getenv("COMPUTE_MANAGER_MONEY_LEDGER_BASE_URL"),
		MoneyLedgerBookID:    env.Getenv("COMPUTE_MANAGER_MONEY_LEDGER_BOOK_ID"),
		MoneyLedgerAccountID: env.Getenv("COMPUTE_MANAGER_MONEY_LEDGER_ACCOUNT_ID"),
	}
	if value := env.Getenv("COMPUTE_MANAGER_PRETEND_PROVIDERS"); value != "" {
		if err := json.Unmarshal([]byte(value), &c.PretendProviders); err != nil {
			return Config{}, fmt.Errorf("COMPUTE_MANAGER_PRETEND_PROVIDERS must be a JSON object of provider and address: %w", err)
		}
	}
	var err error
	if c.ReconcileInterval, err = durationWith(env, "COMPUTE_MANAGER_RECONCILE_INTERVAL", c.ReconcileInterval); err != nil {
		return Config{}, err
	}
	if c.ExpiryInterval, err = durationWith(env, "COMPUTE_MANAGER_EXPIRY_INTERVAL", c.ExpiryInterval); err != nil {
		return Config{}, err
	}
	if value := env.Getenv("COMPUTE_MANAGER_MONTHLY_SPEND_CAP_MINOR"); value != "" {
		var parsed int64
		if _, scanErr := fmt.Sscan(value, &parsed); scanErr != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("COMPUTE_MANAGER_MONTHLY_SPEND_CAP_MINOR must be a positive integer: %q", value)
		}
		c.MonthlySpendCapMinor = parsed
	}
	if value := env.Getenv("COMPUTE_MANAGER_TENANT_CEILING_MINUTES"); value != "" {
		var parsed int64
		if _, scanErr := fmt.Sscan(value, &parsed); scanErr != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("COMPUTE_MANAGER_TENANT_CEILING_MINUTES must be a positive integer: %q", value)
		}
		c.TenantCeilingMinutes = parsed
	}
	return c, nil
}

func durationWith(env envreader.Reader, key string, fallback time.Duration) (time.Duration, error) {
	value := env.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration: %q", key, value)
	}
	return parsed, nil
}

func duration(key string, fallback time.Duration) (time.Duration, error) {
	return durationWith(envreader.System{}, key, fallback)
}
