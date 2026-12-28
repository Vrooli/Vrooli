package modules

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

// Check the schema a fresh server can actually use. Counting providers
// allowed missing tables to pass if another provider appeared at the same time.
func TestAllSchemasRegistersEveryOwnedDomain(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"profiles", "deployments", "releases", "deployment_evidence_verdicts", "readiness_reviews", "release_decision_asks", "shop_calls", "shop_packages", "store_submissions", "shopper_walks", "shop_listings", "shop_office", "office_diary", "shop_questions", "shop_reviewer_signins", "shop_refund_notices", "shop_review_details", "shop_question_wishes", "shop_question_walks", "shop_picture_sets", "shop_trial_uploads", "shop_list_sequences", "shopper_boots", "shopper_repairs"} {
		var found int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&found); err != nil || found != 1 {
			t.Errorf("missing %s: %v", name, err)
		}
	}
}
