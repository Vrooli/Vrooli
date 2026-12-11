package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
	"image-tools/internal/ai"
	"image-tools/internal/analysis"
	"image-tools/internal/capacity"
	"image-tools/internal/diskpolicy"
	"image-tools/internal/httpx"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

const (
	videoInputPrefix         = "input/video-"
	videoJoinPath            = "/api/v1/video/join"
	videoEditPath            = "/api/v1/video/edit"
	videoSegmentPath         = "/api/v1/video/segment"
	videoDeblurPath          = "/api/v1/video/deblur"
	videoContinuePath        = "/api/v1/video/continue"
	videoAnimatePath         = "/api/v1/video/animate"
	videoExportAnimationPath = "/api/v1/video/export-animation"
	videoStillsPath          = "/api/v1/video/stills"
	videoOCRPath             = "/api/v1/video/ocr"
	videoOCRReportLimit      = 1 << 20
	videoAnalyzePath         = "/api/v1/video/analyze"
	videoParamsBytes         = 4096
	videoOutputBudget        = video.MaxOutputBytes + (8 << 20) // mux overhead plus blob staging
	// Full-frame safety review runs for both source and output and can dominate
	// execution for a long clip. Keep a bounded deadline, but leave room for
	// the 9,000-frame stream limit and a local CPU reviewer.
	videoReviewedTimeoutSeconds = 4 * 60 * 60
)

type videoPayload struct {
	GeneratorID string                   `json:"generator_model_id,omitempty"`
	Generate    *video.GenerationRequest `json:"generate,omitempty"`
	Conditioned *video.Continuation      `json:"continue,omitempty"`
	Join        *video.Join              `json:"join,omitempty"`
	NextInput   string                   `json:"next_input,omitempty"`
	Edit        video.Edit               `json:"edit"`
	Stills      *video.Stills            `json:"stills,omitempty"`
	OCR         *video.TextRequest       `json:"ocr,omitempty"`
	Analyze     *video.AnalyzeRequest    `json:"analyze,omitempty"`
	Animation   *video.Animation         `json:"animation,omitempty"`
	Segment     *video.SegmentRequest    `json:"segment,omitempty"`
	Deblur      *video.DeblurRequest     `json:"deblur,omitempty"`
	Face        *referenceClipParams     `json:"face,omitempty"`
	Reference   string                   `json:"reference,omitempty"`
	Input       string                   `json:"input"`
}

type videoJobs struct {
	store       *storage.Store
	disk        sharedcapacity.DiskJobAdmitter
	logger      *log.Logger
	gate        *safety.Gate
	modeled     *ModeledClips
	recognition *analysis.Service
}

func RegisterVideoRunner(dispatcher *jobrunner.Dispatcher, store *storage.Store, disk sharedcapacity.DiskJobAdmitter, gate *safety.Gate, modeled *ModeledClips, recognition *analysis.Service) {
	h := videoJobs{store: store, disk: disk, logger: log.Default(), gate: gate, modeled: modeled, recognition: recognition}
	dispatcher.Register(video.EditOperation, h.run)
	dispatcher.Register(video.JoinOperation, h.run)
	dispatcher.Register(video.AssembleOperation, h.run)
	dispatcher.Register(video.StillsOperation, h.run)
	dispatcher.Register(video.AnalyzeOperation, h.run)
	dispatcher.Register(video.AnimationOperation, h.run)
	if recognition != nil {
		dispatcher.Register(video.OCROperation, h.run)
		dispatcher.RegisterAdmission(video.OCROperation, h.admitOCR)
	}
	// The standard edit/analysis/OCR paths also review every input frame.
	// Hold the configured review models around their existing CPU/OCR admission.
	if modeled != nil && gate != nil {
		if review, ok := modeled.Engine.(interface {
			AdmitVideoReview(context.Context, jobs.Job) (jobs.Admission, error)
		}); ok {
			for _, operation := range []string{video.EditOperation, video.JoinOperation, video.AssembleOperation, video.StillsOperation, video.AnalyzeOperation, video.AnimationOperation, video.OCROperation} {
				if gate.Policy().RequiresMinorReview(operation) && (operation != video.OCROperation || recognition != nil) {
					dispatcher.WrapAdmission(operation, func(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
						admission, err := review.AdmitVideoReview(ctx, job)
						if err != nil {
							return admission, err
						}
						budget := modeled.ReviewRAMBytes
						if budget <= 0 {
							budget = 2 << 30
						}
						base := admission.Context
						if base == nil {
							base = ctx
						}
						// The reviewer and frame decoder can run together. The later
						// support/OCR admission claims their estimated combined floor.
						admission.Context = capacity.WithResourceFloor(base, budget+(1<<30), int64(min(6, runtime.NumCPU()))*1000)
						if admission.Meta == nil {
							admission.Meta = map[string]string{}
						}
						admission.Meta["video_review_ram_estimate_bytes"] = strconv.FormatInt(budget, 10)
						return admission, nil
					})
				}
			}
		}
	}
	if modeled != nil {
		for _, operation := range []string{faceClipOperation, video.AppearanceOperation, video.GenerateOperation, video.ContinueOperation, video.AnimateOperation, video.SegmentOperation, video.DeblurOperation} {
			if h.modeled.enabled(operation) {
				dispatcher.Register(operation, h.run)
				dispatcher.RegisterAdmission(operation, h.modeled.admit)
			}
		}
	}
}

func (h videoJobs) reserve(ctx context.Context, owner, id, root string, bytes int64) (sharedcapacity.DiskJobLease, error) {
	if h.disk == nil {
		return nil, fmt.Errorf("video disk admission is unavailable")
	}
	return h.disk.ReserveDiskJob(ctx, diskpolicy.Resolve(os.Getenv).Request(owner, id,
		[]sharedcapacity.DiskJobPath{{Path: root, Role: "video-media", PeakBytes: bytes}}))
}

func (h videoJobs) run(ctx context.Context, job jobs.Job, emit func(int, string)) (res jobs.Result, runErr error) {
	started := time.Now()
	var payload videoPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return jobs.Result{}, err
	}
	if err := payload.Edit.Validate(); err != nil {
		return jobs.Result{}, err
	}
	join := job.Operation == video.JoinOperation
	if join {
		if payload.Join == nil || !strings.HasPrefix(payload.NextInput, videoInputPrefix) {
			return jobs.Result{}, errors.New("video join job is missing parameters or the second clip")
		}
		if err := payload.Join.Validate(); err != nil {
			return jobs.Result{}, err
		}
	}
	compare := job.Operation == video.AnalyzeOperation && payload.Analyze != nil && payload.Analyze.CompareReference
	if compare && !strings.HasPrefix(payload.NextInput, videoInputPrefix) {
		return jobs.Result{}, errors.New("video analysis job is missing its reference clip")
	}
	readText := job.Operation == video.OCROperation
	analyze := job.Operation == video.AnalyzeOperation || readText
	if readText {
		if h.recognition == nil || payload.OCR == nil {
			return jobs.Result{}, errors.New("video OCR service or parameters unavailable")
		}
		if err := payload.OCR.Validate(); err != nil {
			return jobs.Result{}, err
		}
	}
	if job.Operation == video.AnalyzeOperation && payload.Analyze == nil {
		return jobs.Result{}, errors.New("missing video analysis parameters")
	}
	extractStills := job.Operation == video.StillsOperation
	if extractStills {
		if payload.Stills == nil {
			return jobs.Result{}, errors.New("missing clip stills parameters")
		}
		if err := payload.Stills.Validate(); err != nil {
			return jobs.Result{}, err
		}
	}
	exportAnimation := job.Operation == video.AnimationOperation
	if exportAnimation {
		if payload.Animation == nil {
			return jobs.Result{}, errors.New("missing animated export parameters")
		}
		if err := payload.Animation.Validate(); err != nil {
			return jobs.Result{}, err
		}
	}

	segment := job.Operation == video.SegmentOperation
	deblur := job.Operation == video.DeblurOperation
	if requiresClipModel(job.Operation) && !h.modeled.enabled(job.Operation) {
		return jobs.Result{}, errors.New("video job requires an enabled model profile")
	}
	if segment {
		if payload.Segment == nil {
			return jobs.Result{}, errors.New("clip segmentation is missing a model or point prompts")
		}
		if err := payload.Segment.Validate(); err != nil {
			return jobs.Result{}, err
		}
	}
	if deblur {
		if payload.Deblur == nil {
			return jobs.Result{}, errors.New("clip deblur is missing parameters")
		}
		if err := payload.Deblur.Validate(); err != nil {
			return jobs.Result{}, err
		}
	}

	withReference := hasClipReference(job.Operation)
	withBackground := segment && payload.Segment.UseBackgroundImage
	if withBackground && !strings.HasPrefix(payload.Reference, videoStillPrefix) {
		return jobs.Result{}, errors.New("clip cutout job is missing its private background attachment")
	}
	withOverlay := payload.Edit.UsesOverlayImage()
	if withOverlay && (job.Operation != video.EditOperation || !strings.HasPrefix(payload.Reference, videoStillPrefix)) {
		return jobs.Result{}, errors.New("video edit job is missing its private overlay attachment")
	}
	if withReference && (payload.Face == nil || !payload.Face.valid(job.Operation) || !payload.Face.Consent || !strings.HasPrefix(payload.Reference, videoInputPrefix)) {
		return jobs.Result{}, errors.New("modeled clip job is missing consent, parameters or reference")
	}
	tools, err := video.Discover()
	if err != nil {
		return jobs.Result{}, err
	}
	generate := job.Operation == video.GenerateOperation
	if generate && payload.Generate == nil {
		return jobs.Result{}, errors.New("video generation job is missing its model or parameters")
	}
	var generationScratch int64
	if generate {
		var err error
		generationScratch, err = payload.Generate.ScratchBytes()
		if err != nil {
			return jobs.Result{}, err
		}
	}
	conditioned := video.ConditionedGeneration(job.Operation)
	animate := job.Operation == video.AnimateOperation
	inputLimit := videoInputLimit(job.Operation)
	if conditioned && (payload.Conditioned == nil || !payload.Conditioned.Consent) {
		return jobs.Result{}, errors.New("conditioned video job is missing consent, model or parameters")
	}
	if animate && payload.Conditioned.HasNativeSettings() {
		generationScratch, err = payload.Conditioned.GenerationRequest().ScratchBytes()
		if err != nil {
			return jobs.Result{}, err
		}
	}

	root, err := h.store.ReservationRoot(ctx)
	if err != nil {
		return jobs.Result{}, err
	}
	bootIdentity, bootKnown := currentVideoBootIdentity()
	if bootKnown {
		if _, recoveryErr := recoverPreviousBootVideoScratch(root, bootIdentity); recoveryErr != nil {
			h.logger.Printf("video: previous-boot scratch recovery: %v", recoveryErr)
		}
	}
	outputBudget := int64(2 * videoOutputBudget)
	if readText {
		// Include the report, the publishing copy and the OCR input raster.
		outputBudget = 3*videoOCRReportLimit + payload.OCR.ScratchBytes()
	} else if analyze {
		outputBudget = 64 << 10
	}
	inputBudget := inputLimit + maxClipReferenceBytes
	if join || compare {
		inputBudget += inputLimit
	}
	attemptID := uuid.NewString()
	lease, err := h.reserve(ctx, "image-tools:"+job.Operation, job.ID+"/attempt/"+attemptID, root, inputBudget+outputBudget+generationScratch)
	if err != nil {
		return jobs.Result{}, err
	}
	reservation := lease.Reservation()
	workCtx, cancel, stopped := maintainDiskLease(ctx, lease, importLinkHeartbeatInterval)
	var work string
	safeToComplete := true
	defer func() {
		cancel()
		<-stopped
		if work != "" {
			if err := os.RemoveAll(work); err != nil {
				runErr = errors.Join(runErr, err)
				return
			}
		}
		if safeToComplete {
			cleanupCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer done()
			if _, err := lease.Complete(cleanupCtx); err != nil {
				h.logger.Printf("video: finalize disk receipt for job %s: %v", job.ID, err)
				if res.Ref == "" {
					runErr = errors.Join(runErr, err)
				}
			}
		}
	}()
	// Keep the disk receipt's attempt ID in the scratch name so an operator
	// can correlate leftover bytes with their owner after an unplanned restart.
	work, err = os.MkdirTemp(root, ".video-edit-"+attemptID+"-")
	if err != nil {
		return jobs.Result{}, err
	}
	if bootKnown {
		if err := markVideoScratch(work, bootIdentity); err != nil {
			return jobs.Result{}, fmt.Errorf("mark video scratch owner: %w", err)
		}
	}
	input, output := filepath.Join(work, "input"), filepath.Join(work, "output.mp4")
	next := filepath.Join(work, "next")
	if !generate {
		emit(5, "Staging source media")
		if err := h.stageVideoSource(workCtx, payload.Input, input, inputLimit); err != nil {
			return jobs.Result{}, err
		}
	}
	if join || compare {
		if err := h.stageVideoSource(workCtx, payload.NextInput, next, inputLimit); err != nil {
			return jobs.Result{}, fmt.Errorf("stage second clip: %w", err)
		}
	}

	if h.gate == nil {
		return jobs.Result{}, errors.New("video safety gate unavailable")
	}
	reviewCtx := workCtx
	if generate || conditioned || (job.Operation == video.AppearanceOperation && h.modeled.Profiles[job.Operation].AppearanceMethod == "vace") {
		reviewCtx = safety.WithStrictReview(reviewCtx)
	}
	review := func(path string) (int, error) {
		return h.gate.ReviewClip(reviewCtx, job.Operation, func(visit func([]byte) error) error {
			return tools.VisitFrames(workCtx, path, visit)
		})
	}
	var info video.Info
	var stills []byte
	var report any
	var frameAssessment video.AnalysisReport
	var readModel models.Model
	var ocrCPUAfterOOM, modeledCPUAfterOOM bool
	var sourceFrames, comparisonFrames int
	var nativeTiming video.NativeProcessTiming
	inferenceCtx := workCtx
	var deviceSelectionStarted, renderStarted time.Time
	prepare := func() (context.Context, error) {
		emit(45, "Selecting compute for video")
		deviceSelectionStarted = time.Now()
		ctx, err := h.modeled.Engine.PrepareClipInference(workCtx)
		if err != nil {
			return nil, err
		}
		renderStarted = time.Now()
		inferenceCtx = video.WithNativeProcessTiming(ctx, &nativeTiming)
		inferenceCtx = video.WithNativeProgress(inferenceCtx, func(message string) { emit(50, message) })
		emit(50, "Rendering modeled video")
		return ctx, nil
	}
	emit(10, "Checking source safety policy")
	if generate {
		emit(20, "Generating video from the prompt")
		if _, err := prepare(); err != nil {
			return jobs.Result{}, err
		}
		info, runErr = h.modeled.Engine.GenerateClip(inferenceCtx, tools, *payload.Generate, work, output)
	} else if animate {
		still, err := os.ReadFile(input)
		if err != nil {
			return jobs.Result{}, err
		}
		if err := inspectAnimationStill(bytes.NewReader(still)); err != nil {
			return jobs.Result{}, err
		}
		decision := h.gate.ReviewMinor(reviewCtx, job.Operation, [][]byte{still})
		if !decision.Allowed {
			return jobs.Result{}, fmt.Errorf("source still review: %s", decision.Reason)
		}
		sourceFrames = 1
		emit(40, "Animating the source image")
		if _, err := prepare(); err != nil {
			return jobs.Result{}, err
		}
		info, runErr = h.renderConditioned(inferenceCtx, tools, job.Operation, input, output, *payload.Conditioned)
	} else if job.Operation == video.AssembleOperation {
		sequence, err := video.OpenSequence(input)
		if err != nil {
			return jobs.Result{}, err
		}
		defer sequence.Close()
		sourceFrames, err = h.gate.ReviewClip(workCtx, job.Operation, func(visit func([]byte) error) error {
			return sequence.Visit(workCtx, visit)
		})
		if err != nil {
			return jobs.Result{}, fmt.Errorf("source sequence review: %w", err)
		}
		emit(40, "Encoding parallax frame sequence")
		info, runErr = tools.AssembleSequence(workCtx, sequence, output)
	} else {
		original, err := tools.Probe(workCtx, input)
		if err != nil {
			return jobs.Result{}, err
		}
		sourceFrames, err = review(input)
		if err != nil {
			return jobs.Result{}, fmt.Errorf("source clip review: %w", err)
		}
		emit(40, "Rendering local video")
		if withReference {
			info, modeledCPUAfterOOM, runErr = h.transformReferenceClip(workCtx, tools, job.Operation, work, input, output, payload, prepare)
		} else if join {
			second, err := tools.Probe(workCtx, next)
			if err != nil {
				return jobs.Result{}, fmt.Errorf("probe second clip: %w", err)
			}
			reviewed, err := review(next)
			if err != nil {
				return jobs.Result{}, fmt.Errorf("second clip review: %w", err)
			}
			sourceFrames += reviewed
			info, runErr = tools.JoinClips(workCtx, input, next, output, *payload.Join, original, second)
		} else if conditioned {
			if _, err := prepare(); err != nil {
				return jobs.Result{}, err
			}
			info, runErr = h.renderConditioned(inferenceCtx, tools, job.Operation, input, output, *payload.Conditioned)
		} else if segment {
			emit(40, "Tracking the selected object")
			var background string
			if withBackground {
				_, png, err := h.reviewVideoStill(workCtx, job.Operation, payload.Reference)
				if err != nil {
					return jobs.Result{}, fmt.Errorf("background review: %w", err)
				}
				background = filepath.Join(work, "background.png")
				if err := os.WriteFile(background, png, 0600); err != nil {
					return jobs.Result{}, err
				}
			}
			if _, err := prepare(); err != nil {
				return jobs.Result{}, err
			}
			info, modeledCPUAfterOOM, runErr = renderModeledClipWithFallback(inferenceCtx, output, func(runCtx context.Context) (video.Info, error) {
				worker, err := h.modeled.Engine.ClipModelWorker(runCtx, h.modeled.Python, background, ai.ClipWorkerParams{Segment: payload.Segment})
				if err != nil {
					return video.Info{}, err
				}
				return tools.SegmentClip(runCtx, input, output, *payload.Segment, original, worker)
			})
		} else if deblur {
			if err := payload.Deblur.ValidateSource(original); err != nil {
				return jobs.Result{}, err
			}
			if _, err := prepare(); err != nil {
				return jobs.Result{}, err
			}
			info, modeledCPUAfterOOM, runErr = renderModeledClipWithFallback(inferenceCtx, output, func(runCtx context.Context) (video.Info, error) {
				worker, err := h.modeled.Engine.ClipModelWorker(runCtx, h.modeled.Python, "", ai.ClipWorkerParams{})
				if err != nil {
					return video.Info{}, err
				}
				return tools.TransformFramesBounded(runCtx, input, output, payload.Deblur.FPS, 96, worker)
			})
		} else if readText {
			emit(40, "Reading text from selected frames")
			readModel, runErr = h.recognition.OCRModel(workCtx)
			if runErr == nil {
				report, runErr = tools.RecognizeText(workCtx, input, work, *payload.OCR, original,
					func(ctx context.Context, paths []string) ([]analysis.OCRResult, error) {
						results, err := h.recognition.OCRFiles(ctx, paths, payload.OCR.MaxDetectorSide, ai.ClipGPUUUID(ctx))
						retry, err := ai.RetryClipOnCPU(ctx, err)
						if !retry {
							return results, err
						}
						ocrCPUAfterOOM = true
						emit(55, "GPU memory unavailable, reading text on CPU")
						return h.recognition.OCRFiles(ctx, paths, payload.OCR.MaxDetectorSide, "")
					})
			}
			info = original
		} else if analyze {
			emit(40, "Measuring video frame quality")
			if compare {
				if err := payload.Analyze.Validate(); err != nil {
					return jobs.Result{}, err
				}
				if _, err := tools.Probe(workCtx, next); err != nil {
					return jobs.Result{}, fmt.Errorf("probe reference clip: %w", err)
				}
				comparisonFrames, err = review(next)
				if err != nil {
					return jobs.Result{}, fmt.Errorf("reference clip review: %w", err)
				}
				frameAssessment, runErr = tools.CompareFrames(workCtx, input, next, original)
			} else {
				frameAssessment, runErr = tools.Analyze(workCtx, input, *payload.Analyze, original)
			}
			report = frameAssessment
			info = original
		} else if extractStills {
			emit(40, "Extracting video stills")
			var size image.Point
			stills, size, runErr = tools.ExtractStills(workCtx, input, *payload.Stills, original)
			info = video.Info{Width: size.X, Height: size.Y, Frames: len(payload.Stills.TimestampsMS)}
		} else if exportAnimation {
			info, runErr = tools.ExportAnimation(workCtx, input, output, *payload.Animation, original)
		} else {
			if withOverlay {
				payload.Edit.OverlayImage, _, err = h.reviewVideoStill(workCtx, job.Operation, payload.Reference)
				if err != nil {
					return jobs.Result{}, fmt.Errorf("overlay review: %w", err)
				}
			}
			info, runErr = tools.Render(workCtx, input, output, payload.Edit, original)
		}
	}
	if runErr != nil {
		if cause := context.Cause(inferenceCtx); cause != nil && !errors.Is(runErr, cause) {
			runErr = errors.Join(runErr, cause)
		}
		return jobs.Result{}, runErr
	}
	renderFinished := time.Now()
	if err := ai.ReleaseClipInference(inferenceCtx); err != nil {
		return jobs.Result{}, fmt.Errorf("release clip inference before review: %w", err)
	}
	outputReviewStarted := time.Now()
	if !analyze {
		emit(75, "Checking result safety policy")
	}
	var encoded io.Reader
	var outputFrames int
	format, mime, extension := "mp4", "video/mp4", "mp4"
	if analyze {
		data, err := json.Marshal(report)
		if err != nil {
			return jobs.Result{}, err
		}
		if readText && len(data) > videoOCRReportLimit {
			return jobs.Result{}, errors.New("video OCR result exceeds the report size limit")
		}
		format, mime, extension = "json", "application/json", "json"
		encoded = bytes.NewReader(data)
	} else if extractStills {
		decision := h.gate.ReviewMinor(workCtx, job.Operation, [][]byte{stills})
		if !decision.Allowed {
			return jobs.Result{}, fmt.Errorf("result stills review: %s", decision.Reason)
		}
		format, mime, extension = "png", "image/png", "png"
		encoded = bytes.NewReader(stills)
	} else {
		if exportAnimation {
			format = payload.Animation.Format
			mime, extension = "image/"+format, format
			if format == "apng" {
				extension = "png"
			}
			outputFrames, err = h.gate.ReviewClip(reviewCtx, job.Operation, func(visit func([]byte) error) error {
				return tools.VisitAnimation(workCtx, output, format, visit)
			})
		} else {
			outputFrames, err = review(output)
		}
		if err != nil {
			return jobs.Result{}, fmt.Errorf("output clip review: %w", err)
		}
		file, err := os.Open(output)
		if err != nil {
			return jobs.Result{}, err
		}
		defer file.Close()
		encoded = file
	}
	outputReviewFinished := time.Now()
	emit(95, "Publishing verified output")
	ref, err := h.store.Write(workCtx, storage.OutputTarget{BlobKey: "out/video-" + job.ID + "." + extension}, encoded, mime)
	if err != nil {
		// Storage may have written staging bytes. Leave the disk receipt for reconciliation.
		safeToComplete = false
		return jobs.Result{}, err
	}
	meta := map[string]string{
		"mime": mime, "format": format,
		"disk_job_reservation_id": reservation.ID, "disk_job_attempt_id": reservation.JobID,
		"width": strconv.Itoa(info.Width), "height": strconv.Itoa(info.Height),
		"source_review_frames": strconv.Itoa(sourceFrames),
		"frames":               strconv.Itoa(info.Frames),
	}
	if !renderStarted.IsZero() {
		meta["clip_preparation_ms"] = strconv.FormatInt(deviceSelectionStarted.Sub(started).Milliseconds(), 10)
		meta["clip_device_selection_ms"] = strconv.FormatInt(renderStarted.Sub(deviceSelectionStarted).Milliseconds(), 10)
		meta["clip_render_ms"] = strconv.FormatInt(renderFinished.Sub(renderStarted).Milliseconds(), 10)
		meta["clip_output_review_ms"] = strconv.FormatInt(outputReviewFinished.Sub(outputReviewStarted).Milliseconds(), 10)
	}
	if nativeTiming.Recorded {
		meta["native_worker_elapsed_ms"] = strconv.FormatInt(nativeTiming.Elapsed.Milliseconds(), 10)
		meta["native_worker_user_cpu_ms"] = strconv.FormatInt(nativeTiming.UserCPU.Milliseconds(), 10)
		meta["native_worker_system_cpu_ms"] = strconv.FormatInt(nativeTiming.SystemCPU.Milliseconds(), 10)
		if nativeTiming.PeakRSSMeasured {
			meta["process_peak_rss_bytes"] = strconv.FormatInt(nativeTiming.PeakRSSBytes, 10)
			meta["process_peak_rss_source"] = "child_wait4_rusage_maxrss"
		}
	}
	if modeledCPUAfterOOM {
		meta["modeled_cpu_retry"] = "gpu_out_of_memory"
	}
	if withOverlay {
		meta["overlay_review_frames"] = "1"
	}
	if withBackground {
		meta["background_review_frames"] = "1"
	}
	if info.Stabilization != "" {
		meta["stabilization"] = info.Stabilization
	}
	if analyze {
		if readText {
			meta["model_id"] = readModel.ID
			meta["execution_device"] = "cpu"
			if ocrCPUAfterOOM {
				meta["capacity_fallback"] = "cpu_after_oom"
			} else if ai.ClipGPUUUID(workCtx) != "" {
				meta["execution_device"] = "cuda"
			}
			meta["sample_count"] = strconv.Itoa(len(payload.OCR.TimestampsMS))
			if payload.OCR.MaxDetectorSide != 0 {
				meta["requested_max_detector_side"] = strconv.Itoa(payload.OCR.MaxDetectorSide)
			}
		} else if frameAssessment.Aggregate != nil {
			meta["analyzed_frames"] = strconv.Itoa(frameAssessment.Aggregate.Frames)
			if compare {
				meta["reference_review_frames"] = strconv.Itoa(comparisonFrames)
			}
		} else {
			meta["sample_count"] = strconv.Itoa(len(frameAssessment.Samples))
		}
		meta["duration_ms"] = strconv.FormatInt(info.DurationMS, 10)
		meta["has_audio"] = strconv.FormatBool(info.HasAudio)
	} else if extractStills {
		timestamps, _ := json.Marshal(payload.Stills.TimestampsMS)
		meta["requested_timestamps_ms"] = string(timestamps)
	} else {
		meta["output_review_frames"] = strconv.Itoa(outputFrames)
		meta["duration_ms"] = strconv.FormatInt(info.DurationMS, 10)
		meta["has_audio"] = strconv.FormatBool(info.HasAudio)
	}
	return jobs.Result{Ref: ref, Meta: meta}, nil
}

func (h videoJobs) stageVideoSource(ctx context.Context, key, path string, limit int64) error {
	src, _, err := h.store.Get(ctx, key)
	if err != nil {
		return err
	}
	defer src.Close()
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(src, limit+1))
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if n == 0 || n > limit {
		return fmt.Errorf("source media is empty or exceeds the byte limit")
	}
	return nil
}

func (h videoJobs) renderConditioned(ctx context.Context, tools video.Tools, operation, input, output string, request video.Continuation) (video.Info, error) {
	if err := request.Validate(); err != nil {
		return video.Info{}, err
	}
	var stillPath string
	if operation == video.AnimateOperation {
		stillPath = input
	}
	if err := h.gate.RecordConsent(ctx, operation, safety.OpWeight(operation), "local conditioned video generation"); err != nil {
		return video.Info{}, err
	}
	if stillPath != "" {
		info, handled, err := h.modeled.Engine.GenerateStillClip(ctx, tools, request, input, filepath.Dir(output), output)
		if handled || err != nil {
			return info, err
		}
	}
	worker, err := h.modeled.Engine.ClipModelWorker(ctx, h.modeled.Python, stillPath, ai.ClipWorkerParams{
		Prompt: request.Prompt, NegativePrompt: request.NegativePrompt, Seed: request.Seed,
	})
	if err != nil {
		return video.Info{}, err
	}
	if stillPath != "" {
		return tools.AnimateStill(ctx, output, request, worker)
	}
	return tools.ContinueClip(ctx, input, output, request, worker)
}

func inspectAnimationStill(src io.Reader) error {
	guard := storage.DefaultGuard()
	guard.MaxBytes = maxClipReferenceBytes
	image, err := guard.Inspect(src)
	if err != nil {
		return err
	}
	switch image.Format {
	case "png", "jpeg", "webp":
	default:
		return errors.New("the first frame must be a PNG, JPEG or WebP still")
	}
	short, long := min(image.Width, image.Height), max(image.Width, image.Height)
	if short < 128 || long > 1920 || short*480 < long*128 {
		return errors.New("the first frame must be between 128 and 1920 pixels per edge and fit the supported animation canvas")
	}
	return nil
}

func (h videoJobs) submit(queue retainedJobQueue, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		withReference := hasClipReference(operation)
		withNext := operation == video.JoinOperation
		requiresModel := requiresClipModel(operation)
		inputLimit := videoInputLimit(operation)
		if requiresModel && !h.modeled.enabled(operation) {
			httpx.WriteError(w, 503, httpx.CodeInternal, "This video operation needs a qualified model profile")
			return
		}
		id := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if id == "" || len(id) > 128 {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Video edit requires an Idempotency-Key of 1..128 characters")
			return
		}
		if _, err := video.Discover(); err != nil {
			httpx.WriteError(w, 503, httpx.CodeInternal, "Local video requires ffmpeg and ffprobe on PATH")
			return
		}
		mediaBudget := inputLimit
		if withNext || operation == video.AnalyzeOperation {
			mediaBudget += inputLimit
		}
		r.Body = http.MaxBytesReader(w, r.Body, mediaBudget+videoParamsBytes+maxClipReferenceBytes+(64<<10))
		parts, err := r.MultipartReader()
		if err != nil {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Expected a multipart video request")
			return
		}
		// Read and validate the bounded parameters first, before accepting video bytes.
		params, err := parts.NextPart()
		if err != nil || params.FormName() != "params" {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Send a params part followed by a file part")
			return
		}
		raw, err := io.ReadAll(io.LimitReader(params, videoParamsBytes+1))
		if err != nil || len(raw) > videoParamsBytes {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Invalid video parameters")
			return
		}
		payload, status, err := h.decodeVideoSubmission(operation, raw)
		if err != nil {
			httpx.WriteError(w, status, httpx.CodeInvalidRequest, err.Error())
			return
		}
		if payload.Conditioned != nil {
			profile := h.modeled.Profiles[operation]
			if _, err := h.modeled.Engine.ConditionedVideoRequirements(r.Context(), profile.ModelID, operation, *payload.Conditioned); err != nil {
				httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, err.Error())
				return
			}
		}

		if operation == video.AnalyzeOperation {
			withNext = payload.Analyze.CompareReference
			if !withNext {
				mediaBudget -= inputLimit
			}
		}
		part, err := parts.NextPart()
		if err != nil || part.FormName() != "file" {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Missing source file part")
			return
		}
		root, err := h.store.ImportReservationRoot(r.Context())
		if err != nil {
			httpx.WriteError(w, 503, httpx.CodeInternal, "Could not prepare video ingest storage")
			return
		}
		ingestID := uuid.NewString()
		lease, err := h.reserve(r.Context(), "image-tools:video-ingest", ingestID, root, 2*(mediaBudget+1)+maxClipReferenceBytes)
		if err != nil {
			httpx.WriteError(w, 503, httpx.CodeInternal, "Video ingest storage capacity is unavailable")
			return
		}
		ctx, cancel, stopped := maintainDiskLease(r.Context(), lease, importLinkHeartbeatInterval)
		var staged []*os.File
		safeToComplete := true
		defer func() {
			cancel()
			<-stopped
			for _, file := range staged {
				_ = file.Close()
				if err := os.Remove(file.Name()); err != nil {
					h.logger.Printf("video: failed to remove ingest staging file: %v", err)
					safeToComplete = false
				}
			}
			if safeToComplete {
				cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer done()
				if _, err := lease.Complete(cleanup); err != nil {
					h.logger.Printf("video: finalize ingest disk receipt: %v", err)
				}
			}
		}()
		stage := func(part io.Reader) (*os.File, string) {
			file, err := os.CreateTemp(root, ".video-ingest-"+ingestID+"-")
			if err != nil {
				httpx.WriteError(w, 500, httpx.CodeInternal, "Could not stage the video")
				return nil, ""
			}
			staged = append(staged, file)
			digest := sha256.New()
			n, err := io.Copy(io.MultiWriter(file, digest), io.LimitReader(part, inputLimit+1))
			if n > inputLimit {
				httpx.WriteError(w, 413, httpx.CodeInvalidRequest, fmt.Sprintf("Source media exceeds %d MiB", inputLimit>>20))
				return nil, ""
			}
			if err != nil || n == 0 {
				httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Could not read the source media")
				return nil, ""
			}
			return file, videoInputPrefix + hex.EncodeToString(digest.Sum(nil))
		}
		first, key := stage(part)
		if first == nil {
			return
		}
		payload.Input = key
		if operation == video.AnimateOperation {
			if _, err := first.Seek(0, io.SeekStart); err != nil {
				httpx.WriteError(w, 500, httpx.CodeInternal, "Could not reopen the staged image")
				return
			}
			if err := inspectAnimationStill(first); err != nil {
				httpx.WriteError(w, 422, httpx.CodeInvalidRequest, err.Error())
				return
			}
		}

		var attachment []byte
		attachmentField := ""
		if withReference {
			attachmentField = "reference"
		} else if payload.Edit.UsesOverlayImage() {
			attachmentField = "overlay"
		} else if payload.Segment != nil && payload.Segment.UseBackgroundImage {
			attachmentField = "background"
		}
		if attachmentField != "" {
			part, err := parts.NextPart()
			if err != nil || part.FormName() != attachmentField {
				httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Missing image part named "+attachmentField)
				return
			}
			inspected, err := inspectVideoAttachment(part, !withReference)
			if err != nil {
				httpx.WriteError(w, 422, httpx.CodeInvalidRequest, err.Error())
				return
			}
			attachment = inspected.Bytes
			digest := sha256.Sum256(attachment)
			payload.Reference = videoStillPrefix + hex.EncodeToString(digest[:])
		}
		var next *os.File
		if withNext {
			nextPart, err := parts.NextPart()
			if err != nil || nextPart.FormName() != "next" {
				httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Missing second video part named next")
				return
			}
			next, payload.NextInput = stage(nextPart)
			if next == nil {
				return
			}
		}
		if _, err := parts.NextPart(); !errors.Is(err, io.EOF) {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Unexpected multipart field")
			return
		}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not encode video job parameters")
			return
		}
		fingerprint := sha256.Sum256(payloadJSON)
		fingerprintHex := hex.EncodeToString(fingerprint[:])
		prior, err := queue.GetByClientOperation(ctx, id)
		switch {
		case err == nil:
			if prior.Operation != operation || prior.RequestFingerprint != fingerprintHex {
				httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "Operation id already names a different request")
				return
			}
			respondRetainedJob(w, prior)
			return
		case !errors.Is(err, jobs.ErrNotFound):
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not inspect the saved operation")
			return
		}
		retain := func(file *os.File, key string) bool {
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				httpx.WriteError(w, 500, httpx.CodeInternal, "Could not reopen the staged clip")
				return false
			}
			if err := h.store.Put(ctx, key, file, "application/octet-stream"); err != nil {
				safeToComplete = false
				httpx.WriteError(w, 500, httpx.CodeInternal, "Could not retain the source clip")
				return false
			}
			return true
		}
		if !retain(first, payload.Input) {
			return
		}
		if withNext && payload.NextInput != payload.Input && !retain(next, payload.NextInput) {
			return
		}
		if attachment != nil {
			if err := h.store.Put(ctx, payload.Reference, bytes.NewReader(attachment), "application/octet-stream"); err != nil {
				safeToComplete = false
				httpx.WriteError(w, 500, httpx.CodeInternal, "Could not retain the image attachment")
				return
			}
		}
		timeoutSeconds := videoExecutionTimeout(operation, payload.Edit.Deblur || requiresModel || operation == video.OCROperation, h.gate != nil && h.gate.Policy().RequiresMinorReview(operation))
		job, err := queue.Submit(ctx, jobs.Spec{
			Operation: operation, Lane: jobs.LaneCPU,
			Payload: payloadJSON, ClientOperationID: id,
			RequestFingerprint: fingerprintHex, ExecutionTimeoutSeconds: timeoutSeconds,
		})
		if errors.Is(err, jobs.ErrIdempotencyConflict) {
			httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "Operation id already names a different request")
			return
		}
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not queue the video edit")
			return
		}
		respondRetainedJob(w, job)
	}
}

// videoExecutionTimeout accounts for review as well as rendering. The 720p
// CPU NAFNet experiment took over 12 seconds per frame, making the old 15-minute
// deadline shorter than a valid 96-frame modeled-deblur request.
func videoExecutionTimeout(operation string, slowRender, review bool) int {
	if review || operation == video.DeblurOperation {
		return videoReviewedTimeoutSeconds
	}
	if slowRender {
		return 900
	}
	return 300
}

func decodeVideoParams(raw []byte, edit any) error {
	jsonObject := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(jsonObject, "{") {
		return fmt.Errorf("edit parameters must be a JSON object")
	}
	dec := json.NewDecoder(strings.NewReader(jsonObject))
	dec.DisallowUnknownFields()
	if err := dec.Decode(edit); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("edit parameters must contain exactly one object")
	}
	return nil
}

func respondRetainedJob(w http.ResponseWriter, job jobs.Job) {
	body, _ := protojson.Marshal(&opsv1.RunOpResponse{JobId: job.ID})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Image-Tools-Job-Id", job.ID)
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write(body)
}
