package calendar

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/httpx"
)

const moveProposalRoot = "/api/v1/calendar/move-proposals"

func mountMoveRoutes(r *mux.Router, service d.Service) {
	r.HandleFunc(moveProposalRoot, func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			AllocationID     string `json:"allocation_id"`
			ExpectedRevision int64  `json:"expected_revision"`
			TargetDate       string `json:"target_local_date"`
			StartMinutes     int    `json:"start_minutes"`
		}
		if !decodeMoveBody(w, req, &body) {
			return
		}
		proposal, err := service.PreviewMove(req.Context(), d.PreviewMoveInput{AllocationID: body.AllocationID, ExpectedRevision: body.ExpectedRevision, LocalDate: body.TargetDate, StartMinutes: body.StartMinutes})
		if err != nil {
			writeMoveError(w, err)
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, proposal)
	}).Methods(http.MethodPost)

	r.HandleFunc(moveProposalRoot+"/{proposalID}/apply", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			ExpectedScheduleRevision int64  `json:"expected_schedule_revision"`
			IdempotencyKey           string `json:"idempotency_key"`
		}
		if !decodeMoveBody(w, req, &body) {
			return
		}
		allocation, err := service.ApplyMove(req.Context(), d.ApplyMoveInput{ProposalID: mux.Vars(req)["proposalID"], ExpectedScheduleRevision: body.ExpectedScheduleRevision, IdempotencyKey: body.IdempotencyKey})
		if err != nil {
			writeMoveError(w, err)
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, struct {
			Allocation d.Allocation `json:"allocation"`
		}{allocation})
	}).Methods(http.MethodPost)

	r.HandleFunc(moveProposalRoot+"/{proposalID}/undo", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			IdempotencyKey string `json:"idempotency_key"`
		}
		if !decodeMoveBody(w, req, &body) {
			return
		}
		result, err := service.UndoMove(req.Context(), d.UndoMoveInput{ProposalID: mux.Vars(req)["proposalID"], IdempotencyKey: body.IdempotencyKey})
		if err != nil {
			writeMoveError(w, err)
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, result)
	}).Methods(http.MethodPost)
}

func decodeMoveBody(w http.ResponseWriter, req *http.Request, target any) bool {
	mediaType, _, mediaErr := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, httpx.CodeInvalidRequest, "use application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "move proposal request is invalid")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "move proposal request must contain one JSON value")
		return false
	}
	return true
}

func writeMoveError(w http.ResponseWriter, err error) {
	var missing d.ErrProposalNotFound
	var allocationMissing d.ErrAllocationNotFound
	if errors.As(err, &missing) || errors.As(err, &allocationMissing) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "move proposal or allocation was not found")
		return
	}
	var scheduleConflict d.ErrScheduleRevisionConflict
	var allocationConflict d.ErrAllocationRevisionConflict
	var locked d.ErrAllocationLocked
	var notFeasible d.ErrProposalNotFeasible
	var constraintConflict d.ErrAllocationConflict
	if errors.As(err, &scheduleConflict) || errors.As(err, &allocationConflict) || errors.As(err, &locked) || errors.As(err, &notFeasible) || errors.As(err, &constraintConflict) {
		httpx.WriteError(w, http.StatusConflict, "schedule_conflict", "the schedule or allocation changed; review the current plan and preview again")
		return
	}
	var invalid d.ErrInvalidAllocation
	if errors.As(err, &invalid) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "move proposal details are invalid")
		return
	}
	httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not complete the allocation move")
}
