package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/vrooli/api-core/storage"
	"video-studio/internal/importer"
	"video-studio/internal/library"
	"video-studio/internal/store"
)

type testEnv struct {
	server   *httptest.Server
	store    *store.Store
	resolver *library.Resolver
	root     string
	dir      string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "video-studio.db")
	dsn, err := storage.SQLiteDSNAt(dbPath, storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	st := store.New(db)
	if err := st.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	resolver, err := library.NewResolver(library.SelfScenario)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	resolver = resolver.WithRootOverride(root)
	srv := New(st, resolver)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &testEnv{server: ts, store: st, resolver: resolver, root: root, dir: filepath.Dir(dbPath)}
}

func (e *testEnv) req(t *testing.T, method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func decode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return out
}

func writeCatalogFixture(t *testing.T) (catalogPath, sourceRoot string) {
	t.Helper()
	sourceRoot = t.TempDir()
	projectFile := filepath.Join(sourceRoot, "demo", "clip.mp4")
	if err := os.MkdirAll(filepath.Dir(projectFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte("fake-mp4-payload-0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	thumbFile := filepath.Join(sourceRoot, "thumbnails", "clip.jpg")
	if err := os.MkdirAll(filepath.Dir(thumbFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(thumbFile, []byte("fake-jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	partialFile := filepath.Join(t.TempDir(), "scene-1.mp4")
	if err := os.WriteFile(partialFile, []byte("partial-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, size, err := library.HashFile(projectFile)
	if err != nil {
		t.Fatal(err)
	}
	score := 9.5
	reviewDate := "2026-11-27"
	cat := importer.Catalog{
		Schema: "vrooli.video.catalog/v1",
		Videos: []importer.CatalogVideo{{
			ID: "clip-2026-11-27-master", Title: "Test Film", Category: "demo", Lane: "game-stories",
			Status: "deliverable", Origin: "deliverable-record", DeliverableID: "test-film",
			Version: "2026-11-27", Role: "master", Kind: "video", Owner: "research/run",
			Summary: "A deterministic fixture film.", Score: &score, Feedback: []any{"great pacing"},
			ReviewDate: &reviewDate, OriginalPath: filepath.Join(sourceRoot, "original", "clip.mp4"),
			ProjectPath: "docs/videos/demo/clip.mp4", ManifestPath: "/tmp/manifest.json",
			Adopted: true, DurationSeconds: 12.5, Width: 1280, Height: 720, FPS: 30,
			VideoCodec: "h264", AudioCodec: "aac", HasAudio: true, SizeBytes: size,
			Sha256: digest, Mtime: "2026-11-27T00:00:00Z", Thumbnail: "thumbnails/clip.jpg",
		}},
		PartialMaterial: []importer.CatalogPartial{{
			ID: "partial-run", Title: "Scene 1", Category: "demo", Lane: "explainers",
			Status: "partial", Origin: "research-run", Kind: "partial", Owner: "/tmp/research/run-a",
			Summary: "Working export", OriginalPath: partialFile, DurationSeconds: 7, Width: 1920, Height: 1080,
			FPS: 24, VideoCodec: "h264", HasAudio: false, SizeBytes: 13,
		}},
	}
	catalogPath = filepath.Join(sourceRoot, "catalog.json")
	raw, err := json.Marshal(cat)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return catalogPath, sourceRoot
}

func TestImportCatalogManagedAndQuery(t *testing.T) {
	env := newTestEnv(t)
	catalogPath, sourceRoot := writeCatalogFixture(t)

	resp, raw := env.req(t, http.MethodPost, "/api/v1/import/catalog", map[string]any{
		"catalog_path": catalogPath, "source_root": sourceRoot, "mode": "managed",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import status=%d body=%s", resp.StatusCode, raw)
	}
	summary := decode[importer.Summary](t, raw)
	if summary.Works != 1 || summary.Versions != 2 || summary.CopiedFiles != 2 || summary.Reviews != 1 || summary.PartialVersions != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	// Default list is project scope.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/works", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status=%d body=%s", resp.StatusCode, raw)
	}
	list := decode[struct {
		Items []store.Work `json:"items"`
		Total int          `json:"total"`
	}](t, raw)
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("unexpected project list: %+v", list)
	}
	work := list.Items[0]
	if work.ID != "test-film" || len(work.Versions) != 1 {
		t.Fatalf("unexpected work: %+v", work)
	}
	version := work.Versions[0]
	if len(version.Reviews) != 1 || version.Reviews[0].Rating == nil || *version.Reviews[0].Rating != 9.5 {
		t.Fatalf("imported review missing: %+v", version.Reviews)
	}
	var managed, thumb *store.Location
	for i := range version.Media {
		for j := range version.Media[i].Locations {
			loc := &version.Media[i].Locations[j]
			if version.Media[i].Role == "picture" && loc.Managed {
				managed = loc
			}
			if version.Media[i].Role == "thumbnail" && loc.Managed {
				thumb = loc
			}
		}
	}
	if managed == nil || thumb == nil {
		t.Fatalf("managed locations missing: %+v", version.Media)
	}
	if !strings.HasPrefix(managed.URI, "storage://video-studio/data/media/") {
		t.Fatalf("managed URI = %s", managed.URI)
	}
	if !strings.HasPrefix(thumb.URI, "storage://video-studio/data/media/thumbnails/") {
		t.Fatalf("thumbnail URI = %s", thumb.URI)
	}

	// Playback streams known bytes and supports Range requests.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/locations/"+managed.ID+"/content", nil, nil)
	if resp.StatusCode != http.StatusOK || string(raw) != "fake-mp4-payload-0123456789" {
		t.Fatalf("content status=%d body=%q", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/locations/"+managed.ID+"/content", nil, map[string]string{"Range": "bytes=0-3"})
	if resp.StatusCode != http.StatusPartialContent || string(raw) != "fake" {
		t.Fatalf("range status=%d body=%q", resp.StatusCode, raw)
	}

	// Research scope is queryable separately.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/works?scope=research", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("research list status=%d", resp.StatusCode)
	}
	research := decode[struct {
		Total int `json:"total"`
	}](t, raw)
	if research.Total != 1 {
		t.Fatalf("research total = %d", research.Total)
	}

	// Search finds both scopes.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/works?scope=all&q=fixture", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("search status=%d", resp.StatusCode)
	}
	found := decode[struct {
		Total int `json:"total"`
	}](t, raw)
	if found.Total != 1 {
		t.Fatalf("search total = %d", found.Total)
	}

	// Stats reflect the imported library and durable bytes.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/stats", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stats status=%d", resp.StatusCode)
	}
	stats := decode[store.Stats](t, raw)
	if stats.Works != 2 || stats.ManagedLocations != 2 || stats.ManagedBytes == 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// Re-import is idempotent for works/versions/reviews.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/import/catalog", map[string]any{
		"catalog_path": catalogPath, "source_root": sourceRoot, "mode": "managed",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-import status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/works/test-film", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("work get status=%d", resp.StatusCode)
	}
	work = decode[store.Work](t, raw)
	if len(work.Versions[0].Reviews) != 1 {
		t.Fatalf("re-import duplicated reviews: %+v", work.Versions[0].Reviews)
	}
}

func TestImportReferenceModeRegistersExternal(t *testing.T) {
	env := newTestEnv(t)
	catalogPath, sourceRoot := writeCatalogFixture(t)
	resp, raw := env.req(t, http.MethodPost, "/api/v1/import/catalog", map[string]any{
		"catalog_path": catalogPath, "source_root": sourceRoot, "mode": "reference",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	summary := decode[importer.Summary](t, raw)
	if summary.CopiedFiles != 0 {
		t.Fatalf("reference mode copied files: %+v", summary)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/works/test-film", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status=%d", resp.StatusCode)
	}
	work := decode[store.Work](t, raw)
	foundFile := false
	for _, m := range work.Versions[0].Media {
		for _, l := range m.Locations {
			if l.Scheme == "file" && !l.Managed && l.Label == "external-file" {
				foundFile = true
			}
		}
	}
	if !foundFile {
		t.Fatalf("reference mode did not register external location: %+v", work.Versions[0].Media)
	}
}

func TestCreateVersionAndFormatPick(t *testing.T) {
	env := newTestEnv(t)
	// Create a work, then add a version with a registered external location.
	resp, raw := env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"title": "Pipeline Test Film", "category": "product", "lane": "launch-films",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create work status=%d body=%s", resp.StatusCode, raw)
	}
	file := filepath.Join(t.TempDir(), "cut.mp4")
	if err := os.WriteFile(file, []byte("version-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/works/pipeline-test-film/versions", map[string]any{
		"id": "pipeline-test-film-v1", "version_label": "v1", "role": "master", "status": "review",
		"uri": "file://" + file,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create version status=%d body=%s", resp.StatusCode, raw)
	}
	version := decode[store.Version](t, raw)
	if version.WorkID != "pipeline-test-film" || len(version.Media) != 1 || len(version.Media[0].Locations) != 1 {
		t.Fatalf("unexpected created version: %+v", version)
	}
	if version.Media[0].Locations[0].Available == nil || !*version.Media[0].Locations[0].Available {
		t.Fatalf("registered location not verified: %+v", version.Media[0].Locations[0])
	}
	if version.Sha256 == "" || version.Sha256 != version.Media[0].Locations[0].VerifiedChecksum || version.SizeBytes != int64(len("version-bytes")) {
		t.Fatalf("verified location checksum did not bind to version/media: version=%+v loc=%+v", version, version.Media[0].Locations[0])
	}

	// Sync two formats and verify get + deterministic seeded pick.
	records := []map[string]any{
		{"id": "ui-launch-film", "name": "UI Launch Film", "category": "product-launch", "status": "active", "technologies": []string{"remotion"}, "_path": "templates/video/formats/ui-launch-film.json"},
		{"id": "ugc-native-ad", "name": "UGC Native Ad", "category": "social-ads", "status": "active", "technologies": []string{"ffmpeg"}, "_path": "templates/video/formats/ugc-native-ad.json"},
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/formats/sync", map[string]any{"records": records}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("formats sync status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/formats/ui-launch-film", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get format status=%d body=%s", resp.StatusCode, raw)
	}
	format := decode[store.FormatRecord](t, raw)
	if format.Key != "ui-launch-film" || format.Category != "product-launch" {
		t.Fatalf("unexpected format: %+v", format)
	}
	var firstCard map[string]any
	for i := 0; i < 2; i++ {
		resp, raw = env.req(t, http.MethodGet, "/api/v1/formats/pick?category=product-launch&seed=42", nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("pick status=%d body=%s", resp.StatusCode, raw)
		}
		card := decode[map[string]any](t, raw)
		if card["schema"] != "vrooli.video.style-card/v1" || card["format"] != "ui-launch-film" || card["seed"].(float64) != 42 {
			t.Fatalf("unexpected card: %+v", card)
		}
		if i == 0 {
			firstCard = card
		} else if firstCard["format"] != card["format"] {
			t.Fatalf("same seed changed choice: %+v vs %+v", firstCard, card)
		}
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/formats/pick?category=does-not-exist", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for empty pick, got %d %s", resp.StatusCode, raw)
	}
}

func TestReviewRegisterVerifyPromoteAndFormats(t *testing.T) {
	env := newTestEnv(t)
	catalogPath, sourceRoot := writeCatalogFixture(t)
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/import/catalog", map[string]any{
		"catalog_path": catalogPath, "source_root": sourceRoot, "mode": "reference",
	}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("import status=%d body=%s", resp.StatusCode, raw)
	}
	// Add a manual review.
	resp, raw := env.req(t, http.MethodPost, "/api/v1/versions/clip-2026-11-27-master/reviews", map[string]any{
		"rating": 8.75, "decision": "revise", "feedback": "tighten the intro",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("review status=%d body=%s", resp.StatusCode, raw)
	}
	review := decode[store.Review](t, raw)
	if review.Rating == nil || *review.Rating != 8.75 || review.Reviewer != "operator" {
		t.Fatalf("unexpected review: %+v", review)
	}

	// Register an external file location and verify it.
	external := filepath.Join(t.TempDir(), "external.mp4")
	if err := os.WriteFile(external, []byte("fake-mp4-payload-0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/versions/clip-2026-11-27-master/locations", map[string]any{
		"uri": "file://" + external, "label": "manual-external", "rights": "own-work",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status=%d body=%s", resp.StatusCode, raw)
	}
	loc := decode[store.Location](t, raw)
	if !loc.Managed && loc.Available == nil {
		t.Fatalf("expected verified availability: %+v", loc)
	}
	// Promote to managed storage.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/locations/"+loc.ID+"/promote", map[string]any{}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("promote status=%d body=%s", resp.StatusCode, raw)
	}
	// Verify the original location marks itself as promoted-source.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/locations/"+loc.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get location status=%d", resp.StatusCode)
	}
	sourceLoc := decode[store.Location](t, raw)
	if sourceLoc.PromotionStatus != "promoted-source" {
		t.Fatalf("source promotion status = %q", sourceLoc.PromotionStatus)
	}

	// Non-local references return a clear conflict on content.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/versions/clip-2026-11-27-master/locations", map[string]any{
		"uri": "asset://asset-123", "label": "asset-ref", "verify": false,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register asset status=%d body=%s", resp.StatusCode, raw)
	}
	assetLoc := decode[store.Location](t, raw)
	resp, raw = env.req(t, http.MethodGet, "/api/v1/locations/"+assetLoc.ID+"/content", nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("asset content status=%d body=%s", resp.StatusCode, raw)
	}

	// Sync and list formats.
	record := map[string]any{
		"id": "ui-launch-film", "name": "UI Launch Film", "category": "product-launch",
		"status": "active", "description": "Product-led launch film", "_path": "templates/video/formats/ui-launch-film.json",
		"technologies": []string{"remotion", "hyperframes"},
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/formats/sync", map[string]any{"records": []any{record}}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("formats sync status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/formats", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("formats list status=%d", resp.StatusCode)
	}
	formats := decode[struct {
		Total int `json:"total"`
	}](t, raw)
	if formats.Total != 1 {
		t.Fatalf("formats total = %d", formats.Total)
	}

	// Create work, update with tags, create collection.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"title": "Brand New Film", "category": "marketing", "lane": "ads", "format_key": "ui-launch-film",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create work status=%d body=%s", resp.StatusCode, raw)
	}
	created := decode[store.Work](t, raw)
	if created.ID != "brand-new-film" {
		t.Fatalf("created id = %q", created.ID)
	}
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/works/"+created.ID, map[string]any{
		"summary": "updated", "tags": []string{"launch", "hero"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch status=%d body=%s", resp.StatusCode, raw)
	}
	patched := decode[store.Work](t, raw)
	if len(patched.Tags) != 2 || patched.Summary != "updated" {
		t.Fatalf("unexpected patched work: %+v", patched)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/collections", map[string]any{
		"name": "Launch Kit", "description": "Flagship launch films",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("collection status=%d body=%s", resp.StatusCode, raw)
	}
	col := decode[store.Collection](t, raw)
	resp, raw = env.req(t, http.MethodPost, "/api/v1/collections/"+col.ID+"/items", map[string]any{"work_id": created.ID}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("collection item status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestPromoteToAssetAndProxyAssetContent(t *testing.T) {
	env := newTestEnv(t)
	payload := []byte("proxy-video-bytes-0123456789")
	var ingestPayload map[string]any
	assetServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/vrooli.asset_studio.v1.studio.StudioService/IngestExternalAsset":
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
				http.Error(w, "bad connect call", http.StatusBadRequest)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&ingestPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"asset": map[string]any{
				"id": "asset-video-1", "status": "in_review", "mediaType": ingestPayload["mediaType"],
				"width": ingestPayload["width"], "height": ingestPayload["height"],
			}})
		case "/api/v1/assets/asset-video-1/content":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Accept-Ranges", "bytes")
			if r.Header.Get("Range") == "bytes=6-14" {
				w.Header().Set("Content-Range", "bytes 6-14/27")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[6:15])
				return
			}
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer assetServer.Close()
	env.resolver.SetAssetStudioURL(assetServer.URL)

	// Create a local registered video version with dimensions and promote its bytes to Asset Studio.
	file := filepath.Join(t.TempDir(), "cut.mp4")
	if err := os.WriteFile(file, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"title": "Asset Seam Film", "format_key": "ui-launch-film",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create work status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/works/asset-seam-film/versions", map[string]any{
		"id": "asset-seam-film-v1", "role": "master", "status": "review", "width": 1920, "height": 1080,
		"duration_seconds": 12.5, "uri": "file://" + file,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create version status=%d body=%s", resp.StatusCode, raw)
	}
	version := decode[store.Version](t, raw)
	loc := version.Media[0].Locations[0]

	resp, raw = env.req(t, http.MethodPost, "/api/v1/locations/"+loc.ID+"/promote-asset", map[string]any{
		"alt_text": "A launch film showing one workspace workflow", "strategy": "rendered",
		"parameters": `{"fps":30}`,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("promote-asset status=%d body=%s", resp.StatusCode, raw)
	}
	promoted := decode[struct {
		Location store.Location `json:"location"`
		Asset    map[string]any `json:"asset"`
		Source   store.Location `json:"source"`
	}](t, raw)
	if promoted.Location.URI != "asset://asset-video-1" || promoted.Location.Scheme != "asset" || promoted.Location.Provider != "asset-studio" {
		t.Fatalf("unexpected asset location: %+v", promoted.Location)
	}
	if promoted.Asset["id"] != "asset-video-1" || ingestPayload["mediaType"] != "video/mp4" || ingestPayload["width"].(float64) != 1920 {
		t.Fatalf("ingest payload/response mismatch: %+v / %+v", ingestPayload, promoted.Asset)
	}
	if ingestPayload["image"] == "" {
		t.Fatal("ingest payload omitted base64 bytes")
	}

	// Verify and stream through Video Studio; Range is forwarded to Asset Studio.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/locations/"+promoted.Location.ID+"/verify", map[string]any{}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"verified":true`) {
		t.Fatalf("asset verify status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/locations/"+promoted.Location.ID+"/content", nil, map[string]string{"Range": "bytes=6-14"})
	if resp.StatusCode != http.StatusPartialContent || string(raw) != string(payload[6:15]) {
		t.Fatalf("proxy range status=%d body=%q", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/locations/"+promoted.Location.ID+"/content", nil, nil)
	if resp.StatusCode != http.StatusOK || string(raw) != string(payload) {
		t.Fatalf("proxy full status=%d body=%q", resp.StatusCode, raw)
	}
}
