package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	internalanalysis "image-tools/internal/analysis"
	"image-tools/internal/httpx"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/steps"
	"image-tools/internal/storage"

	"github.com/gorilla/mux"
	"google.golang.org/protobuf/encoding/protojson"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

// Scheduler owns analysis admission, execution and terminal persistence. The
// multipart API waits once for the job while client disconnects leave it owned.
type Scheduler interface {
	Submit(context.Context, internaljobs.Spec) (internaljobs.Job, error)
	Wait(context.Context, string) (internaljobs.Job, error)
}

// Deps wires the analyze edge's seams.
type Deps struct {
	Jobs   Scheduler
	Guard  storage.Guard
	Store  *storage.Store
	Logger *log.Logger
}

const maxMultipartMemory = 32 << 20

// analyzeHandler is POST /api/v1/analysis/{operation}: the multipart edge for
// the image→data ops (ocr / nsfw_classify / probe). The `file` part carries the
// image. By default, wait for the common scheduler and return the report.
// Prefer: respond-async returns the same job identity before admission.
func (h *Deps) analyzeHandler(w http.ResponseWriter, r *http.Request) {
	op := mux.Vars(r)["operation"]
	if !internalanalysis.Has(op) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, fmt.Sprintf("unknown analysis operation %q", op))
		return
	}
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "malformed multipart form")
		return
	}
	defer r.MultipartForm.RemoveAll()
	img, ok := h.readImage(w, r)
	if !ok {
		return
	}

	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) > 256 {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "idempotency key exceeds 256 bytes")
		return
	}
	inputRef, err := steps.StoreInput(r.Context(), h.Store, img)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "failed to retain analysis input")
		return
	}
	payload, err := json.Marshal(reportInput{InputRef: inputRef})
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "failed to describe analysis input")
		return
	}
	job, err := h.Jobs.Submit(r.Context(), internaljobs.Spec{
		Operation: op, Payload: payload, Lane: internaljobs.LaneCPU, Priority: internaljobs.PriorityInteractive,
		ClientOperationID: key, RequestFingerprint: op + "/" + inputRef,
	})
	if errors.Is(err, internaljobs.ErrIdempotencyConflict) {
		httpx.WriteError(w, http.StatusConflict, httpx.CodeConflict, "this operation ID already belongs to a different request")
		return
	}
	if err != nil {
		h.logf("analysis submit: %v", err)
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "failed to schedule analysis")
		return
	}
	w.Header().Set("X-Image-Tools-Job-ID", job.ID)
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Prefer")), "respond-async") {
		w.Header().Set("Preference-Applied", "respond-async")
		httpx.WriteProto(w, http.StatusAccepted, &sharedv1.AnalyzeResponse{JobId: job.ID})
		return
	}
	h.waitForReport(w, r, job.ID)
}

func (h *Deps) waitForReport(w http.ResponseWriter, r *http.Request, id string) {
	job, err := h.Jobs.Wait(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, err.Error())
		return
	}
	if job.State != internaljobs.StateSucceeded {
		h.writeAnalyzeError(w, job)
		return
	}
	// The synchronous caller reads the same released report as a reconnected client.
	rc, _, err := h.Store.Get(r.Context(), job.ResultRef)
	if err != nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "analysis report unavailable")
		return
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	var report sharedv1.AnalyzeResponse
	if err != nil || protojson.Unmarshal(raw, &report) != nil || report.JobId != id || report.Result == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "invalid analysis report")
		return
	}
	httpx.WriteProto(w, http.StatusOK, &report)
}

func (h *Deps) readImage(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	inputRef := r.FormValue("input_ref")
	file, _, err := r.FormFile("file")
	if inputRef != "" && err == nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "provide either \"file\" or \"input_ref\", not both")
		_ = file.Close()
		return nil, false
	}
	if inputRef != "" {
		if !storage.CanReadArtifact(inputRef) {
			httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "unavailable input_ref")
			return nil, false
		}
		if h.Store == nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "stored input references are unavailable")
			return nil, false
		}
		rc, _, getErr := h.Store.Get(r.Context(), inputRef)
		if getErr != nil {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, fmt.Sprintf("input_ref %q not found", inputRef))
			return nil, false
		}
		defer func() { _ = rc.Close() }()
		inspected, inspectErr := h.Guard.Inspect(rc)
		if inspectErr != nil {
			httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, inspectErr.Error())
			return nil, false
		}
		return inspected.Bytes, true
	}
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "missing \"file\" image part")
		return nil, false
	}
	defer func() { _ = file.Close() }()
	inspected, err := h.Guard.Inspect(file)
	if err != nil {
		if errors.Is(err, storage.ErrTooLarge) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.CodeInvalidRequest, err.Error())
		} else {
			httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, err.Error())
		}
		return nil, false
	}
	return inspected.Bytes, true
}

func (h *Deps) writeAnalyzeError(w http.ResponseWriter, job internaljobs.Job) {
	if job.Meta["refusal_reason"] == "backend_unavailable" {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, job.Error)
		return
	}
	if job.State == internaljobs.StateCanceled {
		httpx.WriteError(w, http.StatusConflict, httpx.CodeConflict, "analysis canceled")
		return
	}
	switch internaljobs.ParseFailureKind(job.Meta[internaljobs.MetaFailureKind]) {
	case internaljobs.FailureRefused:
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden, job.Error)
	case internaljobs.FailureInvalidInput:
		httpx.WriteError(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, job.Error)
	case internaljobs.FailureInterrupted, internaljobs.FailureCapacity, internaljobs.FailureSafetyUnavailable:
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, job.Error)
	default:
		h.logf("analysis %s failed: %s", job.ID, job.Error)
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "analysis failed")
	}
}

func (h *Deps) logf(format string, args ...any) {
	if h.Logger != nil {
		h.Logger.Printf(format, args...)
	}
}
