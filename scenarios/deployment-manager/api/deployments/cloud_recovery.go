package deployments

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"deployment-manager/releases"

	"connectrpc.com/connect"
	s2cdeploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
)

type cloudRecoveryEnvelope struct {
	Receipt CloudRecoveryReceipt `json:"receipt"`
}

func (r *CloudRecoveryReceipt) matches(request *CloudRecoveryRequest) bool {
	return r.DeploymentID == request.DeploymentID && r.Action == request.Action
}

func (r *CloudRecoveryReceipt) inProgress() bool {
	return r.Outcome == "pending" || r.Outcome == "running"
}

// Apply the same effect proof whether it arrived immediately or after polling.
func (r *CloudRecoveryReceipt) effect(owner string) (*CloudRecoveryReceipt, error) {
	if r.SchemaVersion != 1 || r.ExternalReceipt == "" || r.ObservedAt.IsZero() || r.DryRun || !validCloudRecoveryOutcome(r.Action, *r) {
		return nil, fmt.Errorf("%s returned an incomplete effect receipt", owner)
	}
	return r, nil
}

func (c *HTTPCloudHealthClient) RecoverCloud(ctx context.Context, request *CloudRecoveryRequest) (*CloudRecoveryReceipt, error) {
	if request == nil || !cloudFieldsPresent(request.DeploymentID, request.Action) {
		return nil, fmt.Errorf("cloud recovery requires deployment and action identity")
	}
	payload := map[string]interface{}{
		"action":                 request.Action,
		"expected_bundle_sha256": request.ExpectedBundleSHA,
		"repair_bundle_sha256":   request.RepairBundleSHA,
		"data_compatibility":     request.DataCompatibility,
		"idempotency_key":        request.IdempotencyKey,
		"confirmation":           request.Confirmation,
		"dry_run":                request.DryRun,
		"review_ref":             request.ReviewKey,
		"release_digest":         request.ReleaseDigest,
		"preview_ref":            request.PreviewRef,
	}
	var envelope cloudRecoveryEnvelope
	if err := c.cloudJSON(ctx, http.MethodPost, "/api/v1/deployments/"+url.PathEscape(request.DeploymentID)+"/recovery", payload, http.StatusOK, &envelope); err != nil {
		return nil, fmt.Errorf("recover cloud deployment %s: %w", request.DeploymentID, err)
	}
	if !envelope.Receipt.matches(request) {
		return nil, fmt.Errorf("cloud recovery receipt does not match requested identity")
	}
	if request.DryRun {
		if !envelope.Receipt.DryRun || envelope.Receipt.Outcome != "preview" {
			return nil, fmt.Errorf("cloud recovery preview returned an invalid receipt")
		}
		return &envelope.Receipt, nil
	}
	if envelope.Receipt.inProgress() {
		if strings.TrimSpace(envelope.Receipt.OperationID) == "" {
			return nil, fmt.Errorf("cloud recovery returned an in-progress receipt without an operation identity")
		}
		return c.waitForCloudRecovery(ctx, request, envelope.Receipt.OperationID)
	}
	return envelope.Receipt.effect("cloud recovery")
}

func (c *HTTPCloudHealthClient) waitForCloudRecovery(ctx context.Context, request *CloudRecoveryRequest, operationID string) (*CloudRecoveryReceipt, error) {
	ticker := c.cloudPollTicker()
	defer ticker.Stop()
	path := "/api/v1/deployments/" + url.PathEscape(request.DeploymentID) + "/recovery/" + url.PathEscape(operationID)
	for {
		var envelope cloudRecoveryEnvelope
		if err := c.cloudJSON(ctx, http.MethodGet, path, nil, http.StatusOK, &envelope); err != nil {
			return nil, fmt.Errorf("read cloud recovery operation %s: %w", operationID, err)
		}
		if !envelope.Receipt.matches(request) || envelope.Receipt.OperationID != operationID {
			return nil, fmt.Errorf("cloud recovery operation returned a mismatched receipt")
		}
		if envelope.Receipt.Outcome == "failed" {
			return nil, fmt.Errorf("%s", cmp.Or(envelope.Receipt.Error, "cloud recovery operation failed"))
		}
		if !envelope.Receipt.inProgress() {
			return envelope.Receipt.effect("cloud recovery operation")
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for cloud recovery operation %s: %w", operationID, ctx.Err())
		case <-ticker.C:
		}
	}
}

// GetCloudRecoveryOperation reads one exact human-started S2C recovery.
func (c *HTTPCloudHealthClient) GetCloudRecoveryOperation(ctx context.Context, deploymentID, operationID string) (*releases.CloudRecoveryOperation, error) {
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.GetDeploymentRecoveryOperation(ctx, connect.NewRequest(&s2cdeploymentsv1.GetDeploymentRecoveryOperationRequest{DeploymentId: deploymentID, OperationId: operationID}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read S2C recovery operation %q: %w", operationID, err)
	}
	return s2cRecoveryOperationFromProto(response.Msg), nil
}

// FindCloudRecoveryOperation reconciles a human-started operation whose first
// readback was lost, using only DM's persisted stable key.
func (c *HTTPCloudHealthClient) FindCloudRecoveryOperation(ctx context.Context, deploymentID, idempotencyKey string) (*releases.CloudRecoveryOperation, error) {
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.FindDeploymentRecoveryOperation(ctx, connect.NewRequest(&s2cdeploymentsv1.FindDeploymentRecoveryOperationRequest{DeploymentId: deploymentID, IdempotencyKey: idempotencyKey}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find S2C recovery by stable key: %w", err)
	}
	return s2cRecoveryOperationFromProto(response.Msg), nil
}

func s2cRecoveryOperationFromProto(value *s2cdeploymentsv1.DeploymentRecoveryOperation) *releases.CloudRecoveryOperation {
	if value == nil {
		return nil
	}
	return &releases.CloudRecoveryOperation{
		DeploymentID: value.GetDeploymentId(), OperationID: value.GetOperationId(), IdempotencyKey: value.GetIdempotencyKey(),
		Action: value.GetAction(), Status: value.GetStatus(), ExpectedCurrentBundleSHA256: value.GetExpectedCurrentBundleSha256(),
		LastGoodReleaseDigest: value.GetLastGoodReleaseDigest(), ReleaseDigest: value.GetReleaseDigest(), ReviewRef: value.GetReviewRef(), PreviewRef: value.GetPreviewRef(),
		DataCompatibility: value.GetDataCompatibility(), ReceiptJSON: json.RawMessage(value.GetReceiptJson()), Error: value.GetError(),
	}
}

var _ releases.CloudRecoveryOperationReader = (*HTTPCloudHealthClient)(nil)

func validCloudRecoveryOutcome(action string, receipt CloudRecoveryReceipt) bool {
	if action != "halt" && strings.TrimSpace(receipt.BundleSHA256) == "" {
		return false
	}
	switch action {
	case "halt":
		return receipt.Outcome == "halted" && receipt.Health == "stopped"
	case "rollback":
		return receipt.Outcome == "rolled_back" && receipt.Health == "healthy"
	case "forward_repair":
		return receipt.Outcome == "forward_repaired" && receipt.Health == "healthy"
	default:
		return false
	}
}
