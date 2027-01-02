package releases

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/eventbus"
)

// ListByProfile handles GET /api/v1/profiles/{id}/releases.
func (h *Handler) ListByProfile(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	profileID := mux.Vars(r)["id"]
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 500 {
		limit = n
	}
	rows, err := h.repo.ListByProfile(r.Context(), profileID, limit)
	if err != nil {
		shared.JSONError(w, fmt.Sprintf("list releases: %v", err), http.StatusInternalServerError)
		return
	}
	if receipts, ok := h.repo.(ClientUpdateReceiptRepository); ok {
		for _, release := range rows {
			release.ClientUpdateReceipts, err = receipts.ListClientUpdateReceipts(r.Context(), release.ID)
			if err != nil {
				shared.JSONError(w, fmt.Sprintf("list client update receipts: %v", err), http.StatusInternalServerError)
				return
			}
		}
	}
	// The Connect list decoder requires an array even before the first release.
	if rows == nil {
		rows = []*Release{}
	}
	shared.JSONOK(w, map[string]interface{}{"releases": rows})
}

// Get handles GET /api/v1/releases/{release_id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	id := mux.Vars(r)["release_id"]
	rel, err := h.repo.Get(r.Context(), id)
	if err != nil {
		shared.JSONError(w, fmt.Sprintf("get release: %v", err), http.StatusNotFound)
		return
	}
	if receipts, ok := h.repo.(RecoveryReceiptRepository); ok {
		stored, err := receipts.ListRecoveryReceipts(r.Context(), id)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list recovery receipts: %v", err), http.StatusInternalServerError)
			return
		}
		rel.RecoveryReceipts = stored
	}
	if receipts, ok := h.repo.(ClientUpdateReceiptRepository); ok {
		stored, err := receipts.ListClientUpdateReceipts(r.Context(), id)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list client update receipts: %v", err), http.StatusInternalServerError)
			return
		}
		rel.ClientUpdateReceipts = stored
	}
	shared.JSONOK(w, rel)
}

// GetOperation handles GET /api/v1/release-operations/{operation_id}.
// Operation standing has its own identity and read model; it must not be
// inferred by routing an operation ID through release lookup.
func (h *Handler) GetOperation(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	h.writeOperationStanding(w, r, mux.Vars(r)["operation_id"])
}

func (h *Handler) writeOperationStanding(w http.ResponseWriter, r *http.Request, id string) {
	operation, err := h.repo.GetOperation(r.Context(), id)
	if err != nil {
		shared.JSONError(w, fmt.Sprintf("get operation: %v", err), http.StatusNotFound)
		return
	}
	hydrateOperationCloudComputeRefs(operation)
	if operation.CloudTeardownReceipt != nil && !operation.validRetirement(w, operation.computeSnapshot(w)) {
		return
	}
	if cloudSteps, ok := h.repo.(CloudStepRepository); ok {
		step, stepErr := cloudSteps.GetCloudStep(r.Context(), id)
		if stepErr != nil {
			shared.JSONError(w, fmt.Sprintf("get operation cloud step: %v", stepErr), http.StatusServiceUnavailable)
			return
		}
		operation.CloudStep = step
		operation.CloudRecoveryHandoff = h.recoveryHandoff(r.Context(), operation, step)
	}
	shared.JSONOK(w, operation)
}

// ListOperationsByProfile returns a stable index of persisted operation IDs.
// Every standing is subsequently read by exact ID through GetOperation.
func (h *Handler) ListOperationsByProfile(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	profileID := strings.TrimSpace(mux.Vars(r)["profile_id"])
	if !h.visibleProfile(w, r, profileID) {
		return
	}
	pageSize := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("page_size")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > maxOperationIndexPageSize {
			shared.JSONError(w, fmt.Sprintf("page_size must be between 0 and %d", maxOperationIndexPageSize), http.StatusBadRequest)
			return
		}
		pageSize = parsed
	}
	repo, ok := h.repo.(OperationIndexRepository)
	if !ok {
		shared.JSONError(w, "release operation index is unavailable", http.StatusServiceUnavailable)
		return
	}
	page, err := repo.ListOperationIDsByProfile(r.Context(), profileID, r.URL.Query().Get("page_token"), pageSize)
	if err != nil {
		if errors.Is(err, ErrInvalidOperationPageToken) {
			shared.JSONError(w, err.Error(), http.StatusBadRequest)
			return
		}
		shared.JSONError(w, fmt.Sprintf("list release operations: %v", err), http.StatusInternalServerError)
		return
	}
	shared.JSONOK(w, page)
}

func (h *Handler) visibleProfile(w http.ResponseWriter, r *http.Request, profileID string) bool {
	if profileID == "" {
		shared.JSONError(w, "profile_id is required", http.StatusBadRequest)
		return false
	}
	if h.operationProfileVisible == nil {
		shared.JSONError(w, "release operation profile visibility is not configured", http.StatusServiceUnavailable)
		return false
	}
	visible, visibilityErr := h.operationProfileVisible(r.Context(), profileID)
	if visibilityErr != nil {
		shared.JSONError(w, fmt.Sprintf("resolve deployment profile: %v", visibilityErr), http.StatusInternalServerError)
		return false
	}
	if !visible {
		shared.JSONError(w, fmt.Sprintf("profile %q not found", profileID), http.StatusNotFound)
		return false
	}
	return true
}

// Dossier handles GET /api/v1/releases/{release_id}/dossier. It is the
// canonical read model for independent review and handoff; it never grants a
// release effect and reports absent identity proof explicitly.
func (h *Handler) Dossier(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	dossier := h.loadHealth(w, r)
	if dossier == nil {
		return
	}
	h.addDossierProof(r.Context(), dossier)
	shared.JSONOK(w, dossier)
}

func (h *Handler) addDossierProof(ctx context.Context, dossier *ReleaseDossier) {
	release := dossier.Release
	if h.identity == nil {
		dossier.MissingProof = append(dossier.MissingProof, "identity_repository", "candidate", "destination", "review")
		return
	}

	dossier.Candidate = lookupProof(ctx, dossier, "candidate", release.CandidateID, h.identity.GetCandidate)
	dossier.Review = lookupProof(ctx, dossier, "review", release.ReadinessReviewKey, h.identity.GetReview)
}

func lookupProof[T any](ctx context.Context, dossier *ReleaseDossier, kind, key string, get func(context.Context, string) (*T, error)) *T {
	var record *T
	var err error
	if key != "" {
		record, err = get(ctx, key)
	}
	if err != nil || record == nil {
		dossier.MissingProof = append(dossier.MissingProof, kind)
	}
	return record
}

// Health handles GET /api/v1/releases/{release_id}/health.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	if !h.requireReadAuthorization(w, r) {
		return
	}
	dossier := h.loadHealth(w, r)
	if dossier == nil {
		return
	}
	h.publishHealthAlerts(r.Context(), dossier.Health)
	shared.JSONOK(w, dossier.Health)
}

func (h *Handler) loadHealth(w http.ResponseWriter, r *http.Request) *ReleaseDossier {
	id := strings.TrimSpace(mux.Vars(r)["release_id"])
	release, err := h.repo.Get(r.Context(), id)
	if err != nil || release == nil {
		shared.JSONError(w, "release was not found", http.StatusNotFound)
		return nil
	}
	if !h.loadReceipts(w, r, id, release) {
		return nil
	}
	now := time.Now().UTC()
	dossier := &ReleaseDossier{SchemaVersion: 1, GeneratedAt: now, Release: release}
	if h.identity != nil {
		dossier.Destination = lookupProof(r.Context(), dossier, "destination", release.DestinationRevisionID, h.identity.GetDestinationRevision)
	}
	cloud := h.standaloneCloudPublication(r.Context(), release, dossier.Destination)
	var health ReleaseHealth
	if cloud == nil {
		health = AssessHealth(release, now)
	} else {
		health = assessHealth(release, now, cloud)
	}
	h.applyRecoveryControls(r.Context(), release, &health)
	h.addHealthDurationMeasurements(r.Context(), release, &health)
	if cloud == nil {
		h.appendSigningExpiryAlerts(r.Context(), release, &health, now)
	}
	dossier.Health = health
	return dossier
}

// A missing operation or receipt on a cloud destination must remain visible
// as missing cloud proof. Only an explicit combined publication also needs
// desktop download and installed-client evidence.
func (h *Handler) standaloneCloudPublication(ctx context.Context, release *Release, destination *DestinationRevisionRecord) *cloudPublication {
	if destination == nil || (destination.Revision.Kind != "cloud" && destination.Revision.Kind != "cloud-provision") {
		return nil
	}
	cloud, err := loadCloudPublication(ctx, h.repo, release)
	if err != nil || !release.MatchesCloudDeployment(destination) {
		return &cloudPublication{}
	}
	if !cloud.request.StandaloneCloud() && len(cloud.request.CloudManifest) > 0 {
		return nil
	}
	if (destination.Revision.Kind == "cloud-provision") != cloud.request.CloudAcquireCompute || !cloud.request.StandaloneCloud() {
		return &cloudPublication{}
	}
	return cloud
}

func (h *Handler) loadReceipts(w http.ResponseWriter, r *http.Request, id string, release *Release) bool {
	var err error
	if receipts, ok := h.repo.(PublicationReceiptRepository); ok {
		release.PublicationReceipts, err = receipts.ListPublicationReceipts(r.Context(), id)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list publication receipts: %v", err), http.StatusInternalServerError)
			return false
		}
	}
	if receipts, ok := h.repo.(RecoveryReceiptRepository); ok {
		release.RecoveryReceipts, err = receipts.ListRecoveryReceipts(r.Context(), id)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list recovery receipts: %v", err), http.StatusInternalServerError)
			return false
		}
	}
	if receipts, ok := h.repo.(ClientUpdateReceiptRepository); ok {
		release.ClientUpdateReceipts, err = receipts.ListClientUpdateReceipts(r.Context(), id)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list client update receipts: %v", err), http.StatusInternalServerError)
			return false
		}
	}
	return true
}

func (h *Handler) applyRecoveryControls(ctx context.Context, release *Release, health *ReleaseHealth) {
	if h == nil || h.recovery == nil || release == nil || health == nil || strings.TrimSpace(release.DestinationRevisionID) == "" {
		return
	}
	provider, ok := h.recovery.(RecoveryControlProvider)
	if !ok {
		return
	}
	controls, err := provider.RecoveryControls(ctx, release.DestinationRevisionID)
	if err != nil {
		if h.log != nil {
			h.log("release recovery controls unavailable", map[string]interface{}{
				"release_id":              release.ID,
				"destination_revision_id": release.DestinationRevisionID,
				"error":                   err.Error(),
			})
		}
		return
	}
	health.SupportedControls = append([]string(nil), controls...)
	if len(health.UnsupportedControls) == 0 {
		health.UnsupportedControls = []string{"cohort_rollout"}
	}
}

func (h *Handler) addHealthDurationMeasurements(ctx context.Context, release *Release, health *ReleaseHealth) {
	if release == nil || health == nil {
		return
	}
	h.addReviewDuration(ctx, release, health)
	if release.PublishedAt == nil {
		return
	}
	if health.PublicationVerified {
		health.addPublicationDurations(release)
	}
	if len(release.RecoveryReceipts) > 0 {
		last := release.RecoveryReceipts[len(release.RecoveryReceipts)-1]
		addDuration(health.KnownDurationsMillis, "publication_to_recovery", *release.PublishedAt, last.ObservedAt)
	}
}

func (h *Handler) addReviewDuration(ctx context.Context, release *Release, health *ReleaseHealth) {
	if h.readiness != nil && release.ReadinessReviewKey != "" {
		approval, err := h.readiness(ctx, release.ReadinessReviewKey)
		if err != nil {
			h.log("release readiness timing unavailable", map[string]interface{}{
				"release_id": release.ID,
				"review_key": release.ReadinessReviewKey,
				"error":      err.Error(),
			})
		} else if approval != nil && approval.ApprovedAt != nil {
			addDuration(health.KnownDurationsMillis, "prepare_to_reviewed", release.CreatedAt, *approval.ApprovedAt)
		}
	}
}

func (health *ReleaseHealth) addPublicationDurations(release *Release) {
	var latestPublication time.Time
	for _, receipt := range release.PublicationReceipts {
		if !receipt.TrustedPublication() || !matchesReleasePublication(release, receipt) || receipt.ObservedAt.Before(latestPublication) {
			continue
		}
		latestPublication = receipt.ObservedAt
	}
	addDuration(health.KnownDurationsMillis, "promote_to_publicly_verified", *release.PublishedAt, latestPublication)
	if health.ClientUpdatesHealthy {
		var latestHealthyEvidence time.Time
		for _, receipt := range release.ClientUpdateReceipts {
			if receipt.TrustedUpdate() && matchesReleaseUpdate(release, receipt) && !receipt.ObservedAt.After(health.ObservedAt) && receipt.ObservedAt.After(latestHealthyEvidence) {
				latestHealthyEvidence = receipt.ObservedAt
			}
		}
		if len(release.ClientUpdateReceipts) == 0 && !windowsRelease(release) {
			for _, evidence := range release.VerificationEvidence {
				if evidence.Match && evidence.SHA512Match && evidence.CheckedAt.After(latestHealthyEvidence) {
					latestHealthyEvidence = evidence.CheckedAt
				}
			}
		}
		addDuration(health.KnownDurationsMillis, "update_to_healthy", *release.PublishedAt, latestHealthyEvidence)
	}
}

func (h *Handler) appendSigningExpiryAlerts(ctx context.Context, release *Release, health *ReleaseHealth, now time.Time) {
	if h.signing == nil || release == nil || health == nil || !health.PublicationVerified {
		return
	}
	for _, platform := range release.Platforms {
		observation, err := h.signing.LookupSigningExpiry(ctx, release.ProfileID, platform.Platform)
		if err != nil {
			h.log("release signing expiry unavailable", map[string]interface{}{
				"release_id": release.ID,
				"platform":   platform.Platform,
				"error":      err.Error(),
			})
			continue
		}
		if observation == nil || observation.ExpiresAt.IsZero() {
			continue
		}
		health.assessSigner(platform.Platform, observation, now)
	}
}

func (health *ReleaseHealth) assessSigner(platform string, observation *SigningExpiry, now time.Time) {
	days := observation.DaysToExpiry(now)
	severity := ""
	if observation.ExpiresAt.Before(now) || days <= 7 {
		severity = "critical"
	} else if days <= 30 {
		severity = "high"
	}
	if severity == "" {
		return
	}
	message := fmt.Sprintf("The %s signing credential expires in %d days.", platform, days)
	if observation.ExpiresAt.Before(now) {
		message = fmt.Sprintf("The %s signing credential has expired.", platform)
	}
	health.Status = "attention"
	health.Alerts = append(health.Alerts, ReleaseAlert{
		Code: "signing_expiry", Severity: severity, Target: platform,
		Message:    message,
		NextAction: "Renew the owner-controlled signing credential before publishing or repairing this target.",
	})
}

func (h *Handler) publishHealthAlerts(ctx context.Context, health ReleaseHealth) {
	if h.alerts == nil {
		return
	}
	for _, alert := range health.Alerts {
		message := strings.TrimSpace(alert.Message)
		if nextAction := strings.TrimSpace(alert.NextAction); nextAction != "" {
			message = strings.TrimSpace(message + " Next action: " + nextAction)
		}
		if err := h.alerts.PublishDomainEvent(ctx, eventbus.DomainEvent{
			Source:    "deployment-manager",
			EventType: "deployment-manager.release.alert.v1",
			Payload: map[string]any{
				"check_id":   alert.Code,
				"severity":   alert.Severity,
				"status":     health.Status,
				"message":    message,
				"reason":     alert.Message,
				"release_id": health.ReleaseID,
				"target":     alert.Target,
			},
		}); err != nil {
			h.log("release health alert event unavailable", map[string]interface{}{
				"release_id": health.ReleaseID,
				"alert_code": alert.Code,
				"error":      err.Error(),
			})
		}
	}
}
