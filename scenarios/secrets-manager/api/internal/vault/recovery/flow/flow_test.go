package recovery

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"

	"secrets-manager-api/internal/vault"
	"secrets-manager-api/internal/vault/recovery/flow/generated"
)

func TestSQLiteRecoveryEpochFormalReplay(t *testing.T) {
	store, err := database.Open(t.Context(), database.Config{
		Driver: database.DriverSQLite, DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := vault.EnsureSchema(t.Context(), store, database.DriverSQLite); err != nil {
		t.Fatal(err)
	}
	generated.RunReplay(t, recoveryEpochReplay(t, store))
}

func TestPostgresRecoveryEpochFormalReplay(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires an isolated PostgreSQL test URL")
	}
	store, err := database.Open(t.Context(), database.Config{Driver: database.DriverPostgres, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := vault.EnsureSchema(t.Context(), store, database.DriverPostgres); err != nil {
		t.Fatal(err)
	}
	generated.RunReplay(t, recoveryEpochReplay(t, store))
}

func recoveryEpochReplay(t *testing.T, store *database.RoutedDB) generated.Transition {
	t.Helper()
	ctx := t.Context()
	workspace := uuid.NewString()
	t.Cleanup(func() {
		if _, err := store.ExecContext(context.WithoutCancel(ctx), "DELETE FROM pm_recovery_state WHERE workspace_id=$1", workspace); err != nil {
			t.Error(err)
		}
	})

	epochs := map[generated.Epoch]uint64{
		generated.RecoveryEpochOne: 1, generated.RecoveryEpochTwo: 2, generated.RecoveryEpochThree: 3,
	}
	requests := map[generated.Event]uint64{
		generated.RecoveryActivateEpochOne: 1, generated.RecoveryActivateEpochTwo: 2,
	}
	return func(state generated.Epoch, event generated.Event) (generated.Epoch, error) {
		initial, knownState := epochs[state]
		expected, knownEvent := requests[event]
		if !knownState || !knownEvent {
			t.Fatalf("unmapped state or event: %s / %s", state, event)
		}
		if _, err := store.ExecContext(ctx, `INSERT INTO pm_recovery_state(workspace_id,epoch)
			VALUES ($1,$2) ON CONFLICT (workspace_id) DO UPDATE SET epoch=EXCLUDED.epoch`, workspace, initial); err != nil {
			t.Fatal(err)
		}
		result, err := Activate(ctx, store, workspace, expected)
		if err != nil && !errors.Is(err, ErrEpochConflict) {
			t.Fatalf("unexpected activation error: %v", err)
		}
		var observed uint64
		if readErr := store.QueryRowContext(ctx, "SELECT epoch FROM pm_recovery_state WHERE workspace_id=$1", workspace).Scan(&observed); readErr != nil {
			t.Fatal(readErr)
		}
		if err == nil && result != observed {
			t.Fatalf("activation returned epoch %d but stored %d", result, observed)
		}
		for status, epoch := range epochs {
			if epoch == observed {
				return status, err
			}
		}
		t.Fatalf("recovery wrote epoch %d outside the fixture bound", observed)
		return "", nil
	}
}
