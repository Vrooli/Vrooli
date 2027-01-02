package brands

import (
	"context"
	"database/sql"
	"strings"

	"github.com/vrooli/api-core/schedule"
)

// RecordPickedMark binds the brand repositories to the caller's transaction.
// A retry of the same selection must not manufacture another version.
func RecordPickedMark(clk schedule.Clock) func(context.Context, *sql.Tx, string, string) error {
	return func(ctx context.Context, tx *sql.Tx, brandID, assetID string) error {
		if strings.TrimSpace(assetID) == "" {
			return ErrInvalidBrand{Field: "mark_asset_id", Reason: "required"}
		}
		repo := NewSQLiteRepository(tx, clk)
		current, err := repo.Get(ctx, brandID)
		if err != nil {
			return err
		}
		if current.MarkAssetID == assetID {
			return nil
		}
		current.MarkAssetID = assetID
		updated, err := repo.Update(ctx, current)
		if err != nil {
			return err
		}
		return saveSnapshot(ctx, NewSQLiteVersionRepository(tx, clk), updated)
	}
}
