package routing_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"google.golang.org/protobuf/proto"

	"ai-gateway/internal/providers"
	"ai-gateway/internal/routing"
	testdb "github.com/vrooli/api-core/databasetest"
)

func TestFallbackPersistsFailedResourceTelemetryAttemptAndReadsItBack(t *testing.T) {
	runner := roleRunner()
	failedOutput := `{"response":"discarded failure output","request_telemetry":{"contract_version":"ollama.resource.gateway.v1","operation":"generate","role":"chat.default","model":"qwen3.5:9b","runtime_profile_version":1,"context_window_tokens":4096,"requested_max_tokens":64,"admission_wait_ns":1200,"provider_duration_ns":91000000,"load_duration_ns":9000000,"prompt_eval_count":17,"prompt_eval_duration_ns":12000000,"eval_count":31,"eval_duration_ns":47000000,"total_duration_ns":72000000,"ttft_available":false,"ttft_status":"unavailable_buffered","gateway_queue_status":"outside_resource_scope","route_total_status":"outside_resource_scope","vram_status":"not_collected_by_resource","host_pressure_before":{"observed_at":"2026-11-25T00:00:00Z","mem_total_bytes":64000000000,"mem_available_bytes":32000000000},"host_pressure_after":{"observed_at":"2026-11-25T00:00:01Z","cpu_some_avg10":0.5}}}`
	runner.ErrorMatch = func(command providers.Command) error {
		if strings.Contains(command.String(), "resource-ollama gateway generate ") {
			runner.Results[command.String()] = providers.Result{Stdout: failedOutput}
			return errors.New("fixture provider failure")
		}
		return nil
	}
	runner.DefaultOK = true
	runner.Default = providers.Result{Stdout: `{"response":"fallback response"}`}
	db := newSchemaDB(t)
	repo := routing.NewSQLRepository(db)
	svc := newService(testAdapters(runner), repo)

	response, err := svc.Execute(context.Background(), baseRequest(sharedv1.Profile_PROFILE_LOCAL_FIRST), "hello")
	require.NoError(t, err)
	require.Equal(t, "succeeded", response.GetEvidence().GetStatus())
	require.True(t, response.GetEvidence().GetFallbackUsed())
	require.Len(t, response.GetEvidence().GetResourceAttempts(), 1)
	attempt := response.GetEvidence().GetResourceAttempts()[0]
	require.Equal(t, int32(1), attempt.GetAttempt())
	require.Equal(t, providers.ProviderOllama, attempt.GetProvider())
	require.Equal(t, "chat.default", attempt.GetResourceRole())
	require.Equal(t, int64(91_000_000), attempt.GetProviderDurationNs())
	require.Equal(t, int64(12_000_000), attempt.GetPromptEvalDurationNs())
	require.Equal(t, int64(47_000_000), attempt.GetEvalDurationNs())
	require.False(t, attempt.GetTtftAvailable())
	require.Equal(t, int64(64_000_000_000), attempt.GetHostPressureBefore().GetMemTotalBytes())
	require.Nil(t, attempt.GetHostPressureBefore().SwapFreeBytes)
	require.Equal(t, int64(32_000_000_000), attempt.GetHostPressureBefore().GetMemAvailableBytes())
	require.Nil(t, attempt.GetHostPressureAfter().MemorySomeAvg10)
	require.Equal(t, 0.5, attempt.GetHostPressureAfter().GetCpuSomeAvg10())
	require.NotContains(t, response.GetOutputText(), "discarded failure output")

	readBack, err := repo.Get(context.Background(), response.GetEvidence().GetEventId())
	require.NoError(t, err)
	require.True(t, proto.Equal(response.GetEvidence(), readBack), "all attempt fields and optional signal presence survive SQL readback")
	listed, err := repo.List(context.Background(), routing.EvidenceFilter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.True(t, proto.Equal(response.GetEvidence(), listed[0]), "the maintained list path returns typed attempts too")
	var storedTelemetry string
	require.NoError(t, db.QueryRow("SELECT resource_attempts_json FROM route_events WHERE event_id = ?", response.GetEvidence().GetEventId()).Scan(&storedTelemetry))
	require.NotContains(t, storedTelemetry, "discarded failure output", "only the typed telemetry is retained")
}

func TestRouteEvidenceSchemaAddsResourceAttemptsToExistingLedger(t *testing.T) {
	db := testdb.NewSQLite(t)
	oldSchema := strings.Replace(routing.Schema(), "  caller TEXT NOT NULL DEFAULT '',\n  resource_attempts_json TEXT NOT NULL DEFAULT '[]'\n", "  caller TEXT NOT NULL DEFAULT ''\n", 1)
	require.NotEqual(t, oldSchema, routing.Schema())
	require.NoError(t, database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(func() string { return oldSchema })))
	require.NoError(t, database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(routing.Schema)))
	require.NoError(t, routing.NewSQLRepository(db).Create(context.Background(), &routingv1.RouteEvidence{EventId: "legacy-schema", RequestId: "r", Status: "succeeded", CreatedAt: "2026-11-25T00:00:00Z"}))
	got, err := routing.NewSQLRepository(db).Get(context.Background(), "legacy-schema")
	require.NoError(t, err)
	require.Empty(t, got.GetResourceAttempts())
}
