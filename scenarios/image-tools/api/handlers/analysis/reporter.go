package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	internalanalysis "image-tools/internal/analysis"
	"image-tools/internal/jobs"
	"image-tools/internal/storage"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

// Reporter runs through the shared dispatcher. Its input survives disconnect
// and restart. Only the dispatcher can release the stored report.
type Reporter struct {
	Service *internalanalysis.Service
	Store   *storage.Store
}

type reportInput struct {
	InputRef string `json:"input_ref"`
}

func (h *Reporter) Run(ctx context.Context, job jobs.Job, emit func(int, string)) (jobs.Result, error) {
	var input reportInput
	if err := json.Unmarshal(job.Payload, &input); err != nil || !storage.CanReadArtifact(input.InputRef) {
		return jobs.Result{}, jobs.Kinded(jobs.FailureInvalidInput, errors.New("missing analysis input"))
	}
	rc, _, err := h.Store.Get(ctx, input.InputRef)
	if err != nil {
		return jobs.Result{}, err
	}
	defer rc.Close()
	// Multipart memory is a spill threshold, not an image byte limit.
	source, err := storage.DefaultGuard().Inspect(rc)
	if err != nil {
		return jobs.Result{}, jobs.Kinded(jobs.FailureInvalidInput, err)
	}
	resp, err := h.analyze(ctx, job.Operation, source.Bytes, emit)
	if err != nil {
		switch job.Operation {
		case internalanalysis.OpProbe, internalanalysis.OpQuality, internalanalysis.OpDuplicate:
			return jobs.Result{}, jobs.Kinded(jobs.FailureInvalidInput, err)
		}
		return jobs.Result{}, err
	}
	emit(90, "Preparing the report")
	resp.JobId = job.ID
	encoded, err := protojson.Marshal(resp)
	if err != nil {
		return jobs.Result{}, err
	}
	ref := "out/analysis-" + job.ID + ".json"
	err = h.Store.Put(ctx, ref, bytes.NewReader(encoded), "application/json")
	return jobs.Result{Ref: ref, Meta: map[string]string{"execution_device": "cpu", "execution_tier": "local-cpu"}}, err
}

func (h *Reporter) analyze(ctx context.Context, op string, img []byte, emit func(int, string)) (*sharedv1.AnalyzeResponse, error) {
	switch op {
	case internalanalysis.OpProbe:
		emit(10, "Reading image details")
		res, err := internalanalysis.Probe(img)
		if err != nil {
			return nil, err
		}
		return &sharedv1.AnalyzeResponse{Result: &sharedv1.AnalyzeResponse_Probe{Probe: probeToProto(res)}}, nil
	case internalanalysis.OpOCR:
		emit(10, "Reading text in the picture")
		res, err := h.Service.OCR(ctx, img)
		if err != nil {
			return nil, err
		}
		return &sharedv1.AnalyzeResponse{Result: &sharedv1.AnalyzeResponse_Ocr{Ocr: ocrToProto(res)}}, nil
	case internalanalysis.OpNSFW:
		emit(10, "Checking the picture for sensitive content")
		res, err := h.Service.NSFW(ctx, img)
		if err != nil {
			return nil, err
		}
		return &sharedv1.AnalyzeResponse{Result: &sharedv1.AnalyzeResponse_Nsfw{Nsfw: nsfwToProto(res)}}, nil
	case internalanalysis.OpDuplicate:
		emit(10, "Creating a visual fingerprint")
		res, err := internalanalysis.DuplicateDetect(img)
		if err != nil {
			return nil, err
		}
		return &sharedv1.AnalyzeResponse{Result: &sharedv1.AnalyzeResponse_Duplicate{Duplicate: duplicateToProto(res)}}, nil
	case internalanalysis.OpQuality:
		emit(10, "Measuring sharpness and exposure")
		res, err := internalanalysis.QualityAssess(img)
		if err != nil {
			return nil, err
		}
		return &sharedv1.AnalyzeResponse{Result: &sharedv1.AnalyzeResponse_Quality{Quality: qualityToProto(res)}}, nil
	case internalanalysis.OpFaceDetection:
		emit(10, "Locating faces in the picture")
		res, err := h.Service.FaceDetection(ctx, img)
		if err != nil {
			return nil, err
		}
		return &sharedv1.AnalyzeResponse{Result: &sharedv1.AnalyzeResponse_FaceDetection{FaceDetection: faceDetectionToProto(res)}}, nil
	default:
		return nil, fmt.Errorf("unsupported analysis operation %q", op)
	}
}
