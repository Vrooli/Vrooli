package analysis

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	dbtest "github.com/vrooli/api-core/databasetest"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/internal/access"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
)

type heldAnalysis struct {
	spec   jobs.Spec
	waited bool
}

func (h *heldAnalysis) Submit(_ context.Context, spec jobs.Spec) (jobs.Job, error) {
	h.spec = spec
	return jobs.Job{ID: "queued", Operation: spec.Operation, State: jobs.StateQueued}, nil
}

func (h *heldAnalysis) Wait(context.Context, string) (jobs.Job, error) {
	h.waited = true
	return jobs.Job{}, jobs.ErrNotFound
}

func TestAsyncAnalysisReturnsAJobBeforeAdmissionAndStoresItsReport(t *testing.T) {
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	held := &heldAnalysis{}
	h := &Deps{Jobs: held, Guard: storage.DefaultGuard(), Store: store}
	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "swatch.png")
	part.Write(pngBytes(t, 64, 48))
	writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/analysis/probe", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Prefer", "respond-async")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := httptest.NewRecorder()
	h.analyzeHandler(w, mux.SetURLVars(req.WithContext(ctx), map[string]string{"operation": "probe"}))
	cancel()
	var accepted sharedv1.AnalyzeResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &accepted); err != nil || w.Code != http.StatusAccepted || w.Header().Get("Preference-Applied") != "respond-async" || accepted.JobId != "queued" || held.waited || accepted.Result != nil {
		t.Fatalf("request waited=%v code=%d body=%q error=%v", held.waited, w.Code, w.Body.String(), err)
	}
	reporter := &Reporter{Store: store}
	var messages []string
	output, err := reporter.Run(t.Context(), jobs.Job{ID: accepted.JobId, Operation: held.spec.Operation, Payload: held.spec.Payload}, func(_ int, message string) { messages = append(messages, message) })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(messages, []string{"Reading image details", "Preparing the report"}) {
		t.Fatalf("unexpected progress %v", messages)
	}
	reader, mime, err := store.Get(t.Context(), output.Ref)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var report sharedv1.AnalyzeResponse
	payload := new(bytes.Buffer)
	if _, err = payload.ReadFrom(reader); err != nil {
		t.Fatal(err)
	}
	if err = protojson.Unmarshal(payload.Bytes(), &report); err != nil || mime != "application/json" || report.JobId != accepted.JobId || report.GetProbe().GetWidth() != 64 || report.GetProbe().GetHeight() != 48 {
		t.Fatalf("queued report %v %q %q", err, mime, payload.String())
	}
}

func TestReportRetryReadsOneReleasedResult(t *testing.T) {
	db := dbtest.NewSQLite(t)
	if _, err := db.ExecContext(t.Context(), jobs.Schema()+safety.Schema()+access.Schema()); err != nil {
		t.Fatal(err)
	}
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	dispatch := jobrunner.New()
	d := &safety.Decisions{DB: db, Blobs: store}
	store.BeforeWrite, store.BeforeRead = d.BeginBlob, d.ReadBlob
	dispatch.Decisions = d
	dispatch.Register("probe", (&Reporter{Store: store}).Run)
	q := jobs.New(db, jobs.Config{Admit: dispatch.Admit, Runner: dispatch.Run})
	if err := q.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	router := mux.NewRouter()
	Module(nil, store, q, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	submit := func(width int, async bool, status int) *sharedv1.AnalyzeResponse {
		body := new(bytes.Buffer)
		writer := multipart.NewWriter(body)
		part, err := writer.CreateFormFile("file", "swatch.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(pngBytes(t, width, 48)); err != nil {
			t.Fatal(err)
		}
		if err = writer.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/v1/analysis/probe", body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Idempotency-Key", "same-probe")
		if async {
			req.Header.Set("Prefer", "respond-async")
		}
		reply, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer reply.Body.Close()
		response := new(bytes.Buffer)
		if _, err = response.ReadFrom(reply.Body); err != nil {
			t.Fatal(err)
		}
		if reply.StatusCode != status {
			t.Fatalf("status %v want %d body %s", reply.Status, status, response.String())
		}
		if status == http.StatusConflict {
			return nil
		}
		var report sharedv1.AnalyzeResponse
		if err := protojson.Unmarshal(response.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		return &report
	}
	queued := submit(64, true, http.StatusAccepted)
	report := submit(64, false, http.StatusOK)
	if queued.JobId == "" || queued.Result != nil || report.JobId != queued.JobId || report.GetProbe().GetWidth() != 64 {
		t.Fatalf("queued %v report %v", queued, report)
	}
	submit(65, true, http.StatusConflict)
	history, err := q.List(t.Context(), 10)
	if err != nil || len(history) != 1 || history[0].Meta["decision_id"] == "" {
		t.Fatalf("expected one released report, got %+v err=%v", history, err)
	}
}
