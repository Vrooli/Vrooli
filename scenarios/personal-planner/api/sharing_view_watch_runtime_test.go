package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	cv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	cc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	sv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	sc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing/sharing_v1connect"
	wv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	wc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type sharingWatchResult struct {
	response *connect.Response[sv.ViewGrantedRecordsResponse]
	err      error
}

func sharingWatch(
	ctx context.Context,
	client sc.SharedViewerServiceClient,
	token string,
	request *sv.ViewGrantedRecordsRequest,
) <-chan sharingWatchResult {
	results := make(chan sharingWatchResult, 1)
	go func() {
		response, err := client.ViewGrantedRecords(ctx, workspaceRequest(request, token))
		results <- sharingWatchResult{response: response, err: err}
	}()
	return results
}

func awaitSharingWatch(t *testing.T, results <-chan sharingWatchResult, timeout time.Duration) sharingWatchResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(timeout):
		t.Fatal("SharedViewerService.ViewGrantedRecords did not return")
		return sharingWatchResult{}
	}
}

func sharingWatchHasNoData(result sharingWatchResult) bool {
	return result.response == nil || result.response.Msg == nil
}

// TestSharingViewGrantedRecordsHeldWatch proves a distinct recipient's typed
// Connect shared-viewer session watches only the projection explicitly granted
// by its owner. The projection fields avoid clock-derived values, so the
// expected projection and cursor stability are deterministic.
func TestSharingViewGrantedRecordsHeldWatch(t *testing.T) {
	const (
		ownerSubject    = "grant-watch-owner-fixture"
		viewerSubject   = "grant-watch-viewer-fixture"
		outsiderSubject = "grant-watch-outsider-fixture"
		publicResult    = "Deliver the watched prototype"
		initialBoundary = "2036-05-12"
		revisedBoundary = "2036-06-15"
		privateCriteria = "Private definition for held watch"
		privateResult   = "Private source result"
		unrelatedResult = "Unrelated second commitment"
	)
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	tokenExpiry := time.Now().UTC().Add(time.Hour)
	owner := workspaceJWT(t, key, ownerSubject, testAudience, tokenExpiry)
	viewer := workspaceJWT(t, key, viewerSubject, testAudience, tokenExpiry)
	outsider := workspaceJWT(t, key, outsiderSubject, testAudience, tokenExpiry)
	require.NotEqual(t, owner, viewer)
	ownerCode := shareFixtureRecipientCode(ownerSubject)
	viewerCode := shareFixtureRecipientCode(viewerSubject)
	grantExpiry := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()

	commitments := cc.NewCommitmentsServiceClient(server.Client(), server.URL)
	work := wc.NewWorkServiceClient(server.Client(), server.URL)
	shares := sc.NewSharingServiceClient(server.Client(), server.URL)
	sharedViewer := sc.NewSharedViewerServiceClient(server.Client(), server.URL)

	createdCommitment, err := commitments.CreateCommitment(ctx, workspaceRequest(&cv.CreateCommitmentRequest{
		Result: privateResult, DefinitionOfDone: privateCriteria,
		PromisedBoundary: initialBoundary, Timezone: "UTC", State: "active",
		Beneficiary: "Private beneficiary", Assumptions: "Private initial assumption",
		ScopeExclusions: "Private scope exclusion",
	}, owner))
	require.NoError(t, err)
	commitment := createdCommitment.Msg.GetCommitment()
	require.EqualValues(t, 1, commitment.GetRevision())

	draft := &sv.ShareDraft{
		RecipientCode: viewerCode, ExpiresAtUnixSeconds: grantExpiry,
		Fields:  []sv.SharedField{sv.SharedField_SHARED_FIELD_RESULT, sv.SharedField_SHARED_FIELD_PROMISED_BOUNDARY},
		Records: []*sv.ShareSelection{{CommitmentId: commitment.GetId(), PublicResult: publicResult}},
	}
	preview, err := shares.PreviewProjection(ctx, workspaceRequest(&sv.PreviewProjectionRequest{Draft: draft}, owner))
	require.NoError(t, err)
	createdGrant, err := shares.CreateGrant(ctx, workspaceRequest(&sv.CreateGrantRequest{
		Draft: draft, PreviewDigest: preview.Msg.GetPreviewDigest(),
	}, owner))
	require.NoError(t, err)
	grantID := createdGrant.Msg.GetGrant().GetGrantId()
	require.NotEmpty(t, grantID)

	expectedProjection := func(boundary string) *sv.ViewerProjection {
		return &sv.ViewerProjection{Commitments: []*sv.SharedCommitment{{
			Result:           proto.String(publicResult),
			PromisedBoundary: &sv.PromisedBoundary{Value: boundary, Timezone: "UTC"},
		}}}
	}

	initial, err := sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: grantID,
	}, viewer))
	require.NoError(t, err)
	require.True(t, proto.Equal(expectedProjection(initialBoundary), initial.Msg.GetProjection()))
	require.NotEmpty(t, initial.Msg.GetCursor())
	require.Contains(t, strings.ToLower(initial.Header().Get("Cache-Control")), "no-store")
	require.Equal(t, "no-referrer", initial.Header().Get("Referrer-Policy"))
	initialCursor := initial.Msg.GetCursor()

	for _, denied := range []struct {
		name  string
		token string
	}{
		{name: "unrelated recipient", token: outsider},
		{name: "owner is not the recipient", token: owner},
	} {
		response, err := sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{
			OwnerCode: ownerCode, GrantId: grantID, After: initialCursor,
		}, denied.token))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), denied.name)
		require.True(t, response == nil || response.Msg == nil, denied.name)
	}
	missingResponse, err := sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: uuid.NewString(), After: initialCursor,
	}, viewer))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	require.True(t, missingResponse == nil || missingResponse.Msg == nil)

	held := sharingWatch(ctx, sharedViewer, viewer, &sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: grantID, After: initialCursor,
	})
	time.Sleep(150 * time.Millisecond)

	// An omitted-field revision advances the owner's private commitment state
	// without changing the granted projection.
	omitted, err := commitments.ReviseCommitment(ctx, workspaceRequest(&cv.ReviseCommitmentRequest{
		Id: commitment.GetId(), ExpectedRevision: commitment.GetRevision(),
		PromisedBoundary: initialBoundary,
		Assumptions:      "Private assumption changed without changing the projection",
		ScopeExclusions:  "Private changed exclusion", Reason: "Private reason never granted",
	}, owner))
	require.NoError(t, err)
	require.Equal(t, initialBoundary, omitted.Msg.GetCommitment().GetPromisedBoundary())
	require.Greater(t, omitted.Msg.GetCommitment().GetRevision(), commitment.GetRevision())

	// Unrelated mutations in the same owner workspace must not advance the
	// projection cursor or wake its granted viewer.
	_, err = work.CreateWorkItem(ctx, workspaceRequest(&wv.CreateWorkItemRequest{
		Title: "Unrelated workspace work", RemainingMinutes: 15, IdempotencyKey: "grant-watch-unrelated-work",
	}, owner))
	require.NoError(t, err)
	_, err = commitments.CreateCommitment(ctx, workspaceRequest(&cv.CreateCommitmentRequest{
		Result: unrelatedResult, PromisedBoundary: "2037-01-01", Timezone: "UTC", State: "active",
	}, owner))
	require.NoError(t, err)

	select {
	case result := <-held:
		t.Fatalf("held viewer watch observed an omitted-only or unrelated change: err=%v", result.err)
	case <-time.After(1300 * time.Millisecond):
	}
	unchanged, err := sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: grantID,
	}, viewer))
	require.NoError(t, err)
	require.Equal(t, initialCursor, unchanged.Msg.GetCursor(),
		"unrelated mutations must not change the granted projection cursor")
	require.True(t, proto.Equal(expectedProjection(initialBoundary), unchanged.Msg.GetProjection()))

	revisedAt := time.Now()
	revised, err := commitments.ReviseCommitment(ctx, workspaceRequest(&cv.ReviseCommitmentRequest{
		Id: commitment.GetId(), ExpectedRevision: omitted.Msg.GetCommitment().GetRevision(),
		PromisedBoundary: revisedBoundary, Assumptions: "Private permitted assumption",
		ScopeExclusions: "Private scope exclusion", Reason: "Private permitted revision",
	}, owner))
	require.NoError(t, err)
	require.Equal(t, revisedBoundary, revised.Msg.GetCommitment().GetPromisedBoundary())
	wake := awaitSharingWatch(t, held, 3*time.Second)
	require.Less(t, time.Since(revisedAt), 3*time.Second,
		"a permitted owner update must appear within 3 seconds")
	require.NoError(t, wake.err)
	require.NotNil(t, wake.response)
	require.True(t, proto.Equal(expectedProjection(revisedBoundary), wake.response.Msg.GetProjection()),
		"held projection must contain exactly the granted fields: %v", wake.response.Msg.GetProjection())
	updatedCursor := wake.response.Msg.GetCursor()
	require.NotEmpty(t, updatedCursor)
	require.NotEqual(t, initialCursor, updatedCursor)
	require.Contains(t, strings.ToLower(wake.response.Header().Get("Cache-Control")), "no-store")
	require.Equal(t, "no-referrer", wake.response.Header().Get("Referrer-Policy"))
	encoded, err := protojson.Marshal(wake.response.Msg)
	require.NoError(t, err)
	for _, private := range []string{privateCriteria, privateResult, unrelatedResult, commitment.GetId(), grantID} {
		require.NotContains(t, string(encoded), private)
	}

	afterUpdate, err := sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: grantID,
	}, viewer))
	require.NoError(t, err)
	require.Equal(t, updatedCursor, afterUpdate.Msg.GetCursor())
	require.True(t, proto.Equal(expectedProjection(revisedBoundary), afterUpdate.Msg.GetProjection()))

	cancelCtx, cancel := context.WithCancel(ctx)
	cancelled := sharingWatch(cancelCtx, sharedViewer, viewer, &sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: grantID, After: updatedCursor,
	})
	time.Sleep(150 * time.Millisecond)
	cancel()
	cancelledResult := awaitSharingWatch(t, cancelled, 2*time.Second)
	require.Equal(t, connect.CodeCanceled, connect.CodeOf(cancelledResult.err))
	require.True(t, sharingWatchHasNoData(cancelledResult), "canceled held watch must not return data")

	revokeHold := sharingWatch(ctx, sharedViewer, viewer, &sv.ViewGrantedRecordsRequest{
		OwnerCode: ownerCode, GrantId: grantID, After: updatedCursor,
	})
	time.Sleep(150 * time.Millisecond)
	_, err = shares.RevokeGrant(ctx, workspaceRequest(&sv.RevokeGrantRequest{GrantId: grantID}, owner))
	require.NoError(t, err)
	revokedResult := awaitSharingWatch(t, revokeHold, 3*time.Second)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(revokedResult.err))
	require.True(t, sharingWatchHasNoData(revokedResult), "revoked held watch must not return stale data")

	for _, after := range []string{"", updatedCursor} {
		response, err := sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{
			OwnerCode: ownerCode, GrantId: grantID, After: after,
		}, viewer))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "after=%q", after)
		require.True(t, response == nil || response.Msg == nil, "after=%q", after)
	}
}
