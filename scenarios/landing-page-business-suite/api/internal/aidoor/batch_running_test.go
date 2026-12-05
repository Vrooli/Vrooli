package aidoor

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestBatchRunningMonitorCoalescesOnePoolAndPreservesScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	store := BatchStore{DB: db}
	const active = 24
	scope := BatchScope{Account: "account", Actor: "actor", App: "audio-tools", Feature: "audio-tools.stt"}
	results := sqlmock.NewRows([]string{"operation_id", "account_id", "actor_id", "app_key", "feature_id", "livemode"})
	ids := make([]string, 0, active)
	for i := range active {
		id := fmt.Sprintf("fixture-%02d", i)
		ids = append(ids, id)
		if i == 0 {
			continue // The other replica removed the running authority.
		}
		results.AddRow(id, scope.Account, scope.Actor, scope.App, scope.Feature, i == 1)
	}
	// One query checks all active watches, including a cancellation and a row
	// whose wallet belongs to a different funding mode.
	mock.ExpectQuery("SELECT d.operation_id,d.account_id").WithArgs(batchOperationArray(ids)).WillReturnRows(results)
	contexts := make([]context.Context, 0, active)
	release := make([]func(), 0, active)
	for _, id := range ids {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		contexts = append(contexts, ctx)
		done := store.watchRunning(ctx, batchBinding{ID: id, BatchScope: scope}, cancel)
		release = append(release, done)
		defer done()
	}
	for _, ctx := range contexts[:2] {
		select {
		case <-ctx.Done():
		case <-time.After(3 * batchCancellationCheckInterval):
			t.Fatal("unsafe dispatch remained in flight")
		}
	}
	for _, unsubscribe := range release {
		unsubscribe()
	}
	for _, ctx := range contexts[2:] {
		require.NoError(t, ctx.Err())
	}
	require.NoError(t, mock.ExpectationsWereMet())
	batchRunningMonitors.Lock()
	_, stillRunning := batchRunningMonitors.byPool[db]
	batchRunningMonitors.Unlock()
	require.False(t, stillRunning, "last operation must release the pool monitor")
}

func TestBatchRunningPageStopsWorkOnDatabaseError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery("SELECT d.operation_id,d.account_id").WillReturnError(errors.New("fixture connection lost"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := BatchStore{DB: db}
	store.checkRunningPage(t.Context(), []*batchRunningWatch{
		{binding: batchBinding{ID: "fixture-operation"}, context: ctx, cancel: cancel},
	})
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.NoError(t, mock.ExpectationsWereMet())
}

type batchOperationArray []string

func (expected batchOperationArray) Match(value driver.Value) bool {
	array, ok := value.(string)
	if !ok || strings.Count(array, ",") != len(expected)-1 {
		return false
	}
	for _, id := range expected {
		if !strings.Contains(array, `"`+id+`"`) {
			return false
		}
	}
	return true
}
