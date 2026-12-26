package journal

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"

	"source-ledger/internal/access"
	"source-ledger/internal/forest"
	internaljournal "source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"
)

type delayedJournalList struct {
	*connectHandler
	loaded, release chan struct{}
}

func (h *delayedJournalList) ListEntries(ctx context.Context, req *connect.Request[journalv1.ListEntriesRequest]) (*connect.Response[journalv1.ListEntriesResponse], error) {
	resp, err := h.connectHandler.ListEntries(ctx, req)
	if err != nil || req.Msg.GetLimit() != 1 {
		return resp, err
	}
	close(h.loaded)
	select {
	case <-h.release:
		return resp, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestTransportRejectsJournalPayloadPreparedBeforeQuarantine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db := openJournalTestDB(t, "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, apidb.EnsureSchemas(ctx, db.Primary(), apidb.SchemaProviderFunc(access.Schema), apidb.SchemaProviderFunc(forest.Schema)))
	require.NoError(t, policy.NewRegistry(db.Primary()).Ensure(ctx, policy.Config{}))
	service := internaljournal.NewService(internaljournal.NewSQLiteRepository(db.Primary()), nil)
	handler := NewConnectHandler(service, nil)
	handler.trust = sourcepolicy.NewRepository(db.Primary())
	delayed := &delayedJournalList{connectHandler: handler, loaded: make(chan struct{}), release: make(chan struct{})}
	_, transport := journalconnect.NewJournalServiceHandler(delayed, access.ConnectOptions()...)
	gate := &access.Gate{
		Service:   access.NewService(access.NewSQLiteRepository(db.Primary(), db.Reader()), time.Now),
		IsPrivate: func(context.Context) bool { return true },
		TrustRevision: func(ctx context.Context, scope string) (int64, error) {
			return sourcepolicy.Revision(ctx, db.Reader(), scope)
		},
	}
	server := httptest.NewServer(gate.Middleware(transport))
	t.Cleanup(server.Close)
	client := journalconnect.NewJournalServiceClient(server.Client(), server.URL)
	input := &journalv1.AppendEntryRequest{
		Body: "revocable claim", Kind: "observation", RequestKey: "evidence-1",
		Source: &sharedv1.SourceReference{SourceId: "supplier", EvidenceChainId: "certificate-1", ArtifactUri: "urn:certificate"},
	}
	added, err := client.AppendEntry(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	entry := added.Msg.GetEntry()
	require.Equal(t, access.LocalOwner, entry.GetSubmitter().GetPrincipalId())
	require.Equal(t, "supplier", entry.GetSource().GetSourceId())
	type outcome struct {
		result *connect.Response[journalv1.ListEntriesResponse]
		err    error
	}
	inflight := make(chan outcome, 1)
	go func() {
		result, err := client.ListEntries(ctx, connect.NewRequest(&journalv1.ListEntriesRequest{Limit: 1}))
		inflight <- outcome{result, err}
	}()
	select {
	case <-delayed.loaded:
	case <-ctx.Done():
		t.Fatal("journal list never reached release boundary")
	}
	revision := int64(0)
	decision, err := client.SetSourceTrust(ctx, connect.NewRequest(&journalv1.SetSourceTrustRequest{
		Target: &sharedv1.TrustTarget{Identifier: &sharedv1.TrustTarget_EvidenceChainId{EvidenceChainId: "certificate-1"}},
		State:  sharedv1.TrustState_TRUST_STATE_QUARANTINED, Reason: "withdrawn", ExpectedRevision: &revision,
	}))
	require.NoError(t, err)
	require.Equal(t, "0.1", decision.Header().Get(access.RevisionHeader))
	close(delayed.release)
	select {
	case got := <-inflight:
		require.Nil(t, got.result)
		require.Equal(t, connect.CodeAborted, connect.CodeOf(got.err))
	case <-ctx.Done():
		t.Fatal("journal list never finished after quarantine")
	}

	_, err = client.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Id: entry.GetId()}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	list, err := client.ListEntries(ctx, connect.NewRequest(&journalv1.ListEntriesRequest{Limit: 2}))
	require.NoError(t, err)
	require.Empty(t, list.Msg.GetEntries())
	replay, err := client.AppendEntry(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	require.True(t, replay.Msg.GetExisting())
	require.Equal(t, entry.GetId(), replay.Msg.GetEntry().GetId())
	require.Empty(t, replay.Msg.GetEntry().GetBody())
	audit, err := client.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Id: entry.GetId(), Audit: true}))
	require.NoError(t, err)
	require.Equal(t, input.GetBody(), audit.Msg.GetEntry().GetBody())
	require.Equal(t, sharedv1.TrustState_TRUST_STATE_QUARANTINED, audit.Msg.GetEntry().GetTrust())
	history, err := client.ListSourceTrust(ctx, connect.NewRequest(&journalv1.ListSourceTrustRequest{}))
	require.NoError(t, err)
	require.Len(t, history.Msg.GetDecisions(), 1)
	require.Equal(t, access.LocalOwner, history.Msg.GetDecisions()[0].GetReviewerId())
}
