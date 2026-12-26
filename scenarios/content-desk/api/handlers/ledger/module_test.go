package ledger

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"content-desk/internal/artifacts"
	"content-desk/internal/claims"
	localdb "content-desk/internal/database"
	internalledger "content-desk/internal/ledger"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	ledgerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/ledger"
	ledgerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/ledger/ledger_v1connect"
)

// [REQ:CHANMGR-P1-007] The generated Content Desk ingress accepts one metric
// sample identity exactly once, proving the replay-safe handoff contract.
func TestIngestMetricSampleOverConnectIsIdempotent(t *testing.T) {
	db := databasetest.NewSQLite(t)
	var err error
	if err = database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(artifacts.Schema), database.SchemaProviderFunc(claims.Schema), database.SchemaProviderFunc(internalledger.Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := ledgerconnect.NewLedgerServiceClient(http.DefaultClient, server.URL)
	req := &ledgerv1.IngestMetricSampleRequest{SampleId: "sample-connect", ReleaseId: "release-connect", DraftId: "draft-connect", Metric: "impressions", Value: 55, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	first, err := client.IngestMetricSample(t.Context(), connect.NewRequest(req))
	if err != nil || !first.Msg.Accepted {
		t.Fatalf("first=%v err=%v", first, err)
	}
	second, err := client.IngestMetricSample(t.Context(), connect.NewRequest(req))
	if err != nil || second.Msg.SampleId != first.Msg.SampleId {
		t.Fatalf("second=%v err=%v", second, err)
	}
}

// [REQ:CONTENTD-P2-001] The read surface reports a measured zero as present and
// a draft with no samples as missing, so the two are never conflated.
func TestGetDraftMetricsOverConnectDistinguishesZeroFromMissing(t *testing.T) {
	db := databasetest.NewSQLite(t)
	var err error
	if err = database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(artifacts.Schema), database.SchemaProviderFunc(claims.Schema), database.SchemaProviderFunc(internalledger.Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := ledgerconnect.NewLedgerServiceClient(http.DefaultClient, server.URL)

	if _, err = client.IngestMetricSample(t.Context(), connect.NewRequest(&ledgerv1.IngestMetricSampleRequest{SampleId: "zero-connect", ReleaseId: "release-connect", DraftId: "draft-zero-connect", Metric: "impressions", Value: 0, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)})); err != nil {
		t.Fatal(err)
	}
	present, err := client.GetDraftMetrics(t.Context(), connect.NewRequest(&ledgerv1.GetDraftMetricsRequest{DraftId: "draft-zero-connect", StaleAfterDays: 30}))
	if err != nil || !present.Msg.HasMeasurements || len(present.Msg.Readings) != 1 || present.Msg.Readings[0].Value != 0 || present.Msg.Readings[0].State != internalledger.MetricStateMeasured {
		t.Fatalf("present=%v err=%v", present, err)
	}
	absent, err := client.GetDraftMetrics(t.Context(), connect.NewRequest(&ledgerv1.GetDraftMetricsRequest{DraftId: "draft-none-connect", StaleAfterDays: 30}))
	if err != nil || absent.Msg.HasMeasurements || len(absent.Msg.Readings) != 0 {
		t.Fatalf("absent=%v err=%v", absent, err)
	}
}

func TestListPublishRecordsForDraftsNeverReturnsUnrelatedRows(t *testing.T) {
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db,
		database.SchemaProviderFunc(localdb.SystemSchema),
		database.SchemaProviderFunc(artifacts.Schema),
		database.SchemaProviderFunc(claims.Schema),
		database.SchemaProviderFunc(internalledger.Schema),
	))
	repo := internalledger.NewSQLiteRepository(db)
	for _, draftID := range []string{"mp1-a", "mp1-b", "unrelated"} {
		_, err := repo.RecordPublish(t.Context(), internalledger.PublishRecord{ID: "publish-" + draftID, DraftID: draftID, PublishedURL: "https://example.test/" + draftID, PlatformPostID: draftID})
		require.NoError(t, err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := ledgerconnect.NewLedgerServiceClient(http.DefaultClient, server.URL)
	response, err := client.ListPublishRecordsForDrafts(t.Context(), connect.NewRequest(&ledgerv1.ListPublishRecordsForDraftsRequest{DraftIds: []string{"mp1-a", "mp1-b"}}))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"mp1-a", "mp1-b"}, response.Msg.DraftIds)
	require.Len(t, response.Msg.PublishRecords, 2)
	for _, row := range response.Msg.PublishRecords {
		require.Contains(t, []string{"mp1-a", "mp1-b"}, row.DraftId)
		require.NotContains(t, row.PublishedUrl, "unrelated")
	}
	_, err = client.ListPublishRecordsForDrafts(t.Context(), connect.NewRequest(&ledgerv1.ListPublishRecordsForDraftsRequest{}))
	require.Error(t, err, "empty scope must not fall back to the global list")
}
