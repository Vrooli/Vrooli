package releases

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
)

// Verify handles POST /api/v1/releases/{release_id}/verify. Re-runs the
// verify call for every platform row and persists the outcome on the release.
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	h.verifyAuthorized(w, r)
}

func (h *Handler) verifyAuthorized(w http.ResponseWriter, r *http.Request) {
	if h.verifier == nil {
		shared.JSONError(w, "lpbs verify client not configured", http.StatusServiceUnavailable)
		return
	}
	id := mux.Vars(r)["release_id"]
	rel, err := h.repo.Get(r.Context(), id)
	if err != nil || rel == nil {
		shared.JSONError(w, fmt.Sprintf("release not found: %v", err), http.StatusNotFound)
		return
	}
	cfg, err := h.lpbsConfig.Get(r.Context(), rel.ProfileID)
	if err != nil || cfg == nil || cfg.LPBSAppKey == "" {
		shared.JSONError(w, "lpbs release config missing app_key for profile", http.StatusPreconditionFailed)
		return
	}
	h.verifyPlatforms(w, r, rel, cfg.LPBSAppKey)
}

func (h *Handler) verifyPlatforms(w http.ResponseWriter, r *http.Request, rel *Release, appKey string) {
	expectedDigests := make(map[string]string, len(rel.Platforms))
	identityBound := strings.TrimSpace(rel.CandidateID) != "" || strings.TrimSpace(rel.DestinationRevisionID) != ""
	if identityBound {
		if !h.publicationDigests(w, r, rel, expectedDigests) {
			return
		}
	}
	var evidence []VerificationItem
	allMatch := true
	for _, p := range rel.Platforms {
		expectedSHA512 := expectedDigests[p.Platform]
		item, ok := h.verifyPlatform(r, rel, p, appKey, expectedSHA512, identityBound)
		allMatch = allMatch && ok
		evidence = append(evidence, item)
	}
	h.saveVerification(w, r, rel, evidence, allMatch)
}

func (h *Handler) publicationDigests(w http.ResponseWriter, r *http.Request, rel *Release, expectedDigests map[string]string) bool {
	publicationStore, ok := h.repo.(PublicationReceiptRepository)
	if !ok {
		shared.JSONError(w, "publication receipt store is unavailable for identity-bound verification", http.StatusServiceUnavailable)
		return false
	}
	publications, listErr := publicationStore.ListPublicationReceipts(r.Context(), rel.ID)
	if listErr != nil {
		shared.JSONError(w, fmt.Sprintf("list publication receipts: %v", listErr), http.StatusServiceUnavailable)
		return false
	}
	for _, receipt := range publications {
		if receipt.TrustedPublication() && matchesReleasePublication(rel, receipt) {
			digest := strings.TrimSpace(strings.TrimPrefix(receipt.ArtifactDigest, "sha512:"))
			if digest != "" {
				expectedDigests[receipt.TargetID] = digest
			}
		}
	}
	return true
}

func (h *Handler) verifyPlatform(r *http.Request, rel *Release, p ReleasePlatform, appKey, expectedSHA512 string, identityBound bool) (VerificationItem, bool) {
	out, verr := h.verifier.Verify(r.Context(), &VerifyCall{
		AppKey:          appKey,
		Channel:         rel.Channel,
		Platform:        p.Platform,
		ExpectedVersion: rel.ReleaseVersion,
		ExpectedSHA512:  expectedSHA512,
		Deep:            r.URL.Query().Get("deep") == "true",
	})
	item := VerificationItem{
		Platform:        p.Platform,
		Channel:         rel.Channel,
		ExpectedVersion: rel.ReleaseVersion,
		CheckedAt:       time.Now().UTC(),
	}
	switch {
	case identityBound && expectedSHA512 == "":
		item.Error = "trusted publication digest is missing for target"
	case verr != nil:
		item.Error = verr.Error()
	case out == nil:
		item.Error = "verification returned no result"
	default:
		item.ObservedVersion = out.ObservedVersion
		item.Match, item.SHA512Match, item.Error = out.Match, out.SHA512Match, out.Error
		return item, out.Match && out.SHA512Match && out.ObservedVersion == rel.ReleaseVersion
	}
	return item, false
}

func (h *Handler) saveVerification(w http.ResponseWriter, r *http.Request, rel *Release, evidence []VerificationItem, allMatch bool) {
	if err := h.repo.SetVerificationEvidence(r.Context(), rel.ID, evidence); err != nil {
		shared.JSONError(w, fmt.Sprintf("persist evidence: %v", err), http.StatusInternalServerError)
		return
	}

	status := StatusVerifyFailed
	if allMatch {
		// An owner observation proves what is currently installed. It cannot
		// replace a missing publication receipt or clear an ambiguous effect.
		status = rel.Status
		if status == "" {
			status = StatusPending
		}
	}
	if err := h.repo.UpdateStatus(r.Context(), rel.ID, status); err != nil {
		shared.JSONError(w, fmt.Sprintf("persist verification status: %v", err), http.StatusServiceUnavailable)
		return
	}

	rel.Status = status
	rel.VerificationEvidence = evidence
	shared.JSONOK(w, rel)
}

// Reconcile performs the owner observation used to resolve an uncertain
// release. It shares the verified observation path with reverify; the durable
// release status is preserved when the observation cannot prove publication.
func (h *Handler) Reconcile(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	if h.identity != nil {
		releaseID := strings.TrimSpace(mux.Vars(r)["release_id"])
		release, err := h.repo.Get(r.Context(), releaseID)
		if err == nil && release != nil {
			destination, destinationErr := h.identity.GetDestinationRevision(r.Context(), release.DestinationRevisionID)
			if destinationErr == nil && destination != nil && !strings.EqualFold(destination.Revision.Kind, "lpbs") {
				h.reconcileOwnerObservation(w, r, release)
				return
			}
		}
	}
	h.verifyAuthorized(w, r)
}

func (h *Handler) reconcileOwnerObservation(w http.ResponseWriter, r *http.Request, release *Release) {
	provider, ok := h.orch.(ReleaseObservationProvider)
	if !ok {
		shared.JSONError(w, "release observation owner is unavailable", http.StatusNotImplemented)
		return
	}
	if receipts, receiptStore := h.repo.(PublicationReceiptRepository); receiptStore {
		publicationReceipts, err := receipts.ListPublicationReceipts(r.Context(), release.ID)
		if err != nil {
			shared.JSONError(w, fmt.Sprintf("list publication receipts: %v", err), http.StatusServiceUnavailable)
			return
		}
		release.PublicationReceipts = publicationReceipts
	}
	observation, err := provider.ObserveRelease(r.Context(), release)
	if err != nil || observation == nil {
		if err == nil {
			err = errors.New("owner returned no observation")
		}
		shared.JSONError(w, fmt.Sprintf("owner observation failed: %v", err), http.StatusConflict)
		return
	}
	h.saveObservation(w, r, release, ownerVerification(release, observation))
}

func ownerVerification(release *Release, observation *OwnerObservation) VerificationItem {
	expected := strings.TrimSpace(observation.ExpectedReleaseDigest)
	observed := strings.TrimSpace(observation.ObservedReleaseDigest)
	digestMatch := expected != "" && observed != "" && strings.EqualFold(strings.TrimPrefix(observed, "sha256:"), strings.TrimPrefix(expected, "sha256:"))
	item := VerificationItem{Platform: observation.TargetID, Channel: release.Channel, ExpectedVersion: release.ReleaseVersion, ObservedVersion: release.ReleaseVersion, Match: observation.Healthy && digestMatch, SHA512Match: digestMatch, CheckedAt: observation.ObservedAt}
	if item.CheckedAt.IsZero() {
		item.CheckedAt = time.Now().UTC()
	}
	if !item.Match {
		item.Error = observation.Detail
		if item.Error == "" {
			item.Error = "owner observation is unhealthy or has a mismatched release digest"
		}
	}
	return item
}

func (h *Handler) saveObservation(w http.ResponseWriter, r *http.Request, release *Release, item VerificationItem) {
	if err := h.repo.SetVerificationEvidence(r.Context(), release.ID, []VerificationItem{item}); err != nil {
		shared.JSONError(w, fmt.Sprintf("persist owner observation: %v", err), http.StatusServiceUnavailable)
		return
	}
	status := release.Status
	if !item.Match && status != StatusAmbiguous {
		status = StatusVerifyFailed
	}
	if err := h.repo.UpdateStatus(r.Context(), release.ID, status); err != nil {
		shared.JSONError(w, fmt.Sprintf("persist observation status: %v", err), http.StatusServiceUnavailable)
		return
	}
	release.VerificationEvidence = []VerificationItem{item}
	release.Status = status
	shared.JSONOK(w, release)
}
