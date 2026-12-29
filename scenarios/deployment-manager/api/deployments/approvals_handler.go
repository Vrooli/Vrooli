package deployments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	ledger "deployment-manager/internal/evidence"
	"github.com/gorilla/mux"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// ApprovalsHandler handles HTTP endpoints for deployment approval gating.
type ApprovalsHandler struct {
	repo  ApprovalsRepository
	log   func(string, map[string]interface{})
	actor func(context.Context) (string, error)
}

// NewApprovalsHandler creates a new approvals handler.
func NewApprovalsHandler(repo ApprovalsRepository, log func(string, map[string]interface{})) *ApprovalsHandler {
	return &ApprovalsHandler{repo: repo, log: log}
}

// WithActorResolver binds approval attribution to the verified caller. The
// request reviewer field remains a display hint and cannot authorize a
// decision when the production boundary is configured.
func (h *ApprovalsHandler) WithActorResolver(resolve func(context.Context) (string, error)) *ApprovalsHandler {
	h.actor = resolve
	return h
}

// Create handles POST /api/v1/profiles/{id}/approvals
func (h *ApprovalsHandler) Create(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]

	var req CreateApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid JSON: %v"}`, err), http.StatusBadRequest)
		return
	}

	if req.GitCommitHash == "" {
		http.Error(w, `{"error":"git_commit_hash is required"}`, http.StatusBadRequest)
		return
	}
	if req.Platform == "" {
		http.Error(w, `{"error":"platform is required"}`, http.StatusBadRequest)
		return
	}

	approval := &DeploymentApproval{
		ID:            generateApprovalID(),
		ProfileID:     profileID,
		GitCommitHash: req.GitCommitHash,
		Platform:      req.Platform,
		Status:        ApprovalStatusPending,
		ValidationID:  req.ValidationID,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	if err := h.repo.Create(r.Context(), approval); err != nil {
		h.log("failed to create approval", map[string]interface{}{"error": err.Error()})
		http.Error(w, fmt.Sprintf(`{"error":"failed to create approval: %v"}`, err), http.StatusInternalServerError)
		return
	}

	h.log("approval created", map[string]interface{}{
		"approval_id": approval.ID,
		"profile_id":  profileID,
		"platform":    req.Platform,
		"commit":      req.GitCommitHash,
	})

	writeJSON(w, http.StatusCreated, approval)
}

// ListByProfile handles GET /api/v1/profiles/{id}/approvals
func (h *ApprovalsHandler) ListByProfile(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]
	commit := r.URL.Query().Get("commit")

	var (
		approvals []*DeploymentApproval
		err       error
	)

	if commit != "" {
		approvals, err = h.repo.ListByCommit(r.Context(), profileID, commit)
	} else {
		approvals, err = h.repo.ListByProfile(r.Context(), profileID, 50)
	}

	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	if approvals == nil {
		approvals = []*DeploymentApproval{}
	}

	writeJSON(w, http.StatusOK, approvals)
}

// Get handles GET /api/v1/approvals/{id}
func (h *ApprovalsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	approval, err := h.repo.Get(r.Context(), id)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, approval)
}

// Decide handles POST /api/v1/approvals/{id}/decide
func (h *ApprovalsHandler) Decide(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]

	var req ApprovalDecisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid JSON: %v"}`, err), http.StatusBadRequest)
		return
	}

	if req.Decision != ApprovalStatusApproved && req.Decision != ApprovalStatusRejected {
		http.Error(w, `{"error":"decision must be 'approved' or 'rejected'"}`, http.StatusBadRequest)
		return
	}
	reviewer := req.Reviewer
	if h.actor != nil {
		resolved, err := h.actor(r.Context())
		if err != nil || resolved == "" {
			http.Error(w, `{"error":"verified reviewer identity is required"}`, http.StatusForbidden)
			return
		}
		reviewer = resolved
	}
	if reviewer == "" {
		http.Error(w, `{"error":"reviewer is required"}`, http.StatusBadRequest)
		return
	}

	if err := h.repo.UpdateDecision(r.Context(), id, req.Decision, reviewer, req.Notes); err != nil {
		if errors.Is(err, ErrApprovalChanged) {
			http.Error(w, `{"error":"This approval changed. Refresh before deciding."}`, http.StatusConflict)
			return
		}
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	h.log("approval decided", map[string]interface{}{
		"approval_id": id,
		"decision":    req.Decision,
		"reviewer":    reviewer,
	})

	// Return the updated approval
	approval, err := h.repo.Get(r.Context(), id)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, approval)
}

// CheckReleaseGate handles GET /api/v1/profiles/{id}/release-gate?commit={hash}
func (h *ApprovalsHandler) CheckReleaseGate(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]
	commit := r.URL.Query().Get("commit")

	if commit == "" {
		http.Error(w, `{"error":"commit query parameter is required"}`, http.StatusBadRequest)
		return
	}

	gate, err := h.repo.CheckReleaseGate(r.Context(), profileID, commit)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, gate)
}

// SetRequiredPlatforms handles PUT /api/v1/profiles/{id}/required-platforms
func (h *ApprovalsHandler) SetRequiredPlatforms(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]

	var req SetRequiredPlatformsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid JSON: %v"}`, err), http.StatusBadRequest)
		return
	}

	if err := h.repo.SetRequiredPlatforms(r.Context(), profileID, req.Platforms); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	h.log("required platforms set", map[string]interface{}{
		"profile_id": profileID,
		"platforms":  req.Platforms,
	})

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"profile_id": profileID,
		"platforms":  req.Platforms,
	})
}

// GetRequiredPlatforms handles GET /api/v1/profiles/{id}/required-platforms
func (h *ApprovalsHandler) GetRequiredPlatforms(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]

	platforms, err := h.repo.GetRequiredPlatforms(r.Context(), profileID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	if platforms == nil {
		platforms = []string{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"profile_id": profileID,
		"platforms":  platforms,
	})
}

// SetRequiredTargets configures the exact target set whose evidence must pass
// before a release can be approved.
func (h *ApprovalsHandler) SetRequiredTargets(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]
	var req SetRequiredTargetsRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid JSON: %v"}`, err), http.StatusBadRequest)
		return
	}
	if req.ProfileID != profileID || !desktopRequirements(req.Targets) {
		http.Error(w, `{"error":"provide one exact desktop installer and its installation scopes"}`, http.StatusBadRequest)
		return
	}
	if err := h.repo.SetRequiredTargets(r.Context(), profileID, req.Targets); err != nil {
		if errors.Is(err, errTargetReduction) {
			http.Error(w, `{"error":"existing desktop requirements must be preserved"}`, http.StatusConflict)
			return
		}
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"profile_id": profileID, "targets": req.Targets})
}

func desktopRequirements(targets []RequiredTarget) bool {
	if len(targets) < 1 || len(targets) > 2 {
		return false
	}
	first := targets[0]
	pack, err := ramp.DesktopRelease(first.DeliveryTargetID, first.Format)
	if err != nil || pack.Format == "tar.gz" {
		return false
	}
	var scopes []string
	for _, target := range targets {
		if target.Ramp != ledger.DesktopRamp || target.Validate() != nil || target.DeliveryTargetID != pack.ID || target.Format != pack.Format {
			return false
		}
		if target.InstallationScope != "" {
			scopes = append(scopes, target.InstallationScope)
		}
	}
	_, err = ramp.CanonicalInstallationScopes(pack.OS, scopes)
	return err == nil && (pack.OS == "windows" || len(targets) == 1)
}

func (h *ApprovalsHandler) GetRequiredTargets(w http.ResponseWriter, r *http.Request) {
	profileID := mux.Vars(r)["id"]
	targets, err := h.repo.GetRequiredTargets(r.Context(), profileID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}
	if targets == nil {
		targets = []RequiredTarget{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"profile_id": profileID, "targets": targets})
}

// writeJSON sends a JSON response.
func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// generateApprovalID creates a unique approval ID.
func generateApprovalID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("approval-%s", hex.EncodeToString(b))
}
