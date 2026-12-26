package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"

	"image-tools/internal/access"
	"image-tools/internal/ai"
	"image-tools/internal/capability"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

// A job may have crossed a restart or come from a previous API. Decode and
// validate it before reserving scratch or opening any of its attachments.
func TestClipReplayRejectsInvalidCommandsBeforeWork(t *testing.T) {
	root := t.TempDir()
	gate := safety.NewGate(safety.TierPublic)
	models := &ModeledClips{Engine: echoFaceEngine{}, Gate: gate, Profiles: map[string]ai.ClipModelProfile{
		video.ContinueOperation: {}, video.AppearanceOperation: {}, video.FaceSwapOperation: {},
	}}
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	for _, tc := range []struct {
		name, operation string
		payload         videoPayload
	}{
		{"unknown operation", "unknown_clip", videoPayload{Input: videoInputPrefix + "src"}},
		{"crossed operation", video.EditOperation, videoPayload{Generate: &video.GenerationRequest{Prompt: "wrong"}, Input: videoInputPrefix + "src"}},
		{"unscoped input", video.EditOperation, videoPayload{Input: "out/other"}},
		{"unavailable private source", video.EditOperation, videoPayload{FromRevision: true, Input: videoInputPrefix + "staged"}},
		{"declared reference missing", video.JoinOperation, videoPayload{Input: videoInputPrefix + "src", Join: &video.Join{Width: 160, Height: 120, FPS: 12}}},
		{"invalid measurement", video.AnalyzeOperation, videoPayload{Input: videoInputPrefix + "src", Analyze: &video.AnalyzeRequest{CompareReference: true}, NextInput: videoInputPrefix + "other"}},
		{"continued without consent", video.ContinueOperation, videoPayload{Input: videoInputPrefix + "src", Conditioned: &video.Continuation{FPS: 12, Prompt: "more"}}},
		{"reference without consent", video.FaceSwapOperation, videoPayload{Input: videoInputPrefix + "src", Reference: videoStillPrefix + "other", Face: &referenceClipParams{FPS: 12}}},
		{"model changed", video.AppearanceOperation, videoPayload{Input: videoInputPrefix + "src", Reference: videoStillPrefix + "other", Face: &referenceClipParams{FPS: 12, Parts: []string{"hair"}, Prompt: "more", Consent: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := &fakeLinkAdmission{}
			h := videoJobs{store: store, disk: disk, gate: gate, modeled: models, logger: log.Default()}
			raw, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			result, err := h.run(context.Background(), jobs.Job{ID: "bad-clip", Operation: tc.operation, Payload: raw}, func(int, string) {})
			if err == nil || result.Ref != "" || disk.reserved {
				t.Fatalf("invalid request reached the renderer, reservation %t, result %q, error %v", disk.reserved, result.Ref, err)
			}
		})
	}
}

// Every published video tool must have an HTTP endpoint and a runnable
// Steps command. Verify the typed job which survives closing the editor.
func TestClipCatalogSubmitsDurableSteps(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	cases := map[string]struct{ path, params, attachment string }{
		video.EditOperation:       {videoEditPath, `{"fps":10,"frame_operations":[{"operation":"overlay","use_overlay_image":true,"params":{"opacity":1}}]}`, "overlay"},
		video.GenerateOperation:   {videoGeneratePath, `{"prompt":"a teal boat","width":128,"height":128,"frames":5,"fps":8,"steps":4}`, ""},
		video.AnimateOperation:    {videoAnimatePath, `{"prompt":"clouds","fps":12,"consent_affirmed":true}`, ""},
		video.ContinueOperation:   {videoContinuePath, `{"prompt":"clouds","fps":12,"consent_affirmed":true}`, ""},
		video.AssembleOperation:   {videoAssemblePath, "{}", ""},
		video.JoinOperation:       {videoJoinPath, `{"width":160,"height":120,"fps":12}`, "next"},
		video.AnimationOperation:  {videoExportAnimationPath, `{"format":"gif"}`, ""},
		video.OCROperation:        {videoOCRPath, `{"timestamps_ms":[0]}`, ""},
		video.AnalyzeOperation:    {videoAnalyzePath, `{"all_frames":true,"compare_reference":true}`, "next"},
		video.StillsOperation:     {videoStillsPath, `{"timestamps_ms":[0]}`, ""},
		video.SegmentOperation:    {videoSegmentPath, `{"points":[{"x":0.3,"y":0.3}],"fps":8,"mode":"cutout","use_background_image":true}`, "background"},
		video.DeblurOperation:     {videoDeblurPath, `{"fps":8}`, ""},
		video.FaceSwapOperation:   {faceClipPath, `{"fps":12,"consent_affirmed":true}`, "reference"},
		video.AppearanceOperation: {appearanceClipPath, `{"fps":12,"parts":["hair"],"consent_affirmed":true}`, "reference"},
	}
	tools := capability.ByEngine(capability.EngineVideo)
	if len(cases) != len(tools) {
		t.Fatalf("%d cases for %d tools", len(cases), len(tools))
	}
	ctx := access.WithOwner(t.Context(), "synthetic-editor")
	root := t.TempDir()
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	const ref = "inputs/fixture.png"
	if err := store.Put(ctx, ref, bytes.NewReader(pngBytes(t, 160, 160)), "image/png"); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(store, nil, nil, nil).Mount(router)
	for _, m := range tools {
		t.Run(m.ID, func(t *testing.T) {
			tc := cases[m.ID]
			if tc.path != "/api/v1/video/"+m.CLI.Verb {
				t.Fatalf("route no longer agrees with tool %s", m.ID)
			}
			// Stop at the idempotency check. The worker suite submits actual media.
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, nil))
			if w.Code != 400 {
				t.Fatalf("missing operation id got HTTP %d", w.Code)
			}
			profiles := map[string]ai.ClipModelProfile{}
			s := steps.Submission{Operation: m.ID, OperationID: "op-" + m.ID, Seed: 42, Params: []byte(tc.params)}
			if m.Requires.Weights {
				profiles[m.ID] = ai.ClipModelProfile{ModelID: "clip-fixture"}
				s.Model = "clip-fixture"
			}
			if m.ID != video.GenerateOperation {
				s.InputRef = "inputs/source"
			}
			if tc.attachment != "" {
				s.ReferenceRef = ref
			}
			q := &parallaxQueueFixture{}
			submit := ClipSteps(q, store, &ModeledClips{Engine: echoFaceEngine{}, Gate: safety.NewGate(safety.TierPublic), Profiles: profiles})
			if id, err := submit(ctx, s); err != nil || id == "" {
				t.Fatalf("submit: %q %v", id, err)
			}
			if len(q.specs) != 1 || q.specs[0].ExecutionTimeoutSeconds <= 0 || q.job.Operation != m.ID {
				t.Fatalf("incorrect queued command: %+v", q.specs)
			}
			p, err := decodeClip(ctx, m.ID, q.job.Payload, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.validateMedia(); err != nil {
				t.Fatal(err)
			}
			if p.render == nil || p.Input != s.InputRef || p.FromRevision != (s.InputRef != "") || p.imagePart() != "" && p.imagePart() != tc.attachment || p.pair() != (tc.attachment == "next") {
				t.Fatalf("wrong renderer or attachment class for %s", tc.attachment)
			}
			if tc.attachment == "next" && p.NextInput != ref || tc.attachment != "" && tc.attachment != "next" && p.Reference != ref {
				t.Fatal("lost attachment")
			}
			if p.Generate != nil && (p.GeneratorID != s.Model || p.Generate.Seed != 42) || p.Conditioned != nil && p.Conditioned.Seed != 42 {
				t.Fatal("lost model or seed")
			}
			if id, err := submit(ctx, s); err != nil || id != q.job.ID || len(q.specs) != 1 {
				t.Fatalf("retry: %q %v", id, err)
			}
			if p.Reference != "" {
				if _, err := submit(access.WithOwner(ctx, "different-editor"), s); err == nil {
					t.Fatal("accepted another editor's reference")
				}
			}
		})
	}
}

func TestClipStepsRejectInvalidSettingsAndReusedIDs(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	q := &parallaxQueueFixture{}
	submit := ClipSteps(q, nil, nil)
	s := steps.Submission{Operation: video.EditOperation, OperationID: "my-cut", InputRef: "inputs/source", Params: []byte("{}")}
	if _, err := submit(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"fps":12}`, `{"unexpected":7}`, `[]`, "{} {}", `{"fps":99}`, strings.Repeat(" ", videoParamsBytes+1)} {
		s.Params = []byte(raw)
		if _, err := submit(t.Context(), s); err == nil {
			t.Fatal("accepted conflicting or malformed settings")
		}
	}
	s.Params = []byte("{}")
	for _, seed := range []int64{-1, 1 << 32} {
		s.Seed = seed
		if _, err := submit(t.Context(), s); err == nil {
			t.Fatal("accepted invalid seed")
		}
	}
	s.Seed = 0
	s.ReferenceRef = videoStillPrefix + "private"
	if _, err := submit(t.Context(), s); err == nil {
		t.Fatal("accepted private upload key")
	}
	if len(q.specs) != 1 {
		t.Fatal("invalid command queued")
	}
}

func TestVideoLegacyInputsAreJobPrivate(t *testing.T) {
	p := clipCommand{operation: video.EditOperation, videoPayload: videoPayload{Input: "input/video-old"}}
	if err := p.validateMedia(); err != nil {
		t.Fatal(err)
	}
	p.FromRevision = true
	if err := p.validateMedia(); err == nil {
		t.Fatal("legacy stage became a user-readable reference")
	}
}

func TestClipOCRAdmissionKeepsActualDeviceAndReleasesBoth(t *testing.T) {
	var order []string
	sentinel := errors.New("GPU release")
	cpu := jobs.Admission{Meta: map[string]string{"execution_device": "cpu"}, Release: func(context.Context) error { order = append(order, "cpu"); return nil }}
	gpu := jobs.Admission{Meta: map[string]string{"execution_device": "gpu", "reservation": "granted"}, Release: func(context.Context) error { order = append(order, "gpu"); return sentinel }}
	both := joinOCRAdmission(cpu, gpu)
	if both.Meta["execution_device"] != "cpu" || both.Meta["reservation"] != "granted" || gpu.Meta["execution_device"] != "gpu" {
		t.Fatal("device metadata was overwritten")
	}
	if err := both.Release(t.Context()); !errors.Is(err, sentinel) || strings.Join(order, ",") != "gpu,cpu" {
		t.Fatalf("release order %v, err %v", order, err)
	}
}

func TestClipRetainedJobFingerprintSurvivesUpgrade(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	// Field order and the implicit edit object belong to the previous wire format.
	expected := []byte(`{"from_revision":true,"edit":{"fps":12},"input":"inputs/source"}`)
	fingerprint := sha256.Sum256(expected)
	q := &parallaxQueueFixture{job: jobs.Job{ID: "existing-job", Operation: video.EditOperation, ClientOperationID: "source-12", RequestFingerprint: hex.EncodeToString(fingerprint[:])}}
	s := steps.Submission{Operation: video.EditOperation, OperationID: "source-12", InputRef: "inputs/source", Params: []byte(`{"fps":12}`)}
	id, err := ClipSteps(q, nil, nil)(t.Context(), s)
	if err != nil || id != q.job.ID || len(q.specs) != 0 {
		t.Fatalf("replay %q, %v (%d new jobs)", id, err, len(q.specs))
	}
}

func TestClipAnimationSourceLimitsAreIndependentOfOverlays(t *testing.T) {
	still := pngBytes(t, 1600, 1400)
	if err := inspectAnimationStill(bytes.NewReader(still)); err != nil {
		t.Fatalf("valid still: %v", err)
	}
	if _, err := inspectVideoAttachment(bytes.NewReader(still), true); err == nil {
		t.Fatal("oversized overlay accepted")
	}
	if err := inspectAnimationStill(bytes.NewReader(pngBytes(t, 120, 120))); err == nil {
		t.Fatal("tiny animation source accepted")
	}
}

type clipQueueFault struct {
	inspect, submit error
}

func (q clipQueueFault) GetByClientOperation(context.Context, string) (jobs.Job, error) {
	return jobs.Job{}, q.inspect
}

func (q clipQueueFault) Submit(context.Context, jobs.Spec) (jobs.Job, error) {
	return jobs.Job{}, q.submit
}

func TestVideoGenerationHTTPFailureContracts(t *testing.T) {
	gate := safety.NewGate(safety.TierPublic)
	models := &ModeledClips{Gate: gate, Engine: echoFaceEngine{}, Profiles: map[string]ai.ClipModelProfile{video.GenerateOperation: {ModelID: "synthetic"}}}
	const valid = `{"prompt":"a teal boat","width":128,"height":128,"frames":5,"fps":8,"steps":4}`
	fault := errors.New("internal queue detail")
	for _, tc := range []struct {
		name  string
		model *ModeledClips
		body  string
		queue clipQueueFault
		want  int
	}{
		{"profile offline", nil, valid, clipQueueFault{inspect: jobs.ErrNotFound}, 503},
		{"malformed", models, "[]", clipQueueFault{}, 400},
		{"oversized", models, strings.Repeat(" ", 65537), clipQueueFault{}, 400},
		{"incompatible settings", models, `{"fps":60}`, clipQueueFault{inspect: jobs.ErrNotFound}, 422},
		{"lookup failed", models, valid, clipQueueFault{inspect: fault}, 500},
		{"conflicting submission", models, valid, clipQueueFault{jobs.ErrNotFound, jobs.ErrIdempotencyConflict}, 409},
		{"submission failed", models, valid, clipQueueFault{jobs.ErrNotFound, fault}, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := videoJobs{modeled: tc.model, gate: gate}
			req := httptest.NewRequest(http.MethodPost, videoGeneratePath, strings.NewReader(tc.body))
			req.Header.Set("Idempotency-Key", "fixture-"+tc.name)
			w := httptest.NewRecorder()
			h.submitGeneration(tc.queue).ServeHTTP(w, req)
			if w.Code != tc.want || w.Header().Get("X-Image-Tools-Job-Id") != "" || strings.Contains(w.Body.String(), fault.Error()) {
				t.Fatalf("unexpected failure response: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

type clipGPURequirement struct {
	echoFaceEngine
	err error
}

func (e clipGPURequirement) VideoGenerationRequirements(context.Context, string, video.GenerationRequest) (bool, error) {
	return true, e.err
}

func TestClipAdmissionPreservesBusyCapacityAndCPURestrictions(t *testing.T) {
	models := &ModeledClips{Gate: safety.NewGate(safety.TierPublic), Profiles: map[string]ai.ClipModelProfile{video.GenerateOperation: {ForceCPU: true}}}
	job := jobs.Job{Operation: video.GenerateOperation, Payload: []byte(`{"edit":{},"generate":{"prompt":"a square"}}`)}
	models.Engine = clipGPURequirement{err: jobs.ErrCapacityBusy}
	if _, err := models.admit(t.Context(), job); !errors.Is(err, jobs.ErrCapacityBusy) {
		t.Fatalf("queue could no longer defer a busy model: %v", err)
	}
	models.Engine = clipGPURequirement{}
	if _, err := models.admit(t.Context(), job); err == nil || !strings.Contains(err.Error(), "GPU-enabled") {
		t.Fatalf("GPU-only request admitted on CPU: %v", err)
	}
}
