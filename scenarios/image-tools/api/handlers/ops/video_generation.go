package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"image-tools/internal/httpx"
	"image-tools/internal/jobs"
	"image-tools/internal/video"
)

const videoGeneratePath = "/api/v1/video/generate"

func (h videoJobs) submitGeneration(queue retainedJobQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if id == "" || len(id) > 128 {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Video generation requires an Idempotency-Key of 1..128 characters")
			return
		}
		var request video.GenerationRequest
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil || decodeVideoParams(body, &request) != nil {
			httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Expected bounded video generation parameters")
			return
		}
		pending := videoPayload{Generate: &request}
		params, err := json.Marshal(pending)
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not encode video generation parameters")
			return
		}
		// User parameters determine the retry identity. The submission-time
		// model is persisted separately so a profile change cannot reroute it.
		digest := sha256.Sum256(params)
		fingerprint := hex.EncodeToString(digest[:])
		prior, err := queue.GetByClientOperation(r.Context(), id)
		switch {
		case err == nil:
			if prior.Operation != video.GenerateOperation || prior.RequestFingerprint != fingerprint {
				httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "Operation id already names a different request")
				return
			}
			respondRetainedJob(w, prior)
			return
		case !errors.Is(err, jobs.ErrNotFound):
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not inspect the saved operation")
			return
		}
		if !h.modeled.enabled(video.GenerateOperation) {
			httpx.WriteError(w, 503, httpx.CodeInternal, "Video generation needs a configured local model")
			return
		}
		profile := h.modeled.Profiles[video.GenerateOperation]
		if request.ModelID != "" {
			profile.ModelID = request.ModelID
		}
		requireGPU, err := h.modeled.Engine.VideoGenerationRequirements(r.Context(), profile.ModelID, request)
		if err != nil {
			httpx.WriteError(w, 422, httpx.CodeInvalidRequest, err.Error())
			return
		}
		if requireGPU && profile.ForceCPU {
			httpx.WriteError(w, 422, httpx.CodeInvalidRequest, "This video generation request requires a GPU-enabled profile")
			return
		}
		if !h.gate.AllowRate() {
			httpx.WriteError(w, 429, httpx.CodeInvalidRequest, "Modeled video rate limit reached")
			return
		}
		pending.GeneratorID = profile.ModelID
		payload, err := json.Marshal(pending)
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not encode video generation parameters")
			return
		}
		job, err := queue.Submit(r.Context(), jobs.Spec{
			Operation: video.GenerateOperation, Lane: jobs.LaneCPU, Payload: payload,
			ClientOperationID: id, RequestFingerprint: fingerprint, ExecutionTimeoutSeconds: 1800,
		})
		if errors.Is(err, jobs.ErrIdempotencyConflict) {
			httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "Operation id already names a different request")
			return
		}
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not queue video generation")
			return
		}
		respondRetainedJob(w, job)
	}
}
