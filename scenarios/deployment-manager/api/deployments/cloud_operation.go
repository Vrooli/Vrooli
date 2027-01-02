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

	operationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations/operationsv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type cloudOperationStanding struct {
	OperationID    string                        `json:"operation_id"`
	DeploymentID   string                        `json:"deployment_id"`
	RequestKey     string                        `json:"request_key"`
	State          string                        `json:"state"`
	ErrorMessage   string                        `json:"error_message,omitempty"`
	StepReceipts   []cloudOperationStepReceipt   `json:"step_receipts,omitempty"`
	UnknownEffects []cloudOperationUnknownEffect `json:"unknown_effects,omitempty"`
	ActiveStep     string                        `json:"active_step,omitempty"`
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

// Use the owner's schema on both reads. Protobuf JSON accepts both field
// spellings and preserves uint64 fences through their decimal representation.
// Keep cloudJSON's bounded responses, operator identity and safe error classes.
func (c *HTTPCloudHealthClient) readOperation(ctx context.Context, procedure string, request, response proto.Message) error {
	body, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(request)
	if err != nil {
		return fmt.Errorf("encode cloud operation request: %w", err)
	}
	var raw json.RawMessage
	if err := c.cloudJSON(ctx, http.MethodPost, procedure, json.RawMessage(body), http.StatusOK, &raw); err != nil {
		return err
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, response); err != nil {
		return fmt.Errorf("invalid Scenario to Cloud operation response")
	}
	return nil
}

func (c *HTTPCloudHealthClient) cloudOperationStanding(ctx context.Context, operationID string) (cloudOperationStanding, error) {
	var owner operationsv1.OperationStanding
	if err := c.readOperation(ctx, operationsv1connect.OperationsServiceGetOperationProcedure, &operationsv1.GetOperationRequest{OperationId: operationID}, &owner); err != nil {
		return cloudOperationStanding{}, err
	}
	// Keep the durable DNS evidence projection stable across wire changes.
	s := cloudOperationStanding{OperationID: owner.GetOperationId(), DeploymentID: owner.GetDeploymentId(), RequestKey: owner.GetRequestKey(), State: owner.GetState(), ActiveStep: owner.GetActiveStep(), ErrorMessage: owner.GetError().GetMessage()}
	for _, r := range owner.GetStepReceipts() {
		s.StepReceipts = append(s.StepReceipts, cloudOperationStepReceipt{Step: r.GetStep(), Outcome: r.GetOutcome(), Source: r.GetSource(), Fence: r.GetFence(), Detail: r.GetDetail(), Error: r.GetError()})
	}
	for _, u := range owner.GetUnknownEffects() {
		s.UnknownEffects = append(s.UnknownEffects, cloudOperationUnknownEffect{Step: u.GetStep(), Reason: u.GetReason()})
	}
	return s, nil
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

const managedDNSStep = "edge.dns.ensure"

func (standing cloudOperationStanding) managedDNSEvidence() ([]cloudOperationStepReceipt, []cloudOperationUnknownEffect) {
	var receipts []cloudOperationStepReceipt
	var unknown []cloudOperationUnknownEffect
	for _, receipt := range standing.StepReceipts {
		if receipt.Step == managedDNSStep {
			receipts = append(receipts, receipt)
		}
	}
	for _, effect := range standing.UnknownEffects {
		if effect.Step == managedDNSStep {
			unknown = append(unknown, effect)
		}
	}
	return receipts, unknown
}

func projectManagedDNSStanding(standing cloudOperationStanding) managedDNSProjection {
	receipts, unknown := standing.managedDNSEvidence()
	if len(receipts) > 1 || (len(receipts) > 0 && len(unknown) > 0) {
		return dnsProjection("ambiguous", "S2C returned contradictory managed DNS step evidence", receipts, unknown)
	}
	if len(unknown) > 0 {
		return dnsProjection("ambiguous", "S2C could not determine whether the managed DNS effect completed", nil, unknown)
	}
	if len(receipts) == 1 {
		return projectManagedDNSReceipt(receipts[0])
	}

	if standing.ActiveStep != managedDNSStep {
		switch standing.State {
		case "succeeded":
			return managedDNSProjection{State: "ambiguous", Reason: "S2C operation succeeded without the configured managed DNS step receipt"}
		case "failed", "failed_recovery", "cancelled":
			return managedDNSProjection{State: "not_reached", Reason: "S2C ended before committing a managed DNS step receipt"}
		}
	}
	return managedDNSProjection{State: "pending", Reason: "S2C has not committed a managed DNS step receipt"}
}

func projectManagedDNSReceipt(receipt cloudOperationStepReceipt) managedDNSProjection {
	receipts := []cloudOperationStepReceipt{receipt}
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

func mergeManagedDNSReadback(oldState, _, oldDigest, newState, newReason, newDigest string) (string, string, string) {
	if oldState == "" || oldState == "pending" || oldState == "ambiguous" {
		return newState, newReason, newDigest
	}
	if oldState == newState && (oldDigest == "" || oldDigest == newDigest) {
		return newState, newReason, newDigest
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
	var list operationsv1.ListDeploymentOperationsResponse
	if err := c.readOperation(ctx, operationsv1connect.OperationsServiceListDeploymentOperationsProcedure, &operationsv1.ListDeploymentOperationsRequest{DeploymentId: deploymentID}, &list); err != nil {
		return "", err
	}
	if list.GetDeploymentId() != "" && list.GetDeploymentId() != deploymentID {
		return "", fmt.Errorf("operation list belongs to a different deployment")
	}
	var id string
	for _, op := range list.GetOperations() {
		if op.GetRequestKey() != requestKey {
			continue
		}
		if op.GetDeploymentId() != "" && op.GetDeploymentId() != deploymentID {
			return "", fmt.Errorf("matching cloud operation belongs to a different deployment")
		}
		if id != "" {
			return "", fmt.Errorf("multiple cloud operations match the same request key")
		}
		id = strings.TrimSpace(op.GetOperationId())
		if id == "" {
			return "", fmt.Errorf("matching cloud operation has no identity")
		}
	}
	return id, nil
}

// Evidence covers the release and target. A governed publication, if one
// exists, must also belong to the operation that produced this receipt.
func (c *HTTPCloudHealthClient) cloudEvidence(ctx context.Context, receipt *CloudDeploymentReceipt) (*CloudEvidenceSummary, *CloudPublication, error) {
	deploymentID, releaseDigest := receipt.DeploymentID, receipt.ReleaseDigest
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
	var envelope struct {
		Publication *CloudPublication `json:"publication"`
	}
	path := "/api/v1/deployments/" + url.PathEscape(deploymentID) + "/publication?operation_id=" + url.QueryEscape(receipt.OperationID)
	if err := c.cloudJSON(ctx, http.MethodGet, path, nil, http.StatusOK, &envelope); err != nil {
		// Ordinary execute and candidate update admit an operation directly.
		if response, ok := err.(*cloudOwnerHTTPError); ok && response.status == http.StatusNotFound {
			return summary, nil, nil
		}
		return nil, nil, err
	}
	if !publicationMatchesReceipt(envelope.Publication, receipt) {
		return nil, nil, fmt.Errorf("cloud publication does not match the signed deployment operation")
	}
	return summary, envelope.Publication, nil
}

func publicationMatchesReceipt(pub *CloudPublication, receipt *CloudDeploymentReceipt) bool {
	return pub != nil && pub.OperationID != "" && pub.OperationID == receipt.OperationID &&
		pub.DeploymentID == receipt.DeploymentID && pub.TargetKey == receipt.TargetKey &&
		sameCloudDigest(pub.ReleaseDigest, receipt.ReleaseDigest)
}
