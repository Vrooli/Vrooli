package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"image-tools/internal/httpx"
	"image-tools/internal/jobrunner"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/opid"
	internalops "image-tools/internal/ops"
	"image-tools/internal/quarantine"
	"image-tools/internal/storage"
)

const storedPrintPrepJob = "ops/stored_print_prep"
const maxStoredPrintPrepRequest = 64 << 10

type storedPrintPrepPayload struct {
	InputRef    string                `json:"input_ref"`
	InputSHA256 string                `json:"input_sha256"`
	Params      *internalops.Settings `json:"params"`
}

type storedPrintPrepRequest struct {
	OperationID string          `json:"operation_id"`
	InputRef    string          `json:"input_ref"`
	Params      json.RawMessage `json:"params"`
}

// RegisterPrintPrepRunner executes retained print-preparation work through the
// shared durable job manager. The payload binds the stable input reference to
// its content digest so restart recovery cannot silently consume changed bytes.
func RegisterPrintPrepRunner(dispatcher *jobrunner.Dispatcher, store BlobStore, guard storage.Guard) {
	dispatcher.Register(opid.PrintPrep, func(ctx context.Context, job internaljobs.Job, emit func(int, string)) (internaljobs.Result, error) {
		var payload storedPrintPrepPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return internaljobs.Result{}, fmt.Errorf("decode stored print preparation payload: %w", err)
		}
		if payload.InputRef == "" || payload.Params == nil || len(payload.InputSHA256) != 64 {
			return internaljobs.Result{}, fmt.Errorf("stored print preparation payload is incomplete")
		}
		reader, _, err := store.Get(ctx, payload.InputRef)
		if err != nil {
			return internaljobs.Result{}, fmt.Errorf("read stored print preparation input: %w", err)
		}
		inspected, inspectErr := guard.Inspect(reader)
		closeErr := reader.Close()
		if inspectErr != nil {
			return internaljobs.Result{}, fmt.Errorf("inspect stored print preparation input: %w", inspectErr)
		}
		if closeErr != nil {
			return internaljobs.Result{}, fmt.Errorf("close stored print preparation input: %w", closeErr)
		}
		if inspected.Format == "" {
			return internaljobs.Result{}, fmt.Errorf("stored print preparation input is not a supported image")
		}
		inputHash := sha256.Sum256(inspected.Bytes)
		if hex.EncodeToString(inputHash[:]) != payload.InputSHA256 {
			return internaljobs.Result{}, fmt.Errorf("stored print preparation input changed after admission")
		}
		emit(5, "Preparing print-ready image")
		result, err := internalops.ExecuteContext(ctx, opid.PrintPrep, inspected.Bytes, payload.Params)
		if err != nil {
			return internaljobs.Result{}, err
		}
		emit(95, "Publishing print-prepared image")
		outputRef, err := store.Write(ctx, storage.OutputTarget{BlobKey: "out/print-prep-" + job.ID + ".png"}, bytes.NewReader(result.Bytes), result.Mime)
		if err != nil {
			return internaljobs.Result{}, fmt.Errorf("publish print-prepared image: %w", err)
		}
		meta := map[string]string{
			"format": result.Format,
			"mime":   result.Mime,
			"width":  strconv.Itoa(result.Width),
			"height": strconv.Itoa(result.Height),
		}
		for name, value := range result.ResolvedParams {
			meta["resolved_"+name] = strconv.FormatFloat(value, 'f', -1, 64)
		}
		return internaljobs.Result{Ref: outputRef, Meta: meta}, nil
	})
	// Old persisted work had a transport-specific operation name. Resume
	// through the canonical runner so its admissions and releases also apply.
	dispatcher.Register(storedPrintPrepJob, func(ctx context.Context, job internaljobs.Job, emit func(int, string)) (internaljobs.Result, error) {
		job.Operation = opid.PrintPrep
		return dispatcher.Run(ctx, job, emit)
	})
}

// submitStoredPrintPrep accepts a managed image reference and typed params,
// validates them before admission, and binds retries to the exact source bytes.
func (h *Deps) submitStoredPrintPrep(w http.ResponseWriter, r *http.Request) {
	queue, ok := h.Jobs.(retainedJobQueue)
	if !ok {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "Print preparation job runner is unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStoredPrintPrepRequest)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request storedPrintPrepRequest
	if err := decoder.Decode(&request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.CodeInvalidRequest, "stored print preparation request is too large")
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "invalid stored print preparation request")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "request must contain exactly one JSON object")
		return
	}
	operationID := strings.TrimSpace(request.OperationID)
	if _, err := uuid.Parse(operationID); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "operation_id must be a UUID")
		return
	}
	inputRef := strings.TrimSpace(request.InputRef)
	if inputRef == "" || quarantine.IsKey(inputRef) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "input_ref must identify a managed image artifact")
		return
	}
	var wireParams opsv1.OpParams
	if len(request.Params) != 0 {
		if err := protojson.Unmarshal(request.Params, &wireParams); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "params must use the typed OpParams JSON contract")
			return
		}
	}
	job, err := SubmitStoredPrintPrep(r.Context(), queue, h.Store, h.Guard, operationID, inputRef, &wireParams)
	if err != nil {
		var submissionErr *printPrepSubmissionError
		if errors.As(err, &submissionErr) {
			httpx.WriteError(w, submissionErr.status, submissionErr.code, submissionErr.publicMessage)
			return
		}
		h.logf("ops.submit stored print preparation: %v", err)
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "could not submit stored print preparation")
		return
	}
	respondRetainedJob(w, job)
}

type printPrepSubmissionError struct {
	status        int
	code          string
	publicMessage string
	err           error
}

func (e *printPrepSubmissionError) Error() string { return e.publicMessage }
func (e *printPrepSubmissionError) Unwrap() error { return e.err }

// SubmitStoredPrintPrep admits print preparation from a managed image ref.
// Recipe coordinators call this to use the same validation, content binding,
// and idempotent job owner as the REST endpoint.
func SubmitStoredPrintPrep(ctx context.Context, queue retainedJobQueue, store BlobStore, guard storage.Guard, operationID, inputRef string, wireParams *opsv1.OpParams) (internaljobs.Job, error) {
	operationID = strings.TrimSpace(operationID)
	if _, err := uuid.Parse(operationID); err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusBadRequest, code: httpx.CodeInvalidRequest, publicMessage: "operation_id must be a UUID", err: err}
	}
	inputRef = strings.TrimSpace(inputRef)
	if inputRef == "" || quarantine.IsKey(inputRef) {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusBadRequest, code: httpx.CodeInvalidRequest, publicMessage: "input_ref must identify a managed image artifact"}
	}
	if wireParams == nil || wireParams.GetPrintPrep() == nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusBadRequest, code: httpx.CodeInvalidRequest, publicMessage: "params.print_prep is required"}
	}
	params, err := internalops.FromProto(opid.PrintPrep, wireParams)
	if err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusBadRequest, code: httpx.CodeInvalidRequest, publicMessage: err.Error(), err: err}
	}
	if err := internalops.ValidatePrintPrepParams(params); err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusUnprocessableEntity, code: httpx.CodeInvalidRequest, publicMessage: err.Error(), err: err}
	}
	reader, _, err := store.Get(ctx, inputRef)
	if err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusNotFound, code: httpx.CodeNotFound, publicMessage: "input_ref does not identify a stored Image Tools artifact", err: err}
	}
	inspected, inspectErr := guard.Inspect(reader)
	closeErr := reader.Close()
	if inspectErr != nil {
		if errors.Is(inspectErr, storage.ErrTooLarge) {
			return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusRequestEntityTooLarge, code: httpx.CodeInvalidRequest, publicMessage: inspectErr.Error(), err: inspectErr}
		} else {
			return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusUnprocessableEntity, code: httpx.CodeInvalidRequest, publicMessage: inspectErr.Error(), err: inspectErr}
		}
	}
	if closeErr != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusInternalServerError, code: httpx.CodeInternal, publicMessage: "could not inspect stored image", err: closeErr}
	}
	if inspected.Format == "" {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusUnprocessableEntity, code: httpx.CodeInvalidRequest, publicMessage: "input_ref is not a supported image"}
	}
	inputHash := sha256.Sum256(inspected.Bytes)
	canonicalParams, err := (proto.MarshalOptions{Deterministic: true}).Marshal(wireParams)
	if err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusBadRequest, code: httpx.CodeInvalidRequest, publicMessage: "could not canonicalize typed print preparation params", err: err}
	}
	fingerprintHash := sha256.New()
	fingerprintHash.Write([]byte(storedPrintPrepJob + "\x00"))
	fingerprintHash.Write(inputHash[:])
	fingerprintHash.Write(canonicalParams)
	fingerprint := hex.EncodeToString(fingerprintHash.Sum(nil))
	if prior, err := queue.GetByClientOperation(ctx, operationID); err == nil {
		if prior.RequestFingerprint != fingerprint {
			return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusConflict, code: httpx.CodeInvalidRequest, publicMessage: "operation_id was already used for different print preparation input"}
		}
		return prior, nil
	} else if !errors.Is(err, internaljobs.ErrNotFound) {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusServiceUnavailable, code: httpx.CodeUnavailable, publicMessage: "could not inspect the saved operation", err: err}
	}
	payload, err := json.Marshal(storedPrintPrepPayload{InputRef: inputRef, InputSHA256: hex.EncodeToString(inputHash[:]), Params: params})
	if err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusInternalServerError, code: httpx.CodeInternal, publicMessage: "could not prepare stored print preparation job", err: err}
	}
	job, err := queue.Submit(ctx, internaljobs.Spec{
		Operation: opid.PrintPrep, Lane: internaljobs.LaneCPU, Payload: payload,
		ClientOperationID: operationID, RequestFingerprint: fingerprint, ExecutionTimeoutSeconds: 180,
	})
	if errors.Is(err, internaljobs.ErrIdempotencyConflict) {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusConflict, code: httpx.CodeInvalidRequest, publicMessage: "operation_id was already used for different print preparation input", err: err}
	}
	if err != nil {
		return internaljobs.Job{}, &printPrepSubmissionError{status: http.StatusServiceUnavailable, code: httpx.CodeUnavailable, publicMessage: "could not submit stored print preparation", err: err}
	}
	return job, nil
}
