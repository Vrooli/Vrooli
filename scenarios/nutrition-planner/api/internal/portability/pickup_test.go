package portability

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/shopping"
)

func TestWorkspaceBackupPreservesPendingAndClaimedPickups(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	repo := shopping.NewSQLiteRepository(db, clock)
	key := "ingredient:tofu"
	evidence := shopping.Line{Key: key, ItemID: "tofu", Label: "Firm tofu", Unit: "g"}
	for _, id := range []string{"claimed", "pending"} {
		_, err := repo.SetPickup(ctx, "source", "", shopping.Pickup{ID: id, Key: key, Amount: "400", Unit: "g"}, evidence)
		require.NoError(t, err)
		if id == "claimed" {
			require.NoError(t, repo.ConfirmPurchases(ctx, "source", "trip", []shopping.PurchaseLine{{
				Key: key, ItemID: "tofu", PickupID: id, Amount: decimalx.KnownInt(400), Unit: "g",
			}}))
		}
	}
	source := readShoppingState(t, db, "source")
	content, err := Workspace(WorkspaceSnapshot{ID: "source", Shopping: source})
	require.NoError(t, err)
	staged, err := ImportWorkspace(content)
	require.NoError(t, err)
	restorer := NewSQLiteRestorer(db, clock)
	applied, err := restorer.ApplyWorkspace(ctx, "w1", 3, "pickup-import", staged)
	require.NoError(t, err)
	require.Equal(t, source, readShoppingState(t, db, "w1"))

	claimed := shopping.PurchaseLine{Key: key, ItemID: "tofu", PickupID: "claimed", Amount: decimalx.KnownInt(400), Unit: "g"}
	require.NoError(t, repo.ConfirmPurchases(ctx, "w1", "trip", []shopping.PurchaseLine{claimed}))
	require.ErrorIs(t, repo.ConfirmPurchases(ctx, "w1", "duplicate", []shopping.PurchaseLine{claimed}), shopping.ErrPickupChanged)
	stock := inventory.NewSQLiteRepository(db)
	events, err := stock.List(ctx, "w1")
	require.NoError(t, err)
	require.Empty(t, events, "restoring and replaying a historical purchase must preserve inventory")
	pending, err := repo.PendingPickups(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "pending", pending[0].ID)

	_, err = restorer.RecoverRestoreCheckpoint(ctx, "w1", applied.CheckpointID, 4, "pickup-import-undo")
	require.NoError(t, err)
	require.Empty(t, readShoppingState(t, db, "w1").Pickups)
}

func TestWorkspaceShoppingSnapshotCannotReplayExistingTypedStock(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	clock := schedule.System()
	repo := shopping.NewSQLiteRepository(db, clock)
	key := "ingredient:tofu"
	pickup := shopping.Pickup{ID: "pack", Key: key, Amount: "400", Unit: "g"}
	evidence := shopping.Line{Key: key, ItemID: "tofu", Label: "Firm tofu", Unit: "g"}
	_, err := repo.SetPickup(ctx, "w1", "", pickup, evidence)
	require.NoError(t, err)
	backup, err := Workspace(WorkspaceSnapshot{ID: "w1", Shopping: readShoppingState(t, db, "w1")})
	require.NoError(t, err)
	staged, err := ImportWorkspace(backup)
	require.NoError(t, err)

	actual := shopping.PurchaseLine{Key: key, ItemID: "tofu", PickupID: pickup.ID, Amount: decimalx.KnownInt(400), Unit: "g"}
	require.NoError(t, repo.ConfirmPurchases(ctx, "w1", "original", []shopping.PurchaseLine{actual}))
	_, err = NewSQLiteRestorer(db, clock).ApplyWorkspace(ctx, "w1", 3, "restore-before-purchase", staged)
	require.NoError(t, err)

	require.ErrorIs(t, repo.ConfirmPurchases(ctx, "w1", "duplicate", []shopping.PurchaseLine{actual}), shopping.ErrPickupChanged)
	events, err := inventory.NewSQLiteRepository(db).List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "400", events[0].Amount.String())
}
