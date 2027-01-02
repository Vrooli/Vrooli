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

	for _, invalid := range []string{"?preview_sha256=wrong", "?preview_sha256=" + asset.ContentSha256 + "&content_sha256=" + asset.ContentSha256} {
		res, err := http.Get(server.URL + "/api/v1/assets/" + asset.Id + "/content" + invalid)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusPreconditionFailed {
			t.Fatalf("unverified preview returned %d", res.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/assets/"+asset.Id+"/content?preview_sha256="+asset.ContentSha256, nil)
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

func TestExactTransferRejectsChangedBytesAndRevocation(t *testing.T) {
	ctx := context.Background()
	blobs := blobstore.NewFilesystemBlobStore(t.TempDir())
	h := NewConnectHandlerWithStore(core.New(), nil, blobs)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/assets/{id}/content", h.AssetContent)
	path, handler := studioconnect.NewStudioServiceHandler(h)
	router.PathPrefix(path).Handler(handler)
	server := httptest.NewServer(router)
	defer server.Close()
	c := studioconnect.NewStudioServiceClient(http.DefaultClient, server.URL)
	upload := &studiov1.IngestExternalAssetRequest{IdempotencyKey: "video:v1", Image: []byte("cut one"), MediaType: "video/mp4", Width: 1080, Height: 1920, AltText: "First cut", Provenance: &studiov1.ExternalProvenance{ProducingScenario: "video-studio", ProducerVersion: "v1"}}
	resp, err := c.IngestExternalAsset(ctx, connect.NewRequest(upload))
	if err != nil {
		t.Fatal(err)
	}
	asset := resp.Msg.Asset
	prior, err := c.IngestExternalAsset(ctx, connect.NewRequest(upload))
	if err != nil || prior.Msg.Asset.Id != asset.Id || asset.ByteLength != 7 || len(asset.ContentSha256) != 64 || asset.ReleaseVersion != "" || asset.ProducerVersion != "v1" {
		t.Fatalf("candidate replay: %+v / %v", prior, err)
	}
	upload.Image = []byte("cut two")
	if _, err = c.IngestExternalAsset(ctx, connect.NewRequest(upload)); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("changed upload accepted: %v", err)
	}
	read := connect.NewRequest(&studiov1.GetReleasedAssetReferenceRequest{AssetId: asset.Id})
	if _, err = c.GetReleasedAssetReference(ctx, read); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("unreleased read: %v", err)
	}
	release := connect.NewRequest(&studiov1.ReleaseAssetRequest{AssetId: asset.Id, ExpectedContentSha256: asset.ContentSha256})
	if _, err = c.ReleaseAsset(ctx, release); err == nil {
		t.Fatal("released without rights evidence")
	}
	release.Msg.RightsRef = "rights:fixture"
	first, err := c.ReleaseAsset(ctx, release)
	if err != nil {
		t.Fatal(err)
	}
	pin := first.Msg.Asset
	target := server.URL + "/api/v1/assets/" + asset.Id + "/content?release_version=" + pin.ReleaseVersion
	check := func(url string, status int) {
		t.Helper()
		r, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		if r.StatusCode != status || (status == 200 && buf.String() != "cut one") {
			t.Fatalf("transfer %d, %q", r.StatusCode, buf.String())
		}
	}
	check(target, http.StatusPreconditionFailed)
	target += "&content_sha256=" + pin.ContentSha256
	check(target, 200)
	replace := func(value string) {
		t.Helper()
		if err := blobs.Put(ctx, "external/"+asset.Id, strings.NewReader(value), "video/mp4"); err != nil {
			t.Fatal(err)
		}
	}
	replace("cut two")
	if _, err = c.GetReleasedAssetReference(ctx, read); connect.CodeOf(err) != connect.CodeDataLoss {
		t.Fatalf("swapped bytes: %v", err)
	}
	check(target, http.StatusPreconditionFailed)
	replace("cut one")
	withdraw := connect.NewRequest(&studiov1.WithdrawReleaseRequest{AssetId: asset.Id, ReleaseVersion: pin.ReleaseVersion, Reason: "expired rights"})
	if _, err = c.WithdrawRelease(ctx, withdraw); err != nil {
		t.Fatal(err)
	}
	check(target, http.StatusPreconditionFailed)
	if _, err = c.GetReleasedAssetReference(ctx, read); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("withdrawn read: %v", err)
	}
	second, err := c.ReleaseAsset(ctx, release)
	if err != nil || second.Msg.Asset.ReleaseVersion == pin.ReleaseVersion {
		t.Fatalf("stale version reused: %v", err)
	}
	if _, err = c.WithdrawRelease(ctx, withdraw); err == nil {
		t.Fatal("stale withdrawal succeeded")
	}
	check(target, http.StatusPreconditionFailed)
}

func TestCaptionCompanionIsBytePinnedWithoutPixelDimensions(t *testing.T) {
	h := NewConnectHandlerWithStore(core.New(), nil, blobstore.NewFilesystemBlobStore(t.TempDir()))
	m := &studiov1.IngestExternalAssetRequest{MediaType: "text/vtt", AltText: "English captions", Provenance: &studiov1.ExternalProvenance{ProducingScenario: "video-studio", ProducerVersion: "cut-7", Strategy: "captions"}}
	for _, invalid := range []string{"<html>not captions</html>", "WEBVTT\n\nNo timed cue", "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n\xff"} {
		m.Image = []byte(invalid)
		if _, err := h.IngestExternalAsset(t.Context(), connect.NewRequest(m)); err == nil {
			t.Fatal("invalid WebVTT accepted")
		}
	}
	m.Image = []byte("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n[Click]\n")
	res, err := h.IngestExternalAsset(t.Context(), connect.NewRequest(m))
	if err != nil {
		t.Fatal(err)
	}
	a := res.Msg.Asset
	if a.Status != "in_review" || a.Width != 0 || a.Height != 0 || a.ByteLength != int64(len(m.Image)) || a.ProducerVersion != "cut-7" || a.ContentSha256 == "" {
		t.Fatalf("caption track lost its cut or byte evidence %+v", a)
	}
}

func TestGeneratedCandidatePreviewRequiresTheObservedBytes(t *testing.T) {
	ctx := t.Context()
	blobs := blobstore.NewFilesystemBlobStore(t.TempDir())
	h := NewConnectHandlerWithStore(core.New(), nil, blobs)
	asset := &core.Asset{ID: "pending", BlobKey: "generated.png", Status: core.InReview, MediaType: "image/png"}
	h.studio.Assets[asset.ID] = asset
	put := func(data string) {
		if err := blobs.Put(ctx, asset.BlobKey, strings.NewReader(data), asset.MediaType); err != nil {
			t.Fatal(err)
		}
	}
	put("first")
	observed, err := h.GetAssetCandidate(ctx, connect.NewRequest(&studiov1.GetAssetCandidateRequest{AssetId: asset.ID}))
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/assets/{id}/content", h.AssetContent)
	preview := func(want int) {
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/assets/pending/content?preview_sha256="+observed.Msg.Asset.ContentSha256, nil))
		if res.Code != want {
			t.Fatalf("got %d, want %d", res.Code, want)
		}
	}
	preview(http.StatusOK)
	put("other")
	preview(http.StatusPreconditionFailed)
	if asset.ContentSHA256 != "" || asset.ReleaseVersion != "" {
		t.Fatal("a preview changed the stored asset")
	}
}
