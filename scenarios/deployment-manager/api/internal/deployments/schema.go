package deployments

import (
	"context"
	"deployment-manager/internal/database"
	"deployment-manager/shared"
	_ "embed"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

// MigrateLegacyTargetConstraints preserves the original rows while allowing
// independent deliveries at one commit and multiple scopes per desktop.
func MigrateLegacyTargetConstraints(ctx context.Context, db shared.RoutedDBTX) error {
	for _, migration := range []database.IdentityMigration{
		{Table: "profile_required_targets", History: "profile target declarations", Schema: Schema(), LegacyColumns: []string{"profile_id", "ramp", "platform", "os", "device_kind"}},
		{Table: "deployment_approvals", History: "approval history", Schema: Schema(), LegacyColumns: []string{"profile_id", "git_commit_hash", "platform"}},
	} {
		if err := migration.Apply(ctx, db); err != nil {
			return err
		}
	}
	return nil
}
