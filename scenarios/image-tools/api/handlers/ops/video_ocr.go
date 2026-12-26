package ops

import (
	"context"
	"errors"
	"strconv"

	"image-tools/internal/ai"
	"image-tools/internal/analysis"
	"image-tools/internal/jobs"
	"image-tools/internal/video"
)

// This profile was measured with the full detector and recognizer resident on
// the same device. Larger detector pyramids remain on CPU.
const (
	paddleOCRGPUModel         = "paddleocr"
	paddleOCRGPUDetectorLimit = 1280
	paddleOCRGPUBytes         = 4 << 30
)

func (h videoJobs) admitOCR(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	p, err := decodeClip(ctx, video.OCROperation, job.Payload, true)
	if err != nil {
		return jobs.Admission{}, err
	}
	imageJob := job
	imageJob.Operation = analysis.OpOCR
	admission, err := h.recognition.Admit(ctx, imageJob)
	if err != nil {
		return admission, err
	}
	limit := p.OCR.MaxDetectorSide
	if limit == 0 || limit > paddleOCRGPUDetectorLimit || h.modeled == nil || h.modeled.AdmitOCRGPU == nil {
		return admission, nil
	}
	model, err := h.recognition.OCRModel(admission.Context)
	if err != nil || model.ID != paddleOCRGPUModel || model.Backend != "onnxruntime" {
		return admission, err
	}
	device, err := h.modeled.AdmitOCRGPU(admission.Context, job, paddleOCRGPUBytes)
	return joinOCRAdmission(admission, device), err
}

func joinOCRAdmission(admission, device jobs.Admission) jobs.Admission {
	if device.Release != nil {
		releaseCPU := admission.Release
		admission.Release = func(ctx context.Context) error {
			err := device.Release(ctx)
			if releaseCPU != nil {
				return errors.Join(err, releaseCPU(ctx))
			}
			return err
		}
		admission.ReleaseRetryable = admission.ReleaseRetryable && device.ReleaseRetryable
	}
	if device.Context != nil {
		admission.Context = device.Context
	}
	if admission.Meta == nil {
		admission.Meta = make(map[string]string)
	}
	for k, v := range device.Meta {
		if k != "execution_device" {
			admission.Meta[k] = v
		}
	}
	return admission
}

func (r *clipRun) readText(req video.TextRequest) (video.Info, error) {
	r.emit(40, "Reading text from selected frames")
	model, err := r.recognition.OCRModel(r.ctx)
	if err != nil {
		return video.Info{}, err
	}
	r.meta["model_id"] = model.ID
	r.meta["execution_device"] = "cpu"
	if ai.ClipGPUUUID(r.ctx) != "" {
		r.meta["execution_device"] = "cuda"
	}
	r.meta["sample_count"] = strconv.Itoa(len(req.TimestampsMS))
	if req.MaxDetectorSide != 0 {
		r.meta["requested_max_detector_side"] = strconv.Itoa(req.MaxDetectorSide)
	}
	report, err := r.tools.RecognizeText(r.ctx, r.input, r.dir, req, r.original,
		func(ctx context.Context, paths []string) ([]analysis.OCRResult, error) {
			results, err := r.recognition.OCRFiles(ctx, paths, req.MaxDetectorSide, ai.ClipGPUUUID(ctx))
			retry, err := ai.RetryClipOnCPU(ctx, err)
			if !retry {
				return results, err
			}
			r.meta["execution_device"] = "cpu"
			r.meta["capacity_fallback"] = "cpu_after_oom"
			r.emit(55, "GPU memory unavailable, reading text on CPU")
			return r.recognition.OCRFiles(ctx, paths, req.MaxDetectorSide, "")
		})
	if err != nil {
		return video.Info{}, err
	}
	info, err := r.report(report)
	if len(r.data) > videoOCRReportLimit {
		return video.Info{}, errors.New("video OCR result exceeds the report size limit")
	}
	return info, err
}
