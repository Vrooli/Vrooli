package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
)

const GoalDecisionPath = "/api/v1/goals/decide"

func DecideAttachedGoal(o *orchestration.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var obs orchestration.AttachedGoalObservation
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if dec.Decode(&obs) != nil || dec.Decode(new(any)) != io.EOF ||
			strings.TrimSpace(obs.Objective) == "" || obs.Tools < 0 || obs.PreviousTools < 0 ||
			obs.ContextLimit < 0 || obs.OutputTokens < 0 || obs.ContextTokens < 0 || obs.Turn < 0 || (obs.Initial && obs.Turn != 0) {
			writeJSONError(w, http.StatusBadRequest, "invalid goal observation")
			return
		}
		if n := obs.MaxFollowUps; n != nil && (*n < 1 || *n > 1000) {
			writeJSONError(w, http.StatusBadRequest, "maxFollowUps must be between 1 and 1000")
			return
		}
		if n := obs.CompactPercent; n != nil && (*n < 1 || *n > 100) {
			writeJSONError(w, http.StatusBadRequest, "compactPercent must be between 1 and 100")
			return
		}
		switch obs.Harness {
		case "", domain.RunnerTypeOpenCode, domain.RunnerTypeCodex, domain.RunnerTypeClaudeCode:
		default:
			writeJSONError(w, http.StatusBadRequest, "unsupported goal harness")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, o.DecideAttachedGoal(obs))
	}
}
