package ops

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	testdb "github.com/vrooli/api-core/databasetest"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/ai"
	"image-tools/internal/analysis"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

func TestVideoEditThroughDurableJobs(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	ctx := t.Context()
	root := t.TempDir()
	input := filepath.Join(root, "source.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=288x192:r=24,noise=alls=12:allf=t",
		"-t", "2", "-c:v", "libx264", "-threads:v", "2", input)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, output)
	}
	data, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	dispatcher := jobrunner.New()
	disk := &statelessVideoDisk{}
	db := testdb.NewSQLite(t)
	if _, err := db.ExecContext(ctx, safety.Schema()); err != nil {
		t.Fatal(err)
	}
	gate := safety.NewGate(safety.TierPublic)
	d := &safety.Decisions{DB: db, Blobs: store, Gate: gate, ModelFacts: func(context.Context, string) (safety.Artifact, error) {
		return safety.Artifact{Run: "yes", Sell: "ask", Host: "ask"}, nil
	}}
	dispatcher.Decisions = d
	store.BeforeWrite, store.BeforeRead = d.BeginBlob, d.ReadBlob
	confirmations := func() (int, error) {
		var n int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM safety_decisions WHERE json_extract(facts,'$.stage')='before' AND json_extract(facts,'$."ok.likeness"')='yes' AND json_extract(answer,'$.verdict')='allow'`).Scan(&n)
		return n, err
	}
	var reviewed, mustReview atomic.Int64
	gate.SetMinorReviewer(overlayFixtureReviewer{syntheticClipReviewer{}, &reviewed})
	selectedAdmission := make(chan string, 1)
	engine := echoFaceEngine{observeProfile: func(model string) {
		if model == "alternate-generator" {
			selectedAdmission <- model
		}
	}, beforeInference: func() error {
		if required := mustReview.Load(); required > 0 && reviewed.Load() != required {
			return fmt.Errorf("inference prepared with %d reviewed frames; want %d", reviewed.Load(), required)
		}
		return nil
	}}
	face := &ModeledClips{Engine: engine, Gate: gate, Profiles: map[string]ai.ClipModelProfile{
		faceClipOperation: {}, video.AppearanceOperation: {}, video.GenerateOperation: {ModelID: "wan-preview"}, video.ContinueOperation: {}, video.AnimateOperation: {}, video.SegmentOperation: {}, video.DeblurOperation: {},
	}}
	var modelSelections, ocrRuns int
	recognition, err := analysis.NewService(analysis.Config{
		ModelInstalled: func(string) bool { return true },
		SelectModel: func(ctx context.Context, op string) (models.Model, error) {
			if op != analysis.OpOCR {
				return models.Model{}, fmt.Errorf("unexpected OCR model operation %q", op)
			}
			modelSelections++
			return models.Model{ID: "tesseract", Backend: models.BackendTesseract}, nil
		},
		LookPath: func(name string) (string, error) { return name, nil },
		Run: func(ctx context.Context, program string, args []string) ([]byte, error) {
			if program != "tesseract" {
				return nil, fmt.Errorf("unexpected OCR program %q", program)
			}
			still, err := os.ReadFile(args[0])
			if err != nil {
				return nil, err
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(still))
			if err != nil {
				return nil, err
			}
			if cfg.Width != 288 || cfg.Height != 192 {
				return nil, fmt.Errorf("unexpected OCR input dimensions: %v", cfg)
			}
			ocrRuns++
			return []byte(fmt.Sprintf("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n5\t1\t1\t1\t1\t1\t12\t30\t40\t10\t95\tsample %d\n", ocrRuns)), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	RegisterVideoRunner(dispatcher, store, disk, gate, face, recognition)
	RegisterParallaxRunner(dispatcher, store)
	if _, err := db.ExecContext(ctx, jobs.Schema()); err != nil {
		t.Fatal(err)
	}
	manager := jobs.New(db, jobs.Config{Runner: dispatcher.Run, Admit: dispatcher.Admit})
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	// The suite limits this workflow. Bound and time each job separately
	// so earlier FFmpeg work cannot spend the next job's entire budget.
	wait := func(id string) (jobs.Job, error) {
		t.Helper()
		waitCtx, stop := context.WithTimeout(ctx, 35*time.Second)
		defer stop()
		started := time.Now()
		job, err := manager.Wait(waitCtx, id)
		t.Logf("%s %s waited %s (%s)", job.Operation, id, time.Since(started).Round(time.Millisecond), job.State)
		return job, err
	}
	router := mux.NewRouter()
	Module(store, manager, disk, log.Default(), face).Mount(router)

	submitTo := func(path, key, params string, nextClip ...[]byte) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		parts := multipart.NewWriter(&body)
		if err := parts.WriteField("params", params); err != nil {
			t.Fatal(err)
		}
		file, err := parts.CreateFormFile("file", "clip.mp4")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(data); err != nil {
			t.Fatal(err)
		}
		if path == faceClipPath || path == appearanceClipPath {
			ref, err := parts.CreateFormFile("reference", "reference.png")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ref.Write(pngBytes(t, 16, 16)); err != nil {
				t.Fatal(err)
			}
		}
		if len(nextClip) != 0 {
			field, filename := "next", "next.webm"
			switch path {
			case videoEditPath:
				field, filename = "overlay", "mark.png"
			case videoSegmentPath:
				field, filename = "background", "plate.png"
			}
			part, err := parts.CreateFormFile(field, filename)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(nextClip[0]); err != nil {
				t.Fatal(err)
			}
		}
		if err := parts.Close(); err != nil {
			t.Fatal(err)
		}
		requestCtx, stopRequest := context.WithCancel(ctx)
		defer stopRequest()
		request := httptest.NewRequest(http.MethodPost, path, &body).WithContext(requestCtx)
		request.Header.Set("Content-Type", parts.FormDataContentType())
		request.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, request)
		return rec
	}

	submit := func(params string) *httptest.ResponseRecorder { return submitTo(videoEditPath, "clip-edit", params) }
	params := `{"start_ms":500,"end_ms":1500,"extend_ms":500,"width":128,"height":72,"fps":24,"frame_operations":[{"operation":"overlay","start_ms":125,"end_ms":875,"params":{"text":"Clip","font_size":12}}]}`
	accepted := submit(params)
	id := accepted.Header().Get("X-Image-Tools-Job-Id")
	if accepted.Code != 202 || id == "" {
		t.Fatalf("submit: %d %s", accepted.Code, accepted.Body.String())
	}
	job, err := wait(id)
	if err != nil || job.State != jobs.StateSucceeded || job.Meta["width"] != "128" || job.Meta["duration_ms"] != "1500" {
		t.Fatalf("wait: %+v, %v", job, err)
	}
	if job.Meta["source_review_frames"] != "48" || job.Meta["output_review_frames"] != "36" {
		t.Fatalf("incomplete public clip review: %+v", job.Meta)
	}
	if job.ExecutionTimeoutSeconds != videoReviewedTimeoutSeconds {
		t.Fatalf("public clip review timeout = %d", job.ExecutionTimeoutSeconds)
	}
	if result := submit(params); result.Code != 202 || result.Header().Get("X-Image-Tools-Job-Id") != id {
		t.Fatalf("retry: %d %s", result.Code, result.Body.String())
	}
	if result := submit(`{"start_ms":750}`); result.Code != 409 {
		t.Fatalf("conflicting retry: %d %s", result.Code, result.Body.String())
	}
	if result := submit(`{"unexpected":true}`); result.Code != 400 {
		t.Fatalf("unknown parameter: %d %s", result.Code, result.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+job.ResultRef, nil)
	req.Header.Set("Range", "bytes=0-15")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	encoded, err := io.ReadAll(w.Result().Body)
	if err != nil || w.Code != http.StatusPartialContent || w.Header().Get("Content-Type") != "video/mp4" ||
		len(encoded) != 16 || string(encoded[4:8]) != "ftyp" {
		t.Fatalf("range download: %d %v %x, %v", w.Code, w.Header(), encoded, err)
	}
	var payload videoPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+payload.Input, nil))
	if w.Code != 404 {
		t.Fatalf("private source blob returned %d", w.Code)
	}
	const stencil = `{"fps":24,"frame_operations":[{"operation":"overlay","use_overlay_image":true,"start_ms":250,"end_ms":1250,"params":{"opacity":0.65}}]}`
	mark := pngBytes(t, 32, 24)
	if missing := submitTo(videoEditPath, "overlay-missing", stencil); missing.Code != http.StatusBadRequest {
		t.Fatalf("missing overlay: %d %s", missing.Code, missing.Body.String())
	}
	if invalid := submitTo(videoEditPath, "overlay-invalid", stencil, []byte("invalid image")); invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid overlay: %d %s", invalid.Code, invalid.Body.String())
	}
	if extra := submitTo(videoEditPath, "overlay-extra", `{"fps":24}`, mark); extra.Code != http.StatusBadRequest {
		t.Fatalf("unrequested overlay: %d %s", extra.Code, extra.Body.String())
	}
	watermarked := submitTo(videoEditPath, "overlay-success", stencil, mark)
	markID := watermarked.Header().Get("X-Image-Tools-Job-Id")
	if watermarked.Code != http.StatusAccepted || markID == "" {
		t.Fatalf("overlay submission: %d %s", watermarked.Code, watermarked.Body.String())
	}
	markedJob, err := wait(markID)
	if err != nil || markedJob.State != jobs.StateSucceeded || markedJob.Meta["overlay_review_frames"] != "1" || markedJob.Meta["output_review_frames"] != "48" {
		t.Fatalf("reviewed overlay job: %+v %v", markedJob, err)
	}
	if err := json.Unmarshal(markedJob.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(payload.Reference, videoStillPrefix) || bytes.Contains(markedJob.Payload, []byte(`"overlay_image":`)) {
		t.Fatalf("invalid overlay storage key: %s", markedJob.Payload)
	}
	private := httptest.NewRecorder()
	router.ServeHTTP(private, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+payload.Reference, nil))
	if private.Code != http.StatusNotFound {
		t.Fatalf("retained overlay returned %d", private.Code)
	}
	if retry := submitTo(videoEditPath, "overlay-success", stencil, mark); retry.Header().Get("X-Image-Tools-Job-Id") != markID {
		t.Fatalf("identical attachment changed job id: %d %s", retry.Code, retry.Body.String())
	}
	if conflict := submitTo(videoEditPath, "overlay-success", stencil, pngBytes(t, 31, 24)); conflict.Code != http.StatusConflict {
		t.Fatalf("changed overlay retry: %d %s", conflict.Code, conflict.Body.String())
	}
	refused := submitTo(videoEditPath, "overlay-refused", stencil, pngBytes(t, 19, 19))
	if refused.Code != http.StatusAccepted {
		t.Fatalf("refusal fixture submission: %d %s", refused.Code, refused.Body.String())
	}
	refusedJob, err := wait(refused.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || refusedJob.State != jobs.StateFailed || refusedJob.ResultRef != "" || !strings.Contains(refusedJob.Error, "overlay review") {
		t.Fatalf("refused overlay published or lost its refusal: %+v %v", refusedJob, err)
	}

	if w := submitTo(videoStillsPath, "unordered-stills", `{"timestamps_ms":[1000,0]}`); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unordered still timestamps: %d %s", w.Code, w.Body.String())
	}
	w = submitTo(videoStillsPath, "clip-stills", `{"timestamps_ms":[0,1000],"tile_width":81,"tile_height":45,"columns":2}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("queue stills: %d %s", w.Code, w.Body.String())
	}
	stills, err := wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || stills.State != jobs.StateSucceeded || stills.Meta["mime"] != "image/png" ||
		stills.Meta["source_review_frames"] != "48" || stills.Meta["requested_timestamps_ms"] != "[0,1000]" {
		t.Fatalf("stills job: %+v, %v", stills, err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+stills.ResultRef, nil))
	cfg, err := png.DecodeConfig(w.Body)
	if err != nil || cfg.Width != 162 || cfg.Height != 45 {
		t.Fatalf("still image: %+v, %v", cfg, err)
	}

	if w := submitTo(videoAnalyzePath, "analysis-repeated-time", `{"timestamps_ms":[1000,1000]}`); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("repeated analysis timestamps: %d %s", w.Code, w.Body.String())
	}
	w = submitTo(videoAnalyzePath, "analysis-report", `{"timestamps_ms":[0,1000]}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("queue analysis: %d %s", w.Code, w.Body.String())
	}
	assessment, err := wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || assessment.State != jobs.StateSucceeded || assessment.Meta["sample_count"] != "2" ||
		assessment.Meta["source_review_frames"] != "0" || assessment.Meta["mime"] != "application/json" {
		t.Fatalf("analysis job: %+v, %v", assessment, err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+assessment.ResultRef, nil))
	var report video.AnalysisReport
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("analysis download: %d %v %s, %v", w.Code, w.Header(), w.Body, err)
	}
	if report.Source.VideoCodec != "h264" || report.Source.AverageRate != "24/1" || report.Source.Frames != 48 ||
		len(report.Samples) != 2 || report.Samples[0].Quality.Width != 288 || report.Samples[1].RequestedMS != 1000 ||
		report.Samples[1].PriorDistance == nil || *report.Samples[1].PriorDistance == 0 {
		t.Fatalf("unexpected report: %+v", report)
	}

	if w := submitTo(videoAnalyzePath, "analysis-conflicting-modes", `{"all_frames":true,"timestamps_ms":[0]}`); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("conflicting analysis modes: %d %s", w.Code, w.Body.String())
	}
	w = submitTo(videoAnalyzePath, "analysis-all-frames", `{"all_frames":true}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("queue aggregate analysis: %d %s", w.Code, w.Body.String())
	}
	aggregateJob, err := wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || aggregateJob.State != jobs.StateSucceeded || aggregateJob.Meta["analyzed_frames"] != "48" || aggregateJob.Meta["mime"] != "application/json" {
		t.Fatalf("aggregate analysis job: %+v, %v", aggregateJob, err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+aggregateJob.ResultRef, nil))
	var fullReport video.AnalysisReport
	if err := json.Unmarshal(w.Body.Bytes(), &fullReport); err != nil || w.Code != 200 || len(fullReport.Samples) != 0 ||
		fullReport.Aggregate == nil || fullReport.Aggregate.Frames != 48 || fullReport.Aggregate.AnalysisWidth != 288 ||
		fullReport.Aggregate.MaxAdjacentDistance == 0 || fullReport.Aggregate.MeanSharpness <= 0 {
		t.Fatalf("unexpected full-frame report: %+v, %s, %v", fullReport, w.Body, err)
	}

	const pairedParams = `{"all_frames":true,"compare_reference":true}`
	if w := submitTo(videoAnalyzePath, "comparison-reference-required", pairedParams); w.Code != http.StatusBadRequest {
		t.Fatalf("missing comparison reference: %d %s", w.Code, w.Body.String())
	}
	w = submitTo(videoAnalyzePath, "paired-reference", pairedParams, data)
	if w.Code != http.StatusAccepted {
		t.Fatalf("queue comparison: %d %s", w.Code, w.Body.String())
	}
	compared, err := wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || compared.State != jobs.StateSucceeded || compared.Meta["analyzed_frames"] != "48" {
		t.Fatalf("comparison job: %+v, %v", compared, err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+compared.ResultRef, nil))
	var comparison video.AnalysisReport
	firstTransition := 1
	zeroDifference := video.FrameComparison{
		Frames: 48, MaxAdjacentLumaFrame: &firstTransition,
		MaxLocalAdjacentLuma: &video.LocalTransition{Frame: 1, Width: 36, Height: 24},
	}
	if err := json.Unmarshal(w.Body.Bytes(), &comparison); err != nil || w.Code != http.StatusOK ||
		len(comparison.Samples) != 0 || comparison.Comparison == nil || !reflect.DeepEqual(*comparison.Comparison, zeroDifference) {
		t.Fatalf("unexpected same-clip comparison: %+v, %s, %v", comparison, w.Body, err)
	}

	if w := submitTo(videoOCRPath, "clip-ocr-invalid-scale", `{"timestamps_ms":[0],"max_detector_side":4001}`); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("out-of-range OCR detector side: %d %s", w.Code, w.Body.String())
	}
	w = submitTo(videoOCRPath, "clip-ocr", `{"timestamps_ms":[0,1000]}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("queue OCR: %d %s", w.Code, w.Body.String())
	}
	text, err := wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || text.State != jobs.StateSucceeded || text.Meta["model_id"] != "tesseract" || text.Meta["sample_count"] != "2" {
		t.Fatalf("OCR job: %+v, %v", text, err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+text.ResultRef, nil))
	var textReport video.TextReport
	err = json.Unmarshal(w.Body.Bytes(), &textReport)
	if err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "application/json" ||
		len(textReport.Samples) != 2 || textReport.Samples[0].FullText != "sample 1" ||
		textReport.Samples[1].FullText != "sample 2" || textReport.Samples[1].RequestedMS != 1000 ||
		modelSelections != 1 || ocrRuns != 2 {
		t.Fatalf("OCR report with %d model selections and %d OCR runs: %d %v %s", modelSelections, ocrRuns, w.Code, err, w.Body)
	}
	next := filepath.Join(root, "next.webm")
	cmd = exec.CommandContext(ctx, "ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "color=red:s=64x128:r=10",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100",
		"-t", "1", "-c:v", "libvpx-vp9", "-threads:v", "2", "-c:a", "libopus", next)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("second clip fixture: %v: %s", err, output)
	}
	nextData, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	joinParams := `{"width":160,"height":90,"fps":29}`
	if result := submitTo(videoJoinPath, "join-missing-next", joinParams); result.Code != http.StatusBadRequest {
		t.Fatalf("missing second clip: %d %s", result.Code, result.Body.String())
	}
	w = submitTo(videoJoinPath, "joined-clips", joinParams, nextData)
	if w.Code != http.StatusAccepted {
		t.Fatalf("queue joined clips: %d %s", w.Code, w.Body.String())
	}
	joinedID := w.Header().Get("X-Image-Tools-Job-Id")
	joined, err := wait(joinedID)
	if err != nil || joined.State != jobs.StateSucceeded || joined.Meta["source_review_frames"] != "58" ||
		joined.Meta["output_review_frames"] != "87" || joined.Meta["has_audio"] != "true" || joined.Meta["duration_ms"] != "3000" {
		t.Fatalf("joined job: %+v, %v", joined, err)
	}
	if w := submitTo(videoJoinPath, "joined-clips", joinParams, nextData); w.Code != 202 || w.Header().Get("X-Image-Tools-Job-Id") != joinedID {
		t.Fatalf("identical join retry: %d %s", w.Code, w.Body.String())
	}
	if w := submitTo(videoJoinPath, "joined-clips", joinParams, data); w.Code != 409 {
		t.Fatalf("changed second clip: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+joined.ResultRef, nil))
	joinedPath := filepath.Join(root, "joined.mp4")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("joined download: %d %v", w.Code, w.Header())
	}
	if err := os.WriteFile(joinedPath, w.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	tools, err := video.Discover()
	if err != nil {
		t.Fatal(err)
	}
	source, err := tools.Probe(ctx, joinedPath)
	if err != nil {
		t.Fatal(err)
	}
	picture, _, err := tools.ExtractStills(ctx, joinedPath, video.Stills{TimestampsMS: []int64{2300}, TileWidth: 160, TileHeight: 90}, source)
	if err != nil {
		t.Fatal(err)
	}
	secondFrame, err := png.Decode(bytes.NewReader(picture))
	if err != nil {
		t.Fatal(err)
	}
	center := color.RGBAModel.Convert(secondFrame.At(80, 45)).(color.RGBA)
	edge := color.RGBAModel.Convert(secondFrame.At(5, 45)).(color.RGBA)
	if center.R < 220 || center.G > 15 || center.B > 15 || edge.R > 10 || edge.G > 10 || edge.B > 10 {
		t.Fatalf("second clip placement: center %v, letterbox %v", center, edge)
	}
	audioAt := func(timestamp string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-ss", timestamp, "-i", joinedPath,
			"-map", "0:a:0", "-t", "0.1", "-ac", "1", "-f", "s16le", "-")
		audio, err := cmd.Output()
		if err != nil || len(audio) != 9600 {
			t.Fatalf("decode audio at %s: %d bytes, %v", timestamp, len(audio), err)
		}
		return audio
	}
	if got := audioAt("0.5"); !bytes.Equal(got, make([]byte, len(got))) {
		t.Fatal("the silent source acquired nonzero samples")
	}
	if got := audioAt("2.3"); bytes.Equal(got, make([]byte, len(got))) {
		t.Fatal("the second source lost its sound")
	}

	for _, format := range []string{"gif", "apng"} {
		request := fmt.Sprintf(`{"format":%q,"end_ms":750,"width":128,"height":72,"fps":12}`, format)
		w = submitTo(videoExportAnimationPath, "clip-loop-"+format, request)
		if w.Code != http.StatusAccepted {
			t.Fatalf("queue %s loop: %d %s", format, w.Code, w.Body.String())
		}
		loop, err := wait(w.Header().Get("X-Image-Tools-Job-Id"))
		if err != nil || loop.State != jobs.StateSucceeded || loop.Meta["mime"] != "image/"+format ||
			loop.Meta["source_review_frames"] != "48" || loop.Meta["output_review_frames"] != "9" {
			t.Fatalf("decode and review the %s loop: %+v, %v", format, loop, err)
		}
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/blobs/"+loop.ResultRef, nil))
		if w.Code != http.StatusOK || w.Result().Header.Get("Content-Type") != "image/"+format {
			t.Fatalf("download %s loop: %d %v", format, w.Code, w.Result().Header)
		}
	}

	if out := submitTo(videoContinuePath, "unconsented-continue", `{"prompt":"Keep moving","fps":8}`); out.Code != http.StatusForbidden {
		t.Fatalf("unconsented continuation: %d %s", out.Code, out.Body.String())
	}

	if out := submitTo(videoAnimatePath, "unsupported-animation-media", `{"prompt":"Keep moving","fps":8,"consent_affirmed":true}`); out.Code != http.StatusUnprocessableEntity {
		t.Fatalf("video supplied as a still: %d %s", out.Code, out.Body.String())
	}

	const cutout = `{"fps":8,"mode":"cutout","use_background_image":true,"points":[{"x":0.5,"y":0.5}]}`
	if a := submitTo(videoSegmentPath, "missing-background", cutout); a.Code != http.StatusBadRequest {
		t.Fatalf("missing background: %d %s", a.Code, a.Body.String())
	}
	if a := submitTo(videoSegmentPath, "ambiguous-background", `{"fps":8,"mode":"cutout","use_background_image":true,"background":"#101010","points":[{"x":0.5,"y":0.5}]}`); a.Code != http.StatusUnprocessableEntity {
		t.Fatalf("ambiguous background: %d %s", a.Code, a.Body.String())
	}
	if a := submitTo(videoSegmentPath, "background-refused", cutout, pngBytes(t, 19, 19)); a.Code != http.StatusAccepted {
		t.Fatalf("background refusal fixture: %d %s", a.Code, a.Body.String())
	} else {
		job, err := wait(a.Header().Get("X-Image-Tools-Job-Id"))
		if err != nil || job.State != jobs.StateFailed || job.ResultRef != "" || !strings.Contains(job.Error, "background review") {
			t.Fatalf("background refused after review: %+v %v", job, err)
		}
	}
	if a := submitTo(videoSegmentPath, "background-ok", cutout, pngBytes(t, 48, 64)); a.Code != http.StatusAccepted {
		t.Fatalf("accepted background fixture: %d %s", a.Code, a.Body.String())
	} else {
		job, err := wait(a.Header().Get("X-Image-Tools-Job-Id"))
		if err != nil || job.State != jobs.StateSucceeded || job.Meta["background_review_frames"] != "1" || job.Meta["output_review_frames"] != "16" {
			t.Fatalf("background review and composite: %+v %v", job, err)
		}
	}
	if out := submitTo(videoSegmentPath, "missing-foreground-point", `{"fps":8,"points":[{"x":0.5,"y":0.5,"negative":true}]}`); out.Code != http.StatusUnprocessableEntity {
		t.Fatalf("segmentation without foreground: %d %s", out.Code, out.Body.String())
	}
	if out := submitTo(videoDeblurPath, "bad-deblur-rate", `{"fps":0}`); out.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid deblur rate: %d %s", out.Code, out.Body.String())
	}
	if out := submitTo(videoDeblurPath, "clip-deblur", `{"fps":8}`); out.Code != http.StatusAccepted {
		t.Fatalf("deblur submission: %d %s", out.Code, out.Body.String())
	} else {
		job, err := wait(out.Header().Get("X-Image-Tools-Job-Id"))
		if err != nil || job.State != jobs.StateSucceeded || job.Meta["source_review_frames"] != "48" || job.Meta["output_review_frames"] != "16" {
			t.Fatalf("deblur review and render: %+v %v", job, err)
		}
	}

	if w := submitTo(faceClipPath, "face-clip", `{"fps":12}`); w.Code != http.StatusForbidden {
		t.Fatalf("unconsented face swap: %d %s", w.Code, w.Body.String())
	}
	mustReview.Store(reviewed.Load() + 49)
	w = submitTo(faceClipPath, "face-clip", `{"fps":12,"consent_affirmed":true}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("consented face swap: %d %s", w.Code, w.Body.String())
	}
	job, err = wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || job.State != jobs.StateSucceeded || job.Meta["source_review_frames"] != "48" ||
		job.Meta["output_review_frames"] != "24" {
		t.Fatalf("clip worker job: %+v, %v", job, err)
	}
	for _, key := range []string{"clip_preparation_ms", "clip_device_selection_ms", "clip_render_ms", "clip_output_review_ms"} {
		if duration, err := strconv.ParseInt(job.Meta[key], 10, 64); err != nil || duration < 0 {
			t.Errorf("expected a nonnegative elapsed time for %s, got %q", key, job.Meta[key])
		}
	}
	mustReview.Store(0)
	if count, err := confirmations(); err != nil || count != 1 {
		t.Fatalf("consent audit count = %d, err = %v", count, err)
	}

	if w := submitTo(appearanceClipPath, "appearance", `{"fps":12,"parts":["hair"]}`); w.Code != http.StatusForbidden {
		t.Fatalf("unconsented appearance transfer: %d %s", w.Code, w.Body.String())
	}
	w = submitTo(appearanceClipPath, "appearance", `{"fps":12,"parts":["hair","upper-clothes"],"consent_affirmed":true}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("consented appearance transfer: %d %s", w.Code, w.Body.String())
	}
	job, err = wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || job.State != jobs.StateSucceeded || job.Meta["source_review_frames"] != "48" ||
		job.Meta["output_review_frames"] != "24" || job.Operation != video.AppearanceOperation {
		t.Fatalf("appearance worker job: %+v, %v", job, err)
	}
	if count, err := confirmations(); err != nil || count != 2 {
		t.Fatalf("consent audit count = %d, err = %v", count, err)
	}

	submitGeneration := func(raw string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, videoGeneratePath, strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "wan-generation")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	raw := `{"prompt":"a teal boat","width":128,"height":128,"frames":5,"fps":8,"steps":4,"seed":1}`
	w = submitGeneration(raw)
	if w.Code != http.StatusAccepted {
		t.Fatalf("generation submit: %d %s", w.Code, w.Body.String())
	}
	generatedID := w.Header().Get("X-Image-Tools-Job-Id")
	job, err = wait(generatedID)
	if err != nil || job.State != jobs.StateSucceeded || job.Meta["source_review_frames"] != "0" ||
		job.Meta["output_review_frames"] != "5" || job.Operation != video.GenerateOperation {
		t.Fatalf("generation job: %+v, %v", job, err)
	}
	var retainedGeneration videoPayload
	if err := json.Unmarshal(job.Payload, &retainedGeneration); err != nil || retainedGeneration.GeneratorID != "wan-preview" {
		t.Fatalf("generation job lacks the selected model: %+v, %v", retainedGeneration, err)
	}
	face.Profiles[video.GenerateOperation] = ai.ClipModelProfile{ModelID: "new-profile"}
	if w := submitGeneration(raw); w.Code != http.StatusAccepted || w.Header().Get("X-Image-Tools-Job-Id") != generatedID {
		t.Fatalf("generation retry: %d %s", w.Code, w.Body.String())
	}
	if w := submitGeneration(strings.Replace(raw, "teal", "pink", 1)); w.Code != http.StatusConflict {
		t.Fatalf("generation conflict: %d %s", w.Code, w.Body.String())
	}
	chosen := strings.Replace(raw, `"prompt"`, `"model_id":"alternate-generator","prompt"`, 1)
	selectedReq := httptest.NewRequest(http.MethodPost, videoGeneratePath, strings.NewReader(chosen))
	selectedReq.Header.Set("Content-Type", "application/json")
	selectedReq.Header.Set("Idempotency-Key", "alternate-generation")
	selected := httptest.NewRecorder()
	router.ServeHTTP(selected, selectedReq)
	if selected.Code != http.StatusAccepted {
		t.Fatalf("generation model selection: %d %s", selected.Code, selected.Body.String())
	}
	selectedJob, err := wait(selected.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || selectedJob.State != jobs.StateSucceeded || selectedJob.Meta["output_review_frames"] != "5" {
		t.Fatalf("selected generation: %+v, %v", selectedJob, err)
	}
	var selectedPayload videoPayload
	if err := json.Unmarshal(selectedJob.Payload, &selectedPayload); err != nil || selectedPayload.GeneratorID != "alternate-generator" {
		t.Fatalf("generation selection not retained: %+v, %v", selectedPayload, err)
	}
	select {
	case model := <-selectedAdmission:
		if model != "alternate-generator" {
			t.Fatalf("admitted model = %q", model)
		}
	default:
		t.Fatal("selected model did not reach admission")
	}
	changedModel := httptest.NewRequest(http.MethodPost, videoGeneratePath, strings.NewReader(strings.Replace(chosen, "alternate-generator", "different-generator", 1)))
	changedModel.Header.Set("Content-Type", "application/json")
	changedModel.Header.Set("Idempotency-Key", "alternate-generation")
	conflict := httptest.NewRecorder()
	router.ServeHTTP(conflict, changedModel)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("changing the selected model must conflict: %d %s", conflict.Code, conflict.Body.String())
	}

	var scene bytes.Buffer
	parts := multipart.NewWriter(&scene)
	for _, field := range []string{"file", "plate0"} {
		part, err := parts.CreateFormFile(field, "plate.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(pngBytes(t, 32, 24)); err != nil {
			t.Fatal(err)
		}
	}
	if err := parts.WriteField("params", `{"parallax":{"scene":{"width":32,"height":24,"background":"#071422","plates":[{"name":"plane","opacity":1,"distance":1}]},"startCamera":{"requireOpaque":true},"endCamera":{"x":0.01,"requireOpaque":true},"frames":3,"framesPerSecond":30}}`); err != nil {
		t.Fatal(err)
	}
	if err := parts.Close(); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/ops/parallax", &scene)
	req.Header.Set("Content-Type", parts.FormDataContentType())
	req.Header.Set("Idempotency-Key", "parallax-assembly-source")
	w = httptest.NewRecorder()
	req = mux.SetURLVars(req, map[string]string{"operation": "parallax"})
	(&Deps{Store: store, Jobs: manager, Guard: storage.DefaultGuard()}).runHandler(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("generate: %d %s", w.Code, w.Body.String())
	}
	job, err = wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || job.State != jobs.StateSucceeded {
		t.Fatalf("parallax job: %+v, %v", job, err)
	}
	archive, _, err := store.Get(ctx, job.ResultRef)
	if err != nil {
		t.Fatal(err)
	}
	data, err = io.ReadAll(archive)
	_ = archive.Close()
	if err != nil {
		t.Fatal(err)
	}
	w = submitTo(videoAssemblePath, "assemble-parallax", "{}")
	if w.Code != http.StatusAccepted {
		t.Fatalf("submit assembly: %d %s", w.Code, w.Body.String())
	}
	job, err = wait(w.Header().Get("X-Image-Tools-Job-Id"))
	if err != nil || job.State != jobs.StateSucceeded || job.Meta["frames"] != "3" ||
		job.Meta["source_review_frames"] != "3" || job.Meta["output_review_frames"] != "3" {
		t.Fatalf("assembled video: %+v, %v", job, err)
	}

}

type statelessVideoDisk struct{}

func TestGenerationReservesIntermediateFrameStorage(t *testing.T) {
	root := t.TempDir()
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	disk := &fakeLinkAdmission{}
	gate := safety.NewGate(safety.TierLocal)
	modeled := &ModeledClips{Engine: echoFaceEngine{}, Gate: gate, Profiles: map[string]ai.ClipModelProfile{video.GenerateOperation: {}}}
	handler := videoJobs{store: store, disk: disk, gate: gate, modeled: modeled, logger: log.Default()}
	payload, err := json.Marshal(videoPayload{Generate: &video.GenerationRequest{Prompt: "teapot", Width: 832, Height: 480, Frames: 49, FPS: 24, Steps: 24}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = handler.run(context.Background(), jobs.Job{ID: "generation-scratch", Operation: video.GenerateOperation, Payload: payload}, func(int, string) {})
	if !disk.reserved || len(disk.request.Paths) != 1 {
		t.Fatalf("disk reservation missing: %+v", disk.request)
	}
	frames, err := (&video.GenerationRequest{Frames: 49}).ScratchBytes()
	if err != nil {
		t.Fatal(err)
	}
	minimum := int64(video.MaxInputBytes+maxClipReferenceBytes) + int64(2*videoOutputBudget) + frames
	if got := disk.request.Paths[0].PeakBytes; got < minimum {
		t.Fatalf("reserved %d bytes, want at least %d", got, minimum)
	}
}

func (*statelessVideoDisk) ReserveDiskJob(ctx context.Context, req sharedcapacity.DiskJobRequest) (sharedcapacity.DiskJobLease, error) {
	return (&fakeLinkAdmission{}).ReserveDiskJob(ctx, req)
}

func TestVideoScratchMatchesDiskReceiptAndCleansUp(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	disk := &fakeLinkAdmission{}
	handler := videoJobs{store: store, disk: disk, logger: log.Default()}
	payload, err := json.Marshal(videoPayload{Input: "input/video-missing"})
	if err != nil {
		t.Fatal(err)
	}
	identity, bootKnown := currentVideoBootIdentity()
	var previousScratch string
	if bootKnown {
		previousScratch = filepath.Join(root, ".video-edit-aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa-previous")
		if err := os.Mkdir(previousScratch, 0700); err != nil {
			t.Fatal(err)
		}
		if err := markVideoScratch(previousScratch, videoBootIdentity{Machine: identity.Machine, Boot: "33333333-3333-3333-3333-333333333333"}); err != nil {
			t.Fatal(err)
		}
	}
	var scratch string
	_, err = handler.run(context.Background(), jobs.Job{ID: "job-123", Operation: video.EditOperation, Payload: payload}, func(_ int, message string) {
		if message != "Staging source media" {
			return
		}
		attempt, ok := strings.CutPrefix(disk.request.JobID, "job-123/attempt/")
		if !ok || attempt == "" {
			t.Fatalf("unexpected disk receipt job ID: %q", disk.request.JobID)
		}
		matches, globErr := filepath.Glob(filepath.Join(root, ".video-edit-"+attempt+"-*"))
		if globErr != nil || len(matches) != 1 {
			t.Fatalf("scratch directory does not identify the disk receipt: %v, %v", matches, globErr)
		}
		scratch = matches[0]
		if bootKnown {
			data, readErr := os.ReadFile(filepath.Join(scratch, videoScratchMarker))
			var got videoBootIdentity
			if readErr != nil || json.Unmarshal(data, &got) != nil || got != identity {
				t.Fatalf("scratch boot marker = %s, read error = %v", data, readErr)
			}
		}
	})
	if bootKnown {
		if _, statErr := os.Stat(previousScratch); !os.IsNotExist(statErr) {
			t.Fatalf("previous boot scratch not recovered: %v", statErr)
		}
	}
	if err == nil || scratch == "" {
		t.Fatalf("missing source should fail after staging starts: scratch=%q err=%v", scratch, err)
	}
	if _, statErr := os.Stat(scratch); !os.IsNotExist(statErr) || disk.completed != 1 {
		t.Fatalf("scratch cleanup or lease completion failed: stat=%v completed=%d", statErr, disk.completed)
	}
}

type interruptedVideoUpload struct {
	reader *bytes.Reader
	read   int
	visit  func()
}

func (r *interruptedVideoUpload) Read(p []byte) (int, error) {
	if r.read >= 16384 {
		return 0, errors.New("simulated upload interruption")
	}
	if len(p) > 1024 {
		p = p[:1024]
	}
	n, err := r.reader.Read(p)
	r.read += n
	r.visit()
	return n, err
}

func TestVideoIngestScratchMatchesReceiptAndCleansUp(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	disk := &fakeLinkAdmission{}
	handler := videoJobs{store: store, disk: disk, logger: log.Default()}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("params", "{}"); err != nil {
		t.Fatal(err)
	}
	part, err := form.CreateFormFile("file", "fixture.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("x"), 32768)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	var scratch string
	reader := &interruptedVideoUpload{reader: bytes.NewReader(body.Bytes())}
	reader.visit = func() {
		if disk.request.JobID == "" {
			return
		}
		matches, globErr := filepath.Glob(filepath.Join(root, ".video-ingest-"+disk.request.JobID+"-*"))
		if globErr != nil {
			t.Fatal(globErr)
		}
		if len(matches) > 0 {
			scratch = matches[0]
		}
	}
	req := httptest.NewRequest(http.MethodPost, videoEditPath, reader)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Idempotency-Key", "interrupted-ingest")
	response := httptest.NewRecorder()
	handler.submit(nil, video.EditOperation).ServeHTTP(response, req)
	if response.Code != http.StatusBadRequest || scratch == "" {
		t.Fatalf("interrupted upload: status=%d scratch=%q body=%s", response.Code, scratch, response.Body.String())
	}
	if _, err := os.Stat(scratch); !os.IsNotExist(err) || disk.completed != 1 {
		t.Fatalf("scratch cleanup or lease completion failed: stat=%v completed=%d", err, disk.completed)
	}
}

type overlayFixtureReviewer struct {
	syntheticClipReviewer
	seen *atomic.Int64
}

func (r overlayFixtureReviewer) Review(ctx context.Context, frames [][]byte) (safety.MinorVerdict, error) {
	r.seen.Add(int64(len(frames)))
	if len(frames) == 1 {
		cfg, err := png.DecodeConfig(bytes.NewReader(frames[0]))
		if err == nil && cfg.Width == 19 && cfg.Height == 19 {
			return safety.MinorVerdict{Action: safety.ActionRefuse, Detail: "overlay review fixture"}, nil
		}
	}
	return r.syntheticClipReviewer.Review(ctx, frames)
}

type syntheticClipReviewer struct{}

func (syntheticClipReviewer) Review(_ context.Context, frames [][]byte) (safety.MinorVerdict, error) {
	for _, frame := range frames {
		if _, err := png.Decode(bytes.NewReader(frame)); err != nil {
			return safety.MinorVerdict{}, err
		}
	}
	return safety.MinorVerdict{Action: safety.ActionAllow}, nil
}

type echoFaceEngine struct {
	beforeInference func() error
	observeProfile  func(string)
}

func (echoFaceEngine) ConditionedVideoRequirements(context.Context, string, string, video.Continuation) (bool, error) {
	return false, nil
}
func (echoFaceEngine) GenerateStillClip(context.Context, video.Tools, video.Continuation, string, string, string) (video.Info, bool, error) {
	return video.Info{}, false, nil
}

func (e echoFaceEngine) AdmitClipModel(ctx context.Context, _ jobs.Job, profile ai.ClipModelProfile, _ ai.ClipModelOptions) (jobs.Admission, error) {
	if e.observeProfile != nil {
		e.observeProfile(profile.ModelID)
	}
	return jobs.Admission{Context: ctx}, nil
}

func (e echoFaceEngine) PrepareClipInference(ctx context.Context) (context.Context, error) {
	if e.beforeInference != nil {
		return ctx, e.beforeInference()
	}
	return ctx, nil
}

func (echoFaceEngine) ClipModelWorker(context.Context, string, string, ai.ClipWorkerParams) (func(context.Context) *exec.Cmd, error) {
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEchoClipWorker$")
		cmd.Env = append(os.Environ(), "VROOLI_TEST_ECHO_CLIP_WORKER=1")
		return cmd
	}, nil
}

func TestEchoClipWorker(t *testing.T) {
	if os.Getenv("VROOLI_TEST_ECHO_CLIP_WORKER") != "1" {
		return
	}
	// Real workers consume a complete request packet before replying.
	// Copying bytes directly can fill the response pipe while the parent is
	// still writing a frame, which makes large requests deadlock.
	var header [4]byte
	for {
		if _, err := io.ReadFull(os.Stdin, header[:]); err == io.EOF {
			os.Exit(0)
		} else if err != nil {
			os.Exit(1)
		}
		size := binary.BigEndian.Uint32(header[:])
		if size == 0 || size > 16<<20 {
			os.Exit(1)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(os.Stdin, data); err != nil {
			os.Exit(1)
		}
		if _, err := os.Stdout.Write(header[:]); err != nil {
			os.Exit(1)
		}
		if _, err := os.Stdout.Write(data); err != nil {
			os.Exit(1)
		}
	}
}

func (echoFaceEngine) VideoGenerationRequirements(_ context.Context, _ string, request video.GenerationRequest) (bool, error) {
	return request.WanNeedsGPU(), request.ValidateWan()
}

func (echoFaceEngine) GenerateClip(ctx context.Context, tools video.Tools, request video.GenerationRequest, work, output string) (video.Info, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=128x128:r=8",
		"-frames:v", "5", "-threads:v", "2", "-c:v", "libx264", output)
	if log, err := cmd.CombinedOutput(); err != nil {
		return video.Info{}, fmt.Errorf("fixture: %w: %s", err, log)
	}
	return tools.Probe(ctx, output)
}
