package deployments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DeployCloud creates a scenario-to-cloud deployment, starts its server-owned
// pipeline, and waits for the durable receipt. It never treats connection or
// an accepted execution request as deployment success.
func (c *HTTPCloudHealthClient) DeployCloud(ctx context.Context, request *CloudDeploymentRequest) (*CloudDeploymentReceipt, error) {
	if request == nil || len(bytes.TrimSpace(request.Manifest)) == 0 {
		return nil, fmt.Errorf("cloud deployment manifest is required")
	}
	dnsConfigured := managedDNSConfigured(request.Manifest)
	if strings.TrimSpace(request.ReviewedPlanDigest) != "" && strings.TrimSpace(request.ExistingDeploymentID) == "" {
		return nil, errors.New("reviewed existing-cloud update requires the deployment id bound by readiness")
	}
	createPayload := map[string]interface{}{
		"name":              request.Name,
		"manifest":          json.RawMessage(request.Manifest),
		"bundle_path":       request.BundlePath,
		"bundle_sha256":     request.BundleSHA256,
		"bundle_size_bytes": request.BundleSizeBytes,
	}
	if request.Review != nil {
		createPayload["review"] = request.Review
	}
	deploymentID := strings.TrimSpace(request.ExistingDeploymentID)
	if deploymentID == "" && strings.TrimSpace(request.ReviewedPlanDigest) == "" {
		var created struct {
			Deployment struct {
				ID string `json:"id"`
			} `json:"deployment"`
		}
		if err := c.cloudJSON(ctx, http.MethodPost, "/api/v1/deployments", createPayload, http.StatusCreated, &created); err != nil {
			return nil, fmt.Errorf("create cloud deployment: %w", err)
		}
		deploymentID = strings.TrimSpace(created.Deployment.ID)
		if deploymentID == "" {
			return nil, fmt.Errorf("create cloud deployment returned no deployment id")
		}
		if err := c.progress(request, CloudStepProgress{State: "deployment_ready", DeploymentID: deploymentID}); err != nil {
			return nil, fmt.Errorf("persist cloud deployment identity: %w", err)
		}
	}
	ownerOperationID := strings.TrimSpace(request.ExistingOperationID)
	if ownerOperationID == "" {
		// Read by deployment first. This reconciles an accepted S2C operation
		// whose 202 response was lost, before any retry can submit work again.
		foundID, lookupErr := c.findCloudOperation(ctx, deploymentID, request.RequestKey)
		if lookupErr != nil {
			return nil, fmt.Errorf("reconcile cloud operation: %w", lookupErr)
		}
		ownerOperationID = foundID
	}
	if ownerOperationID == "" && strings.TrimSpace(request.ReviewedPlanDigest) != "" {
		admission, err := c.ApplyCloudDeploymentUpdate(ctx, request)
		if err != nil {
			// A committed owner admission whose response was lost must attach by
			// the same stable key before any retry can submit work again.
			foundID, lookupErr := c.findCloudOperation(ctx, deploymentID, request.RequestKey)
			if lookupErr != nil {
				_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, Reason: lookupErr.Error()})
				return nil, fmt.Errorf("%w: update response failed (%v), owner read-back failed: %v", ErrCloudOperationAmbiguous, err, lookupErr)
			}
			ownerOperationID = foundID
			if ownerOperationID == "" {
				return nil, fmt.Errorf("apply reviewed cloud update: %w", err)
			}
		} else {
			ownerOperationID = admission.OperationID
		}
	}
	if ownerOperationID == "" {
		if strings.TrimSpace(request.ExistingDeploymentID) != "" && !request.DeploymentCreatedForThisRelease {
			return nil, errors.New("existing cloud deployment requires a reviewed update plan; refusing legacy execute path")
		}
		var started map[string]interface{}
		err := c.cloudJSON(ctx, http.MethodPost, "/api/v1/deployments/"+url.PathEscape(deploymentID)+"/execute", map[string]interface{}{
			"run_preflight": request.RunPreflight, "request_key": request.RequestKey,
		}, http.StatusAccepted, &started)
		if err != nil {
			// The admission transaction may have committed before the response
			// was lost. Query by the same stable key before declaring ambiguity.
			foundID, lookupErr := c.findCloudOperation(ctx, deploymentID, request.RequestKey)
			if lookupErr != nil {
				_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, Reason: lookupErr.Error()})
				return nil, fmt.Errorf("%w: execute response failed (%v), owner read-back failed: %v", ErrCloudOperationAmbiguous, err, lookupErr)
			}
			ownerOperationID = foundID
			if ownerOperationID == "" {
				return nil, fmt.Errorf("start cloud deployment %s: %w", deploymentID, err)
			}
		} else if id, _ := started["operation_id"].(string); strings.TrimSpace(id) != "" {
			ownerOperationID = strings.TrimSpace(id)
		}
		if ownerOperationID == "" {
			return nil, fmt.Errorf("start cloud deployment %s returned no operation identity", deploymentID)
		}
	}
	if err := c.progress(request, CloudStepProgress{State: "operation_admitted", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID}); err != nil {
		return nil, fmt.Errorf("persist cloud operation identity: %w", err)
	}
	// A resumed DM worker must reattach to the exact S2C operation it saved,
	// not infer that operation's state from the mutable deployment summary.
	// This read is observational and happens before any further polling or
	// receipt acceptance.
	treatAsReattach := strings.TrimSpace(request.ExistingOperationID) != ""
	observeManagedDNS := func() error {
		if !dnsConfigured {
			return nil
		}
		standing, err := c.cloudOperationStanding(ctx, ownerOperationID)
		if err != nil {
			_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID, ManagedDNSState: "ambiguous", ManagedDNSReason: "S2C managed DNS standing could not be read: " + err.Error()})
			return fmt.Errorf("%w: read managed DNS step standing: %v", ErrCloudOperationAmbiguous, err)
		}
		if standing.OperationID != ownerOperationID || standing.DeploymentID != deploymentID || standing.RequestKey != request.RequestKey {
			_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID, ManagedDNSState: "ambiguous", ManagedDNSReason: "S2C operation identity does not match the saved deployment and request key", ManagedDNSEvidenceSHA256: managedDNSStandingDigest(standing)})
			return fmt.Errorf("%w: S2C managed DNS standing identity does not match the saved request", ErrCloudOperationAmbiguous)
		}
		projection := projectManagedDNSStanding(standing)
		if projection.EvidenceSHA256 == "" {
			projection.EvidenceSHA256 = managedDNSStandingDigest(standing)
		}
		if err := c.progress(request, CloudStepProgress{State: "operation_admitted", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID, ManagedDNSState: projection.State, ManagedDNSReason: projection.Reason, ManagedDNSEvidenceSHA256: projection.EvidenceSHA256}); err != nil {
			return fmt.Errorf("persist managed DNS read-back: %w", err)
		}
		return nil
	}
	if treatAsReattach {
		standing, err := c.cloudOperationStanding(ctx, ownerOperationID)
		if err != nil {
			_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID, Reason: err.Error()})
			return nil, fmt.Errorf("%w: read persisted cloud operation: %v", ErrCloudOperationAmbiguous, err)
		}
		if standing.OperationID != ownerOperationID || standing.DeploymentID != deploymentID || standing.RequestKey != request.RequestKey {
			return nil, fmt.Errorf("%w: persisted cloud operation identity does not match the saved request", ErrCloudOperationAmbiguous)
		}
		if err := observeManagedDNS(); err != nil {
			return nil, err
		}
		switch standing.State {
		case "failed", "failed_recovery", "cancelled":
			return nil, fmt.Errorf("cloud operation %s ended %s: %s", ownerOperationID, standing.State, standing.ErrorMessage)
		case "admitted", "waiting_input", "running", "verifying", "reconciling", "recovering", "cancel_requested", "succeeded":
			// Keep observing through the deployment's owner-backed status and
			// receipt endpoints below. A succeeded operation still needs its
			// signed deployment receipt and health observation.
		default:
			return nil, fmt.Errorf("%w: cloud operation %s has unknown state %q", ErrCloudOperationAmbiguous, ownerOperationID, standing.State)
		}
	}

	pollInterval := c.pollInterval
	if pollInterval <= 0 {
		pollInterval = cloudDeploymentPollInterval
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if treatAsReattach {
			// The exact saved operation was already read and checked above. Do
			// not immediately repeat that read: resume through the same bounded
			// poll cadence used for subsequent observations, and let cancellation
			// return the durable progress captured by the initial read.
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("wait for cloud operation %s: %w", ownerOperationID, ctx.Err())
			case <-ticker.C:
			}
			standing, err := c.cloudOperationStanding(ctx, ownerOperationID)
			if err != nil {
				_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID, Reason: err.Error()})
				return nil, fmt.Errorf("%w: observe persisted cloud operation: %v", ErrCloudOperationAmbiguous, err)
			}
			if standing.OperationID != ownerOperationID || standing.DeploymentID != deploymentID || standing.RequestKey != request.RequestKey {
				return nil, fmt.Errorf("%w: observed cloud operation identity does not match the saved request", ErrCloudOperationAmbiguous)
			}
			if err := observeManagedDNS(); err != nil {
				return nil, err
			}
			switch standing.State {
			case "failed", "failed_recovery", "cancelled":
				return nil, fmt.Errorf("cloud operation %s ended %s: %s", ownerOperationID, standing.State, standing.ErrorMessage)
			case "succeeded":
				// Continue to the deployment's signed receipt and fresh health
				// read-back before DM treats the effect as complete.
			case "admitted", "waiting_input", "running", "verifying", "reconciling", "recovering", "cancel_requested":
				continue
			default:
				return nil, fmt.Errorf("%w: cloud operation %s has unknown state %q", ErrCloudOperationAmbiguous, ownerOperationID, standing.State)
			}
		}
		if !treatAsReattach {
			if err := observeManagedDNS(); err != nil {
				return nil, err
			}
		}
		status, err := c.cloudDeploymentStatus(ctx, deploymentID)
		if err != nil {
			return nil, err
		}
		switch status.Status {
		case "failed", "stopped":
			return nil, fmt.Errorf("cloud deployment %s ended %s: %s", deploymentID, status.Status, status.ErrorMessage)
		case "deployed":
			var envelope struct {
				Receipt CloudDeploymentReceipt `json:"receipt"`
			}
			receiptPath := "/api/v1/deployments/" + url.PathEscape(deploymentID) + "/receipt"
			if expected := strings.TrimSpace(request.ExpectedReleaseDigest); expected != "" {
				receiptPath += "?release_digest=" + url.QueryEscape(expected)
			}
			if err := c.cloudJSON(ctx, http.MethodGet, receiptPath, nil, http.StatusOK, &envelope); err != nil {
				return nil, fmt.Errorf("read cloud deployment receipt %s: %w", deploymentID, err)
			}
			if err := validateCloudReceipt(envelope.Receipt, deploymentID, request); err != nil {
				return nil, err
			}
			if c.receiptVerificationStrict {
				if c.receiptVerifier == nil {
					return nil, fmt.Errorf("cloud deployment %s receipt verifier is unavailable", deploymentID)
				}
				if err := envelope.Receipt.VerifySignature(ctx, c.receiptVerifier); err != nil {
					return nil, fmt.Errorf("cloud deployment %s receipt signature is invalid: %w", deploymentID, err)
				}
			}
			// The receipt's health field is derived from the deployment
			// record's status; only the typed observation proves the
			// target is running the delivered release now.
			health, err := c.CheckDeploymentHealth(ctx, DeploymentHealthRequest{
				DeploymentID:          deploymentID,
				ExpectedReleaseDigest: envelope.Receipt.BundleSHA256,
			})
			if err != nil {
				return nil, fmt.Errorf("observe cloud deployment %s health: %w", deploymentID, err)
			}
			if !health.Healthy {
				return nil, fmt.Errorf("cloud deployment %s receipt is not backed by a healthy current observation: %s", deploymentID, health.Explain())
			}
			receipt := envelope.Receipt
			receipt.Evidence, receipt.Publication = c.cloudEvidence(ctx, deploymentID, receipt.ReleaseDigest)
			encodedReceipt, _ := json.Marshal(struct {
				Receipt     CloudDeploymentReceipt `json:"receipt"`
				Evidence    *CloudEvidenceSummary  `json:"evidence,omitempty"`
				Publication *CloudPublication      `json:"publication,omitempty"`
			}{Receipt: receipt, Evidence: receipt.Evidence, Publication: receipt.Publication})
			if err := c.progress(request, CloudStepProgress{State: "receipt_verified", DeploymentID: deploymentID, OwnerOperationID: ownerOperationID, Receipt: encodedReceipt}); err != nil {
				return nil, fmt.Errorf("persist verified cloud receipt: %w", err)
			}
			return &receipt, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for cloud deployment %s: %w", deploymentID, ctx.Err())
		case <-ticker.C:
		}
	}
}
