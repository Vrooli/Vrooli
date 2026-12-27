package analysis

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	internalanalysis "image-tools/internal/analysis"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/storage"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	"google.golang.org/protobuf/encoding/protojson"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

type fakeRecorder struct {
	jobs   []internaljobs.Job
	runner internaljobs.Runner
}

func (f *fakeRecorder) Submit(ctx context.Context, spec internaljobs.Spec) (internaljobs.Job, error) {
	j := internaljobs.Job{ID: "job-" + spec.Operation, Operation: spec.Operation, State: internaljobs.StateRunning, Priority: spec.Priority, Payload: spec.Payload}
	result, err := f.runner(ctx, j, func(int, string) {})
	j.State = internaljobs.StateSucceeded
	j.ResultRef = result.Ref
	if err != nil {
		j.State = internaljobs.StateFailed
		j.Error = err.Error()
		j.Meta = map[string]string{internaljobs.MetaFailureKind: string(internaljobs.KindOf(err))}
		if errors.Is(err, internalanalysis.ErrBackendUnavailable) {
			j.Meta["refusal_reason"] = "backend_unavailable"
		}
	}
	f.jobs = append(f.jobs, j)
	return j, nil
}

func (f *fakeRecorder) Wait(_ context.Context, id string) (internaljobs.Job, error) {
	for _, j := range f.jobs {
		if j.ID == id {
			return j, nil
		}
	}
	return internaljobs.Job{}, internaljobs.ErrNotFound
}

func newTestServer(t *testing.T, svc *internalanalysis.Service) (*mux.Router, *fakeRecorder) {
	t.Helper()
	r, rec, _ := newTestServerWithStore(t, svc)
	return r, rec
}

func newTestServerWithStore(t *testing.T, svc *internalanalysis.Service) (*mux.Router, *fakeRecorder, *storage.Store) {
	t.Helper()
	rec := &fakeRecorder{}
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	rec.runner = (&Reporter{Service: svc, Store: store}).Run
	deps := &Deps{Jobs: rec, Guard: storage.DefaultGuard(), Store: store}
	r := mux.NewRouter()
	r.HandleFunc("/api/v1/analysis/{operation}", deps.analyzeHandler).Methods(http.MethodPost)
	return r, rec, store
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 10, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func postImage(t *testing.T, r *mux.Router, op string, img []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "in.png")
	_, _ = fw.Write(img)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/analysis/"+op, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func mustService(t *testing.T, cfg internalanalysis.Config) *internalanalysis.Service {
	t.Helper()
	svc, err := internalanalysis.NewService(cfg)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc
}

// TestAnalyze_Probe drives the always-available pure-Go probe end to end.
func TestAnalyze_Probe(t *testing.T) {
	svc := mustService(t, internalanalysis.Config{ModelInstalled: func(string) bool { return true }})
	r, rec := newTestServer(t, svc)
	w := postImage(t, r, "probe", pngBytes(t, 64, 48))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp sharedv1.AnalyzeResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	probe := resp.GetProbe()
	if probe == nil {
		t.Fatal("expected a probe result")
	}
	if probe.Width != 64 || probe.Height != 48 {
		t.Errorf("dimensions = %dx%d, want 64x48", probe.Width, probe.Height)
	}
	if resp.JobId == "" || len(rec.jobs) != 1 {
		t.Errorf("expected a recorded job, got id=%q jobs=%d", resp.JobId, len(rec.jobs))
	}
}

func TestAnalyze_ProbeUsesExistingInputReference(t *testing.T) {
	svc := mustService(t, internalanalysis.Config{ModelInstalled: func(string) bool { return true }})
	r, _, store := newTestServerWithStore(t, svc)
	if err := store.Put(context.Background(), "outputs/parent.png", bytes.NewReader(pngBytes(t, 32, 24)), "image/png"); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("input_ref", "outputs/parent.png"); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/analysis/probe", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	var resp sharedv1.AnalyzeResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if got := resp.GetProbe().GetWidth(); got != 32 {
		t.Fatalf("width = %d", got)
	}
}

// TestAnalyze_OCRUnavailable returns 503 when the backend is absent.
func TestAnalyze_OCRUnavailable(t *testing.T) {
	svc := mustService(t, internalanalysis.Config{
		ModelInstalled: func(string) bool { return true },
		LookPath:       func(string) (string, error) { return "", context.Canceled },
	})
	r, _ := newTestServer(t, svc)
	w := postImage(t, r, "ocr", pngBytes(t, 8, 8))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", w.Code, w.Body.String())
	}
}

// TestAnalyze_Duplicate drives the pure-Go duplicate_detect op end to end.
func TestAnalyze_Duplicate(t *testing.T) {
	svc := mustService(t, internalanalysis.Config{ModelInstalled: func(string) bool { return true }})
	r, _ := newTestServer(t, svc)
	w := postImage(t, r, "duplicate_detect", pngBytes(t, 64, 64))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp sharedv1.AnalyzeResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	d := resp.GetDuplicate()
	if d == nil {
		t.Fatal("expected a duplicate result")
	}
	if d.GetHashBits() != 64 || len(d.GetPhashHex()) != 16 {
		t.Errorf("unexpected fingerprint: bits=%d phash=%q", d.GetHashBits(), d.GetPhashHex())
	}
}

// TestAnalyze_Quality drives the pure-Go quality_assessment op end to end.
func TestAnalyze_Quality(t *testing.T) {
	svc := mustService(t, internalanalysis.Config{ModelInstalled: func(string) bool { return true }})
	r, _ := newTestServer(t, svc)
	w := postImage(t, r, "quality_assessment", pngBytes(t, 64, 64))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp sharedv1.AnalyzeResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	q := resp.GetQuality()
	if q == nil {
		t.Fatal("expected a quality result")
	}
	if q.GetWidthPx() != 64 || q.GetHeightPx() != 64 {
		t.Errorf("quality dimensions = %dx%d, want 64x64", q.GetWidthPx(), q.GetHeightPx())
	}
	// A solid fill has zero contrast → blurry + a low-contrast note.
	if !q.GetBlurry() || q.GetExposure() == "" {
		t.Errorf("unexpected quality: blurry=%v exposure=%q", q.GetBlurry(), q.GetExposure())
	}
}

// TestAnalyze_UnknownOperation returns 404.
func TestAnalyze_UnknownOperation(t *testing.T) {
	svc := mustService(t, internalanalysis.Config{ModelInstalled: func(string) bool { return true }})
	r, _ := newTestServer(t, svc)
	w := postImage(t, r, "bogus", pngBytes(t, 8, 8))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestBadReportPixelsAreInvalidInput(t *testing.T) {
	r, rec := newTestServer(t, nil)
	w := postImage(t, r, "probe", []byte("damaged"))
	if w.Code != http.StatusUnprocessableEntity || len(rec.jobs) != 1 || rec.jobs[0].Meta[internaljobs.MetaFailureKind] != string(internaljobs.FailureInvalidInput) {
		t.Fatalf("status %v body %s jobs %+v", w.Code, w.Body, rec.jobs)
	}
}
