package validation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	core "github.com/vrooli/api-core/validationrun"
	scenariov1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

const maxPhaseEvidenceRequestBytes = 8 << 10

var phaseEvidenceScenarioSlug = regexp.MustCompile(`^[a-z0-9]+(?:[-_][a-z0-9]+)*$`)

type phaseEvidenceRequest struct {
	Query    string `json:"query"`
	Scenario string `json:"scenario"`
	Limit    int    `json:"limit"`
}

type phaseEvidenceResponse struct {
	Query             string                     `json:"query"`
	Scenario          string                     `json:"scenario"`
	Scope             string                     `json:"scope"`
	Source            string                     `json:"source"`
	Basis             string                     `json:"basis"`
	CurrentTestHealth string                     `json:"currentTestHealth"`
	Results           []phaseEvidenceResult      `json:"results"`
	Degradations      []phaseEvidenceDegradation `json:"degradations"`
}

type phaseEvidenceResult struct {
	ID          string                 `json:"id"`
	Title       string                 `json:"title"`
	Snippet     string                 `json:"snippet"`
	Path        string                 `json:"path"`
	Score       float64                `json:"score"`
	Scenario    string                 `json:"scenario"`
	RunID       string                 `json:"runId"`
	RunState    string                 `json:"runState"`
	Phase       string                 `json:"phase"`
	PhaseStatus string                 `json:"phaseStatus"`
	CreatedAt   string                 `json:"createdAt"`
	CompletedAt string                 `json:"completedAt,omitempty"`
	SpecVersion string                 `json:"specVersion"`
	Freshness   phaseEvidenceFreshness `json:"freshness"`
	Findings    []phaseEvidenceFinding `json:"findings"`
	Source      string                 `json:"source"`
	Basis       string                 `json:"basis"`
}

type phaseEvidenceFreshness struct {
	State  string                  `json:"state"`
	Reason string                  `json:"reason"`
	Scopes []phaseEvidenceIdentity `json:"scopes"`
}

type phaseEvidenceIdentity struct {
	Scope            string `json:"scope"`
	State            string `json:"state"`
	CapturedIdentity string `json:"capturedIdentity,omitempty"`
	CurrentIdentity  string `json:"currentIdentity,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

type phaseEvidenceFinding struct {
	Code        string                      `json:"code"`
	Severity    string                      `json:"severity"`
	Red         bool                        `json:"red"`
	Title       string                      `json:"title"`
	Message     string                      `json:"message"`
	Location    string                      `json:"location"`
	Remediation string                      `json:"remediation"`
	Evidence    []phaseEvidenceFindingProof `json:"evidence"`
}

type phaseEvidenceFindingProof struct {
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	Locator string `json:"locator"`
}

type phaseEvidenceDegradation struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// SearchScenarioPhaseEvidence returns only the latest durable validation run
// for one named scenario. Persisted findings remain visible with explicit
// freshness, but stale or absent identity evidence is never called current.
func (h *connectHandler) SearchScenarioPhaseEvidence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPhaseEvidenceRequestBytes))
	decoder.DisallowUnknownFields()
	var request phaseEvidenceRequest
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	request.Query, request.Scenario = strings.TrimSpace(request.Query), strings.TrimSpace(request.Scenario)
	if request.Query == "" || len(request.Query) > 512 {
		http.Error(w, "query is required and must be at most 512 characters", http.StatusBadRequest)
		return
	}
	if !phaseEvidenceScenarioSlug.MatchString(request.Scenario) {
		http.Error(w, "scenario must be one exact scenario slug", http.StatusBadRequest)
		return
	}
	limit := request.Limit
	if limit == 0 {
		limit = 5
	}
	if limit < 1 || limit > 10 {
		http.Error(w, "limit must be between 1 and 10", http.StatusBadRequest)
		return
	}
	response := phaseEvidenceResponse{Query: request.Query, Scenario: request.Scenario, Scope: "scenario:" + request.Scenario, Source: "workflow-health.validation_runs.terminal_result.assessment", Basis: "latest durable provider-owned validation run; findings are historical unless source identity is current", CurrentTestHealth: "UNKNOWN", Results: []phaseEvidenceResult{}, Degradations: []phaseEvidenceDegradation{}}
	if h.deps.Ledger.DB == nil {
		response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"run_ledger_unavailable", "durable Workflow Health validation ledger is unavailable"})
		writePhaseEvidenceJSON(w, response)
		return
	}
	record, err := h.deps.Ledger.LatestForScenario(r.Context(), request.Scenario)
	if err != nil {
		if core.IsCode(err, core.ErrorNotFound) {
			response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"no_validation_run", "no durable Workflow Health validation run exists for this scenario"})
			writePhaseEvidenceJSON(w, response)
			return
		}
		response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"run_ledger_read_failed", "durable validation state could not be read"})
		writePhaseEvidenceJSON(w, response)
		return
	}
	if !record.Run.State.Terminal() {
		response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"latest_run_not_terminal", "the latest accepted run is queued or running; no older run is substituted"})
		writePhaseEvidenceJSON(w, response)
		return
	}
	run := runProto(record)
	refreshCtx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	run = h.currentEvidence(refreshCtx, run)
	result := phaseEvidenceResultFromRun(run, response.Source, response.Basis, request.Query, limit)
	if result.Phase == "" {
		result.Freshness.State = "UNKNOWN"
		result.Freshness.Reason = "terminal assessment has no phase label"
		response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"phase_unknown", "terminal run did not include an assessment phase"})
	}
	if result.Freshness.State != "CURRENT" {
		response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"source_freshness_" + strings.ToLower(result.Freshness.State), result.Freshness.Reason})
	}
	result.Score = phaseEvidenceScore(request.Query, result)
	if result.Score > 0 {
		response.Results = append(response.Results, result)
	}
	if len(response.Results) == 0 {
		response.Degradations = append(response.Degradations, phaseEvidenceDegradation{"no_query_match", "no current or historical phase/finding evidence matched the query"})
	}
	writePhaseEvidenceJSON(w, response)
}

func phaseEvidenceResultFromRun(run *scenariov1.ValidationRun, source, basis, query string, limit int) phaseEvidenceResult {
	createdAt := ""
	if run.GetCreatedAt() != nil {
		createdAt = run.GetCreatedAt().AsTime().UTC().Format(time.RFC3339Nano)
	}
	result := phaseEvidenceResult{ID: "workflow-health:phase-evidence:" + run.GetScenario(), Title: run.GetScenario() + " Workflow Health validation phase", Path: "scenarios/" + run.GetScenario(), Scenario: run.GetScenario(), RunID: run.GetRunId(), RunState: strings.TrimPrefix(strings.ToLower(run.GetState().String()), "validation_run_state_"), CreatedAt: createdAt, Source: source, Basis: basis, Freshness: phaseEvidenceFreshness{State: "UNKNOWN", Reason: "run has no source-identity freshness receipt", Scopes: []phaseEvidenceIdentity{}}, Findings: []phaseEvidenceFinding{}}
	terminal := run.GetTerminalResult()
	if terminal == nil {
		result.Snippet = "Latest durable run is terminal without a terminal validation response."
		return result
	}
	result.PhaseStatus = terminal.GetStatus().String()
	assessment := terminal.GetAssessment()
	if assessment != nil {
		result.Phase, result.SpecVersion = assessment.GetPhase(), assessment.GetVersion()
		for _, item := range assessment.GetFindings() {
			finding := phaseEvidenceFinding{Code: item.GetCode(), Severity: item.GetSeverity(), Red: strings.EqualFold(item.GetSeverity(), "ERROR"), Title: item.GetTitle(), Message: item.GetMessage(), Location: item.GetLocation(), Remediation: item.GetRemediation(), Evidence: []phaseEvidenceFindingProof{}}
			for i, proof := range item.GetEvidence() {
				if i >= 5 {
					break
				}
				finding.Evidence = append(finding.Evidence, phaseEvidenceFindingProof{Kind: proof.GetKind(), Summary: proof.GetSummary(), Locator: proof.GetLocator()})
			}
			result.Findings = append(result.Findings, finding)
		}
		sort.SliceStable(result.Findings, func(i, j int) bool {
			return phaseEvidenceTextScore(query, findingText(result.Findings[i])) > phaseEvidenceTextScore(query, findingText(result.Findings[j]))
		})
		if len(result.Findings) > limit {
			result.Findings = result.Findings[:limit]
		}
	}
	if completed := run.GetCompletedAt(); completed != nil && !completed.AsTime().IsZero() {
		result.CompletedAt = completed.AsTime().UTC().Format(time.RFC3339Nano)
	}
	result.Freshness = phaseEvidenceFreshnessFromRun(run)
	if result.CompletedAt == "" && result.Freshness.State == "CURRENT" {
		result.Freshness.State = "UNKNOWN"
		result.Freshness.Reason = "terminal record has no completed time; currentness cannot be established"
	}
	result.Snippet = phaseEvidenceSnippet(result)
	return result
}

func phaseEvidenceFreshnessFromRun(run *scenariov1.ValidationRun) phaseEvidenceFreshness {
	freshness := phaseEvidenceFreshness{State: "UNKNOWN", Reason: "run has no source-identity freshness receipt", Scopes: []phaseEvidenceIdentity{}}
	native := run.GetTerminalResult().GetNativeDetail()
	if native == nil {
		return freshness
	}
	var detail structpb.Struct
	if native.UnmarshalTo(&detail) != nil {
		freshness.Reason = "terminal native evidence could not be decoded"
		return freshness
	}
	current, ok := detail.AsMap()["current_evidence"].(map[string]any)
	if !ok {
		freshness.Reason = "historical run did not retain current_evidence identities"
		return freshness
	}
	rows, _ := current["scopes"].([]any)
	if len(rows) == 0 {
		freshness.Reason = "run contains no qualified source identity scopes"
		return freshness
	}
	allCurrent, anyStale, anyUnknown := true, false, false
	for _, value := range rows {
		row, _ := value.(map[string]any)
		if row == nil {
			allCurrent = false
			anyUnknown = true
			continue
		}
		scope := phaseEvidenceIdentity{Scope: strings.TrimSpace(mapString(row, "scope")), State: strings.ToUpper(strings.TrimSpace(mapString(row, "state"))), CapturedIdentity: strings.TrimSpace(mapString(row, "captured_identity")), CurrentIdentity: strings.TrimSpace(mapString(row, "current_identity")), Reason: strings.TrimSpace(mapString(row, "reason"))}
		identityMismatch := scope.CapturedIdentity != "" && scope.CurrentIdentity != "" && scope.CapturedIdentity != scope.CurrentIdentity
		if scope.State == "STALE" || identityMismatch {
			anyStale = true
		}
		qualified := scope.Scope != "" && scope.State == "CURRENT" && scope.CapturedIdentity != "" && scope.CurrentIdentity != "" && scope.CapturedIdentity == scope.CurrentIdentity
		if !qualified {
			allCurrent = false
			if scope.State != "STALE" && !identityMismatch {
				anyUnknown = true
			}
		}
		freshness.Scopes = append(freshness.Scopes, scope)
	}
	switch {
	case anyStale:
		freshness.State, freshness.Reason = "STALE", "one or more captured source identities changed after the validation run"
	case allCurrent && !anyUnknown:
		freshness.State, freshness.Reason = "CURRENT", "all captured source identities match the current owner identities"
	default:
		freshness.State, freshness.Reason = "UNKNOWN", "one or more source identity scopes are missing or unqualified"
	}
	return freshness
}

func phaseEvidenceSnippet(result phaseEvidenceResult) string {
	parts := []string{"durable phase", result.Phase, "phase status", result.PhaseStatus, "run state", result.RunState, "freshness", result.Freshness.State}
	for _, finding := range result.Findings {
		parts = append(parts, finding.Code, finding.Severity, finding.Title, finding.Message, finding.Location)
	}
	return strings.Join(parts, " ")
}

func phaseEvidenceScore(query string, result phaseEvidenceResult) float64 {
	return phaseEvidenceTextScore(query, result.Snippet+" "+result.Scenario+" "+result.Phase+" "+result.PhaseStatus)
}

func phaseEvidenceTextScore(query, haystack string) float64 {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return 0
	}
	haystack = strings.ToLower(haystack)
	hits := 0
	for _, term := range terms {
		if len(term) > 1 && strings.Contains(haystack, term) {
			hits++
		}
	}
	return float64(hits) / float64(len(terms))
}

func findingText(finding phaseEvidenceFinding) string {
	return strings.Join([]string{finding.Code, finding.Severity, finding.Title, finding.Message, finding.Location, finding.Remediation}, " ")
}

func mapString(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

func writePhaseEvidenceJSON(w http.ResponseWriter, response phaseEvidenceResponse) {
	if response.Results == nil {
		response.Results = []phaseEvidenceResult{}
	}
	if response.Degradations == nil {
		response.Degradations = []phaseEvidenceDegradation{}
	}
	sort.Slice(response.Results, func(i, j int) bool { return response.Results[i].Score > response.Results[j].Score })
	_ = json.NewEncoder(w).Encode(response)
}
