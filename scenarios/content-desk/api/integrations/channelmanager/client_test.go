package channelmanager

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	channelmanagerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	channelmanagerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
)

type staticResolver struct{ url string }

func (r staticResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return r.url, nil
}

type releaseHandler struct {
	channelmanagerconnect.UnimplementedChannelManagerServiceHandler
}

func (releaseHandler) GetEligibility(_ context.Context, request *connect.Request[channelmanagerv1.GetEligibilityRequest]) (*connect.Response[channelmanagerv1.GetEligibilityResponse], error) {
	if request.Msg.IdentityId != "identity-1" {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&channelmanagerv1.GetEligibilityResponse{Eligibility: "eligible"}), nil
}

func (releaseHandler) SubmitReleaseV2(_ context.Context, request *connect.Request[channelmanagerv1.SubmitReleaseRequest]) (*connect.Response[channelmanagerv1.SubmitReleaseResponse], error) {
	if request.Msg.PackageDigest != "digest" || request.Msg.DecisionId != "decision" || request.Msg.IdempotencyKey != "release-1" || request.Msg.DraftRevisionId != "approved-revision-1" || len(request.Msg.AssetIds) != 1 || request.Msg.AssetIds[0] != "asset-1" || !request.Msg.DisclosureVisible {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&channelmanagerv1.SubmitReleaseResponse{Receipt: &channelmanagerv1.ReleaseReceipt{Id: "release-1", DraftId: "draft-1", DraftRevisionId: "approved-revision-1", PackageDigest: "digest", DecisionId: "decision", ActionId: "action-1", Status: "scheduled"}}), nil
}

type overviewHandler struct {
	channelmanagerconnect.UnimplementedChannelManagerServiceHandler
	identities []*channelmanagerv1.Identity
}

func (h overviewHandler) GetOverview(context.Context, *connect.Request[channelmanagerv1.GetOverviewRequest]) (*connect.Response[channelmanagerv1.GetOverviewResponse], error) {
	return connect.NewResponse(&channelmanagerv1.GetOverviewResponse{Identities: h.identities}), nil
}

func TestClientUsesGeneratedContractAndResolvedURL(t *testing.T) {
	_, handler := channelmanagerconnect.NewChannelManagerServiceHandler(releaseHandler{})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := &Client{resolver: staticResolver{url: server.URL}, http: server.Client()}
	receipt, err := client.SubmitRelease(context.Background(), Submission{IdentityID: "identity-1", Lane: "main", DraftID: "draft-1", DraftRevisionID: "approved-revision-1", IdempotencyKey: "release-1", AssetIDs: []string{"asset-1"}, DisclosureVisible: true, PackageDigest: "digest", DecisionID: "decision"})
	require.NoError(t, err)
	require.Equal(t, Receipt{ID: "release-1", ActionID: "action-1", Status: "scheduled"}, receipt)
	eligibility, err := client.CheckEligibility(context.Background(), Target{IdentityID: "identity-1", Lane: "main", Route: "manual", FormatKind: "image"})
	require.NoError(t, err)
	require.Equal(t, "eligible", eligibility.Status)
}

func TestClientRequiresExactDraftRevision(t *testing.T) {
	client := &Client{}
	_, err := client.SubmitRelease(context.Background(), Submission{IdentityID: "identity-1", Lane: "main", DraftID: "draft-1", IdempotencyKey: "release-1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "approved draft revision")
}

func TestConnectedSurfacesRequiresAnActiveIdentity(t *testing.T) {
	_, handler := channelmanagerconnect.NewChannelManagerServiceHandler(overviewHandler{identities: []*channelmanagerv1.Identity{
		{Id: "identity-warming", Status: "warming"},
		{Id: "identity-active", Status: "active"},
	}})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := &Client{resolver: staticResolver{url: server.URL}, http: server.Client()}

	state, err := client.ConnectedSurfaces(context.Background())
	require.NoError(t, err)
	require.True(t, state.Connected)
	require.Equal(t, overviewSource, state.Source)
	require.NotEmpty(t, state.ObservedAt)
}

func TestConnectedSurfacesReachableWithoutActiveIdentityIsDisconnected(t *testing.T) {
	_, handler := channelmanagerconnect.NewChannelManagerServiceHandler(overviewHandler{identities: []*channelmanagerv1.Identity{
		{Id: "identity-draft", Status: "draft"},
		{Id: "identity-retired", Status: "retired"},
	}})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := &Client{resolver: staticResolver{url: server.URL}, http: server.Client()}

	state, err := client.ConnectedSurfaces(context.Background())
	require.NoError(t, err)
	require.False(t, state.Connected)
	require.Equal(t, overviewSource, state.Source)
}
