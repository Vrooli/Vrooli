package portability

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/shopping"
)

// WorkspaceHistory keeps purchase receipts, their stock effects, and measured
// cooking sessions on one database snapshot.
type WorkspaceHistory struct {
	Shopping shopping.PersistedState
	Stock    *StockSnapshot
	Cooking  *CookingSnapshot
}

func ReadWorkspaceHistory(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock, workspaceID string) (WorkspaceHistory, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return WorkspaceHistory{}, err
	}
	defer tx.Rollback()
	shoppingState, err := shopping.ReadPersistedState(ctx, tx, workspaceID)
	if err != nil {
		return WorkspaceHistory{}, fmt.Errorf("read shopping history: %w", err)
	}
	stock, err := readStockSnapshot(ctx, tx, workspaceID)
	if err != nil {
		return WorkspaceHistory{}, fmt.Errorf("read stock history: %w", err)
	}
	cooking, err := readCookingSnapshot(ctx, tx, workspaceID)
	if err != nil {
		return WorkspaceHistory{}, fmt.Errorf("read cooking history: %w", err)
	}
	cooking.CapturedAt = clock.Now().UTC()
	if err := tx.Commit(); err != nil {
		return WorkspaceHistory{}, err
	}
	return WorkspaceHistory{Shopping: shoppingState, Stock: stock, Cooking: cooking}, nil
}

func workspaceHistoryOmissions(stock *StockSnapshot, cooking *CookingSnapshot) []string {
	omissions := []string{"prices", "routines", "feedback", "capture_sources", "artwork", "jobs", "provider_credentials", "authentication", "entitlements"}
	if stock == nil {
		omissions = append(omissions, "inventory")
	}
	if cooking == nil {
		omissions = append(omissions, cookingOmission)
	}
	return omissions
}
