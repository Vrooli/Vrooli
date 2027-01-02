package main

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func TestRuntimeSchemaUpgradesLegacyCreditLifecycleConcurrently(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 45*time.Second)
	defer stop()
	fixture, err := postgres.Run(ctx, "postgres:16-alpine", postgres.WithDatabase("credit_schema_fixture"),
		postgres.WithUsername("fixture"), postgres.WithPassword("disposable-schema-fixture"), postgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		require.NoError(t, fixture.Terminate(cleanup))
	})
	dsn, err := fixture.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	open := func(name string) *sql.DB {
		t.Helper()
		endpoint, err := url.Parse(dsn)
		require.NoError(t, err)
		values := endpoint.Query()
		values.Set("application_name", name)
		values.Set("statement_timeout", "15000")
		endpoint.RawQuery = values.Encode()
		db, err := sql.Open("postgres", endpoint.String())
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	observer, control := open("credit-schema-observer"), open("credit-schema-control")
	first, second := open("credit-schema-replica-a"), open("credit-schema-replica-b")
	_, err = observer.ExecContext(ctx, `
		CREATE TABLE business_account_credit_lifecycle (
			reservation_id TEXT PRIMARY KEY,
			business_account_id TEXT NOT NULL,
			actor_identity TEXT NOT NULL,
			app_bundle_key TEXT NOT NULL,
			phase TEXT NOT NULL CHECK (phase IN ('reserved','dispatched','settling','settled','released','expired','uncertain')),
			lease_expires_at TIMESTAMPTZ NOT NULL,
			settlement_fingerprint TEXT NOT NULL DEFAULT '',
			provider_receipt_id TEXT NOT NULL DEFAULT '',
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO business_account_credit_lifecycle VALUES
			('legacy-reservation','fixture-account','fixture-actor','audio-tools','settled',
			TIMESTAMPTZ '2025-01-02 03:04:05+00','legacy-fingerprint','legacy-receipt',TIMESTAMPTZ '2025-01-01 03:04:05+00')`)
	require.NoError(t, err)
	var original string
	require.NoError(t, observer.QueryRowContext(ctx, `
		SELECT to_jsonb(l)::text FROM business_account_credit_lifecycle l WHERE reservation_id='legacy-reservation'`).Scan(&original))

	barrier, err := control.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer barrier.Rollback()
	_, err = barrier.ExecContext(ctx, `LOCK TABLE business_account_credit_lifecycle IN ACCESS SHARE MODE`)
	require.NoError(t, err)
	start := func(db *sql.DB) <-chan error {
		result := make(chan error, 1)
		go func() { result <- applyRuntimeSchema(db) }()
		return result
	}
	waitForQuery := func(replica, event, query string) {
		t.Helper()
		require.Eventually(t, func() bool {
			var waiting bool
			err := observer.QueryRowContext(ctx, `
				SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE application_name=$1
				AND wait_event_type='Lock' AND wait_event=$2 AND query LIKE $3)`, replica, event, query).Scan(&waiting)
			return err == nil && waiting
		}, 5*time.Second, 15*time.Millisecond)
	}
	join := func(result <-chan error) {
		t.Helper()
		select {
		case err := <-result:
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatalf("schema application did not finish: %v", ctx.Err())
		}
	}
	firstBoot := start(first)
	waitForQuery("credit-schema-replica-a", "relation", `ALTER TABLE "business_account_credit_lifecycle" ADD COLUMN %`)
	secondBoot := start(second)
	waitForQuery("credit-schema-replica-b", "advisory", "SELECT pg_advisory_lock(%")
	require.NoError(t, barrier.Rollback())
	join(firstBoot)
	join(secondBoot)
	t.Log("PostgreSQL observed the first startup waiting on the legacy table and the second startup waiting on the schema advisory lock")

	var recovered string
	var contractVersion int
	var budget, multiplier int64
	require.NoError(t, observer.QueryRowContext(ctx, `
		SELECT (to_jsonb(l)-ARRAY['contract_version','usd_budget_micros','cost_multiplier'])::text,
			contract_version,usd_budget_micros,cost_multiplier
		FROM business_account_credit_lifecycle l WHERE reservation_id='legacy-reservation'`).
		Scan(&recovered, &contractVersion, &budget, &multiplier))
	require.Equal(t, original, recovered)
	require.Zero(t, contractVersion)
	require.Zero(t, budget)
	require.Zero(t, multiplier)
	t.Log("legacy row was preserved and gained zero values for the three declared columns")

	_, err = observer.ExecContext(ctx, `
		INSERT INTO business_account_credit_lifecycle
			(reservation_id,business_account_id,actor_identity,app_bundle_key,phase,lease_expires_at)
		VALUES ('new-defaults','fixture-account','fixture-actor','audio-tools','reserved',TIMESTAMPTZ '2025-01-03 03:04:05+00');
		INSERT INTO business_account_credit_lifecycle
			(reservation_id,business_account_id,actor_identity,app_bundle_key,phase,lease_expires_at,
			contract_version,usd_budget_micros,cost_multiplier,settlement_fingerprint,provider_receipt_id)
		VALUES ('v1-reservation','fixture-account','fixture-actor','audio-tools','settled',TIMESTAMPTZ '2025-01-04 03:04:05+00',
			1,1234567,3,'v1-fingerprint','v1-receipt');
		INSERT INTO ai_batch_pre_admission_cancellations
			(operation_id,account_id,actor_id,app_key,feature_id,livemode,expires_at)
		VALUES ('00000000-0000-4000-8000-000000005081','fixture-account','fixture-actor','audio-tools','audio-tools.stt',
			FALSE,TIMESTAMPTZ '2025-01-04 03:04:05+00')`)
	require.NoError(t, err)
	var originalV1 string
	require.NoError(t, observer.QueryRowContext(ctx, `
		SELECT to_jsonb(l)::text FROM business_account_credit_lifecycle l WHERE reservation_id='v1-reservation'`).Scan(&originalV1))
	firstBoot, secondBoot = start(first), start(second)
	join(firstBoot)
	join(secondBoot)

	require.NoError(t, observer.QueryRowContext(ctx, `
		SELECT to_jsonb(l)::text,contract_version,usd_budget_micros,cost_multiplier
		FROM business_account_credit_lifecycle l WHERE reservation_id='v1-reservation'`).
		Scan(&recovered, &contractVersion, &budget, &multiplier))
	require.Equal(t, originalV1, recovered)
	require.Equal(t, 1, contractVersion)
	require.EqualValues(t, 1234567, budget)
	require.EqualValues(t, 3, multiplier)
	var defaults, cancellation bool
	require.NoError(t, observer.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM business_account_credit_lifecycle WHERE reservation_id='new-defaults'
			AND contract_version=0 AND usd_budget_micros=0 AND cost_multiplier=0),
			EXISTS(SELECT 1 FROM ai_batch_pre_admission_cancellations WHERE operation_id='00000000-0000-4000-8000-000000005081'
			AND feature_id='audio-tools.stt' AND NOT livemode)`).Scan(&defaults, &cancellation))
	require.True(t, defaults)
	require.True(t, cancellation)
	t.Log("concurrent reapply preserved the stored V1 tuple, defaulted insert and early-cancellation record")
}
