package releases

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
)

// Recover performs one exact, owner-routed recovery action. The release,
// review, candidate, destination, and deployment identities are all checked
// before the owner is called; a preview never creates an effect receipt.
func (h *Handler) Recover(w http.ResponseWriter, r *http.Request) {
	if !h.requireRecoveryAuthorization(w, r) {
		return
	}
	if h.recovery == nil {
		shared.JSONError(w, "release recovery owner is unavailable", http.StatusNotImplemented)
		return
	}
	releaseID := strings.TrimSpace(mux.Vars(r)["release_id"])
	if releaseID == "" {
		shared.JSONError(w, "release ID is required", http.StatusBadRequest)
		return
	}
	request := decodeRecovery(w, r, releaseID)
	if request == nil {
		return
	}
	release := h.recoveryRelease(w, r, releaseID)
	if release == nil {
		return
	}
	request.ProfileID = release.ProfileID
	request.Channel = release.Channel
	deploymentID := h.recoveryDestination(w, r, request, release)
	if deploymentID == "" || !h.canRecover(w, r, request) {
		return
	}
	h.recoverWithOwner(w, r, releaseID, *request, release, deploymentID)
}

func decodeRecovery(w http.ResponseWriter, r *http.Request, releaseID string) *RecoveryRequest {
	var request RecoveryRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
		shared.JSONError(w, fmt.Sprintf("decode recovery request: %v", err), http.StatusBadRequest)
		return nil
	}
	request.ReleaseID = releaseID
	request.ReviewKey = strings.TrimSpace(request.ReviewKey)
	request.CandidateID = strings.TrimSpace(request.CandidateID)
	request.DestinationRevisionID = strings.TrimSpace(request.DestinationRevisionID)
	request.Action = strings.TrimSpace(request.Action)
	request.PreviewRef = strings.TrimSpace(request.PreviewRef)
	if request.ReviewKey == "" || request.CandidateID == "" || request.DestinationRevisionID == "" || request.Action == "" {
		shared.JSONError(w, "review_key, candidate_id, destination_revision_id, and action are required", http.StatusPreconditionFailed)
		return nil
	}
	if !request.DryRun && strings.TrimSpace(request.Confirmation) == "" {
		shared.JSONError(w, "recovery execution requires explicit confirmation", http.StatusPreconditionFailed)
		return nil
	}
	return &request
}

func (h *Handler) recoveryRelease(w http.ResponseWriter, r *http.Request, releaseID string) *Release {
	release, err := h.repo.Get(r.Context(), releaseID)
	if err != nil || release == nil {
		shared.JSONError(w, "release was not found", http.StatusNotFound)
		return nil
	}
	if receipts, ok := h.repo.(PublicationReceiptRepository); ok {
		release.PublicationReceipts, err = receipts.ListPublicationReceipts(r.Context(), releaseID)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list publication receipts: %v", err), http.StatusInternalServerError)
			return nil
		}
	}
	if receipts, ok := h.repo.(RecoveryReceiptRepository); ok {
		release.RecoveryReceipts, err = receipts.ListRecoveryReceipts(r.Context(), releaseID)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list recovery receipts: %v", err), http.StatusInternalServerError)
			return nil
		}
	}
	return release
}

func (h *Handler) recoveryDestination(w http.ResponseWriter, r *http.Request, request *RecoveryRequest, release *Release) string {
	if h.identity == nil {
		shared.JSONError(w, "release recovery identity store is unavailable", http.StatusServiceUnavailable)
		return ""
	}
	destination, destinationErr := h.identity.GetDestinationRevision(r.Context(), request.DestinationRevisionID)
	if destinationErr != nil || destination == nil || destination.ID != request.DestinationRevisionID {
		shared.JSONError(w, "recovery destination revision is not currently registered", http.StatusPreconditionFailed)
		return ""
	}
	if strings.EqualFold(destination.Revision.Kind, "cloud") && !request.DryRun && request.PreviewRef == "" && (request.Action == "rollback" || request.Action == "forward_repair") {
		shared.JSONError(w, "cloud recovery requires the owner reference from a matching preview", http.StatusPreconditionFailed)
		return ""
	}
	return resolveRecoveryDeployment(w, request, release, destination)
}

func resolveRecoveryDeployment(w http.ResponseWriter, request *RecoveryRequest, release *Release, destination *DestinationRevisionRecord) string {
	recoveryDeploymentID := strings.TrimSpace(release.DeploymentID)
	if recoveryDeploymentID == "" && strings.EqualFold(destination.Revision.Kind, "lpbs") {
		recoveryDeploymentID = strings.TrimSpace(destination.Revision.DestinationID)
	}
	if release.ReadinessReviewKey != request.ReviewKey || release.CandidateID != request.CandidateID || release.DestinationRevisionID != request.DestinationRevisionID || recoveryDeploymentID == "" {
		shared.JSONError(w, "recovery identity does not match the durable release", http.StatusPreconditionFailed)
		return ""
	}
	if !strings.EqualFold(destination.Revision.Kind, "lpbs") && request.Action != "halt" && !hasCloudBundleIdentity(release) {
		shared.JSONError(w, "cloud recovery requires a durable published bundle identity", http.StatusPreconditionFailed)
		return ""
	}
	return recoveryDeploymentID
}

func (h *Handler) canRecover(w http.ResponseWriter, r *http.Request, request *RecoveryRequest) bool {
	review, err := h.identity.GetReview(r.Context(), request.ReviewKey)
	if err != nil || review == nil || review.Status != "approved" && review.Status != "promoted" || review.Binding.CandidateID != request.CandidateID || review.Binding.DestinationRevisionID != request.DestinationRevisionID {
		shared.JSONError(w, "recovery review binding is not currently authorized", http.StatusPreconditionFailed)
		return false
	}
	return request.DryRun || h.authorizeRecoveryExecution(w, r)
}

func (h *Handler) authorizeRecoveryExecution(w http.ResponseWriter, r *http.Request) bool {
	authorize := h.recoveryAuthorize
	if authorize == nil {
		authorize = h.authorize
	}
	if authorize == nil {
		shared.JSONError(w, "release recovery authorization is not configured", http.StatusUnauthorized)
		return false
	}
	if err := authorize(r.Context()); err != nil {
		status, message := authorizationFailure(r.Context(), "verified release recovery operator identity required", "deployment-manager destructive capability required")
		shared.JSONError(w, message, status)
		return false
	}
	return true
}

func (h *Handler) recoverWithOwner(w http.ResponseWriter, r *http.Request, releaseID string, request RecoveryRequest, release *Release, recoveryDeploymentID string) {
	receipt, err := h.recovery.Recover(r.Context(), &request, recoveryDeploymentID, recoveryExpectedBundleSHA(release))
	if err != nil {
		shared.JSONError(w, fmt.Sprintf("owner recovery failed: %v", err), http.StatusConflict)
		return
	}
	if !request.matchesReceipt(receipt, releaseID, recoveryDeploymentID) {
		shared.JSONError(w, "owner recovery returned an incomplete or mismatched receipt", http.StatusConflict)
		return
	}
	if !request.DryRun && !h.recordRecovery(w, r, releaseID, receipt) {
		return
	}
	shared.JSONOK(w, map[string]interface{}{"receipt": receipt, "release_id": releaseID, "dry_run": request.DryRun})
}

func (request RecoveryRequest) matchesReceipt(receipt *RecoveryReceipt, releaseID, recoveryDeploymentID string) bool {
	if receipt == nil || receipt.DryRun != request.DryRun {
		return false
	}
	if request.DryRun {
		if receipt.Outcome != "preview" {
			return false
		}
	} else if !receipt.Valid() || request.PreviewRef != receipt.PreviewRef {
		return false
	}
	return receipt.ReleaseID == releaseID &&
		receipt.CandidateID == request.CandidateID &&
		receipt.DestinationRevisionID == request.DestinationRevisionID &&
		receipt.DeploymentID == recoveryDeploymentID &&
		receipt.Action == request.Action
}

func (h *Handler) recordRecovery(w http.ResponseWriter, r *http.Request, releaseID string, receipt *RecoveryReceipt) bool {
	store, ok := h.repo.(RecoveryReceiptRepository)
	if !ok {
		shared.JSONError(w, "release recovery receipt store is unavailable", http.StatusServiceUnavailable)
		return false
	}
	if err := store.RecordRecoveryReceipt(r.Context(), *receipt); err != nil {
		if statusErr := h.repo.UpdateStatus(context.WithoutCancel(r.Context()), releaseID, StatusAmbiguous); statusErr != nil && h.log != nil {
			h.log("error", map[string]interface{}{"msg": "could not persist ambiguous recovery status", "release_id": releaseID, "error": statusErr.Error()})
		}
		shared.JSONError(w, fmt.Sprintf("persist recovery receipt: %v", err), http.StatusServiceUnavailable)
		return false
	}
	if h.durable {
		if err := h.repo.UpdateOperation(context.WithoutCancel(r.Context()), operationIDForRelease(releaseID), OperationComplete, "recover", "owner recovery receipt recorded"); err != nil {
			shared.JSONError(w, fmt.Sprintf("complete recovery operation: %v", err), http.StatusServiceUnavailable)
			return false
		}
	}
	return true
}

// recoveryExpectedBundleSHA resolves the owner identity from durable effect
// evidence. Cloud artifact bundles are recorded in publication receipts and
// later recovery receipts; the release's reviewed artifact digest is only a
// fallback for legacy or non-cloud releases.
func recoveryExpectedBundleSHA(release *Release) string {
	if release == nil {
		return ""
	}
	for i := len(release.RecoveryReceipts) - 1; i >= 0; i-- {
		receipt := release.RecoveryReceipts[i]
		if receipt.DeploymentID == release.DeploymentID && strings.TrimSpace(receipt.BundleSHA256) != "" {
			return receipt.BundleSHA256
		}
	}
	for i := len(release.PublicationReceipts) - 1; i >= 0; i-- {
		receipt := release.PublicationReceipts[i]
		if (strings.HasPrefix(receipt.TargetID, "cloud:") || receipt.Producer == "scenario-to-cloud") && strings.TrimSpace(receipt.ArtifactDigest) != "" {
			return receipt.ArtifactDigest
		}
	}
	return release.ArtifactDigest
}

func hasCloudBundleIdentity(release *Release) bool {
	if release == nil {
		return false
	}
	for _, receipt := range release.PublicationReceipts {
		if receipt.TrustedPublication() && matchesReleasePublication(release, receipt) && (strings.HasPrefix(receipt.TargetID, "cloud:") || receipt.Producer == "scenario-to-cloud") && strings.TrimSpace(receipt.ArtifactDigest) != "" {
			return true
		}
	}
	return false
}
