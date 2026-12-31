package imagetools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brand-manager/internal/generation"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestCutoutUsesDefaultLocalProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params shared.AIParams
		if err := protojson.Unmarshal([]byte(r.FormValue("params")), &params); err != nil {
			t.Error(err)
		}
		if params.QualityPolicy != "fast" || params.FallbackPolicy != "local_only" || params.AllowByok {
			t.Errorf("unexpected cutout policy: %s", &params)
		}
		http.Error(w, `{"code":"model_missing","message":"Install a background removal model."}`, http.StatusConflict)
	}))
	defer srv.Close()
	c := NewClientWithResolver(func(context.Context) (string, error) { return srv.URL, nil }, srv.Client())
	_, err := c.RemoveBackground(t.Context(), generation.ImageRemoveBackgroundRequest{Source: []byte("image")})
	if err == nil || strings.Contains(err.Error(), "{") || !strings.Contains(err.Error(), "Install a background removal model.") {
		t.Fatalf("expected a readable provider hint, got %v", err)
	}
}
