package ops

import (
	"context"
	"encoding/json"
	"errors"
	"maps"

	"image-tools/internal/analysis"
	"image-tools/internal/jobs"
)

// This profile was measured with the full detector and recognizer resident on
// the same device. Larger detector pyramids remain on CPU.
const (
	paddleOCRGPUModel         = "paddleocr"
	paddleOCRGPUDetectorLimit = 1280
	paddleOCRGPUBytes         = 4 << 30
)

func (h videoJobs) admitOCR(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	var payload videoPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return jobs.Admission{}, err
	}
	if payload.OCR == nil {
		return jobs.Admission{}, errors.New("video OCR job is missing parameters")
	}
	if err := payload.OCR.Validate(); err != nil {
		return jobs.Admission{}, err
	}
	imageJob := job
	imageJob.Operation = analysis.OpOCR
	admission, err := h.recognition.Admit(ctx, imageJob)
	if err != nil {
		return admission, err
	}
	if admission.Meta == nil {
		admission.Meta = make(map[string]string)
	}
	limit := payload.OCR.MaxDetectorSide
	if limit == 0 || limit > paddleOCRGPUDetectorLimit || h.modeled == nil || h.modeled.AdmitOCRGPU == nil {
		return admission, nil
	}
	model, err := h.recognition.OCRModel(admission.Context)
	if err != nil || model.ID != paddleOCRGPUModel || model.Backend != "onnxruntime" {
		return admission, err
	}
	device, err := h.modeled.AdmitOCRGPU(admission.Context, job, paddleOCRGPUBytes)
	if device.Release != nil {
		releaseCPU := admission.Release
		admission.Release = func(ctx context.Context) error {
			return errors.Join(device.Release(ctx), releaseCPU(ctx))
		}
		admission.ReleaseRetryable = admission.ReleaseRetryable && device.ReleaseRetryable
	}
	if device.Context != nil {
		admission.Context = device.Context
	}
	delete(device.Meta, "execution_device")
	maps.Copy(admission.Meta, device.Meta)
	return admission, err
}
