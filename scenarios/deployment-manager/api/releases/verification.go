package releases

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/targetmodel"
)

// ErrCloudObservationUnavailable identifies a retryable health owner failure.
var ErrCloudObservationUnavailable = errors.New("current cloud service health is unavailable")

// Verify reruns the download verifier only for desktop publications.
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	release, cloud := h.verificationRelease(w, r)
	if release == nil {
		return
	}
	if cloud != nil {
		shared.JSONError(w, "This release publishes a cloud service. "+cloudObservationAction(release), http.StatusPreconditionFailed)
		return
	}
	h.verifyDownloads(w, r, release)
}

// Reconcile checks what is serving now. A cloud observation can neither
// replace the publication proof nor resolve an interrupted operation.
func (h *Handler) Reconcile(w http.ResponseWriter, r *http.Request) {
	release, cloud := h.verificationRelease(w, r)
	if release == nil {
		return
	}
	if cloud != nil {
		h.reconcileOwnerObservation(w, r, release, cloud)
		return
	}
	h.verifyDownloads(w, r, release)
}

func (h *Handler) verificationRelease(w http.ResponseWriter, r *http.Request) (*Release, *cloudPublication) {
	if !h.requireExecutionAuthorization(w, r) {
		return nil, nil
	}
	id := strings.TrimSpace(mux.Vars(r)["release_id"])
	release, err := h.repo.Get(r.Context(), id)
	if err != nil || release == nil {
		shared.JSONError(w, "release not found", http.StatusNotFound)
		return nil, nil
	}
	return h.releaseVerificationTarget(w, r, release)
}

func (h *Handler) releaseVerificationTarget(w http.ResponseWriter, r *http.Request, release *Release) (*Release, *cloudPublication) {
	if h.identity == nil || release.DestinationRevisionID == "" {
		// Pre-ledger desktop releases have no destination revision.
		if release.DeploymentID != "" {
			shared.JSONError(w, "Restore the release destination before checking the server.", http.StatusPreconditionFailed)
			return nil, nil
		}
		return release, nil
	}
	destination, err := h.identity.GetDestinationRevision(r.Context(), release.DestinationRevisionID)
	if err != nil || destination == nil || destination.ID != release.DestinationRevisionID {
		shared.JSONError(w, "Restore the saved destination revision before checking this release.", http.StatusPreconditionFailed)
		return nil, nil
	}
	switch canonicalDestinationKind(destination.Revision.Kind) {
	case "lpbs":
		return release, nil
	case "cloud", "cloud-provision":
		return release, h.standaloneCloudPublication(r.Context(), release, destination)
	default:
		shared.JSONError(w, "This destination has no supported release verifier.", http.StatusPreconditionFailed)
		return nil, nil
	}
}

func (h *Handler) verifyDownloads(w http.ResponseWriter, r *http.Request, rel *Release) {
	if h.verifier == nil || h.lpbsConfig == nil {
		shared.JSONError(w, "lpbs verify client not configured", http.StatusServiceUnavailable)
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
	var windowsDigest string
	if platform, _, _ := targetmodel.ProjectDesktopPlatform(p.Platform); identityBound && platform == "windows" {
		failure := VerificationItem{Platform: p.Platform, Channel: rel.Channel, ExpectedVersion: rel.ReleaseVersion, CheckedAt: time.Now().UTC(), Error: "reviewed Windows package identity is unavailable"}
		if h.identity == nil {
			return failure, false
		}
		candidate, err := h.identity.GetCandidate(r.Context(), rel.CandidateID)
		if err != nil || candidate == nil || candidate.ID != rel.CandidateID || candidate.ArtifactManifestDigest != rel.ArtifactDigest {
			return failure, false
		}
		id, err := candidate.Candidate.Identity()
		if err != nil || id != rel.CandidateID {
			return failure, false
		}
		windowsDigest, err = candidate.Candidate.WindowsPackageDigest(p.Platform, rel.ReleaseVersion)
		if err != nil {
			return failure, false
		}
	}
	out, verr := h.verifier.Verify(r.Context(), &VerifyCall{
		ExpectedWindowsPackageDigest: windowsDigest,
		AppKey:                       appKey,
		Channel:                      rel.Channel,
		Platform:                     p.Platform,
		ExpectedVersion:              rel.ReleaseVersion,
		ExpectedSHA512:               expectedSHA512,
		Deep:                         windowsDigest != "" || r.URL.Query().Get("deep") == "true",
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

func cloudObservationAction(release *Release) string {
	if release.OperationID != operationIDForRelease(release.ID) {
		return "Restore the saved operation before checking service health."
	}
	return "For current service health, run deployment-manager releases observe-cloud-health " + release.OperationID
}

func (h *Handler) reconcileOwnerObservation(w http.ResponseWriter, r *http.Request, release *Release, cloud *cloudPublication) {
	if cloud.step == nil {
		shared.JSONError(w, "The release has no matching cloud operation. "+cloudObservationAction(release), http.StatusPreconditionFailed)
		return
	}
	provider, ok := h.orch.(ReleaseObservationProvider)
	if !ok {
		shared.JSONError(w, "The cloud health owner is unavailable. "+cloudObservationAction(release), http.StatusServiceUnavailable)
		return
	}
	observation, err := provider.ObserveRelease(r.Context(), release)
	if err != nil {
		status := http.StatusPreconditionFailed
		if errors.Is(err, ErrCloudObservationUnavailable) {
			status = http.StatusServiceUnavailable
		}
		shared.JSONError(w, fmt.Sprintf("Service check failed (%v). %s", err, cloudObservationAction(release)), status)
		return
	}
	if !cloud.confirmedBundle(observation) || !observation.Healthy {
		shared.JSONError(w, "The service check could not confirm the published bundle on this server. "+cloudObservationAction(release), http.StatusPreconditionFailed)
		return
	}
	shared.JSONOK(w, release)
}
