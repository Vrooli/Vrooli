package deployments

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	healthv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/health"
)

func projectCertificateLifecycle(result *CloudHealthResult, obs *healthv1.HealthObservation) {
	blocked := func(reason string) {
		result.CertificateLifecycleState = "blocked"
		result.CertificateLifecycleReason = reason
	}
	if obs == nil || obs.GetCertificateLifecycle() == nil {
		blocked("S2C health observation has no certificate lifecycle sample bound to deployment, target, release and observation")
		return
	}
	c := obs.GetCertificateLifecycle()
	if c.GetObservedAt() == nil || !c.GetObservedAt().IsValid() || c.GetNotAfter() == nil || !c.GetNotAfter().IsValid() || obs.GetTargetId() == "" || obs.GetObservedReleaseDigest() == "" {
		blocked("certificate lifecycle sample is missing expiry, sample time or deployment/target/release identity")
		return
	}
	observedAt, notAfter := c.GetObservedAt().AsTime().UTC(), c.GetNotAfter().AsTime().UTC()
	if observedAt.After(time.Now().Add(time.Minute)) || time.Since(observedAt) > DefaultCloudHealthMaxAge || notAfter.IsZero() {
		blocked("certificate lifecycle sample is stale, future-dated or invalid")
		return
	}
	if c.GetRenewalState() != "blocked" || (c.GetCertificateState() != "valid" && c.GetCertificateState() != "expired") {
		blocked("certificate lifecycle state is unsupported or malformed")
		return
	}
	if (c.GetCertificateState() == "valid") != notAfter.After(observedAt) {
		blocked("certificate state contradicts expiry in the same sample")
		return
	}
	material := strings.Join([]string{obs.GetDeploymentId(), obs.GetTargetId(), normalizeDigest(obs.GetObservedReleaseDigest()), observedAt.Format(time.RFC3339Nano), notAfter.Format(time.RFC3339Nano), c.GetCertificateState(), c.GetRenewalState(), c.GetReasonCode()}, "\x00")
	digest := sha256.Sum256([]byte(material))
	result.CertificateNotAfter = notAfter
	result.CertificateObservedAt = observedAt
	result.CertificateRenewalState = c.GetRenewalState()
	result.CertificateEvidenceSHA256 = "sha256:" + hex.EncodeToString(digest[:])
	result.CertificateLifecycleState = c.GetCertificateState()
	result.CertificateLifecycleReason = c.GetReasonCode()
}

// projectTLSHealthCheck retains only the exact TLS check from the same typed
// deployment/release observation. The digest binds its verdict to the sample
// identity and producer timestamp without retaining arbitrary check detail.
func projectTLSHealthCheck(obs *healthv1.HealthObservation) (string, string, string) {
	if obs == nil {
		return "ambiguous", "health observation is absent", ""
	}
	var found *healthv1.HealthCheck
	for _, check := range obs.GetChecks() {
		if check == nil || check.GetId() != "edge_tls" {
			continue
		}
		if found != nil {
			return "ambiguous", "health observation contains duplicate edge_tls checks", ""
		}
		found = check
	}
	if found == nil || obs.GetDeploymentId() == "" || obs.GetTargetId() == "" || obs.GetObservedReleaseDigest() == "" || obs.GetObservedAt() == nil {
		return "ambiguous", "exact edge_tls check or its deployment, target, release, or observation time is missing", ""
	}
	status := "ambiguous"
	switch found.GetStatus() {
	case healthv1.CheckStatus_CHECK_STATUS_PASSED:
		status = "healthy"
	case healthv1.CheckStatus_CHECK_STATUS_WARNED:
		status = "degraded"
	case healthv1.CheckStatus_CHECK_STATUS_FAILED:
		status = "unhealthy"
	case healthv1.CheckStatus_CHECK_STATUS_UNAVAILABLE:
		status = "unknown"
	case healthv1.CheckStatus_CHECK_STATUS_SKIPPED:
		status = "not_applicable"
	}
	reason := strings.TrimSpace(found.GetReasonCode())
	if detail := strings.TrimSpace(found.GetDetail()); detail != "" {
		if reason != "" {
			reason += ": "
		}
		reason += detail
	}
	if reason == "" {
		reason = "edge_tls check status " + found.GetStatus().String()
	}
	evidence, err := json.Marshal(struct {
		DeploymentID  string `json:"deployment_id"`
		TargetID      string `json:"target_id"`
		ReleaseDigest string `json:"release_digest"`
		ObservedAt    string `json:"observed_at"`
		Status        string `json:"status"`
		ReasonCode    string `json:"reason_code"`
		Detail        string `json:"detail"`
	}{obs.GetDeploymentId(), obs.GetTargetId(), obs.GetObservedReleaseDigest(), obs.GetObservedAt().AsTime().UTC().Format(time.RFC3339Nano), found.GetStatus().String(), found.GetReasonCode(), found.GetDetail()})
	if err != nil {
		return "ambiguous", "edge_tls evidence could not be encoded", ""
	}
	digest := sha256.Sum256(evidence)
	return status, reason, "sha256:" + hex.EncodeToString(digest[:])
}
