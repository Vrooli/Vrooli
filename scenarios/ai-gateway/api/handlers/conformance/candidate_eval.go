package conformance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	internalconformance "ai-gateway/internal/conformance"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
)

const candidateEvalPath = "/api/v1/model-eval/candidates"

// CandidateEvalRequest and response mirror the Agent Manager wire contract.
// Gateway carries bound identity/evidence; Agent Manager owns its validation,
// readiness semantics, dispatch and durable receipt.
type CandidateEvalRequest struct {
	SchemaVersion          string            `json:"schema_version"`
	RunID                  string            `json:"run_id"`
	EvaluationID           string            `json:"evaluation_id"`
	SuiteID                string            `json:"suite_id"`
	CaseIDs                []string          `json:"case_ids"`
	CaseSetSHA256          string            `json:"case_set_sha256"`
	AcquisitionID          string            `json:"acquisition_receipt_id"`
	Artifacts              map[string]string `json:"candidate_artifact_sha256"`
	GatewayReadiness       json.RawMessage   `json:"gateway_readiness,omitempty"`
	GatewayReadinessSHA256 string            `json:"gateway_readiness_sha256,omitempty"`
}

type CandidateEvalResponse struct {
	State           string          `json:"state"`
	Receipt         json.RawMessage `json:"receipt,omitempty"`
	Readiness       json.RawMessage `json:"readiness,omitempty"`
	ReadinessSHA256 string          `json:"readiness_sha256,omitempty"`
}

type CandidateEvalForwarder interface {
	ForwardCandidateEval(context.Context, CandidateEvalRequest) (CandidateEvalResponse, int, error)
}

type DiscoveredCandidateEvalForwarder struct {
	Client     *http.Client
	ResolveURL func(context.Context) (string, error)
}

func (f *DiscoveredCandidateEvalForwarder) ForwardCandidateEval(ctx context.Context, input CandidateEvalRequest) (CandidateEvalResponse, int, error) {
	if f == nil {
		return CandidateEvalResponse{}, 0, errors.New("candidate evaluation owner unavailable")
	}
	resolve := f.ResolveURL
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
		}
	}
	base, err := resolve(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return CandidateEvalResponse{}, 0, errors.New("Agent Manager candidate evaluation discovery failed")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return CandidateEvalResponse{}, 0, errors.New("candidate evaluation request encoding failed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+candidateEvalPath, bytes.NewReader(body))
	if err != nil {
		return CandidateEvalResponse{}, 0, errors.New("candidate evaluation request creation failed")
	}
	req.Header.Set("Content-Type", "application/json")
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return CandidateEvalResponse{}, 0, errors.New("Agent Manager candidate evaluation request failed")
	}
	defer resp.Body.Close()
	var result CandidateEvalResponse
	dec := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	if err := dec.Decode(&result); err != nil {
		return CandidateEvalResponse{}, resp.StatusCode, errors.New("Agent Manager candidate evaluation response invalid")
	}
	return result, resp.StatusCode, nil
}

type candidateEvalHandler struct {
	forwarder CandidateEvalForwarder
	readiness func(context.Context) (internalconformance.ModelEvalReadiness, error)
}

func (h candidateEvalHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if h.forwarder == nil {
		http.Error(w, `{"state":"unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	var input CandidateEvalRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil {
		http.Error(w, `{"state":"refused"}`, http.StatusBadRequest)
		return
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		http.Error(w, `{"state":"refused"}`, http.StatusBadRequest)
		return
	}
	if h.readiness == nil {
		http.Error(w, `{"state":"readiness_unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	readiness, readinessErr := h.readiness(r.Context())
	readinessDetail, detailErr := readinessJSONDetail(readiness)
	if detailErr != nil {
		http.Error(w, `{"state":"readiness_unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	readinessBytes, err := json.Marshal(readinessDetail)
	if err != nil {
		http.Error(w, `{"state":"readiness_unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	readinessSum := sha256.Sum256(readinessBytes)
	readinessDigest := hex.EncodeToString(readinessSum[:])
	if readinessErr != nil || !readiness.Ready || modelEvalReadinessFailed(readiness) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPreconditionFailed)
		_ = json.NewEncoder(w).Encode(CandidateEvalResponse{State: "readiness_refused", Readiness: readinessBytes, ReadinessSHA256: readinessDigest})
		return
	}
	input.GatewayReadiness = append(json.RawMessage(nil), readinessBytes...)
	input.GatewayReadinessSHA256 = readinessDigest
	result, status, err := h.forwarder.ForwardCandidateEval(r.Context(), input)
	if err != nil {
		http.Error(w, `{"state":"unavailable"}`, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if status < 200 || status >= 300 {
		w.WriteHeader(status)
	}
	result.Readiness = readinessBytes
	result.ReadinessSHA256 = readinessDigest
	_ = json.NewEncoder(w).Encode(result)
}

func registerCandidateEvalRoute(r *mux.Router, forwarder CandidateEvalForwarder, readiness func(context.Context) (internalconformance.ModelEvalReadiness, error)) {
	r.Handle(candidateEvalPath, candidateEvalHandler{forwarder: forwarder, readiness: readiness}).Methods(http.MethodPost)
}
