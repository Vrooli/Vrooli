package commerce

import (
	"strings"
	"testing"

	"github.com/vrooli/api-core/database"
)

func TestFinancialSchemaOwnsCommerceRuntimeTables(t *testing.T) {
	sql := strings.ToLower(FinancialSchema())
	for _, table := range []string{"bundle_products", "checkout_sessions", "subscriptions", "credit_transactions", "business_account_credit_wallets", "business_account_credit_transactions", "business_account_credit_lifecycle", "payment_anomaly_log"} {
		if !strings.Contains(sql, "create table if not exists "+table) {
			t.Errorf("missing %s", table)
		}
	}
	want := map[string]string{
		"contract_version":  "CONTRACT_VERSION INTEGER NOT NULL DEFAULT 0",
		"usd_budget_micros": "USD_BUDGET_MICROS BIGINT NOT NULL DEFAULT 0",
		"cost_multiplier":   "COST_MULTIPLIER BIGINT NOT NULL DEFAULT 0",
	}
	for _, column := range database.DeclaredColumnDefs(FinancialSchema())["business_account_credit_lifecycle"] {
		if definition, ok := want[column.Name]; ok {
			got := strings.Join(strings.Fields(strings.ToUpper(column.Definition)), " ")
			if got != definition {
				t.Errorf("lifecycle column %s = %q, want %q", column.Name, got, definition)
			}
			delete(want, column.Name)
		}
	}
	for name := range want {
		t.Errorf("missing lifecycle column %s", name)
	}
}
