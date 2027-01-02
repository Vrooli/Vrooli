package recipes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"image-tools/internal/jobs"
	"image-tools/internal/opid"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

func TestExistingRecipeRouteResumesOnlyTheFailedStage(t *testing.T) {
	db := databasetest.NewSQLite(t)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceUIFailOpen, Subject: "owner", CanonicalSubject: "fixture:owner", Scopes: []string{"*"}, ExpiresAt: time.Now().Add(time.Hour)})
	if _, err := db.ExecContext(ctx, jobs.Schema()+steps.Schema()); err != nil {
		t.Fatal(err)
	}
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	source := image.NewNRGBA(image.Rect(0, 0, 72, 96))
	for y := range 96 {
		for x := range 72 {
			source.Set(x, y, color.White)
			if x > 12 && x < 60 && y > 20 && y < 76 {
				source.Set(x, y, color.Black)
			}
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, source); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	m := jobs.New(db, jobs.Config{Runner: func(ctx context.Context, j jobs.Job, emit func(int, string)) (jobs.Result, error) {
		if calls.Add(1) == 2 {
			return jobs.Result{}, errors.New("retry this fixture")
		}
		ref := "out/" + j.ID + ".png"
		err := store.Put(ctx, ref, bytes.NewReader(raw.Bytes()), "image/png")
		return jobs.Result{Ref: ref}, err
	}})
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	e := &steps.Engine{DB: db, Blobs: store, Jobs: m, Lifetime: t.Context(), Guard: storage.DefaultGuard()}
	e.AI = func(ctx context.Context, s steps.Submission) (string, error) {
		if s.Operation == opid.TextToImage && (s.Seed != 0 || !bytes.Contains(s.Params, []byte("local_only"))) {
			return "", errors.New("lost zero seed or local-only requirement")
		}
		j, err := m.Submit(ctx, jobs.Spec{Operation: s.Operation, Lane: jobs.LaneCPU, ClientOperationID: s.OperationID, RequestFingerprint: s.OperationID, Payload: s.Params})
		return j.ID, err
	}
	r := mux.NewRouter()
	Module(e).Mount(r)
	call := func(method, path, body string, code int) Recipe {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/recipes"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s: status %d %s", path, w.Code, w.Body.String())
		}
		var out Recipe
		if code < 300 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	request := `{"operation_id":"ae6886ad-07c5-4d00-9ef2-2df87a75b101","preset_id":"book_art_line_art","params":{"prompt":"A green square","seed":0},"width_in":0.5,"height_in":0.5}`
	initial := call("POST", "", request, 202)
	path := "/" + initial.ID
	wait := func(status string) Recipe {
		t.Helper()
		for until := time.Now().Add(15 * time.Second); time.Now().Before(until); {
			p := call("GET", path, "", 200)
			if p.Status == status {
				return p
			}
			if p.Status != "running" {
				t.Fatalf("expected %s, got %s: %s", status, p.Status, p.Error)
			}
			time.Sleep(4 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", status)
		return Recipe{}
	}
	failed := wait("failed")
	if failed.CurrentStage != 1 || failed.Stages[0].OutputRef == "" {
		t.Fatal(failed)
	}
	if call("POST", "", request, 202).ID != initial.ID {
		t.Fatal("duplicate parent")
	}
	call("POST", "", strings.ReplaceAll(request, "green", "red"), 422)
	call("POST", path+"/stages/0/retry", "", 409)
	call("POST", path+"/stages/1/retry", "", 202)
	done := wait("completed")
	if done.FinalResultRef == "" || done.Stages[0].JobID != failed.Stages[0].JobID || len(done.Stages[1].Attempts) != 2 || calls.Load() != 3 {
		t.Fatal(done)
	}
	for i, op := range []string{opid.TextToImage, opid.Upscale, opid.PrintPrep} {
		s := done.Stages[i]
		if s.Operation != op || s.State != "succeeded" || s.OutputRef == "" || s.Progress != 100 {
			t.Fatal(s)
		}
	}
	meta := done.Stages[2].ResultMeta
	if meta["resolved_dpi"] != "300" || meta["resolved_width_px"] != "150" || meta["resolved_height_px"] != "150" || meta["resolved_ink_coverage"] == "" {
		t.Fatal(meta)
	}
	pic, err := e.Get(ctx, done.ID, "")
	if err != nil || pic.ResultRef != done.FinalResultRef {
		t.Fatal(pic, err)
	}
	call("GET", "/missing", "", 404)
	call("POST", "/missing/stages/0/retry", "", 404)
	call("POST", path+"/stages/a/retry", "", 400)
	call("POST", "", "{} {}", 400)
	call("POST", "", `{"params":{"unknown":5}}`, 400)
	call("POST", "", "{", 400)
	call("POST", "", `{}`, 422)
}
