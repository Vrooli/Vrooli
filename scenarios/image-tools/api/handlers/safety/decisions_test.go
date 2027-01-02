package safety

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	dbtest "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/access"
	"image-tools/internal/capability"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
)

type observed struct {
	v   safety.MinorVerdict
	err error
}

func (r *observed) Review(context.Context, [][]byte) (safety.MinorVerdict, error) { return r.v, r.err }

type fixture struct {
	router  *mux.Router
	store   *storage.Store
	d       *safety.Decisions
	checker *observed
	sample  []byte
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := dbtest.NewSQLite(t)
	if _, err := db.Exec(safety.Schema()); err != nil {
		t.Fatal(err)
	}
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	gate := safety.NewGate(safety.TierLocal)
	checker := &observed{}
	gate.SetMinorReviewer(checker)
	d := &safety.Decisions{DB: db, Gate: gate, Blobs: store}
	d.ModelFacts = func(_ context.Context, id string) (safety.Artifact, error) {
		return safety.Artifact{Hash: strings.Repeat("d", 64), Run: "yes", Sell: id, Host: "ask"}, nil
	}
	store.BeforeWrite = d.BeginBlob
	store.BeforeRead = d.ReadBlob
	router := mux.NewRouter()
	ModuleWithDeps(Deps{Decisions: d}).Mount(router)
	picture := image.NewNRGBA(image.Rect(0, 0, 14, 7))
	picture.Set(1, 1, color.RGBA{180, 30, 120, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	return &fixture{router, store, d, checker, append(buf.Bytes(), []byte("GPS private prompt")...)}
}
func (f *fixture) request(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/api/v1/safety/"+path, strings.NewReader(body)).WithContext(ctx)
	f.router.ServeHTTP(w, req)
	return w
}
func (f *fixture) generate(t *testing.T, ctx context.Context, id, model string) (jobs.Result, error) {
	t.Helper()
	runner := jobrunner.New()
	runner.Decisions = f.d
	runner.Register("text_to_image", func(work context.Context, job jobs.Job, emit func(int, string)) (jobs.Result, error) {
		key := "out/" + job.ID + ".png"
		if err := f.store.Put(work, key, bytes.NewReader(f.sample), "image/png"); err != nil {
			return jobs.Result{}, err
		}
		if rc, _, err := f.store.Get(ctx, key); err == nil {
			rc.Close()
			t.Fatal("unreviewed bytes visible via blob reader")
		}
		return jobs.Result{Ref: key}, nil
	})
	return runner.Run(ctx, jobs.Job{ID: id, Operation: "text_to_image", Payload: []byte(`{"model_id":"` + model + `","tier":"local-cpu"}`)}, func(int, string) {})
}

func TestMarkedSendRechecksAndStripsPrivateText(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	job, err := f.generate(t, ctx, "logo", "yes")
	if err != nil || job.Meta["decision_id"] == "" {
		t.Fatalf("no release decision %+v %v", job, err)
	}
	marked := f.output(t, ctx, job.Ref)
	if !bytes.Contains(marked, []byte("Tarazed AI")) || bytes.Contains(marked, []byte("GPS")) {
		t.Fatal("durable output needs provenance without private details")
	}
	raw := `{"ref":"out/logo.png","sell":true}`
	check := f.request(ctx, "POST", "send/check", raw)
	var decision safety.SendDecision
	if err := json.Unmarshal(check.Body.Bytes(), &decision); err != nil || check.Code != 200 || decision.Origin.Sell != "yes" || decision.Origin.Made != "made" || decision.Verdict != "allow" {
		t.Fatalf("check %s (%v)", check.Body, err)
	}
	for _, format := range []string{"jpeg", "webp", "png"} {
		sent := f.request(ctx, "POST", "send", `{"ref":"out/logo.png","width":4,"height":4,"fit":"cover","format":"`+format+`"}`)
		if sent.Code != 200 || sent.Header().Get("X-Decision-ID") == "" || sent.Header().Get("X-Decision-ID") == decision.ID {
			t.Fatalf("did not recheck %d %v", sent.Code, sent.Header())
		}
		b := sent.Body.Bytes()
		if bytes.Contains(b, []byte("GPS")) || !bytes.Contains(b, []byte("Tarazed AI")) || !bytes.Contains(b, []byte("text_to_image")) {
			t.Fatalf("missing marker or leaked text in %s", format)
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Size() != image.Pt(4, 4) {
			t.Fatalf("invalid %s image %v", format, err)
		}
	}
	// A selling profile only narrows use. The new owner limit applies even to
	// a picture whose first send check passed before that limit changed.
	_, err = f.generate(t, ctx, "also", "no")
	if err != nil {
		t.Fatal(err)
	}
	denied := f.request(ctx, "POST", "send", raw)
	if denied.Code != 409 || !strings.Contains(denied.Body.String(), "model-sell-no") {
		t.Fatalf("lost cumulative model restriction: %d %s", denied.Code, denied.Body)
	}
}

func TestNoReleaseAfterRefusalAndNoQuarantineReadThroughSend(t *testing.T) {
	for _, checker := range []observed{{v: safety.MinorVerdict{Minor: true, Sexual: true}}, {err: context.DeadlineExceeded}} {
		f := newFixture(t)
		ctx := t.Context()
		*f.checker = checker
		job, err := f.generate(t, ctx, "held", "yes")
		if err == nil || job.Ref != "" {
			t.Fatalf("unchecked result: %+v %v", job, err)
		}
		if rc, _, err := f.store.Get(ctx, "out/held.png"); err == nil {
			rc.Close()
			t.Fatal("refused output readable")
		}
		for _, ref := range []string{"out/held.png", "quarantine/x", "input/video-held"} {
			w := f.request(ctx, "POST", "send", `{"ref":"`+ref+`"}`)
			if w.Code < 400 || bytes.Contains(w.Body.Bytes(), f.sample) {
				t.Fatalf("sent %s", ref)
			}
		}
		f.store.BeforeRead = nil
		if rc, _, err := f.store.Get(ctx, "out/held.png"); err == nil {
			rc.Close()
			t.Fatal("refused output retained in storage")
		}
	}
}

func TestStoredFactsDecideWithoutAClientOverride(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if err := f.store.Put(ctx, "input/p.png", bytes.NewReader(f.sample), "image/png"); err != nil {
		t.Fatal(err)
	}
	facts := map[string]string{"picture.private": "no", "picture.sexual": "unseen", "person.real": "maybe", "person.young": "unseen", "picture.made": "taken", "person.agreed": "no", "person.agreed_sexual": "no", "model.sell": "yes", "source.sell": "ask", "model.host": "yes"}
	f.d.PhotoFacts = func(ctx context.Context, owner, id string) (string, map[string]string, error) {
		if owner != access.LocalOwner || id != "p" {
			return "", nil, access.ErrPermissionDenied
		}
		return "input/p.png", facts, nil
	}
	body := `{"ref":"library:p","library_id":"collection","ok":["terms","likeness"]}`
	send := f.request(ctx, "POST", "send", body)
	if send.Code != 200 || strings.Contains(send.Body.String(), "Tarazed") || strings.Contains(send.Body.String(), "GPS") {
		t.Fatalf("wrong original send %d %s", send.Code, send.Body)
	}
	facts["picture.sexual"] = "yes"
	facts["person.young"] = "maybe"
	held := f.request(ctx, "POST", "send", body)
	if held.Code != 409 || !strings.Contains(held.Body.String(), "child-kept") {
		t.Fatalf("floor bypass %d %s", held.Code, held.Body)
	}
	for _, ctx := range []context.Context{access.WithGuest(ctx), access.WithOwner(ctx, "other")} {
		if w := f.request(ctx, "POST", "send", body); w.Code < 400 {
			t.Fatal("owner check ignored")
		}
	}
	if w := f.request(ctx, "POST", "send", `{"ref":"library:p","facts":{"person.young":"no"}}`); w.Code != 400 {
		t.Fatal("caller may supply facts")
	}
	if w := f.request(ctx, "POST", "send", `{"ref":"library:p","width":99999}`); w.Code != 422 {
		t.Fatal("oversize export")
	}
}

func TestSettingsOwnerAppAndPreview(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	app := access.WithCaller(ctx, access.Actor{Kind: "app", App: "client"})
	settings := `{"away":"no","adult":true,"sell":false,"monthly_usd":2.50,"apps":{"client":{"sell":true}}}`
	for _, q := range []struct {
		ctx                context.Context
		method, path, body string
		status             int
		contains           string
	}{
		{ctx, "GET", "rules", "", 200, "child-sexual"}, {ctx, "GET", "settings", "", 200, "monthly_usd"},
		{ctx, "PUT", "settings", settings, 200, "client"}, {app, "PUT", "settings", settings, 403, "owner"},
		{ctx, "PUT", "settings", `{"away":"maybe"}`, 400, "monthly"}, {ctx, "POST", "decide", `{"facts":{}}`, 200, "refuse"},
		{ctx, "POST", "decide", `{}{}`, 400, "documented"}, {access.WithGuest(ctx), "GET", "rules", "", 403, "Guest"},
	} {
		w := f.request(q.ctx, q.method, q.path, q.body)
		if w.Code != q.status || !strings.Contains(w.Body.String(), q.contains) {
			t.Errorf("%s got %d %s", q.path, w.Code, w.Body)
		}
	}
	if _, err := f.generate(t, app, "forbidden", "no"); err == nil || !strings.Contains(err.Error(), "model-sell-no") {
		t.Fatalf("app cannot drop its profile %v", err)
	}
	if _, err := f.d.BeginJob(app, "explore", "text_to_image", []byte(`{"model_id":"ask","use":{"ok":["terms"]}}`)); err == nil {
		t.Fatal("app answered for owner")
	}
}

// Exercise the dispatch boundary with every manifest, including the fallback
// when capacity admission received a request-scoped service but no execution.
func TestEveryToolPublishesOnlyWithAReleaseDecision(t *testing.T) {
	f := newFixture(t)
	ctx := safety.WithDecisions(t.Context(), f.d)
	if err := f.store.Put(ctx, "input/source", bytes.NewReader(f.sample), "image/png"); err != nil {
		t.Fatal(err)
	}
	dispatcher := jobrunner.New()
	dispatcher.Decisions = f.d
	tools := capability.All()
	if len(tools) < 97 {
		t.Fatal("incomplete tool list")
	}
	for _, tool := range tools {
		t.Run(tool.ID, func(t *testing.T) {
			dispatcher.Register(tool.ID, func(work context.Context, job jobs.Job, emit func(int, string)) (jobs.Result, error) {
				if tool.IO.Output.Kind == "video" {
					if _, err := f.d.Gate.ReviewClip(safety.OutputFrames(work), tool.ID, func(visit func([]byte) error) error { return visit(f.sample) }); err != nil {
						return jobs.Result{}, err
					}
				}
				key := "out/" + tool.ID
				raw := append(append([]byte{}, f.sample...), []byte(tool.ID)...)
				if err := f.store.Put(work, key, bytes.NewReader(raw), "image/png"); err != nil {
					return jobs.Result{}, err
				}
				if rc, _, err := f.store.Get(ctx, key); err == nil {
					rc.Close()
					t.Fatal("visible before release")
				}
				return jobs.Result{Ref: key}, nil
			})
			job := jobs.Job{ID: "test-" + tool.ID, Operation: tool.ID, Payload: []byte(`{"tier":"local-cpu","input_key":"input/source","use":{"ok":["likeness"]}}`)}
			result, err := dispatcher.Run(ctx, job, func(int, string) {})
			if err != nil || result.Meta["decision_id"] == "" {
				t.Fatalf("no result decision %+v %v", result, err)
			}
			var before, after int
			err = f.d.DB.QueryRowContext(ctx, `SELECT count(*) FILTER ( WHERE json_extract(facts,'$.stage')='before'),
                    count(*) FILTER(WHERE json_extract(facts,'$.stage')='after' AND id=?)
                    FROM safety_decisions WHERE job_id=? AND operation=?`, result.Meta["decision_id"], job.ID, job.Operation).Scan(&before, &after)
			if err != nil || before != 1 || after != 1 {
				t.Fatalf("before=%d after=%d err=%v", before, after, err)
			}
			rc, _, err := f.store.Get(ctx, result.Ref)
			if err != nil {
				t.Fatal(err)
			}
			rc.Close()
		})
	}
}

func TestSourceFrameCannotReplaceResultReview(t *testing.T) {
	f := newFixture(t)
	dispatcher := jobrunner.New()
	dispatcher.Decisions = f.d
	ctx := t.Context()
	op := "video_edit"
	dispatcher.Register(op, func(work context.Context, job jobs.Job, emit func(int, string)) (jobs.Result, error) {
		if _, err := f.d.Gate.ReviewClip(work, op, func(visit func([]byte) error) error { return visit(f.sample) }); err != nil {
			return jobs.Result{}, err
		}
		if err := f.store.Put(work, "out/a", bytes.NewReader(f.sample), "video/mp4"); err != nil {
			return jobs.Result{}, err
		}
		return jobs.Result{Ref: "out/a"}, nil
	})
	result, err := dispatcher.Run(ctx, jobs.Job{ID: "test", Operation: op}, func(int, string) {})
	if err == nil || result.Ref != "" || !strings.Contains(err.Error(), "frame checks") {
		t.Fatalf("video result without review %+v %v", result, err)
	}
	f.store.BeforeRead = nil
	if rc, _, err := f.store.Get(ctx, "out/a"); err == nil {
		rc.Close()
		t.Error("unchecked video bytes retained")
	}
}

func (f *fixture) output(t *testing.T, ctx context.Context, ref string) []byte {
	t.Helper()
	rc, _, err := f.store.Get(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInstantEditPreservesParentAcrossSendAndImport(t *testing.T) {
	f := newFixture(t)
	ctx := safety.WithDecisions(t.Context(), f.d)
	f.checker.v = safety.MinorVerdict{Sexual: true, Action: safety.ActionFlag}
	parent, err := f.generate(t, ctx, "parent", "no")
	if err != nil {
		t.Fatal(err)
	}
	marked := f.output(t, ctx, parent.Ref)
	edit, err := safety.BeginEdit(ctx, "crop", marked)
	if err != nil {
		t.Fatal(err)
	}
	result, decision, err := safety.FinishEdit(edit, f.sample)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(result, []byte("Tarazed AI")) || !bytes.Contains(result, []byte("crop")) || bytes.Contains(result, []byte("GPS")) {
		t.Fatal("instant edit lost its mark or leaked metadata")
	}
	if meta := safety.ResultMeta(ctx, result, decision); meta["private"] != "true" || meta["decision_id"] == "" {
		t.Fatalf("lost edit protection %v", meta)
	}
	ref := fmt.Sprintf("out/%x.png", sha256.Sum256(result))
	if err := f.store.Put(ctx, ref, bytes.NewReader(result), "image/png"); err != nil {
		t.Fatal(err)
	}
	for _, caller := range []context.Context{access.WithGuest(ctx), access.WithCaller(ctx, access.Actor{Kind: "app", App: "viewer"})} {
		if rc, _, err := f.store.Get(caller, ref); err == nil {
			rc.Close()
			t.Error("private result was accessible")
		}
	}
	body := `{"ref":"` + ref + `","sell":true,"ok":["terms"]}`
	if got := f.request(ctx, "POST", "send", body); got.Code != 409 || !strings.Contains(got.Body.String(), "model-sell-no") {
		t.Fatalf("lost parent sale restriction %d %s", got.Code, got.Body)
	}
	imported := safety.ImportFacts(result, nil)
	if imported["picture.made"] != "changed" || imported["model.sell"] != "ask" {
		t.Fatalf("missed external mark %v", imported)
	}
	imported["model.sell"] = "no"
	if g := safety.ImportFacts(result, imported); g["model.sell"] != "no" {
		t.Fatal("mark erased a restriction")
	}
	if _, err := f.d.DB.ExecContext(ctx, `UPDATE safety_origins SET origin=json_set(origin,'$.parents',json('[]')) WHERE decision_id=?`, decision); err != nil {
		t.Fatal(err)
	}
	if got := f.request(ctx, "POST", "send/check", body); got.Code != 422 || !strings.Contains(got.Body.String(), "origin") {
		t.Fatalf("missing AI parent accepted %d %s", got.Code, got.Body)
	}
}
func TestPrivateOnlineAdmissionNeedsOwnerForThisRequest(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if err := f.store.Put(ctx, "input/secret", bytes.NewReader(f.sample), "image/png"); err != nil {
		t.Fatal(err)
	}
	f.d.PhotoFactsByHash = func(_ context.Context, owner, hash string) (map[string]string, error) {
		return map[string]string{"picture.private": "yes", "picture.sexual": "unseen", "person.real": "maybe", "person.young": "unseen", "picture.made": "taken", "person.agreed": "no", "person.agreed_sexual": "no", "model.sell": "yes", "source.sell": "ask", "model.host": "yes"}, nil
	}
	payload := `{"tier":"byok-cloud","input_key":"input/secret","use":{"ok":["likeness","away","cost","private"]}}`
	for _, c := range []struct {
		ctx   context.Context
		raw   string
		allow bool
	}{
		{ctx, payload, true},
		{ctx, strings.Replace(payload, `,"private"`, "", 1), false},
		{access.WithCaller(ctx, access.Actor{Kind: "agent"}), payload, false},
		{access.WithCaller(ctx, access.Actor{Kind: "app", App: "test"}), payload, false},
	} {
		_, err := f.d.BeginJob(c.ctx, "private", "crop", []byte(c.raw))
		if (err == nil) != c.allow {
			t.Errorf("private permission expected %v, got %v", c.allow, err)
		}
	}
}

func TestStaleDeviceCannotRestoreAnOldBudgetOrPermission(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	initial := f.request(ctx, "GET", "settings", "")
	current := initial.Header().Get("ETag")
	put := func(etag string, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, "PUT", "/api/v1/safety/settings", strings.NewReader(body))
		req.Header.Set("If-Match", etag)
		f.router.ServeHTTP(w, req)
		return w
	}
	a := put(current, `{"away":"no","monthly_usd":0}`)
	b := put(current, `{"away":"yes","monthly_usd":99,"sell":true}`)
	if current == "" || a.Code != 200 || b.Code != 412 || b.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("stale write at %q after first %d returned %d %s", current, a.Code, b.Code, b.Body)
	}
	settings, err := f.d.Settings(ctx)
	if err != nil || settings.MonthlyUSD != 0 || settings.Away != "no" {
		t.Fatalf("stale policy leaked %+v %v", settings, err)
	}
	c := put(a.Header().Get("ETag"), `{"away":"no","monthly_usd":0,"sell":true}`)
	if c.Code != 200 || c.Header().Get("ETag") == a.Header().Get("ETag") {
		t.Fatalf("could not save after refreshing %d %s", c.Code, c.Body)
	}
}
