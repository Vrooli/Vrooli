package billing

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gorilla/mux"
	"landing-page-business-suite-api/internal/commerce"
	_ "modernc.org/sqlite"
)

func TestLimitCatalogUsesMeterOwnersAndExistingScopes(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
        CREATE TABLE subscription_tier_limits(id TEXT,tier_id TEXT,limit_type TEXT,limit_key TEXT,limit_value INTEGER,cost_multiplier INTEGER,app_bundle_key TEXT,reset_period TEXT,created_at DATETIME,updated_at DATETIME);
        INSERT INTO subscription_tier_limits VALUES
           ('global','pro','cost_based','ai_credits',10,1000000,NULL,'monthly',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
           ('other','solo','count_based','minutes',12,0,'older-app','monthly',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
           ('legacy','solo','app_specific','ai_credits',35000000,1000000,'older-app','monthly',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
    `); err != nil {
		t.Fatal(err)
	}
	svc := commerce.NewLimitsService(db, "sqlite", nil)
	deps := LimitsDependencies{
		WriteError: func(_ http.ResponseWriter, status int, message, _ string) { t.Fatalf("%d %s", status, message) },
		Log:        func(string, map[string]any) {},
	}
	lookup := func(handler http.HandlerFunc, vars map[string]string) ([]string, []commerce.TierLimit) {
		req := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars)
		out := httptest.NewRecorder()
		handler(out, req)
		var body struct {
			Apps   []string                        `json:"app_keys"`
			Limits map[string][]commerce.TierLimit `json:"limits"`
		}
		if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Apps, body.Limits["solo"]
	}
	apps, all := lookup(GetTierLimits(svc, deps), nil)
	if !slices.Contains(apps, "device-control") || !slices.Contains(apps, "older-app") || slices.Contains(apps, "") || !slices.IsSorted(apps) || len(slices.Compact(slices.Clone(apps))) != len(apps) {
		t.Fatalf("apps = %v", apps)
	}
	_, scoped := lookup(GetAppLimits(svc, deps), map[string]string{"app": "older-app"})
	for _, limits := range [][]commerce.TierLimit{all, scoped} {
		i := slices.IndexFunc(limits, func(l commerce.TierLimit) bool { return l.ID == "legacy" })
		if len(limits) != 2 || i < 0 || limits[i].LimitType != "cost_based" || limits[i].DisplayDollars == nil || *limits[i].DisplayDollars != 0.35 {
			t.Fatalf("incorrect scope or units: %+v", limits)
		}
	}
}
