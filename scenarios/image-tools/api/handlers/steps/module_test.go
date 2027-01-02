package steps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	testdb "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/jobs"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

func TestStudioRevisionLifecycle(t *testing.T) {
	db := testdb.NewSQLite(t)
	if _, err := db.ExecContext(t.Context(), jobs.Schema()+steps.Schema()); err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(db, jobs.Config{Runner: func(context.Context, jobs.Job, func(int, string)) (jobs.Result, error) {
		return jobs.Result{}, errors.New("unexpected slow job")
	}})
	if err := manager.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	e := &steps.Engine{DB: db, Jobs: manager, Blobs: store, Guard: storage.DefaultGuard(), Lifetime: t.Context()}
	r := mux.NewRouter()
	Module(e).Mount(r)
	img := image.NewNRGBA(image.Rect(0, 0, 24, 16))
	img.Set(1, 2, color.White)
	var multipartBody bytes.Buffer
	writer := multipart.NewWriter(&multipartBody)
	file, err := writer.CreateFormFile("file", "swatch.png")
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	req := httptest.NewRequest(http.MethodPost, root+"/assets", &multipartBody)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var upload steps.Asset
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &upload) != nil || upload.Ref == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	call := func(verb, path string, body any, status int) []byte {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if s, ok := body.(string); ok {
			raw = []byte(s)
		}
		req := httptest.NewRequest(verb, root+path, bytes.NewReader(raw))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	picture := func(raw []byte) steps.Picture {
		t.Helper()
		var p steps.Picture
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := picture(call("POST", "", steps.Input{InputRef: upload.Ref}, 201))
	path := "/" + first.ID
	step := steps.Step{ID: "one", Tool: "resize", Params: map[string]any{"width": 12, "height": 8}}
	revision := steps.Input{BaseRevision: first.Revision, Steps: []steps.Step{step}}
	edited := picture(call("PUT", path, revision, 201))
	call("PUT", path, revision, 409)
	call("POST", path+"/render", map[string]string{"revision": edited.Revision}, 202)
	var done steps.Picture
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); {
		done = picture(call("GET", path, nil, 200))
		if done.Status != "running" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if done.Status != "completed" || done.ResultRef == "" || len(done.Versions) != 2 {
		t.Fatalf("render %+v", done)
	}
	call("POST", "/keep", map[string]string{"ref": done.ResultRef}, 200)
	rc, _, err := store.Get(t.Context(), done.ResultRef)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(rc)
	rc.Close()
	if err != nil || cfg.Width != 12 || cfg.Height != 8 {
		t.Fatalf("size %+v %v", cfg, err)
	}
	var list struct{ Items []steps.Picture }
	if err := json.Unmarshal(call("GET", "?kind=picture", nil, 200), &list); err != nil || len(list.Items) != 1 {
		t.Fatal(list, err)
	}
	if got := picture(call("POST", path+"/restore", map[string]string{"revision": first.Revision}, 200)); got.ResultRef != upload.Ref {
		t.Fatal(got)
	}
	if got := picture(call("GET", path+"?revision="+edited.Revision, nil, 200)); got.ResultRef != done.ResultRef {
		t.Fatal(got)
	}
	// Activity must reopen the latest edit, even if the job belongs to an
	// older revision. Only the owner and the exact job can match.
	if done.Steps[0].JobID == "" {
		t.Fatal("missing job for rendered step")
	}
	if err := json.Unmarshal(call("GET", "?job_id="+done.Steps[0].JobID, nil, 200), &list); err != nil || len(list.Items) != 1 || list.Items[0].Revision != first.Revision {
		t.Fatal(list, err)
	}
	if err := json.Unmarshal(call("GET", "?job_id=absent", nil, 200), &list); err != nil || len(list.Items) != 0 {
		t.Fatal(list, err)
	}
	call("POST", path+"/restore", map[string]string{"revision": edited.Revision, "base_revision": edited.Revision}, 409)
	if got := picture(call("GET", path, nil, 200)); got.Revision != first.Revision {
		t.Fatal("a stale restore replaced the newer edit")
	}
	tile := call("POST", "/preview", map[string]any{"input_ref": upload.Ref, "step": step}, 200)
	if _, err := png.Decode(bytes.NewReader(tile)); err != nil {
		t.Fatal(err)
	}
	call("POST", "/preview", map[string]any{"input_ref": "quarantine/x", "step": step}, 422)
	e.BatchAllowed = func(context.Context) bool { return false }
	denial := call("POST", "/batch", steps.Input{PhotoID: "a", Steps: []steps.Step{step}}, 403)
	var reason struct{ Code string }
	if json.Unmarshal(denial, &reason) != nil || reason.Code != "household_license_required" {
		t.Fatalf("missing reason for pause %s", denial)
	}
	call("POST", "/batch", "forged", 400)
	call("POST", "/assets", "", 400)
	call("POST", "", "{} {}", 400)
	call("POST", "", `{"steps":[{"id":"bad","tool":"resize","result_ref":"out/forged"}]}`, 400)
	call("GET", "/absent", nil, 404)
	call("PUT", path, "bogus", 400)
	for _, tail := range []string{"/preview", "/keep", path + "/restore", path + "/render"} {
		call("POST", tail, "bogus", 400)
	}
}
