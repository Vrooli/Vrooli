package deployments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type cloudOperationStanding struct {
	OperationID         string                        `json:"operation_id"`
	OperationIDCamel    string                        `json:"operationId"`
	DeploymentID        string                        `json:"deployment_id"`
	DeploymentIDCamel   string                        `json:"deploymentId"`
	RequestKey          string                        `json:"request_key"`
	RequestKeyCamel     string                        `json:"requestKey"`
	State               string                        `json:"state"`
	ErrorMessage        string                        `json:"error_message,omitempty"`
	StepReceipts        []cloudOperationStepReceipt   `json:"step_receipts,omitempty"`
	StepReceiptsCamel   []cloudOperationStepReceipt   `json:"stepReceipts,omitempty"`
	UnknownEffects      []cloudOperationUnknownEffect `json:"unknown_effects,omitempty"`
	UnknownEffectsCamel []cloudOperationUnknownEffect `json:"unknownEffects,omitempty"`
	ActiveStep          string                        `json:"active_step,omitempty"`
	ActiveStepCamel     string                        `json:"activeStep,omitempty"`
	Error               struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type cloudOperationStepReceipt struct {
	Step    string `json:"step"`
	Outcome string `json:"outcome"`
	Source  string `json:"source,omitempty"`
	Fence   uint64 `json:"fence,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Error   string `json:"error,omitempty"`
}

type cloudOperationUnknownEffect struct {
	Step   string `json:"step"`
	Reason string `json:"reason,omitempty"`
}

func (s *cloudOperationStanding) normalize() {
	if s.OperationID == "" {
		s.OperationID = s.OperationIDCamel
	}
	if s.DeploymentID == "" {
		s.DeploymentID = s.DeploymentIDCamel
	}
	if s.RequestKey == "" {
		s.RequestKey = s.RequestKeyCamel
	}
	if s.ActiveStep == "" {
		s.ActiveStep = s.ActiveStepCamel
	}
	if len(s.StepReceipts) == 0 {
		s.StepReceipts = s.StepReceiptsCamel
	}
	if len(s.UnknownEffects) == 0 {
		s.UnknownEffects = s.UnknownEffectsCamel
	}
}

func (c *HTTPCloudHealthClient) cloudOperationStanding(ctx context.Context, operationID string) (cloudOperationStanding, error) {
	var standing cloudOperationStanding
	path := "/vrooli.scenario_to_cloud.v1.operations.OperationsService/GetOperation"
	if err := c.cloudJSON(ctx, http.MethodPost, path, map[string]string{"operation_id": operationID}, http.StatusOK, &standing); err != nil {
		return standing, err
	}
	standing.normalize()
	if standing.ErrorMessage == "" {
		standing.ErrorMessage = standing.Error.Message
	}
	return standing, nil
}

type managedDNSProjection struct {
	State          string
	Reason         string
	EvidenceSHA256 string
}

func managedDNSConfigured(manifest json.RawMessage) bool {
	var value struct {
		Edge struct {
			ManagedDNSProfile string `json:"managed_dns_profile"`
		} `json:"edge"`
	}
	if json.Unmarshal(manifest, &value) != nil {
		return false
	}
	return strings.TrimSpace(value.Edge.ManagedDNSProfile) != ""
}

func projectManagedDNSStanding(standing cloudOperationStanding) managedDNSProjection {
	const stepID = "edge.dns.ensure"
	var receipts []cloudOperationStepReceipt
	var unknown []cloudOperationUnknownEffect
	for _, receipt := range standing.StepReceipts {
		if receipt.Step == stepID {
			receipts = append(receipts, receipt)
		}
	}
	for _, effect := range standing.UnknownEffects {
		if effect.Step == stepID {
			unknown = append(unknown, effect)
		}
	}
	if len(receipts) > 1 || (len(receipts) > 0 && len(unknown) > 0) {
		return dnsProjection("ambiguous", "S2C returned contradictory managed DNS step evidence", receipts, unknown)
	}
	if len(unknown) > 0 {
		return dnsProjection("ambiguous", "S2C could not determine whether the managed DNS effect completed", nil, unknown)
	}
	if len(receipts) == 1 {
		receipt := receipts[0]
		switch receipt.Outcome {
		case "succeeded", "unchanged":
			return dnsProjection("succeeded", "S2C committed the managed DNS step receipt", receipts, nil)
		case "failed":
			return dnsProjection("failed", nonEmptyOr(receipt.Error, "S2C committed a failed managed DNS step"), receipts, nil)
		case "unknown":
			return dnsProjection("ambiguous", nonEmptyOr(receipt.Error, "S2C marked the managed DNS outcome unknown"), receipts, nil)
		default:
			return dnsProjection("ambiguous", "S2C returned an unsupported managed DNS step outcome", receipts, nil)
		}
	}
	if standing.ActiveStep == stepID || (standing.State != "succeeded" && standing.State != "failed" && standing.State != "failed_recovery" && standing.State != "cancelled") {
		return managedDNSProjection{State: "pending", Reason: "S2C has not committed a managed DNS step receipt"}
	}
	if standing.State == "failed" || standing.State == "failed_recovery" || standing.State == "cancelled" {
		return managedDNSProjection{State: "not_reached", Reason: "S2C ended before committing a managed DNS step receipt"}
	}
	return managedDNSProjection{State: "ambiguous", Reason: "S2C operation succeeded without the configured managed DNS step receipt"}
}

func nonEmptyOr(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func dnsProjection(state, reason string, receipts []cloudOperationStepReceipt, unknown []cloudOperationUnknownEffect) managedDNSProjection {
	value := struct {
		Receipts []cloudOperationStepReceipt   `json:"receipts,omitempty"`
		Unknown  []cloudOperationUnknownEffect `json:"unknown_effects,omitempty"`
	}{receipts, unknown}
	encoded, _ := json.Marshal(value)
	digest := sha256.Sum256(encoded)
	return managedDNSProjection{State: state, Reason: reason, EvidenceSHA256: "sha256:" + hex.EncodeToString(digest[:])}
}

func managedDNSStandingDigest(standing cloudOperationStanding) string {
	value := struct {
		OperationID    string                        `json:"operation_id"`
		DeploymentID   string                        `json:"deployment_id"`
		RequestKey     string                        `json:"request_key"`
		State          string                        `json:"state"`
		ActiveStep     string                        `json:"active_step,omitempty"`
		StepReceipts   []cloudOperationStepReceipt   `json:"step_receipts,omitempty"`
		UnknownEffects []cloudOperationUnknownEffect `json:"unknown_effects,omitempty"`
	}{standing.OperationID, standing.DeploymentID, standing.RequestKey, standing.State, standing.ActiveStep, standing.StepReceipts, standing.UnknownEffects}
	encoded, _ := json.Marshal(value)
	digest := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func mergeManagedDNSReadback(oldState, oldReason, oldDigest, newState, newReason, newDigest string) (string, string, string) {
	if oldState == "" || oldState == "pending" || oldState == "ambiguous" {
		return newState, newReason, newDigest
	}
	if oldState == newState && (oldDigest == "" || oldDigest == newDigest) {
		return newState, newReason, newDigest
	}
	if (oldState == "succeeded" || oldState == "failed") && oldState == newState && oldDigest == newDigest {
		return oldState, oldReason, oldDigest
	}
	return "ambiguous", "new S2C DNS evidence conflicts with previously persisted " + oldState + " standing", newDigest
}

func (c *HTTPCloudHealthClient) progress(request *CloudDeploymentRequest, update CloudStepProgress) error {
	if request.OnProgress == nil {
		return nil
	}
	return request.OnProgress(update)
}

func (c *HTTPCloudHealthClient) findCloudOperation(ctx context.Context, deploymentID, requestKey string) (string, error) {
	if strings.TrimSpace(requestKey) == "" {
		return "", fmt.Errorf("stable request key is required")
	}
	var response struct {
		Operations []struct {
			OperationID      string `json:"operation_id"`
			OperationIDCamel string `json:"operationId"`
			RequestKey       string `json:"request_key"`
			RequestKeyCamel  string `json:"requestKey"`
		} `json:"operations"`
	}
	path := "/vrooli.scenario_to_cloud.v1.operations.OperationsService/ListDeploymentOperations"
	if err := c.cloudJSON(ctx, http.MethodPost, path, map[string]string{"deployment_id": deploymentID}, http.StatusOK, &response); err != nil {
		return "", err
	}
	for _, op := range response.Operations {
		key := op.RequestKey
		if key == "" {
			key = op.RequestKeyCamel
		}
		if key == requestKey {
			id := op.OperationID
			if id == "" {
				id = op.OperationIDCamel
			}
			if id == "" {
				return "", fmt.Errorf("matching cloud operation has no identity")
			}
			return id, nil
		}
	}
	return "", nil
}

// cloudEvidence reads the owner's per-cell dispositions and publication for
// the deployed release. Absence is returned as nil so the caller decides
// (it refuses promotion); it is never synthesised into a pass.
func (c *HTTPCloudHealthClient) cloudEvidence(ctx context.Context, deploymentID, releaseDigest string) (*CloudEvidenceSummary, *CloudPublication) {
	var summary *CloudEvidenceSummary
	if strings.TrimSpace(releaseDigest) != "" {
		var envelope struct {
			Evidence *CloudEvidenceSummary `json:"evidence"`
		}
		path := "/api/v1/deployments/" + url.PathEscape(deploymentID) + "/evidence?release_digest=" + url.QueryEscape(releaseDigest)
		if err := c.cloudJSON(ctx, http.MethodGet, path, nil, http.StatusOK, &envelope); err == nil {
			summary = envelope.Evidence
		} else if c.log != nil {
			c.log("cloud evidence unavailable", map[string]interface{}{"deployment_id": deploymentID, "error": err.Error()})
		}
	}
	var publication *CloudPublication
	var pubEnvelope struct {
		Publication *CloudPublication `json:"publication"`
	}
	if err := c.cloudJSON(ctx, http.MethodGet, "/api/v1/deployments/"+url.PathEscape(deploymentID)+"/publication", nil, http.StatusOK, &pubEnvelope); err == nil {
		publication = pubEnvelope.Publication
	}
	return summary, publication
}
