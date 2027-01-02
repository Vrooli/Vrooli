package channelmanager

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"channel-manager/integrations/assetstudio"
	"channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"

	"github.com/gorilla/mux"
)

type captionReader struct{ deliveryStub }

func (c *captionReader) Drafts(_ context.Context, id string) ([]contentdesk.Draft, error) {
	return []contentdesk.Draft{{ID: id, Body: "A caption", Revision: "r2"}}, nil
}

func TestComposerReadRoutes(t *testing.T) {
	assets := &assetResolverStub{reference: assetstudio.Reference{ID: "a1", MediaType: "image/png"}}
	reader := &captionReader{}
	router := mux.NewRouter()
	moduleWithAssetResolver(nil, core.Store{}, reader, nil, assets).Mount(router)
	for _, tt := range []struct {
		path   string
		status int
		want   string
	}{
		{"/api/v1/released-asset?id=a1", 200, `"mediaType":"image/png"`},
		{"/api/v1/released-asset?id=changed", 502, "could not confirm"},
		{"/api/v1/released-asset?q=missing", 502, "Could not search"},
		{"/api/v1/content-drafts?id=d1", 200, `"revision":"r2"`},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if w.Code != tt.status || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s: %d %s", tt.path, w.Code, w.Body)
		}
	}
	if reader.release.ReceiptID != "" || reader.metric.ID != "" {
		t.Fatal("Reading a draft delivered publication evidence")
	}
}
