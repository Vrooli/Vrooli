package deployments

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"deployment-manager/profiles"

	"github.com/gorilla/mux"
)

const androidTemporaryJourney = "android-scenario-app-temporary-test-v1"

var fullGitCommitPattern = regexp.MustCompile(`^(?:[0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)

type AndroidRamp interface {
	Start(context.Context, AndroidValidationRequest) (*AndroidValidationResult, error)
	Status(context.Context, string) (*AndroidValidationResult, error)
}

type AndroidValidationRequest struct {
	ProfileID     string `json:"profile_id"`
	GitCommitHash string `json:"git_commit_hash"`
	ArtifactRef   string `json:"artifact_ref"`
	TargetID      string `json:"target_id,omitempty"`
	Scenario      string `json:"-"`
}

type AndroidValidationResult struct {
	RunID          string         `json:"run_id"`
	State          string         `json:"state"`
	ProfileID      string         `json:"profile_id"`
	GitCommitHash  string         `json:"git_commit_hash"`
	MatrixID       string         `json:"matrix_id"`
	Scenario       string         `json:"scenario"`
	ArtifactRef    string         `json:"artifact_ref"`
	ArtifactDigest string         `json:"artifact_digest"`
	TargetID       string         `json:"target_id"`
	TargetName     string         `json:"target_name"`
	GatePassed     bool           `json:"gate_passed"`
	ReleaseReport  map[string]any `json:"release_report"`
	Run            map[string]any `json:"validation_run"`
}

// AndroidValidationHandler is a deployment-manager operation that delegates
// artifact verification, device selection, installation, journey execution,
// and evidence reporting to scenario-to-android.
type AndroidValidationHandler struct {
	profiles      profiles.Repository
	ramp          AndroidRamp
	authorize     func(context.Context) error
	authorizeRead func(context.Context) error
}

func NewAndroidValidationHandler(repository profiles.Repository, ramp AndroidRamp, authorize, authorizeRead func(context.Context) error) *AndroidValidationHandler {
	return &AndroidValidationHandler{profiles: repository, ramp: ramp, authorize: authorize, authorizeRead: authorizeRead}
}

func allowAndroidRequest(w http.ResponseWriter, r *http.Request, method string, authorize func(context.Context) error) bool {
	if r.Method != method {
		w.Header().Set("Allow", method)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return false
	}
	if authorize != nil {
		if err := authorize(r.Context()); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return false
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return true
}

func decodeAndroidRequest(w http.ResponseWriter, r *http.Request) (AndroidValidationRequest, bool) {
	var request AndroidValidationRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid Android validation request: " + err.Error()})
		return request, false
	}
	if decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected one Android validation request"})
		return request, false
	}
	request.ProfileID = strings.TrimSpace(request.ProfileID)
	request.GitCommitHash = strings.TrimSpace(request.GitCommitHash)
	request.ArtifactRef = strings.TrimSpace(request.ArtifactRef)
	request.TargetID = strings.TrimSpace(request.TargetID)
	if request.ProfileID == "" || request.GitCommitHash == "" || request.ArtifactRef == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "profile_id, git_commit_hash, and artifact_ref are required"})
		return request, false
	}
	if !fullGitCommitPattern.MatchString(request.GitCommitHash) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "git_commit_hash must be a full 40- or 64-character hexadecimal commit"})
		return request, false
	}
	return request, true
}

func (v *AndroidValidationResult) matches(request AndroidValidationRequest) bool {
	return v != nil && matrixRunID.MatchString(v.RunID) && v.ArtifactRef == request.ArtifactRef && v.Scenario == request.Scenario && v.ProfileID == request.ProfileID && v.GitCommitHash == request.GitCommitHash
}

func (h *AndroidValidationHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !allowAndroidRequest(w, r, http.MethodPost, h.authorize) {
		return
	}
	request, ok := decodeAndroidRequest(w, r)
	if !ok {
		return
	}
	if h.profiles == nil || h.ramp == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Android validation owner is unavailable"})
		return
	}
	profile, err := h.profiles.Get(r.Context(), request.ProfileID)
	if err != nil || profile == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "deployment profile not found"})
		return
	}
	request.Scenario = strings.TrimSpace(profile.Scenario)
	result, err := h.ramp.Start(r.Context(), request)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if !result.matches(request) {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "scenario-to-android returned an incomplete or mismatched validation identity"})
		return
	}

	writeJSON(w, http.StatusAccepted, androidStatus{AndroidValidationResult: result})
}

func (h *AndroidValidationHandler) Status(w http.ResponseWriter, r *http.Request) {
	if !allowAndroidRequest(w, r, http.MethodGet, h.authorizeRead) {
		return
	}
	if h.ramp == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Android validation owner is unavailable"})
		return
	}
	runID := strings.TrimSpace(mux.Vars(r)["run_id"])
	if !matrixRunID.MatchString(runID) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid run_id is required"})
		return
	}
	result, err := h.ramp.Status(r.Context(), runID)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if result == nil || result.RunID != runID || result.ProfileID == "" || result.GitCommitHash == "" || result.ArtifactRef == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "scenario-to-android returned incomplete run identity"})
		return
	}
	writeAndroidStatus(w, result)
}

// A terminal matrix can still be waiting for Deployment Manager to record
// its receipt. The producer serializes an unset time.Time as year one.
type androidStatus struct {
	*AndroidValidationResult
	ReceiptConfirmed bool `json:"receipt_confirmed"`
}

func writeAndroidStatus(w http.ResponseWriter, result *AndroidValidationResult) {
	if result.State != "completed" && result.State != "failed" && result.State != "cancelled" {
		writeJSON(w, http.StatusAccepted, androidStatus{AndroidValidationResult: result})
		return
	}
	reportError, _ := result.ReleaseReport["error"].(string)
	if strings.TrimSpace(reportError) != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "scenario-to-android completed without a confirmed deployment-manager evidence receipt", "validation": result})
		return
	}

	stamp, _ := result.ReleaseReport["reported_at"].(string)
	reported, err := time.Parse(time.RFC3339, stamp)
	if err != nil || reported.IsZero() {
		writeJSON(w, http.StatusAccepted, androidStatus{AndroidValidationResult: result})
		return
	}
	writeJSON(w, http.StatusOK, androidStatus{AndroidValidationResult: result, ReceiptConfirmed: true})
}
