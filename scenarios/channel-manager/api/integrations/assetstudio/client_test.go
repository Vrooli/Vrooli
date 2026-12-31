package assetstudio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/search"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/search/search_v1connect"
	studiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
	studioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
)

type staticResolver struct{ url string }

func (r staticResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return r.url, nil
}

type studioHandler struct {
	studioconnect.UnimplementedStudioServiceHandler
}

func (studioHandler) GetReleasedAssetReference(_ context.Context, request *connect.Request[studiov1.GetReleasedAssetReferenceRequest]) (*connect.Response[studiov1.GetReleasedAssetReferenceResponse], error) {
	if request.Msg.AssetId != "asset-1" {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(&studiov1.GetReleasedAssetReferenceResponse{Asset: &studiov1.AssetReference{Id: "asset-1", Status: "released"}}), nil
}

// [REQ:CHANMGR-P1-003] The client resolves only a released metadata reference;
// it neither requests nor has a route for artifact bytes.
func TestClientResolvesReleasedAssetReference(t *testing.T) {
	path, handler := studioconnect.NewStudioServiceHandler(studioHandler{})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := &Client{resolver: staticResolver{url: server.URL}, http: server.Client()}
	reference, err := client.ResolveReleasedAsset(t.Context(), "asset-1")
	if err != nil || reference.ID != "asset-1" {
		t.Fatalf("reference=%+v err=%v", reference, err)
	}
}

type searchHandler struct {
	searchconnect.UnimplementedSearchServiceHandler
}

func (searchHandler) Search(_ context.Context, request *connect.Request[searchv1.SearchRequest]) (*connect.Response[searchv1.SearchResponse], error) {
	if request.Msg.Query != "valley" {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&searchv1.SearchResponse{Results: []*searchv1.SearchResult{
		{Id: "identity", Title: "Unrelated", Kind: "identity"},
		{Id: "a1", Title: "Valley", Kind: "released-asset", Snippet: "Private metadata"},
	}}), nil
}

type changedHandler struct {
	studioconnect.UnimplementedStudioServiceHandler
}

func (changedHandler) GetReleasedAssetReference(_ context.Context, request *connect.Request[studiov1.GetReleasedAssetReferenceRequest]) (*connect.Response[studiov1.GetReleasedAssetReferenceResponse], error) {
	a := &studiov1.AssetReference{Id: "a1", Status: "released", AltText: "Valley", MediaType: "image/png", AiGenerated: true, Disclosure: "Generated image"}
	if request.Msg.AssetId == "draft" {
		a.Id = "draft"
		a.Status = "draft"
	}
	return connect.NewResponse(&studiov1.GetReleasedAssetReferenceResponse{Asset: a}), nil
}

func TestComposerSearchAndRelease(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(searchconnect.NewSearchServiceHandler(searchHandler{}))
	mux.Handle(studioconnect.NewStudioServiceHandler(changedHandler{}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := &Client{resolver: staticResolver{server.URL}, http: server.Client()}
	items, err := client.SearchReleased(t.Context(), "valley")
	if err != nil || len(items) != 1 || items[0].ID != "a1" || items[0].Alt != "Valley" {
		t.Fatalf("search: %+v %v", items, err)
	}
	for _, id := range []string{"draft", "different"} {
		if _, err := client.ResolveReleasedAsset(t.Context(), id); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	ref, err := client.ResolveReleasedAsset(t.Context(), "a1")
	if err != nil || !ref.AI || ref.Disclosure != "Generated image" || ref.MediaType != "image/png" {
		t.Fatalf("ref: %+v %v", ref, err)
	}
}
