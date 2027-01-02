package portability

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/supplement"
)

// WorkspaceHistory keeps purchase receipts, their stock effects, and measured
// cooking sessions on one database snapshot.
type WorkspaceHistory struct {
	Shopping            shopping.PersistedState
	Stock               *StockSnapshot
	Cooking             *CookingSnapshot
	CatalogRevisions    []catalog.Revision
	SupplementSchedules []supplement.Schedule
	SupplementIntakes   []supplement.Intake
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
	catalogRevisions, err := catalog.NewSQLiteRepository(tx, clock).List(ctx, workspaceID)
	if err != nil {
		return WorkspaceHistory{}, fmt.Errorf("read catalog revisions: %w", err)
	}
	supplementSchedules, err := supplement.ListRevisionHistory(ctx, tx, workspaceID)
	if err != nil {
		return WorkspaceHistory{}, fmt.Errorf("read supplement schedule revisions: %w", err)
	}
	supplementIntakes, err := supplement.NewIntakeRepository(tx).List(ctx, workspaceID, "", "")
	if err != nil {
		return WorkspaceHistory{}, fmt.Errorf("read supplement intake history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return WorkspaceHistory{}, err
	}
	return WorkspaceHistory{
		Shopping: shoppingState, Stock: stock, Cooking: cooking,
		CatalogRevisions:    append([]catalog.Revision{}, catalogRevisions...),
		SupplementSchedules: supplementSchedules,
		SupplementIntakes:   append([]supplement.Intake{}, supplementIntakes...),
	}, nil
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
