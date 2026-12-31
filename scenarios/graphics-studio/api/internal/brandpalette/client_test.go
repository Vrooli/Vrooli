package brandpalette

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	brands "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands/brands_v1connect"
)

type paletteServer struct {
	rpc.UnimplementedBrandsServiceHandler
}

func (paletteServer) GetTokens(_ context.Context, req *connect.Request[brands.GetTokensRequest]) (*connect.Response[brands.GetTokensResponse], error) {
	if req.Msg.BrandId != "acme" {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(&brands.GetTokensResponse{Tokens: []*brands.Token{
		{Name: "$brand.primary", Value: "#BB0000"}, {Name: "$brand.accent", Value: "#12ABCD"},
	}}), nil
}

func TestFetchPreservesWorkspaceTokenNames(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(rpc.NewBrandsServiceHandler(paletteServer{}))
	server := httptest.NewServer(mux)
	defer server.Close()
	values, err := Fetch(t.Context(), server.Client(), server.URL+"/", "acme")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"$brand.primary": "#BB0000", "$brand.accent": "#12ABCD"}, values)
	_, err = Fetch(t.Context(), server.Client(), server.URL, "missing")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}
