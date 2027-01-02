package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"image-tools/internal/ai"
	"image-tools/internal/video"
)

func (r *clipRun) edit() (video.Info, error) {
	r.emit(40, "Rendering local video")
	if r.Reference != "" {
		still, _, err := r.reviewVideoStill()
		if err != nil {
			return video.Info{}, fmt.Errorf("overlay review: %w", err)
		}
		r.Edit.OverlayImage = still
		r.meta["overlay_review_frames"] = "1"
	}
	return r.tools.Render(r.ctx, r.input, r.output, r.Edit, r.original)
}

func (r *clipRun) join(req video.Join) (video.Info, error) {
	second, n, err := r.probeAndReview(r.next, "second")
	if err != nil {
		return video.Info{}, err
	}
	r.sourceFrames += n
	r.emit(40, "Joining the clips")
	return r.tools.JoinClips(r.ctx, r.input, r.next, r.output, req, r.original, second)
}

func (r *clipRun) stills(req video.Stills) (video.Info, error) {
	r.emit(40, "Extracting video stills")
	data, size, err := r.tools.ExtractStills(r.ctx, r.input, req, r.original)
	r.format, r.data = "png", data
	times, _ := json.Marshal(req.TimestampsMS)
	r.meta["requested_timestamps_ms"] = string(times)
	return video.Info{Width: size.X, Height: size.Y, Frames: len(req.TimestampsMS)}, err
}

func (r *clipRun) animation(req video.Animation) (video.Info, error) {
	r.emit(40, "Exporting animation")
	r.format = req.Format
	return r.tools.ExportAnimation(r.ctx, r.input, r.output, req, r.original)
}

func (r *clipRun) assemble() (video.Info, error) {
	sequence, err := video.OpenSequence(r.input)
	if err != nil {
		return video.Info{}, err
	}
	defer sequence.Close()
	r.sourceFrames, err = r.gate.ReviewClip(r.review, r.operation, func(visit func([]byte) error) error { return sequence.Visit(r.ctx, visit) })
	if err != nil {
		return video.Info{}, fmt.Errorf("source sequence review: %w", err)
	}
	r.emit(40, "Encoding parallax frame sequence")
	return r.tools.AssembleSequence(r.ctx, sequence, r.output)
}

func (r *clipRun) analyze(req video.AnalyzeRequest) (video.Info, error) {
	r.emit(40, "Measuring video frame quality")
	var report video.AnalysisReport
	var err error
	if req.CompareReference {
		_, n, reviewErr := r.probeAndReview(r.next, "reference")
		if reviewErr != nil {
			return video.Info{}, reviewErr
		}
		r.meta["reference_review_frames"] = strconv.Itoa(n)
		report, err = r.tools.CompareFrames(r.ctx, r.input, r.next, r.original)
	} else {
		report, err = r.tools.Analyze(r.ctx, r.input, req, r.original)
	}
	if err != nil {
		return video.Info{}, err
	}
	if report.Aggregate != nil {
		r.meta["analyzed_frames"] = strconv.Itoa(report.Aggregate.Frames)
	} else {
		r.meta["sample_count"] = strconv.Itoa(len(report.Samples))
	}
	return r.report(report)
}

func (r *clipRun) report(report any) (video.Info, error) {
	var err error
	r.format = "json"
	r.data, err = json.Marshal(report)
	return r.original, err
}

// Frame workers share device preparation, validated CPU fallback and receipts.
func (r *clipRun) transform(still string, params ai.ClipWorkerParams, run func(context.Context, func(context.Context) *exec.Cmd) (video.Info, error)) (video.Info, error) {
	if err := r.prepareModel(); err != nil {
		return video.Info{}, err
	}
	info, retried, err := renderModeledClipWithFallback(r.inference, r.output, func(ctx context.Context) (video.Info, error) {
		worker, err := r.modeled.Engine.ClipModelWorker(ctx, r.modeled.Python, still, params)
		if err != nil {
			return video.Info{}, err
		}
		return run(ctx, worker)
	})
	if retried {
		r.meta["modeled_cpu_retry"] = "gpu_out_of_memory"
	}
	return info, err
}

func (r *clipRun) segment(req video.SegmentRequest) (video.Info, error) {
	r.emit(40, "Tracking the selected object")
	var background string
	if req.UseBackgroundImage {
		_, data, err := r.reviewVideoStill()
		if err != nil {
			return video.Info{}, fmt.Errorf("background review: %w", err)
		}
		background = filepath.Join(r.dir, "background.png")
		if err := os.WriteFile(background, data, 0600); err != nil {
			return video.Info{}, err
		}
		r.meta["background_review_frames"] = "1"
	}
	return r.transform(background, ai.ClipWorkerParams{Segment: &req}, func(ctx context.Context, worker func(context.Context) *exec.Cmd) (video.Info, error) {
		return r.tools.SegmentClip(ctx, r.input, r.output, req, r.original, worker)
	})
}

func (r *clipRun) deblur(req video.DeblurRequest) (video.Info, error) {
	if err := req.ValidateSource(r.original); err != nil {
		return video.Info{}, err
	}
	return r.transform("", ai.ClipWorkerParams{}, func(ctx context.Context, worker func(context.Context) *exec.Cmd) (video.Info, error) {
		return r.tools.TransformFramesBounded(ctx, r.input, r.output, req.FPS, 96, worker)
	})
}
