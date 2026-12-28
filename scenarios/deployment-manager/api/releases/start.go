package releases

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

// newReleaseID returns a hex-encoded 16-byte random string. Collisions are
// astronomically unlikely; we avoid a UUID dep just for this.
func newReleaseID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("rel-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Start handles POST /api/v1/profiles/{id}/releases/start. Validate before
// the durable transaction claims the profile and queues its operation.
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeStart(w, r) {
		return
	}
	profileID := mux.Vars(r)["id"]
	var body StartRequest
	if !h.decodeStart(w, r, &body) || !h.resolveStartDefaults(w, r, profileID, &body) {
		return
	}
	if !h.durable {
		acquired, release, err := h.repo.AcquireProfileLock(r.Context(), profileID)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("acquire profile lock: %v", err), http.StatusInternalServerError)
			return
		}
		if !acquired {
			writeReleaseInFlight(w, profileID, nil)
			return
		}
		defer release()
	}
	if h.replayStart(w, r, profileID, body) || !h.canStart(w, r, profileID, body) {
		return
	}
	h.validateAndStart(w, r, profileID, body)
}

func (h *Handler) authorizeStart(w http.ResponseWriter, r *http.Request) bool {
	principal, _ := identity.PrincipalFromContext(r.Context())
	if principal.Kind != identity.ActorAgent {
		return h.requireAuthorization(w, r)
	}
	if h.identity == nil || h.readiness == nil {
		shared.JSONError(w, "agent execution requires immutable identity and an approved readiness review", http.StatusForbidden)
		return false
	}
	return h.requireExecutionAuthorization(w, r)
}

func (h *Handler) decodeStart(w http.ResponseWriter, r *http.Request, body *StartRequest) bool {
	if h.orch == nil {
		shared.JSONError(w, "orchestrator not configured", http.StatusServiceUnavailable)
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(body); err != nil {
		shared.JSONError(w, fmt.Sprintf("invalid JSON: %v", err), http.StatusBadRequest)
		return false
	}
	body.CloudAcquireRegion = strings.ToLower(strings.TrimSpace(body.CloudAcquireRegion))
	if body.GitCommitHash == "" {
		shared.JSONError(w, "git_commit_hash is required", http.StatusBadRequest)
		return false
	}
	if body.ReleaseVersion == "" {
		shared.JSONError(w, "release_version is required", http.StatusBadRequest)
		return false
	}

	return true
}

func (h *Handler) resolveStartDefaults(w http.ResponseWriter, r *http.Request, profileID string, body *StartRequest) bool {
	if h.lpbsConfig == nil {
		shared.JSONError(w, "release configuration repository is unavailable", http.StatusServiceUnavailable)
		return false
	}
	cfg, configErr := h.lpbsConfig.Get(r.Context(), profileID)
	if configErr != nil {
		shared.JSONError(w, fmt.Sprintf("load release configuration: %v", configErr), http.StatusServiceUnavailable)
		return false
	}
	channel := body.Channel
	if channel == "" {
		if cfg != nil && cfg.DefaultChannel != "" {
			channel = cfg.DefaultChannel
		} else {
			channel = "stable"
		}
	}

	platforms := body.Platforms
	if len(platforms) == 0 {
		platforms = []string{"linux-x64", "darwin-arm64", "win-x64"}
	}
	body.Channel, body.Platforms = channel, platforms
	return true
}

func (h *Handler) replayStart(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest) bool {
	if body.IdempotencyKey == "" {
		return false
	}
	existing, err := h.repo.GetByIdempotencyKey(r.Context(), profileID, body.IdempotencyKey)
	if err != nil {
		shared.JSONError(w, fmt.Sprintf("lookup idempotent release: %v", err), http.StatusInternalServerError)
		return true
	}
	if existing == nil {
		return false
	}
	if !sameReleaseRequest(existing, body, body.Channel, body.Platforms) {
		shared.JSONError(w, "idempotency_key is already bound to a different release identity", http.StatusConflict)
		return true
	}
	response := map[string]interface{}{"release": existing, "idempotent_replay": true}
	if h.durable {
		operation, err := h.repo.GetOperation(r.Context(), operationIDForRelease(existing.ID))
		if err != nil || operation == nil || !operation.belongsTo(existing) || !sameCloudOperationRequest(operation.RequestSnapshot, body) {
			shared.JSONError(w, "idempotency_key is already bound to a different cloud quote, target, or manifest", http.StatusConflict)
			return true
		}
		response["operation_id"] = operation.ID
	}
	shared.JSONOK(w, response)
	return true
}

func (h *Handler) canStart(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest) bool {
	if err := h.validateCloudComputeRequest(r.Context(), profileID, body); err != nil {
		shared.JSONError(w, err.Error(), http.StatusPreconditionFailed)
		return false
	}
	cloudReady := h.durable && h.readiness != nil && h.identity != nil
	if body.CloudExistingDeploymentID != "" && !cloudReady {
		shared.JSONError(w, "an existing cloud deployment requires a durable operation, release identity and approved preview", http.StatusPreconditionFailed)
		return false
	}
	if body.CloudAcquireCompute && !cloudReady {
		shared.JSONError(w, "cloud acquisition requires durable release-operation storage; no acquire request was sent", http.StatusServiceUnavailable)
		return false
	}
	return !h.durable || h.profileAvailable(w, r, profileID, body)
}

// This early check avoids unnecessary owner calls. The enqueue transaction
// checks again after validation, when another process may have committed.
func (h *Handler) profileAvailable(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest) bool {
	operations, err := h.repo.ListActiveOperations(r.Context())
	if err != nil {
		shared.JSONError(w, fmt.Sprintf("list active release operations: %v", err), http.StatusServiceUnavailable)
		return false
	}
	for _, operation := range operations {
		if operation != nil && operation.ProfileID == profileID {
			if operation.IdempotencyKey != body.IdempotencyKey || !h.replayStart(w, r, profileID, body) {
				writeReleaseInFlight(w, profileID, operation)
			}
			return false
		}
	}
	return true
}

func writeReleaseInFlight(w http.ResponseWriter, profileID string, operation *Operation) {
	reply := map[string]interface{}{
		"error":      "release_in_flight",
		"profile_id": profileID,
		"message":    "a release is already in progress for this profile",
	}
	if operation != nil {
		reply["release_id"] = operation.ReleaseID
		reply["operation_id"] = operation.ID
		reply["message"] = "a queued, running, or ambiguous release operation must finish or reconcile before another release starts"
	}
	shared.JSONErrorCode(w, http.StatusConflict, reply)
}

func (h *Handler) startReview(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest) *ReadinessApproval {
	if body.ArtifactDigest == "" || body.ReadinessReviewKey == "" || body.CandidateID == "" || body.DestinationRevisionID == "" || body.AuthorizationEpoch == 0 {
		shared.JSONError(w, "artifact_digest, candidate_id, destination_revision_id, authorization_epoch, and readiness_review_key are required", http.StatusPreconditionFailed)
		return nil
	}
	review, reviewErr := h.readiness(r.Context(), body.ReadinessReviewKey)
	if reviewErr != nil || review == nil {
		shared.JSONError(w, "approved readiness review was not found", http.StatusPreconditionFailed)
		return nil
	}

	if !h.acceptStartReview(w, r, profileID, body, review) {
		return nil
	}
	return review
}

func (review *ReadinessApproval) matchesRelease(profileID string, body StartRequest) bool {
	return review.Key == body.ReadinessReviewKey && review.ProfileID == profileID && review.CandidateCommit == body.GitCommitHash && review.ArtifactDigest == body.ArtifactDigest && review.Channel == body.Channel && sameStringSet(review.Targets, body.Platforms)
}

func (review *ReadinessApproval) matchesBinding(body StartRequest) bool {
	return review.CandidateID == body.CandidateID && review.DestinationRevisionID == body.DestinationRevisionID && review.AuthorizationEpoch == body.AuthorizationEpoch
}

func (review *ReadinessApproval) approved() bool {
	return review.Status == "approved" && review.ApprovedAt != nil
}

func (h *Handler) acceptStartReview(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest, review *ReadinessApproval) bool {
	matches := review.matchesRelease(profileID, body)
	bound := h.identity == nil || review.matchesBinding(body)
	// Only an exact, pending identity may raise an operator decision.
	if matches && bound && !review.approved() {
		h.requestStartDecision(w, r, profileID, body, review)
		return false
	}
	if !matches || !review.approved() {
		shared.JSONError(w, "release identity does not have an exact approved readiness review", http.StatusPreconditionFailed)
		return false
	}
	if !bound {
		shared.JSONError(w, "approved readiness review is not bound to the requested durable release identity", http.StatusPreconditionFailed)
		return false
	}
	if err := validateCloudUpdateReview(body, review); err != nil {
		shared.JSONError(w, err.Error(), http.StatusPreconditionFailed)
		return false
	}
	return true
}

func (h *Handler) bindStart(w http.ResponseWriter, r *http.Request, body StartRequest, approvedReadiness *ReadinessApproval) bool {
	if h.identity != nil {
		if approvedReadiness != nil {
			binding, err := approvedReadiness.ReleaseBinding()
			if err != nil {
				shared.JSONError(w, fmt.Sprintf("approved readiness binding is incomplete: %v", err), http.StatusPreconditionFailed)
				return false
			}
			if _, err := h.identity.RegisterReview(r.Context(), approvedReadiness.Key, binding, "approved", approvedReadiness.ApprovedAt); err != nil {
				shared.JSONError(w, fmt.Sprintf("persist approved readiness binding: %v", err), http.StatusPreconditionFailed)
				return false
			}
		}
		if err := h.validateDurableIdentity(r.Context(), body, body.Channel, body.Platforms); err != nil {
			shared.JSONError(w, err.Error(), http.StatusPreconditionFailed)
			return false
		}
	}
	return true
}

func (h *Handler) enqueueError(w http.ResponseWriter, r *http.Request, profileID string, submitted StartRequest, err error) {
	if !errors.Is(err, errConcurrentStart) && !errors.Is(err, ErrStagingOrderExists) {
		shared.JSONError(w, fmt.Sprintf("enqueue release: %v", err), http.StatusInternalServerError)
		return
	}
	// Compare the caller's exact input, before qualification added any
	// owner-supplied staging fields. A winner may already have finished.
	if h.replayStart(w, r, profileID, submitted) {
		return
	}
	if errors.Is(err, ErrStagingOrderExists) {
		shared.JSONError(w, err.Error(), http.StatusConflict)
		return
	}
	if h.profileAvailable(w, r, profileID, submitted) {
		writeReleaseInFlight(w, profileID, nil)
	}
}

func (h *Handler) createRelease(w http.ResponseWriter, r *http.Request, profileID string, body, submitted StartRequest, approvedReadiness *ReadinessApproval) {
	releasedBy := body.ReleasedBy
	if h.actor != nil {
		actor, actorErr := h.actor(r.Context())
		if actorErr != nil || strings.TrimSpace(actor) == "" {
			shared.JSONError(w, "verified release actor identity is required", http.StatusForbidden)
			return
		}
		releasedBy = actor
	}

	rel, request := h.prepareRelease(profileID, body, approvedReadiness, releasedBy)
	releaseID := rel.ID
	if request.CloudAcquireCompute {
		plan, planErr := canonicalCloudAcquirePlan(request.ProfileID, request.CloudAcquireRegion, request.CloudAcquireIdempotencyKey)
		if planErr != nil {
			shared.JSONError(w, fmt.Sprintf("prepare durable Compute Manager acquisition plan: %v", planErr), http.StatusPreconditionFailed)
			return
		}
		request.CloudAcquirePlan = &plan
	}
	requestSnapshot, snapshotErr := snapshotForDeployRequest(request)
	if snapshotErr != nil {
		shared.JSONError(w, fmt.Sprintf("snapshot release operation request: %v", snapshotErr), http.StatusBadRequest)
		return
	}
	if h.durable {
		operationID := operationIDForRelease(releaseID)
		if err := h.repo.InsertWithOperation(r.Context(), rel, &Operation{
			ID: operationID, ReleaseID: releaseID, ProfileID: profileID,
			IdempotencyKey: body.IdempotencyKey, RequestSnapshot: requestSnapshot, Status: OperationQueued,
		}); err != nil {
			h.enqueueError(w, r, profileID, submitted, err)
			return
		}
		go h.executeRelease(context.WithoutCancel(r.Context()), operationID, releaseID, body.ReadinessReviewKey, request)
		shared.JSONOK(w, map[string]interface{}{
			"operation_id": operationID, "release_id": releaseID, "status": OperationQueued,
		})
		return
	}
	if err := h.repo.Insert(r.Context(), rel); err != nil {
		shared.JSONError(w, fmt.Sprintf("insert release: %v", err), http.StatusInternalServerError)
		return
	}
	h.runInline(w, r, request)
}

func (h *Handler) prepareRelease(profileID string, body StartRequest, approvedReadiness *ReadinessApproval, releasedBy string) (*Release, DeployRequest) {
	channel, platforms := body.Channel, body.Platforms
	releaseID := newReleaseID()
	enrollmentKey := ""
	if body.CloudAcquireCompute {
		// Acquisition and enrollment each get a stable operation-derived key.
		// Both are committed in the snapshot before their respective owner calls.
		body.CloudAcquireIdempotencyKey = "dm-acquire:" + operationIDForRelease(releaseID)
		body.CloudSpendQuoteIdempotencyKey = body.CloudAcquireIdempotencyKey
		enrollmentKey = "dm-enroll:" + operationIDForRelease(releaseID)
	}
	rel := &Release{
		ID:                    releaseID,
		ProfileID:             profileID,
		GitCommitHash:         body.GitCommitHash,
		ArtifactDigest:        body.ArtifactDigest,
		CandidateID:           body.CandidateID,
		DestinationRevisionID: body.DestinationRevisionID,
		AuthorizationEpoch:    body.AuthorizationEpoch,
		IdempotencyKey:        body.IdempotencyKey,
		ReadinessReviewKey:    body.ReadinessReviewKey,
		ReleaseVersion:        body.ReleaseVersion,
		Channel:               channel,
		Status:                StatusPending,
		ReleaseNotes:          body.ReleaseNotes,
		ReleasedBy:            releasedBy,
	}
	for _, p := range platforms {
		rel.Platforms = append(rel.Platforms, ReleasePlatform{Platform: p, Status: PlatformStatusPending})
	}
	request := DeployRequest{
		ProfileID: profileID, ReleaseID: releaseID, Channel: channel, Platforms: platforms,
		GitCommitHash: body.GitCommitHash, ArtifactDigest: body.ArtifactDigest, ReleaseVersion: body.ReleaseVersion, ReleaseNotes: body.ReleaseNotes,
		CandidateID: body.CandidateID, DestinationRevisionID: body.DestinationRevisionID,
		AuthorizationEpoch: body.AuthorizationEpoch, IdempotencyKey: body.IdempotencyKey, ReadinessReviewKey: body.ReadinessReviewKey,
		ReadinessPolicyVersion: func() int {
			if approvedReadiness != nil {
				return approvedReadiness.PolicyVersion
			}
			return 0
		}(),
		AuthorizationCheck: h.releaseAuthorizationCheck(releaseID), CloudManifest: body.CloudManifest,
		CloudExistingDeploymentID: body.CloudExistingDeploymentID,
		CloudTargetID:             body.CloudTargetID, CloudDataCompatibility: body.CloudDataCompatibility,
		CloudDeploymentName: body.CloudDeploymentName, CloudBundlePath: body.CloudBundlePath,
		CloudBundleSHA256: body.CloudBundleSHA256, CloudBundleSizeBytes: body.CloudBundleSizeBytes,
		CloudReviewedPlanDigest:       body.CloudReviewedPlanDigest,
		CloudCandidateReleaseDigest:   body.CloudCandidateReleaseDigest,
		CloudCandidateSourceRevision:  body.CloudCandidateSourceRevision,
		CloudRunPreflight:             body.CloudRunPreflight,
		CloudSpendQuoteIdempotencyKey: body.CloudSpendQuoteIdempotencyKey,
		CloudComputeManagerInstanceID: body.CloudComputeManagerInstanceID,
		CloudQualificationReceiptID:   body.CloudQualificationReceiptID, CloudAcquireCompute: body.CloudAcquireCompute, CloudAcquireRegion: strings.ToLower(strings.TrimSpace(body.CloudAcquireRegion)),
		CloudAcquireIdempotencyKey:    body.CloudAcquireIdempotencyKey,
		CloudEnrollmentIdempotencyKey: enrollmentKey,
	}
	if approvedReadiness != nil && approvedReadiness.CloudUpdatePreview != nil {
		preview := approvedReadiness.CloudUpdatePreview
		request.CloudCandidateReleaseDigest = preview.CandidateReleaseDigest
		request.CloudCandidateSourceRevision = preview.CandidateSourceRevision
		request.CloudBundleSHA256 = preview.CandidateBundleSHA256
		request.CloudBundleSizeBytes = preview.CandidateBundleSizeBytes
		request.CloudExpectedTargetFingerprint = preview.TargetFingerprint
		request.CloudExpectedDeploymentFence = preview.DeploymentFence
		request.CloudExpectedCurrentBundleSHA256 = preview.CurrentBundleSHA256
		request.CloudExpectedCurrentReleaseDigest = preview.CurrentReleaseDigest
	}
	return rel, request
}

func (h *Handler) startFailure(w http.ResponseWriter, r *http.Request, releaseID, action, failure string, err error) {
	statusCtx := context.WithoutCancel(r.Context())
	if statusErr := h.repo.UpdateStatus(statusCtx, releaseID, StatusFailed); statusErr != nil {
		if ambiguousErr := h.repo.UpdateStatus(statusCtx, releaseID, StatusAmbiguous); ambiguousErr != nil && h.log != nil {
			h.log("error", map[string]interface{}{"msg": "could not persist ambiguous release status", "release_id": releaseID, "error": ambiguousErr.Error()})
		}
		shared.JSONError(w, fmt.Sprintf("%s and release state is ambiguous: %v (status persistence: %v)", failure, err, statusErr), http.StatusServiceUnavailable)
		return
	}
	shared.JSONError(w, fmt.Sprintf("%s: %v", action, err), http.StatusInternalServerError)
}

func (h *Handler) runInline(w http.ResponseWriter, r *http.Request, request DeployRequest) {
	releaseID := request.ReleaseID
	result, derr := h.orch.RunDeploy(r.Context(), request)
	if derr != nil {
		h.startFailure(w, r, releaseID, "orchestrator failed", "orchestrator failed", derr)
		return
	}
	if result == nil {
		statusCtx := context.WithoutCancel(r.Context())
		if statusErr := h.repo.UpdateStatus(statusCtx, releaseID, StatusAmbiguous); statusErr != nil && h.log != nil {
			h.log("error", map[string]interface{}{"msg": "could not persist ambiguous release status", "release_id": releaseID, "error": statusErr.Error()})
		}
		shared.JSONError(w, "orchestrator returned no result; release state is ambiguous", http.StatusServiceUnavailable)
		return
	}

	// Re-read and return the final release record so the caller sees
	// verification evidence, platform rows, and the terminal status.
	final, getErr := h.repo.Get(r.Context(), releaseID)
	if getErr != nil {
		shared.JSONError(w, fmt.Sprintf("load final release state: %v", getErr), http.StatusServiceUnavailable)
		return
	}
	if final == nil {
		shared.JSONError(w, "final release state is unavailable after orchestration", http.StatusServiceUnavailable)
		return
	}
	if final.Status == StatusPublished && h.promoted != nil {
		if err := h.promoted(context.WithoutCancel(r.Context()), request.ReadinessReviewKey, time.Now().UTC()); err != nil {
			shared.JSONError(w, fmt.Sprintf("record readiness promotion: %v", err), http.StatusInternalServerError)
			return
		}
	}
	shared.JSONOK(w, map[string]interface{}{
		"release": final,
		"steps":   result.Steps,
	})
}

func (h *Handler) validateAndStart(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest) {
	var review *ReadinessApproval
	if h.readiness != nil {
		review = h.startReview(w, r, profileID, body)
		if review == nil {
			return
		}
	}
	if !h.bindStart(w, r, body, review) {
		return
	}
	submitted := body
	if body.CloudAcquireCompute {
		if err := h.bindCloudStaging(r.Context(), &body); err != nil {
			shared.JSONError(w, err.Error(), http.StatusPreconditionFailed)
			return
		}
	}
	if body.CloudAcquireCompute || body.CloudExistingDeploymentID != "" && len(body.CloudManifest) == 0 {
		if err := h.verifyCloudQualification(r.Context(), profileID, body); err != nil {
			shared.JSONError(w, err.Error(), http.StatusPreconditionFailed)
			return
		}
	}
	h.createRelease(w, r, profileID, body, submitted, review)
}

func (h *Handler) requestStartDecision(w http.ResponseWriter, r *http.Request, profileID string, body StartRequest, review *ReadinessApproval) {
	if outcome, status, msg := h.maybeRaiseReleaseDecision(r.Context(), profileID, body, body.Channel, body.Platforms, review); outcome.raised {
		if status != 0 {
			shared.JSONError(w, msg, status)
			return
		}
		shared.JSONSuccess(w, pendingResponse(outcome.correlationID, body.ReadinessReviewKey), http.StatusAccepted)
		return
	} else if msg != "" {
		shared.JSONError(w, msg, http.StatusInternalServerError)
		return
	}
	shared.JSONError(w, "release identity does not have an exact approved readiness review", http.StatusPreconditionFailed)
	return
}
