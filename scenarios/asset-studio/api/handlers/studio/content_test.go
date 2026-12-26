package studio

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	core "asset-studio/internal/studio"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	studiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
	studioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
)

func TestIngestVideoAndStreamWithRange(t *testing.T) {
	blobs := blobstore.NewFilesystemBlobStore(t.TempDir())
	h := NewConnectHandlerWithStore(core.New(), nil, blobs)
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	resp, err := h.IngestExternalAsset(context.Background(), connect.NewRequest(&studiov1.IngestExternalAssetRequest{
		Image:     payload,
		MediaType: "video/mp4",
		AltText:   "A launch film showing one workspace workflow",
		Width:     1920,
		Height:    1080,
		ActorId:   "operator",
		ActorKind: "operator",
		Provenance: &studiov1.ExternalProvenance{
			ProducingScenario: "video-studio",
			Strategy:          "rendered",
			ModelBacked:       false,
			Parameters:        `{"codec":"h264","fps":30}`,
		},
	}))
	if err != nil {
		t.Fatalf("video ingest refused: %v", err)
	}
	asset := resp.Msg.Asset
	if asset.MediaType != "video/mp4" || asset.Width != 1920 || asset.Height != 1080 || asset.Status != "in_review" {
		t.Fatalf("unexpected ingested video asset: %+v", asset)
	}

	router := mux.NewRouter()
	router.HandleFunc("/api/v1/assets/{id}/content", h.AssetContent).Methods(http.MethodGet, http.MethodHead)
	server := httptest.NewServer(router)
	defer server.Close()

	get, err := http.Get(server.URL + "/api/v1/assets/" + asset.Id + "/content")
	if err != nil {
		t.Fatal(err)
	}
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(get.Body)
	_ = get.Body.Close()
	if get.StatusCode != http.StatusOK || get.Header.Get("Content-Type") != "video/mp4" || !bytes.Equal(body.Bytes(), payload) {
		t.Fatalf("stream status=%d type=%s body=%q", get.StatusCode, get.Header.Get("Content-Type"), body.String())
	}

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/assets/"+asset.Id+"/content", nil)
	req.Header.Set("Range", "bytes=10-19")
	partial, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	part := new(bytes.Buffer)
	_, _ = part.ReadFrom(partial.Body)
	_ = partial.Body.Close()
	if partial.StatusCode != http.StatusPartialContent || part.String() != "abcdefghij" {
		t.Fatalf("range status=%d body=%q", partial.StatusCode, part.String())
	}

	h.mu.Lock()
	h.studio.Assets[asset.Id].Status = "discarded"
	h.mu.Unlock()
	missing, err := http.Get(server.URL + "/api/v1/assets/" + asset.Id + "/content")
	if err != nil {
		t.Fatal(err)
	}
	_ = missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("discarded asset content status=%d", missing.StatusCode)
	}
}

func TestIngestExternalAssetAcceptsConnectJSONVideoPayload(t *testing.T) {
	blobs := blobstore.NewFilesystemBlobStore(t.TempDir())
	h := NewConnectHandlerWithStore(core.New(), nil, blobs)
	path, handler := studioconnect.NewStudioServiceHandler(h)
	router := mux.NewRouter()
	router.PathPrefix(path).Handler(handler)
	server := httptest.NewServer(router)
	defer server.Close()

	body := `{"image":"dmlkZW8tYnl0ZXM=","mediaType":"video/mp4","altText":"Launch film proof","width":1920,"height":1080,"actorId":"operator","actorKind":"operator","provenance":{"producingScenario":"video-studio","strategy":"rendered","modelBacked":false,"parameters":"{\"media_role\":\"picture\"}"}}`
	resp, err := http.Post(server.URL+"/vrooli.asset_studio.v1.studio.StudioService/IngestExternalAsset", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := new(bytes.Buffer)
	_, _ = buf.ReadFrom(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(buf.String(), `"mediaType":"video/mp4"`) {
		t.Fatalf("connect JSON ingest status=%d body=%s", resp.StatusCode, buf.String())
	}
}
