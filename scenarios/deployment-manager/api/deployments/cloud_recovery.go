package deployments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"deployment-manager/releases"

	"connectrpc.com/connect"
	s2cdeploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
)

func (c *HTTPCloudHealthClient) RecoverCloud(ctx context.Context, request *CloudRecoveryRequest) (*CloudRecoveryReceipt, error) {
	if request == nil || strings.TrimSpace(request.DeploymentID) == "" || strings.TrimSpace(request.Action) == "" {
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
	var envelope struct {
		Receipt CloudRecoveryReceipt `json:"receipt"`
	}
	if err := c.cloudJSON(ctx, http.MethodPost, "/api/v1/deployments/"+url.PathEscape(request.DeploymentID)+"/recovery", payload, http.StatusOK, &envelope); err != nil {
		return nil, fmt.Errorf("recover cloud deployment %s: %w", request.DeploymentID, err)
	}
	if envelope.Receipt.DeploymentID != request.DeploymentID || envelope.Receipt.Action != request.Action {
		return nil, fmt.Errorf("cloud recovery receipt does not match requested identity")
	}
	if request.DryRun {
		if !envelope.Receipt.DryRun || envelope.Receipt.Outcome != "preview" {
			return nil, fmt.Errorf("cloud recovery preview returned an invalid receipt")
		}
		return &envelope.Receipt, nil
	}
	if envelope.Receipt.Outcome == "pending" || envelope.Receipt.Outcome == "running" {
		if strings.TrimSpace(envelope.Receipt.OperationID) == "" {
			return nil, fmt.Errorf("cloud recovery returned an in-progress receipt without an operation identity")
		}
		return c.waitForCloudRecovery(ctx, request, envelope.Receipt.OperationID)
	}
	if envelope.Receipt.SchemaVersion != 1 || !validCloudRecoveryOutcome(request.Action, envelope.Receipt) || envelope.Receipt.ExternalReceipt == "" || envelope.Receipt.ObservedAt.IsZero() || envelope.Receipt.DryRun {
		return nil, fmt.Errorf("cloud recovery returned an incomplete effect receipt")
	}
	return &envelope.Receipt, nil
}

func (c *HTTPCloudHealthClient) waitForCloudRecovery(ctx context.Context, request *CloudRecoveryRequest, operationID string) (*CloudRecoveryReceipt, error) {
	pollInterval := c.pollInterval
	if pollInterval <= 0 {
		pollInterval = cloudDeploymentPollInterval
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		var envelope struct {
			Receipt CloudRecoveryReceipt `json:"receipt"`
		}
		path := "/api/v1/deployments/" + url.PathEscape(request.DeploymentID) + "/recovery/" + url.PathEscape(operationID)
		if err := c.cloudJSON(ctx, http.MethodGet, path, nil, http.StatusOK, &envelope); err != nil {
			return nil, fmt.Errorf("read cloud recovery operation %s: %w", operationID, err)
		}
		if envelope.Receipt.DeploymentID != request.DeploymentID || envelope.Receipt.Action != request.Action || envelope.Receipt.OperationID != operationID {
			return nil, fmt.Errorf("cloud recovery operation returned a mismatched receipt")
		}
		switch envelope.Receipt.Outcome {
		case "pending", "running":
		case "failed":
			message := envelope.Receipt.Error
			if message == "" {
				message = "cloud recovery operation failed"
			}
			return nil, fmt.Errorf("%s", message)
		default:
			if envelope.Receipt.SchemaVersion != 1 || !validCloudRecoveryOutcome(request.Action, envelope.Receipt) || envelope.Receipt.ExternalReceipt == "" || envelope.Receipt.ObservedAt.IsZero() || envelope.Receipt.DryRun {
				return nil, fmt.Errorf("cloud recovery operation returned an incomplete effect receipt")
			}
			return &envelope.Receipt, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for cloud recovery operation %s: %w", operationID, ctx.Err())
		case <-ticker.C:
		}
	}
}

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
