package main

import (
	"context"
	"time"

	"web-console/internal/continuity"
	"web-console/internal/dbx"
	"web-console/internal/sessionstore"
)

func interruptStandardAgents(ctx context.Context, db dbx.Handle) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids, err := sessionstore.InterruptStandardAgents(ctx, tx, time.Now())
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := continuity.UpdateLifecycleStateTx(ctx, tx, id, continuity.StateRecoverable); err != nil {
			return err
		}
	}
	return tx.Commit()
}
