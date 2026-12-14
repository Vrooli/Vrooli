package journal

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"source-ledger/internal/classification"
	internaljournal "source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/testutil/mocks"

	"github.com/vrooli/api-core/provenance"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
)

func newHandler(t *testing.T) *connectHandler {
	t.Helper()
	db := openJournalTestDB(t, "file:journal-handler?mode=memory&cache=shared")
	return NewConnectHandler(internaljournal.NewService(internaljournal.NewSQLiteRepository(db.Primary()), &mocks.FakeInference{ClassifyOut: "decision", EmbedOut: []float64{0.1}}), nil)
}

func TestAppendDerivesCorrelationOnlyFromVerifiedProvenance(t *testing.T) { // [REQ:VMEM-P1-002]
	h := newHandler(t)
	ctx := provenance.NewContext(context.Background(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, ProfileKey: "profile-verified", RunID: "run-verified", WorkflowExecutionID: "workflow-verified", Invocation: provenance.Invocation{Scenario: "test-harness"}})
	resp, err := h.AppendEntry(ctx, connect.NewRequest(&journalv1.AppendEntryRequest{Body: "correlated", Correlation: &journalv1.Correlation{RunId: "forged"}}))
	require.NoError(t, err)
	require.Equal(t, "run-verified", resp.Msg.GetEntry().GetCorrelation().GetRunId())
	require.Equal(t, "workflow-verified", resp.Msg.GetEntry().GetCorrelation().GetWorkflowExecutionId())
	require.Equal(t, provenance.ActorAgent, resp.Msg.GetEntry().GetCorrelation().GetActorKind())
	require.Equal(t, "profile-verified", resp.Msg.GetEntry().GetAttribution().GetActorId())
	require.Equal(t, provenance.ActorAgent, resp.Msg.GetEntry().GetAttribution().GetActorKind())
	require.Equal(t, "test-harness", resp.Msg.GetEntry().GetAttribution().GetSourceRuntime())
	require.Equal(t, provenance.VerificationVerified, resp.Msg.GetEntry().GetAttribution().GetVerificationStatus())

	uncorrelated, err := h.AppendEntry(context.Background(), connect.NewRequest(&journalv1.AppendEntryRequest{Body: "outside a run", Correlation: &journalv1.Correlation{RunId: "forged"}}))
	require.NoError(t, err)
	require.Empty(t, uncorrelated.Msg.GetEntry().GetCorrelation().GetRunId())
	require.Equal(t, provenance.VerificationAbsent, uncorrelated.Msg.GetEntry().GetAttribution().GetVerificationStatus())
	require.Empty(t, uncorrelated.Msg.GetEntry().GetAttribution().GetActorId())
}

func TestAppendPreservesHarnessObservationWithoutRunAttribution(t *testing.T) {
	h := newHandler(t)
	ctx := provenance.NewContext(context.Background(), provenance.Provenance{Invocation: provenance.Invocation{HarnessSessionID: "claude-session-1", HarnessKind: "claude-code"}})
	resp, err := h.AppendEntry(ctx, connect.NewRequest(&journalv1.AppendEntryRequest{Body: "observed channel"}))
	require.NoError(t, err)
	attribution := resp.Msg.GetEntry().GetAttribution()
	require.Equal(t, "claude-session-1", attribution.GetHarnessSessionId())
	require.Equal(t, "claude-code", attribution.GetHarnessKind())
	require.Equal(t, provenance.VerificationAbsent, attribution.GetVerificationStatus())
	require.Empty(t, resp.Msg.GetEntry().GetCorrelation().GetRunId())
	require.Empty(t, attribution.GetActorId())
}

func TestConnectHandlerAppendGetAndList(t *testing.T) { // [REQ:VMEM-P0-002] [REQ:SL-P0-004]
	h := newHandler(t)
	ctx := context.Background()
	appended, err := h.AppendEntry(ctx, connect.NewRequest(&journalv1.AppendEntryRequest{Body: "Keep immutable evidence", Kind: "observation", FacetId: "decision"}))
	require.NoError(t, err)
	require.NotEmpty(t, appended.Msg.GetEntry().GetId())
	require.Equal(t, "decision", appended.Msg.GetEntry().GetFacetId())
	require.Len(t, appended.Msg.GetEntry().GetFacetTexts(), 1)

	got, err := h.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Id: appended.Msg.GetEntry().GetId()}))
	require.NoError(t, err)
	require.Equal(t, appended.Msg.GetEntry().GetId(), got.Msg.GetEntry().GetId())

	listed, err := h.ListEntries(ctx, connect.NewRequest(&journalv1.ListEntriesRequest{Limit: 10, FacetId: "decision"}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetEntries(), 1)
}

func TestForwardJournalPagesUseAppendOrderAcrossNonmonotonicTimestamps(t *testing.T) {
	h := newHandler(t)
	ctx := context.Background()
	scope := "team:migration-proof"
	base := time.Date(2026, 11, 27, 7, 0, 0, 0, time.UTC)
	for _, input := range []internaljournal.Entry{
		{ID: "z-first", Scope: scope, CreatedAt: base.Add(time.Hour)},
		{ID: "a-second", Scope: scope, CreatedAt: base},
		{ID: "other-scope", Scope: "team:other", CreatedAt: base},
		{ID: "c-third", Scope: scope, CreatedAt: base},
		{ID: "b-fourth", Scope: scope, CreatedAt: base.Add(-time.Hour)},
		{ID: "y-fifth", Scope: scope, CreatedAt: base.Add(2 * time.Hour)},
	} {
		input.Body = input.ID
		_, err := h.service.Append(ctx, input)
		require.NoError(t, err)
	}
	var ids []string
	cursor := ""
	for range 3 {
		resp, err := h.ListEntries(ctx, connect.NewRequest(&journalv1.ListEntriesRequest{Scope: scope, Cursor: cursor, Limit: 2}))
		require.NoError(t, err)
		for _, entry := range resp.Msg.GetEntries() {
			ids = append(ids, entry.GetId())
		}
		cursor = resp.Msg.GetNextCursor()
	}
	require.Empty(t, cursor)
	require.Equal(t, []string{"z-first", "a-second", "c-third", "b-fourth", "y-fifth"}, ids)

	chronological, err := h.service.List(policy.WithScope(ctx, scope), 10)
	require.NoError(t, err)
	require.Equal(t, "b-fourth", chronological[0].ID)
	recent, err := h.ListEntries(ctx, connect.NewRequest(&journalv1.ListEntriesRequest{Scope: scope, NewestFirst: true, Limit: 1}))
	require.NoError(t, err)
	require.Equal(t, "y-fifth", recent.Msg.GetEntries()[0].GetId())
}

func TestConnectHandlerValidatesAndMapsMissingEntry(t *testing.T) {
	h := newHandler(t)
	_, err := h.AppendEntry(context.Background(), connect.NewRequest(&journalv1.AppendEntryRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.GetEntry(context.Background(), connect.NewRequest(&journalv1.GetEntryRequest{Id: "missing"}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestListClassificationNoticesRejectsUnknownCategory(t *testing.T) {
	h := newHandler(t)
	h.classifier = classification.NewService(nil, nil, []classification.Category{{ID: "known-category"}})
	_, err := h.ListClassificationNotices(context.Background(), connect.NewRequest(
		&journalv1.ListClassificationNoticesRequest{Scope: "agent-memory", CategoryId: "unknown-category", Limit: 100},
	))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestGetImportedEntryByScopedStableIdentity(t *testing.T) {
	h := newHandler(t)
	ctx := context.Background()
	p := &journalv1.ImportProvenance{Runtime: "learning/v1", SourceLocator: "stable-attempt", ContentHash: "immutable-attempt"}
	appended, err := h.AppendEntry(ctx, connect.NewRequest(&journalv1.AppendEntryRequest{Scope: "owner-usage", Body: "attempt", Kind: "task-record", ImportProvenance: p}))
	require.NoError(t, err)
	got, err := h.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Scope: "owner-usage", ImportProvenance: p}))
	require.NoError(t, err)
	require.Equal(t, appended.Msg.Entry.Id, got.Msg.Entry.Id)
	require.NotEqual(t, p.SourceLocator, got.Msg.Entry.Id)
	_, err = h.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Scope: "other-usage", ImportProvenance: p}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Id: got.Msg.Entry.Id, ImportProvenance: p}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{ImportProvenance: &journalv1.ImportProvenance{Runtime: "learning/v1"}}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestWorkRecordRequiresEveryNarrativeField(t *testing.T) { // [REQ:VMEM-P1-001]
	h := newHandler(t)
	_, err := h.AppendEntry(context.Background(), connect.NewRequest(&journalv1.AppendEntryRequest{Body: "record", Kind: "work-record", Trigger: "request", Approach: "implemented", Evidence: "tests"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	resp, err := h.AppendEntry(context.Background(), connect.NewRequest(&journalv1.AppendEntryRequest{Body: "record", Kind: "work-record", Trigger: "request", Approach: "implemented", Evidence: "tests", Outcome: "passed"}))
	require.NoError(t, err)
	require.Contains(t, resp.Msg.GetEntry().GetBody(), "Outcome: passed")
}
