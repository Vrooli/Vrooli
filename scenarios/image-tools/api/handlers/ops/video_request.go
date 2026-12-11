package ops

import (
	"errors"
	"net/http"

	"image-tools/internal/capability"
	"image-tools/internal/video"
)

func requiresClipModel(operation string) bool {
	manifest, ok := capability.Get(operation)
	return ok && manifest.Engine == capability.EngineVideo && manifest.Requires.Weights
}

func videoInputLimit(operation string) int64 {
	if operation == video.AnimateOperation {
		return maxClipReferenceBytes
	}
	return video.MaxInputBytes
}

// decodeVideoSubmission retains each operation's typed shape while sharing
// the multipart validation, consent check and rate limit before media ingest.
func (h videoJobs) decodeVideoSubmission(operation string, raw []byte) (videoPayload, int, error) {
	var payload videoPayload
	var request any
	switch operation {
	case faceClipOperation, video.AppearanceOperation:
		payload.Face = &referenceClipParams{}
		request = payload.Face
	case video.AnimateOperation, video.ContinueOperation:
		payload.Conditioned = &video.Continuation{}
		request = payload.Conditioned
	case video.JoinOperation:
		payload.Join = &video.Join{}
		request = payload.Join
	case video.OCROperation:
		payload.OCR = &video.TextRequest{}
		request = payload.OCR
	case video.AnalyzeOperation:
		payload.Analyze = &video.AnalyzeRequest{}
		request = payload.Analyze
	case video.StillsOperation:
		payload.Stills = &video.Stills{}
		request = payload.Stills
	case video.AnimationOperation:
		payload.Animation = &video.Animation{}
		request = payload.Animation
	case video.SegmentOperation:
		payload.Segment = &video.SegmentRequest{}
		request = payload.Segment
	case video.DeblurOperation:
		payload.Deblur = &video.DeblurRequest{}
		request = payload.Deblur
	case video.AssembleOperation:
		request = &struct{}{}
	case video.EditOperation:
		request = &payload.Edit
	default:
		return payload, http.StatusBadRequest, errors.New("unsupported video operation")
	}

	if err := decodeVideoParams(raw, request); err != nil {
		if payload.Face != nil {
			return payload, http.StatusUnprocessableEntity, errors.New("invalid clip frame rate, face indexes or appearance parts")
		}
		return payload, http.StatusBadRequest, errors.New("invalid video operation parameters")
	}
	if validated, ok := request.(interface{ Validate() error }); ok {
		if err := validated.Validate(); err != nil {
			return payload, http.StatusUnprocessableEntity, err
		}
	}
	if payload.Face != nil {
		if !payload.Face.valid(operation) {
			return payload, http.StatusUnprocessableEntity, errors.New("invalid clip frame rate, face indexes or appearance parts")
		}
		if payload.Face.Prompt != "" && h.modeled.Profiles[operation].AppearanceMethod != "vace" {
			return payload, http.StatusUnprocessableEntity, errors.New("the appearance prompt requires a VACE profile")
		}
		if !payload.Face.Consent {
			return payload, http.StatusForbidden, errors.New("consent is required for the reference and every depicted person in the clip")
		}
	}
	if payload.Conditioned != nil && !payload.Conditioned.Consent {
		return payload, http.StatusForbidden, errors.New("affirm consent from everyone depicted in the input")
	}
	if requiresClipModel(operation) && !h.gate.AllowRate() {
		return payload, http.StatusTooManyRequests, errors.New("modeled video rate limit reached")
	}
	return payload, http.StatusAccepted, nil
}
