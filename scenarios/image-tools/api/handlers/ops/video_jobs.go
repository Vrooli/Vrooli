package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/ai"
	"image-tools/internal/analysis"
	"image-tools/internal/capability"
	"image-tools/internal/capacity"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

const (
	videoInputPrefix         = storage.VideoPrefix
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
	FromRevision bool                     `json:"from_revision,omitempty"`
	GeneratorID  string                   `json:"generator_model_id,omitempty"`
	Generate     *video.GenerationRequest `json:"generate,omitempty"`
	Conditioned  *video.Continuation      `json:"continue,omitempty"`
	Join         *video.Join              `json:"join,omitempty"`
	NextInput    string                   `json:"next_input,omitempty"`
	Edit         video.Edit               `json:"edit"`
	Stills       *video.Stills            `json:"stills,omitempty"`
	OCR          *video.TextRequest       `json:"ocr,omitempty"`
	Analyze      *video.AnalyzeRequest    `json:"analyze,omitempty"`
	Animation    *video.Animation         `json:"animation,omitempty"`
	Segment      *video.SegmentRequest    `json:"segment,omitempty"`
	Deblur       *video.DeblurRequest     `json:"deblur,omitempty"`
	Face         *referenceClipParams     `json:"face,omitempty"`
	Reference    string                   `json:"reference,omitempty"`
	Input        string                   `json:"input"`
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
	for _, m := range capability.ByEngine(capability.EngineVideo) {
		if m.Requires.Weights {
			if !modeled.enabled(m.ID) {
				continue
			}
			dispatcher.RegisterAdmission(m.ID, modeled.admit)
		} else {
			if m.ID == video.OCROperation {
				if recognition == nil {
					continue
				}
				dispatcher.RegisterAdmission(m.ID, h.admitOCR)
			}
			h.wrapReview(dispatcher, m.ID)
		}
		dispatcher.Register(m.ID, h.run)
	}
}

// Standard clips need the reviewer and decoder at the same time. Model jobs
// already account for this memory in their own admission.
func (h videoJobs) wrapReview(dispatcher *jobrunner.Dispatcher, op string) {
	if h.modeled == nil || h.gate == nil || !h.gate.Policy().RequiresMinorReview(op) {
		return
	}
	review, ok := h.modeled.Engine.(interface {
		AdmitVideoReview(context.Context, jobs.Job) (jobs.Admission, error)
	})
	if !ok {
		return
	}
	dispatcher.WrapAdmission(op, func(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
		a, err := review.AdmitVideoReview(ctx, job)
		if err != nil {
			return a, err
		}
		budget := h.modeled.ReviewRAMBytes
		if budget <= 0 {
			budget = 2 << 30
		}
		if a.Context == nil {
			a.Context = ctx
		}
		a.Context = capacity.WithResourceFloor(a.Context, budget+(1<<30), int64(min(6, runtime.NumCPU()))*1000)
		if a.Meta == nil {
			a.Meta = map[string]string{}
		}
		a.Meta["video_review_ram_estimate_bytes"] = strconv.FormatInt(budget, 10)
		return a, nil
	})
}

// One attempt is staged once. Input review precedes model preparation and
// inference always ends before checking output. Jobs owns retries and release.
type clipRun struct {
	videoJobs
	*clipCommand
	*clipWork
	tools               video.Tools
	emit                func(int, string)
	review, inference   context.Context
	input, next, output string
	original            video.Info
	sourceFrames        int
	format              string
	data                []byte
	meta                map[string]string

	started, selecting, rendering, rendered, reviewing time.Time
	native                                             video.NativeProcessTiming
}

func (h videoJobs) run(ctx context.Context, job jobs.Job, emit func(int, string)) (result jobs.Result, runErr error) {
	r := &clipRun{videoJobs: h, emit: emit, started: time.Now(), format: "mp4"}
	p, err := decodeClip(ctx, job.Operation, job.Payload, true)
	if err != nil {
		return jobs.Result{}, err
	}
	if err = p.validateMedia(); err != nil {
		return jobs.Result{}, err
	}
	if requiresClipModel(p.operation) {
		if _, err = h.modeled.profile(p); err != nil {
			return jobs.Result{}, err
		}
	}
	if p.OCR != nil && h.recognition == nil {
		return jobs.Result{}, errors.New("video OCR service unavailable")
	}
	r.clipCommand = p
	r.tools, err = video.Discover()
	if err != nil {
		return jobs.Result{}, err
	}
	r.clipWork, err = h.renderWork(ctx, job.ID, p)
	if err != nil {
		return jobs.Result{}, err
	}
	defer func() {
		if err := r.close(result.Ref != ""); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	if err = r.prepareSource(); err != nil {
		return jobs.Result{}, err
	}
	if !requiresClipModel(p.operation) {
		r.rendering = time.Now()
	}
	info, err := p.render(r)
	if err != nil {
		if cause := context.Cause(r.inference); cause != nil && !errors.Is(err, cause) {
			err = errors.Join(err, cause)
		}
		return jobs.Result{}, err
	}
	r.rendered = time.Now()
	if err := ai.ReleaseClipInference(r.inference); err != nil {
		return jobs.Result{}, fmt.Errorf("release clip inference before review: %w", err)
	}
	return r.publish(job.ID, info)
}

func (r *clipRun) prepareSource() error {
	r.review, r.inference = r.ctx, r.ctx
	r.input, r.next, r.output = filepath.Join(r.dir, "input"), filepath.Join(r.dir, "next"), filepath.Join(r.dir, "output.mp4")
	receipt := r.lease.Reservation()
	r.meta = map[string]string{"disk_job_reservation_id": receipt.ID, "disk_job_attempt_id": receipt.JobID}
	if r.Generate != nil || r.Conditioned != nil || r.operation == video.AppearanceOperation && r.modeled.Profiles[r.operation].AppearanceMethod == "vace" {
		r.review = safety.WithStrictReview(r.ctx)
	}
	if r.Generate == nil {
		r.emit(5, "Staging source media")
		limit := videoInputLimit(r.operation)
		if err := r.stageVideoSource(r.ctx, r.Input, r.input, limit); err != nil {
			return err
		}
		if r.pair() {
			if err := r.stageVideoSource(r.ctx, r.NextInput, r.next, limit); err != nil {
				return fmt.Errorf("stage second clip: %w", err)
			}
		}
	}
	if r.gate == nil {
		return errors.New("video safety gate unavailable")
	}
	r.emit(10, "Checking source safety policy")
	switch r.operation {
	case video.GenerateOperation, video.AnimateOperation, video.AssembleOperation:
		// Prompt, raster and frame sequence have distinct source readers.
		return nil
	}
	var err error
	r.original, r.sourceFrames, err = r.probeAndReview(r.input, "source")
	return err
}

func (r *clipRun) probeAndReview(path, label string) (video.Info, int, error) {
	info, err := r.tools.Probe(r.ctx, path)
	if err != nil {
		return info, 0, fmt.Errorf("probe %s clip: %w", label, err)
	}
	n, err := r.reviewClip(path)
	if err != nil {
		return info, 0, fmt.Errorf("%s clip review: %w", label, err)
	}
	return info, n, nil
}

func (r *clipRun) reviewClip(path string) (int, error) {
	progress, stage := 10, "source"
	if path == r.output {
		progress, stage = 75, "result"
	} else if path == r.next {
		progress, stage = 40, "second"
	}
	var last time.Time
	return r.gate.ReviewClipProgress(r.review, r.operation, func(visit func([]byte) error) error {
		if path == r.output && r.format != "mp4" {
			return r.tools.VisitAnimation(r.ctx, path, r.format, visit)
		}
		return r.tools.VisitFrames(r.ctx, path, visit)
	}, func(n int) {
		if time.Since(last) >= time.Second {
			r.emit(progress, fmt.Sprintf("Checking %s frames · %d", stage, n))
			last = time.Now()
		}
	})
}

func (r *clipRun) prepareModel() error {
	r.emit(45, "Selecting compute for video")
	r.selecting = time.Now()
	ctx, err := r.modeled.Engine.PrepareClipInference(r.ctx)
	if err != nil {
		return err
	}
	r.rendering = time.Now()
	r.inference = video.WithNativeProcessTiming(ctx, &r.native)
	r.inference = video.WithNativeProgress(r.inference, func(message string) { r.emit(50, message) })
	r.emit(50, "Rendering modeled video")
	return nil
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

func inspectAnimationStill(src io.Reader) error {
	image, err := inspectVideoAttachment(src, false)
	if err != nil {
		return err
	}
	// The animation source may be a 1920 px square. Only composited
	// video attachments have to fit the smaller decoded frame canvas.
	switch image.Format {
	case "jpeg", "png", "webp":
	default:
		return errors.New("the first frame must be a PNG, JPEG or WebP still")
	}
	short, long := min(image.Width, image.Height), max(image.Width, image.Height)
	if short < 128 || long > 1920 || short*480 < long*128 {
		return errors.New("the first frame must be between 128 and 1920 pixels per edge and fit the supported animation canvas")
	}
	return nil
}
