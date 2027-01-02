package models

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog/catalog_v1connect"
	inventory "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory/inventory_v1connect"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type testInventory struct {
	inventory_v1connect.UnimplementedInventoryServiceHandler
	catalog_v1connect.UnimplementedCatalogServiceHandler
	calls []string
}

func (*testInventory) GetCapabilityCatalog(context.Context, *connect.Request[catalog.GetCapabilityCatalogRequest]) (*connect.Response[common.AIGatewayCapabilityCatalog], error) {
	resp := &common.AIGatewayCapabilityCatalog{Providers: []*common.AIGatewayProvider{{Id: "on-device", Locality: "local"}, {Id: "hosted", Locality: "remote"}}}
	for _, id := range []string{"write.default", "write.human", "write.diverse", "write.cadence", "author.generator"} {
		resp.Roles = append(resp.Roles, &common.AIGatewayRole{Id: id, Candidates: []*common.AIGatewayRoleCandidate{{Provider: "hosted", ResourceRole: "other"}, {Provider: "on-device", ResourceRole: "writing.local"}}})
	}
	return connect.NewResponse(resp), nil
}
func (i *testInventory) ListProviderRoles(_ context.Context, r *connect.Request[inventory.ListProviderRolesRequest]) (*connect.Response[inventory.ListProviderRolesResponse], error) {
	i.calls = append(i.calls, r.Msg.GetProvider())
	return connect.NewResponse(&inventory.ListProviderRolesResponse{Roles: []*inventory.ProviderRole{
		{Provider: "on-device", Role: "writing.local", Locality: "local", Model: "personal-v2", Status: "available"},
		{Provider: "on-device", Role: "writing.local", Locality: "remote", Model: "not-local"},
		{Provider: "wrong", Role: "writing.local", Locality: "local", Model: "wrong"},
	}}), nil
}
func TestLocalWritingBindingsFollowGatewayCandidates(t *testing.T) {
	inv := &testInventory{}
	mux := http.NewServeMux()
	mux.Handle(catalog_v1connect.NewCatalogServiceHandler(inv))
	mux.Handle(inventory_v1connect.NewInventoryServiceHandler(inv))
	server := httptest.NewServer(mux)
	defer server.Close()
	list := append([]writingRole(nil), modelRoles...)
	require.True(t, describeLocalModels(t.Context(), server.URL, list))
	require.Equal(t, []string{"on-device"}, inv.calls)
	for _, role := range list {
		require.Len(t, role.Local, 1)
		require.Equal(t, "personal-v2", role.Local[0].Model)
	}
	require.Empty(t, modelRoles[0].Local)
	require.False(t, SupportsRole("author.generator"))
}
