package releases

import (
	"context"
	_ "embed"

	"deployment-manager/internal/database"
	"deployment-manager/shared"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

//go:embed indexes.sql
var indexesSQL string

// IndexesSchema returns indexes that depend on columns added to an existing
// release ledger. Call it after database.EnsureSchemas has reconciled additive
// column drift; applying these statements inside the declarative schema would
// make a legacy database fail before reconciliation can run.
func IndexesSchema() string { return indexesSQL }

// MigrateLegacyReleaseConstraints removes the pre-identity uniqueness rule
// that treated one source commit as one release. A rebuilt candidate can
// legitimately reuse that commit while carrying different signed bytes. The
// migration preserves every release row and leaves dependent tables pointing
// at the recreated releases table.
func MigrateLegacyReleaseConstraints(ctx context.Context, db shared.RoutedDBTX) error {
	return database.IdentityMigration{
		Table: "releases", History: "release history", Schema: Schema(),
		LegacyColumns: []string{"profile_id", "git_commit_hash", "channel"},
	}.Apply(ctx, db)
}
