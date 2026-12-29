package steps

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/retention"
	"image-tools/internal/access"
	"image-tools/internal/cleanup"
	"image-tools/internal/jobs"
	"image-tools/internal/ops"
	"image-tools/internal/storage"
	_ "modernc.org/sqlite"
)

func pixels(t *testing.T, mask bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 28))
	for y := range 28 {
		for x := range 40 {
			if mask {
				if x < 20 {
					img.Set(x, y, color.White)
				}
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(x + 10), uint8(y + 22), 83, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func fixture(t *testing.T, root string) (*Engine, *jobs.Manager, func()) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON;" + jobs.Schema() + Schema()); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "blobs")
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(dir), dir)
	ctx, cancel := context.WithCancel(t.Context())
	e := &Engine{DB: db, Lifetime: ctx, Blobs: store, Guard: storage.DefaultGuard()}
	manager := jobs.New(db, jobs.Config{Runner: func(ctx context.Context, j jobs.Job, emit func(int, string)) (jobs.Result, error) {
		var s Submission
		if err := json.Unmarshal(j.Payload, &s); err != nil {
			return jobs.Result{}, err
		}
		src, err := e.readImage(ctx, s.InputRef)
		if err != nil {
			return jobs.Result{}, err
		}
		// The model fixture has observable output and a real queue, without
		// downloading a model or consuming accelerator capacity.
		out, err := ops.ExecuteContext(ctx, "adjust", src, &ops.Settings{Brightness: 4, Format: "png"})
		if err != nil {
			return jobs.Result{}, err
		}
		ref := "out/" + j.ID + ".png"
		err = store.Put(ctx, ref, bytes.NewReader(out.Bytes), out.Mime)
		return jobs.Result{Ref: ref}, err
	}})
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.Jobs = manager
	e.AI = func(ctx context.Context, s Submission) (string, error) {
		raw, err := json.Marshal(s)
		if err != nil {
			return "", err
		}
		j, err := manager.Submit(ctx, jobs.Spec{Operation: s.Operation, Lane: jobs.LaneCPU, Payload: raw, ClientOperationID: s.OperationID, RequestFingerprint: digest(raw)})
		return j.ID, err
	}
	stop := func() {
		cancel()
		manager.Close()
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}
	return e, manager, stop
}

func wait(t *testing.T, e *Engine, id, status string) Picture {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		p, err := e.Get(ctx, id, "")
		if err != nil {
			t.Fatal(err)
		}
		if p.Status != "running" {
			if p.Status != status {
				t.Fatalf("status %s, want %s: %s", p.Status, status, p.Error)
			}
			return p
		}
		select {
		case <-time.After(2 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func upload(t *testing.T, e *Engine, mask bool) string {
	t.Helper()
	a, err := e.Upload(t.Context(), bytes.NewReader(pixels(t, mask)))
	if err != nil {
		t.Fatal(err)
	}
	if a.Width != 40 || a.Height != 28 || a.MIME != "image/png" {
		t.Fatalf("upload %+v", a)
	}
	return a.Ref
}

func TestFiveStepsSurviveRestartAndEditOnlyTheirDependants(t *testing.T) {
	root := t.TempDir()
	e, m, stop := fixture(t, root)
	ctx := t.Context()
	source := upload(t, e, false)
	zero := int64(0)
	input := Input{InputRef: source, Steps: []Step{
		{ID: "light", Tool: "adjust", Params: map[string]any{"brightness": 12}},
		{ID: "size", Tool: "resize", Params: map[string]any{"width": 20, "height": 14}},
		{ID: "slow", Tool: "upscale", Seed: &zero, Model: "a"},
		{ID: "branch", Tool: "upscale", From: "original", Model: "b"},
		{ID: "finish", Tool: "filter", From: "slow", Params: map[string]any{"filter": "grayscale"}},
	}}
	p, err := e.Edit(ctx, "", input)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	if p.Steps[2].State != "waiting" || p.Steps[2].Seed == nil || *p.Steps[2].Seed != 0 {
		stop()
		t.Fatal(p.Steps)
	}
	generated := p.Steps[3].Seed
	if generated == nil || *generated < 0 || *generated >= 1<<31 {
		stop()
		t.Fatalf("missing or invalid seed on the independent branch: %+v", p.Steps[3])
	}
	crash, cut := context.WithCancel(ctx)
	oldSubmit := e.AI
	e.AI = func(ctx context.Context, s Submission) (string, error) {
		id, err := oldSubmit(ctx, s)
		if err != nil {
			return "", err
		}
		if _, err = m.Wait(ctx, id); err != nil {
			return "", err
		}
		cut() // die between durable admission and recording its child link
		return id, ctx.Err()
	}
	_, err = e.DB.ExecContext(ctx, "UPDATE step_run SET status='running',attempt=1 WHERE revision_id=?", p.Revision)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	if err = e.play(crash, p.ID, p.Revision); !errors.Is(err, context.Canceled) {
		stop()
		t.Fatalf("interruption: %v", err)
	}
	before, err := m.List(ctx, 20)
	if err != nil || len(before) != 3 {
		stop()
		t.Fatalf("jobs before restart=%d %v", len(before), err)
	}
	stop()
	e, m, stop = fixture(t, root)
	defer stop()
	if err = e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, p.ID, "completed")
	after, err := m.List(ctx, 20)
	if err != nil || len(after) != 5 {
		t.Fatalf("jobs after restart=%d %v", len(after), err)
	}
	if done.ResultRef == "" || done.Steps[2].State != "good" || done.Steps[2].JobID != before[0].ID {
		t.Fatalf("missing recovered child: %+v", done)
	}
	updated := input
	updated.BaseRevision = p.Revision
	updated.Steps[0].Params["brightness"] = 34
	v2, err := e.Edit(ctx, p.ID, updated)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Steps[2].State != "old" || v2.Steps[3].State != "good" || v2.Steps[2].ResultRef != done.Steps[2].ResultRef || len(v2.Versions) != 2 {
		t.Fatalf("branch: %+v", v2)
	}
	pictures, err := e.ListForJob(ctx, "", "", done.Steps[2].JobID)
	if err != nil || len(pictures) != 1 || pictures[0].ID != p.ID || pictures[0].Revision != v2.Revision {
		t.Fatalf("the original job should resolve to the latest head: %+v %v", pictures, err)
	}
	if others, err := e.ListForJob(access.WithOwner(ctx, "second"), "", "", done.Steps[2].JobID); err != nil || len(others) != 0 {
		t.Fatalf("another owner found the picture: %+v %v", others, err)
	}
	if _, err = e.Edit(ctx, p.ID, updated); !errors.Is(err, ErrConflict) {
		t.Fatalf("concurrent edit: %v", err)
	}
	if _, err = e.Render(ctx, p.ID, v2.Revision, false); err != nil {
		t.Fatal(err)
	}
	stale := wait(t, e, p.ID, "stale")
	if stale.ResultRef != "" {
		t.Fatal("stale branch offered for export")
	}
	if _, err = e.Render(ctx, p.ID, v2.Revision, true); err != nil {
		t.Fatal(err)
	}
	made := wait(t, e, p.ID, "completed")
	for _, version := range []Picture{done, v2, made} {
		step := version.Steps[3]
		if step.Seed == nil || *step.Seed != *generated {
			t.Fatalf("independent seed changed after recovery or editing: %+v", step)
		}
	}
	if len(made.Steps[2].Results) != 2 || len(made.Steps[3].Results) != 1 || made.Steps[2].State != "good" || made.ResultRef == done.ResultRef {
		t.Fatalf("missing versions: %+v", made)
	}
	again, err := e.Restore(ctx, p.ID, p.Revision)
	if err != nil || again.ResultRef != done.ResultRef {
		t.Fatalf("restore: %v %+v", err, again)
	}
	updated.BaseRevision = p.Revision
	updated.Steps[2].UseRef = made.Steps[2].ResultRef
	v3, err := e.Edit(ctx, p.ID, updated)
	if err != nil || v3.Steps[2].State != "good" || v3.Steps[2].ResultRef != made.Steps[2].ResultRef {
		t.Fatalf("leave it: %v %+v", err, v3)
	}
	if _, err = e.Render(ctx, p.ID, v3.Revision, false); err != nil {
		t.Fatal(err)
	}
	wait(t, e, p.ID, "completed")
	later, _ := m.List(ctx, 50)
	if len(later) != 9 {
		t.Fatalf("expected five jobs and only four remakes, got %d", len(later))
	}
	store := e.Blobs.(*storage.Store)
	cache := cleanup.OutputRetention{Jobs: m, Store: store, Now: func() time.Time { return time.Now().Add(45 * 24 * time.Hour) }}
	pruned, err := cache.Prune(ctx, retention.Budget{MaxBytes: 1, MaxAge: time.Hour})
	if err != nil || pruned.Deleted != 0 || pruned.Protected["pinned"] < 5 {
		t.Fatalf("revision retention: %+v %v", pruned, err)
	}
	for _, saved := range []Picture{done, made} {
		for _, s := range saved.Steps {
			if _, err := e.readImage(ctx, s.ResultRef); err != nil {
				t.Fatal(err)
			}
		}
	}
	original, err := e.readImage(ctx, source)
	if err != nil || !bytes.Equal(original, pixels(t, false)) {
		t.Fatal("source changed")
	}
}

func TestMaskPreservesEveryOutsidePixelAndPreviewIsBounded(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	mask, src := upload(t, e, true), upload(t, e, false)
	s := Step{ID: "light", Tool: "adjust", Params: map[string]any{"brightness": 40}, MaskRef: mask}
	preview, err := e.Preview(ctx, src, s, 20)
	if err != nil {
		t.Fatal(err)
	}
	tile, _, err := ops.Decode(preview)
	if err != nil || tile.Bounds().Dx() != 20 || tile.Bounds().Dy() != 14 {
		t.Fatalf("preview: %v", err)
	}
	p, err := e.Edit(ctx, "", Input{InputRef: src, Steps: []Step{s}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Render(ctx, p.ID, p.Revision, false); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, p.ID, "completed")
	data, err := e.readImage(ctx, done.ResultRef)
	if err != nil {
		t.Fatal(err)
	}
	out, _, _ := ops.Decode(data)
	base, _, _ := ops.Decode(pixels(t, false))
	for y := range 28 {
		for x := range 40 {
			a, b := color.NRGBAModel.Convert(base.At(x, y)), color.NRGBAModel.Convert(out.At(x, y))
			if (x < 20) == (a == b) {
				t.Fatalf("pixel (%d,%d) before %v, after %v", x, y, a, b)
			}
		}
	}
}

func TestOwnershipInvalidInputAndKeptOutput(t *testing.T) {
	e, m, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	src := upload(t, e, false)
	p, err := e.Edit(ctx, "", Input{InputRef: src, Kind: "tool", Title: "One", Steps: []Step{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Render(ctx, p.ID, "", false); err == nil {
		t.Fatal("ran unbound tool")
	}
	b := access.WithOwner(ctx, "second")
	if _, err = e.Get(b, p.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner read: %v", err)
	}
	if _, err = e.Restore(b, p.ID, p.Revision); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-owner restore")
	}
	if _, err = e.Edit(b, p.ID, Input{}); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-owner edit")
	}
	if _, err = e.Edit(b, "", Input{InputRef: src}); err == nil {
		t.Fatal("cross-owner input")
	}
	for _, tc := range []struct {
		ctx  context.Context
		want int
	}{{ctx, 1}, {b, 0}} {
		list, err := e.List(tc.ctx, "", "tool")
		if err != nil || len(list) != tc.want {
			t.Fatalf("list: %+v %v", list, err)
		}
	}
	for _, i := range []Input{
		{InputRef: "quarantine/private"}, {InputRef: "input/video-secret"}, {InputRef: "../x"}, {Kind: "bad"},
		{Steps: []Step{{ID: "x", Tool: "missing"}}},
		{Steps: []Step{{ID: "x", Tool: "adjust", From: "later"}}},
		{Steps: []Step{{ID: "x", Tool: "adjust", UseRef: "out/exfil"}}},
		{Steps: []Step{{ID: "x", Tool: "adjust"}, {ID: "x", Tool: "resize"}}},
		{Steps: []Step{{ID: "x", Tool: "adjust", Params: map[string]any{"seed": "nan"}}}},
	} {
		if _, err := e.Edit(ctx, "", i); err == nil {
			t.Fatalf("accepted %+v", i)
		}
	}
	if _, err := e.Upload(ctx, bytes.NewReader([]byte("a text file"))); err == nil {
		t.Fatal("accepted arbitrary file")
	}
	if _, err = e.Preview(ctx, src, Step{Tool: "upscale"}, 200); err == nil {
		t.Fatal("preview ran a model")
	}
	for i := range 2 {
		ref := fmt.Sprintf("out/%d.png", i)
		if _, err = e.Blobs.Write(ctx, storage.OutputTarget{BlobKey: ref}, bytes.NewReader(pixels(t, false)), "image/png"); err != nil {
			t.Fatal(err)
		}
		if _, err = m.RecordContext(ctx, jobs.Spec{Operation: "adjust", Lane: jobs.LaneCPU}, ref, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err = e.Keep(ctx, "out/0.png"); err != nil {
		t.Fatal(err)
	}
	if err = e.Keep(b, "out/0.png"); err == nil {
		t.Fatal("cross-owner pin")
	}
	store := e.Blobs.(*storage.Store)
	ret := cleanup.OutputRetention{Jobs: m, Store: store, Now: func() time.Time { return time.Now().Add(90 * 24 * time.Hour) }}
	res, err := ret.Prune(ctx, retention.Budget{MaxAge: time.Hour})
	if err != nil || res.Deleted != 1 || res.Protected["pinned"] != 1 {
		t.Fatalf("explicit keep: %+v %v", res, err)
	}
	path, _ := store.PathForKey("out/0.png")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestFailedStepCanRetryAndDraftBecomesPicture(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	src := upload(t, e, false)
	var keeps atomic.Int32
	e.KeepMade = func(ctx context.Context, owner, ref, title string) (string, error) {
		keeps.Add(1)
		return "new-photo", nil
	}
	p, err := e.Edit(ctx, "", Input{InputRef: src, Kind: "draft", Steps: []Step{{ID: "ai", Tool: "upscale"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Edit(ctx, "", Input{InputRef: src, Kind: "picture"}); err != nil {
		t.Fatal(err)
	}
	checkCreation := func(kind string) {
		t.Helper()
		items, err := e.List(ctx, "", "creations")
		if err != nil || len(items) != 1 || items[0].ID != p.ID || items[0].Kind != kind {
			t.Fatalf("creations before or after promotion: %+v, %v", items, err)
		}
	}
	checkCreation("draft")
	run := e.AI
	e.AI = func(context.Context, Submission) (string, error) { return "", errors.New("not enough space") }
	if _, err = e.Render(ctx, p.ID, p.Revision, false); err != nil {
		t.Fatal(err)
	}
	failed := wait(t, e, p.ID, "failed")
	if failed.Error == "" || failed.Steps[0].Error == "" || keeps.Load() != 0 {
		t.Fatalf("%+v", failed)
	}
	e.AI = run
	if _, err = e.Render(ctx, p.ID, p.Revision, true); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, p.ID, "completed")
	if done.Kind != "picture" || done.PhotoID != "new-photo" || keeps.Load() != 1 {
		t.Fatalf("made: %+v", done)
	}
	checkCreation("picture")
	list, err := e.List(ctx, "new-photo", "picture")
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	var ref string
	if err = e.DB.QueryRowContext(ctx, "SELECT result_ref FROM step_current_result WHERE photo_id='new-photo'").Scan(&ref); err != nil || ref != done.ResultRef {
		t.Fatalf("projection %q %v", ref, err)
	}
}

func TestPreviewUsesOriginalCropCoordinatesAtEverySize(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	src := upload(t, e, false)
	for _, edge := range []int{1, 17, 20, 40, 256} {
		step := Step{ID: "c", Tool: "crop", Params: map[string]any{"x": 12, "y": 0, "width": 28, "height": 28}}
		data, err := e.Preview(t.Context(), src, step, edge)
		if err != nil {
			t.Fatalf("preview edge %d: %v", edge, err)
		}
		im, _, err := ops.Decode(data)
		if err != nil || im.Bounds().Dx() != im.Bounds().Dy() || im.Bounds().Dx() > edge {
			t.Fatal(edge, im.Bounds(), err)
		}
	}
}

type observedQueue struct {
	Queue
	job jobs.Job
}

func (q observedQueue) Get(ctx context.Context, id string) (jobs.Job, error) {
	if id != q.job.ID || access.Owner(ctx) != q.job.Owner {
		return jobs.Job{}, jobs.ErrNotFound
	}
	return q.job, nil
}

func TestActiveJobFollowsThisRevisionAndOwner(t *testing.T) {
	start := time.Unix(0, 0).UTC()
	e, m, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	p, err := e.Edit(ctx, "", Input{InputRef: upload(t, e, false), Steps: []Step{{ID: "one", Tool: "upscale", Model: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.DB.ExecContext(ctx, "UPDATE step_run SET status='running',job_id='job' WHERE revision_id=?", p.Revision); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		job  jobs.Job
		want string
	}{
		{"queued", jobs.Job{State: jobs.StateQueued}, `{"id":"job","state":"queued","progress":0}`},
		{"preparing", jobs.Job{State: jobs.StateAdmitting, Message: "waiting for capacity"}, `{"id":"job","state":"admitting","progress":0}`},
		{"capacity wait", jobs.Job{State: jobs.StateQueued, Meta: map[string]string{"capacity_wait": "true"}}, `{"id":"job","state":"queued","progress":0,"capacity_wait":true}`},
		{"retry", jobs.Job{State: jobs.StateQueued, Meta: map[string]string{"capacity_retries": "2", "capacity_wait": "true"}}, `{"id":"job","state":"queued","progress":0,"capacity_wait":true,"retrying":true}`},
		{"paused", jobs.Job{State: jobs.StateQueued, Meta: map[string]string{"start_after": "paused", "other": "private"}}, `{"id":"job","state":"queued","progress":0,"start_after":"paused"}`},
		{"working", jobs.Job{State: jobs.StateRunning, Progress: 42}, `{"id":"job","state":"running","progress":42}`},
		{"layer", jobs.Job{State: jobs.StateRunning, StartedAt: &start, Message: "Sampling step 1 of 4 · layer 2 of 25", Progress: 42}, `{"stage":"Sampling step 1 of 4 · layer 2 of 25","started_at":"1970-01-01T00:00:00Z","id":"job","state":"running","progress":42}`},
		{"review capacity", jobs.Job{State: jobs.StateRunning, Message: "Waiting for capacity to check the picture. private host info", Progress: 92}, `{"stage":"Waiting for capacity to check the picture","id":"job","state":"running","progress":92}`},
		{"release", jobs.Job{State: jobs.StateRunning, Message: "Releasing image model", Progress: 90}, `{"stage":"Releasing image model","id":"job","state":"running","progress":90}`},
		{"private suffix", jobs.Job{State: jobs.StateRunning, Message: "Encoding prompt · layer 1 of 36 /private"}, `{"id":"job","state":"running","progress":0}`},
		{"other owner", jobs.Job{State: jobs.StateRunning, Owner: "different"}, ""},
		{"finished", jobs.Job{State: jobs.StateFailed}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := tc.job
			job.ID = "job"
			if job.Message == "" {
				job.Message = "private broker diagnostics"
			}
			if job.Owner == "" {
				job.Owner = access.Owner(ctx)
			}
			e.Jobs = observedQueue{m, job}
			got, err := e.Get(ctx, p.ID, p.Revision)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Active json.RawMessage `json:"active_job"`
			}
			if err = json.Unmarshal(raw, &wire); err != nil || string(wire.Active) != tc.want {
				t.Errorf("active job %s err %v", wire.Active, err)
			}
		})
	}
}

func TestInlineReviewStageBelongsOnlyToActiveRun(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	p, err := e.Edit(ctx, "", Input{InputRef: upload(t, e, false), Steps: []Step{{ID: "one", Tool: "adjust"}}})
	if err != nil {
		t.Fatal(err)
	}
	const stage = "Waiting for capacity to check the picture"
	e.reviews.Store(p.Revision, publicReviewStage(stage+". host diagnostics"))
	for _, tc := range []struct{ status, want string }{{"running", stage}, {"completed", ""}} {
		if _, err = e.DB.ExecContext(ctx, "UPDATE step_run SET cursor=0,status=?,job_id='' WHERE revision_id=?", tc.status, p.Revision); err != nil {
			t.Fatal(err)
		}
		got, err := e.Get(ctx, p.ID, p.Revision)
		if err != nil || got.ActiveJob != nil || got.ReviewStage != tc.want {
			t.Fatalf("%s: stage=%q job=%v err=%v", tc.status, got.ReviewStage, got.ActiveJob, err)
		}
	}
}
