package readiness

import (
	"context"
	_ "embed"

	"deployment-manager/internal/database"
	"deployment-manager/shared"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

// MigrateLegacyReviewConstraints makes the canonical review key authoritative.
// The old unique tuple omitted the candidate, destination revision and
// authorization epoch, preventing independent reviews of the same bytes.
func MigrateLegacyReviewConstraints(ctx context.Context, db shared.RoutedDBTX) error {
	return database.IdentityMigration{
		Table: "readiness_reviews", History: "review history", Schema: Schema(),
		LegacyColumns: []string{"scenario", "profile_id", "candidate_commit", "artifact_digest", "targets_json", "channel", "policy_version"},
	}.Apply(ctx, db)
}
