package monetization

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestLiveMonetizationManifestConforms(t *testing.T) {
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve monetization test workspace: %v", err)
	}
	root := filepath.Clean(filepath.Join(workingDir, "../../../../../"))
	for _, scenario := range []string{"landing-page-business-suite"} {
		findings := scan(filepath.Join(root, "scenarios", scenario))
		for _, finding := range findings {
			t.Errorf("%s live conformance finding %s at %s: %s", scenario, finding.Code, finding.Location, finding.Message)
		}
	}
	if findings := scan(filepath.Join(root, "scenarios", "browser-automation-studio")); len(findings) != 0 {
		t.Errorf("browser-automation-studio should have no paid-surface findings: %v", findings)
	}
	for _, scenario := range []string{"web-console"} {
		findings := scan(filepath.Join(root, "scenarios", scenario))
		if len(findings) != 0 {
			t.Errorf("%s has unexpected paid-surface findings: %v", scenario, findings)
		}
	}
}

func TestLiveFindingsReconcileFixtureDatabase(t *testing.T) {
	root := writeFixture(t, fixtureOptions{})
	db := openCatalogFixture(t)
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO download_apps(app_key, bundle_key) VALUES ('fixture', 'business_suite')`); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	for _, tier := range []string{"free", "pro"} {
		if _, err := db.Exec(`INSERT INTO subscription_tier_limits(tier_id, limit_type, limit_key, limit_value, app_bundle_key) VALUES (?, 'count_based', 'workflow_executions', 10, 'business_suite')`, tier); err != nil {
			t.Fatalf("insert tier %s: %v", tier, err)
		}
	}

	h := Handler{catalog: fixtureCatalogReader{db: db}, bundleKey: func() string { return "business_suite" }}
	findings, err := h.liveFindings(context.Background(), root)
	if err != nil {
		t.Fatalf("live reconciliation: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("conforming live fixture emitted findings: %v", findings)
	}

	if _, err := db.Exec(`DELETE FROM subscription_tier_limits WHERE limit_key = 'workflow_executions'`); err != nil {
		t.Fatalf("delete tier limit: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM download_apps WHERE app_key = 'fixture'`); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	findings, err = h.liveFindings(context.Background(), root)
	if err != nil {
		t.Fatalf("live reconciliation after mutation: %v", err)
	}
	if !hasFindingCode(findings, "money.unregistered_app_key") || !hasFindingCode(findings, "money.meter_missing_tier_limits") {
		t.Fatalf("live catalog mutation was not reconciled: %v", findings)
	}
}

func TestLiveFindingsReturnCatalogUnavailable(t *testing.T) {
	root := writeFixture(t, fixtureOptions{})
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open empty catalog: %v", err)
	}
	defer db.Close()
	h := Handler{catalog: fixtureCatalogReader{db: db}, bundleKey: func() string { return "business_suite" }}
	if _, err := h.liveFindings(context.Background(), root); err == nil {
		t.Fatal("expected an unavailable catalog error")
	}
}

type fixtureCatalogReader struct{ db *sql.DB }

func (r fixtureCatalogReader) ListAppKeysContext(ctx context.Context, bundleKey string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT app_key FROM download_apps WHERE bundle_key = ?`, bundleKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (r fixtureCatalogReader) ListTierLimitKeys(ctx context.Context, bundleKey string) (map[string][]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT tier_id, limit_key FROM subscription_tier_limits WHERE app_bundle_key = ?`, bundleKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string][]string{}
	for rows.Next() {
		var tier, key string
		if err := rows.Scan(&tier, &key); err != nil {
			return nil, err
		}
		result[tier] = append(result[tier], key)
	}
	return result, rows.Err()
}

func openCatalogFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open catalog fixture: %v", err)
	}
	for _, statement := range []string{
		`CREATE TABLE download_apps (app_key TEXT NOT NULL, bundle_key TEXT NOT NULL)`,
		`CREATE TABLE subscription_tier_limits (id TEXT PRIMARY KEY DEFAULT(lower(hex(randomblob(16)))), tier_id TEXT NOT NULL, limit_type TEXT NOT NULL, limit_key TEXT NOT NULL, limit_value BIGINT NOT NULL, cost_multiplier BIGINT DEFAULT 1000000, app_bundle_key TEXT NOT NULL, reset_period TEXT DEFAULT 'monthly', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatalf("create catalog fixture table: %v", err)
		}
	}
	return db
}

func hasFindingCode(findings []*commonv1.AssessmentFinding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}
