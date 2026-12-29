package ops

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

func (r *clipRun) publish(id string, info video.Info) (jobs.Result, error) {
	r.reviewing = time.Now()
	r.review = safety.OutputFrames(r.review)
	if r.format != "json" {
		r.emit(75, "Checking result safety policy")
	}
	encoded, mime, ext, err := r.checkedOutput()
	if err != nil {
		return jobs.Result{}, err
	}
	defer encoded.Close()
	r.recordTiming(time.Now())
	r.emit(95, "Publishing verified output")
	ref, err := r.store.Write(r.ctx, storage.OutputTarget{BlobKey: "out/video-" + id + "." + ext}, encoded, mime)
	if err != nil {
		r.pending = true
		return jobs.Result{}, err
	}
	r.meta["mime"], r.meta["format"] = mime, r.format
	r.meta["width"], r.meta["height"] = strconv.Itoa(info.Width), strconv.Itoa(info.Height)
	r.meta["frames"] = strconv.Itoa(info.Frames)
	r.meta["source_review_frames"] = strconv.Itoa(r.sourceFrames)
	if info.Stabilization != "" {
		r.meta["stabilization"] = info.Stabilization
	}
	if r.format != "png" {
		r.meta["duration_ms"] = strconv.FormatInt(info.DurationMS, 10)
		r.meta["has_audio"] = strconv.FormatBool(info.HasAudio)
	}
	return jobs.Result{Ref: ref, Meta: r.meta}, nil
}

func (r *clipRun) checkedOutput() (io.ReadCloser, string, string, error) {
	switch r.format {
	case "json":
		return io.NopCloser(bytes.NewReader(r.data)), "application/json", "json", nil
	case "png":
		decision := r.gate.ReviewMinor(r.review, r.operation, [][]byte{r.data})
		if !decision.Allowed {
			return nil, "", "", fmt.Errorf("result stills review: %s", decision.Reason)
		}
		return io.NopCloser(bytes.NewReader(r.data)), "image/png", "png", nil
	}
	n, err := r.reviewClip(r.output)
	if err != nil {
		return nil, "", "", fmt.Errorf("output clip review: %w", err)
	}
	r.meta["output_review_frames"] = strconv.Itoa(n)
	ext, mime := r.format, "image/"+r.format
	switch r.format {
	case "mp4":
		mime = "video/mp4"
	case "apng":
		ext = "png"
	}
	f, err := os.Open(r.output)
	return f, mime, ext, err
}

func (r *clipRun) recordTiming(finished time.Time) {
	ms := func(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }
	if !r.rendering.IsZero() {
		if r.selecting.IsZero() {
			r.selecting = r.rendering
		}
		r.meta["clip_preparation_ms"] = ms(r.selecting.Sub(r.started))
		r.meta["clip_device_selection_ms"] = ms(r.rendering.Sub(r.selecting))
		r.meta["clip_render_ms"] = ms(r.rendered.Sub(r.rendering))
		r.meta["clip_output_review_ms"] = ms(finished.Sub(r.reviewing))
	}
	if r.native.Recorded {
		r.meta["native_worker_elapsed_ms"] = ms(r.native.Elapsed)
		r.meta["native_worker_user_cpu_ms"] = ms(r.native.UserCPU)
		r.meta["native_worker_system_cpu_ms"] = ms(r.native.SystemCPU)
		if r.native.PeakRSSMeasured {
			r.meta["process_peak_rss_bytes"] = strconv.FormatInt(r.native.PeakRSSBytes, 10)
			r.meta["process_peak_rss_source"] = "child_wait4_rusage_maxrss"
		}
	}
}
