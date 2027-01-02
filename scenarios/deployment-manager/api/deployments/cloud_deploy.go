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
	if err := request.validateCloudDeployment(); err != nil {
		return nil, err
	}
	deploymentID, err := c.ensureCloudDeployment(ctx, request)
	if err != nil {
		return nil, err
	}
	operationID, err := c.ensureCloudOperation(ctx, deploymentID, request)
	if err != nil {
		return nil, err
	}
	run := cloudDeploymentRun{
		client: c, request: request, deploymentID: deploymentID, operationID: operationID,
		managedDNS: managedDNSConfigured(request.Manifest),
	}
	if err := run.progress(CloudStepProgress{State: "operation_admitted"}); err != nil {
		return nil, fmt.Errorf("persist cloud operation identity: %w", err)
	}
	if err := run.wait(ctx); err != nil {
		return nil, err
	}
	return run.verify(ctx)
}

func (request *CloudDeploymentRequest) validateCloudDeployment() error {
	if request == nil || (len(bytes.TrimSpace(request.Manifest)) == 0 && (request.ExistingDeploymentID == "" || request.ReviewedPlanDigest == "" || request.CandidateReleaseDigest == "")) {
		return fmt.Errorf("cloud deployment manifest is required")
	}
	if strings.TrimSpace(request.RequestKey) == "" {
		return errors.New("stable request key is required")
	}
	if strings.TrimSpace(request.ExistingDeploymentID) == "" {
		if request.ExistingOperationID != "" {
			return errors.New("a saved cloud operation requires its original deployment")
		}
		if strings.TrimSpace(request.ReviewedPlanDigest) != "" {
			return errors.New("reviewed existing-cloud update requires the deployment id bound by readiness")
		}
	}
	return nil
}

// Scenario to Cloud strictly decodes domain.CreateDeploymentRequest. The
// release review stays in the local intent. The active staging operation
// identifies that review when the owner verifies the exact server.
type createCloudDeployment struct {
	Name                    string          `json:"name,omitempty"`
	Manifest                json.RawMessage `json:"manifest"`
	BundlePath              string          `json:"bundle_path,omitempty"`
	BundleSHA256            string          `json:"bundle_sha256,omitempty"`
	BundleSizeBytes         int64           `json:"bundle_size_bytes,omitempty"`
	CandidateReleaseDigest  string          `json:"candidate_release_digest,omitempty"`
	CandidateSourceRevision string          `json:"candidate_source_revision,omitempty"`
	StagingOperationID      string          `json:"staging_operation_id,omitempty"`
	StagingTargetID         string          `json:"staging_target_id,omitempty"`
}

func (c *HTTPCloudHealthClient) ensureCloudDeployment(ctx context.Context, request *CloudDeploymentRequest) (string, error) {
	if id := strings.TrimSpace(request.ExistingDeploymentID); id != "" {
		return id, nil
	}
	createPayload := createCloudDeployment{
		Name: request.Name, Manifest: request.Manifest, BundlePath: request.BundlePath,
		BundleSHA256: request.BundleSHA256, BundleSizeBytes: request.BundleSizeBytes,
	}
	if request.DeploymentCreatedForThisRelease && request.CandidateReleaseDigest != "" {
		createPayload.CandidateReleaseDigest = request.CandidateReleaseDigest
		createPayload.CandidateSourceRevision = request.CandidateSourceRevision
	}
	if request.StagingOperationID != "" {
		createPayload.StagingOperationID = request.StagingOperationID
		createPayload.StagingTargetID = request.TargetID
	}
	var created struct {
		Deployment struct {
			ID string `json:"id"`
		} `json:"deployment"`
	}
	if err := c.cloudJSON(ctx, http.MethodPost, "/api/v1/deployments", createPayload, http.StatusCreated, &created); err != nil {
		return "", fmt.Errorf("create cloud deployment: %w", err)
	}
	deploymentID := strings.TrimSpace(created.Deployment.ID)
	if deploymentID == "" {
		return "", fmt.Errorf("create cloud deployment returned no deployment id")
	}
	if err := c.progress(request, CloudStepProgress{State: "deployment_ready", DeploymentID: deploymentID}); err != nil {
		return "", fmt.Errorf("persist cloud deployment identity: %w", err)
	}
	return deploymentID, nil
}

func (c *HTTPCloudHealthClient) ensureCloudOperation(ctx context.Context, deploymentID string, request *CloudDeploymentRequest) (string, error) {
	if id := strings.TrimSpace(request.ExistingOperationID); id != "" {
		return id, nil
	}
	// Look up the stable key before any retry can submit another effect.
	id, err := c.findCloudOperation(ctx, deploymentID, request.RequestKey)
	if err != nil {
		return "", fmt.Errorf("reconcile cloud operation: %w", err)
	}
	if id != "" {
		return id, nil
	}
	if strings.TrimSpace(request.ReviewedPlanDigest) != "" {
		admission, err := c.ApplyCloudDeploymentUpdate(ctx, request)
		if err != nil {
			return c.reconcileCloudAdmission(ctx, request, deploymentID, "update", err)
		}
		return admission.OperationID, nil
	}
	if strings.TrimSpace(request.ExistingDeploymentID) != "" && !request.DeploymentCreatedForThisRelease {
		return "", errors.New("existing cloud deployment requires a reviewed update plan; refusing legacy execute path")
	}
	var started map[string]interface{}
	err = c.cloudJSON(ctx, http.MethodPost, "/api/v1/deployments/"+url.PathEscape(deploymentID)+"/execute", map[string]interface{}{
		"run_preflight": request.RunPreflight, "request_key": request.RequestKey,
	}, http.StatusAccepted, &started)
	if err != nil {
		return c.reconcileCloudAdmission(ctx, request, deploymentID, "execute", err)
	}
	id, _ = started["operation_id"].(string)
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("start cloud deployment %s returned no operation identity", deploymentID)
	}
	return id, nil
}

// A failed admission response can still mean the owner committed. Read the
// same stable key and leave an inconclusive read resumable.
func (c *HTTPCloudHealthClient) reconcileCloudAdmission(ctx context.Context, request *CloudDeploymentRequest, deploymentID, action string, cause error) (string, error) {
	id, err := c.findCloudOperation(ctx, deploymentID, request.RequestKey)
	if err != nil {
		_ = c.progress(request, CloudStepProgress{State: "reconciliation_required", DeploymentID: deploymentID, Reason: err.Error()})
		return "", fmt.Errorf("%w: %s response failed (%v), owner read-back failed: %v", ErrCloudOperationAmbiguous, action, cause, err)
	}
	if id != "" {
		return id, nil
	}
	if action == "update" {
		return "", fmt.Errorf("apply reviewed cloud update: %w", cause)
	}
	return "", fmt.Errorf("start cloud deployment %s: %w", deploymentID, cause)
}

// Every observation and progress record belongs to this admitted operation.
type cloudDeploymentRun struct {
	client       *HTTPCloudHealthClient
	request      *CloudDeploymentRequest
	deploymentID string
	operationID  string
	managedDNS   bool
}

func (run cloudDeploymentRun) matches(standing cloudOperationStanding) bool {
	return standing.OperationID == run.operationID && standing.DeploymentID == run.deploymentID && standing.RequestKey == run.request.RequestKey
}

func (run cloudDeploymentRun) progress(update CloudStepProgress) error {
	update.DeploymentID, update.OwnerOperationID = run.deploymentID, run.operationID
	return run.client.progress(run.request, update)
}

// A terminal operation can leave the mutable deployment pending. A prior
// release can also leave it deployed. Only this exact operation can unlock
// the deployment, receipt and current health checks.
func (run cloudDeploymentRun) observeOperation(ctx context.Context) (bool, error) {
	standing, err := run.client.cloudOperationStanding(ctx, run.operationID)
	if err != nil {
		if ctx.Err() != nil {
			return false, errors.Join(ErrCloudOperationAmbiguous, ctx.Err())
		}
		return false, run.unconfirmed("Couldn’t read the saved operation in Scenario to Cloud. Check the connection and resume this operation.", err)
	}
	if !run.matches(standing) {
		return false, run.unconfirmed("Scenario to Cloud returned a different operation, deployment or request key. Check the saved operation before continuing.", nil)
	}
	progress := cloudOperationProgress(standing.State)
	if progress.State == "reconciliation_required" {
		return false, run.unconfirmed(progress.Reason, nil)
	}
	if run.managedDNS {
		progress.withManagedDNS(standing)
	}
	if run.managedDNS || progress.State != "operation_admitted" {
		if err := run.progress(progress); err != nil {
			return false, fmt.Errorf("%w: persist cloud operation standing: %w", ErrCloudOperationAmbiguous, err)
		}
	}
	if progress.State == "waiting_input" {
		return false, fmt.Errorf("%w: %s", ErrCloudOperationAmbiguous, progress.Reason)
	}
	if progress.State != "operation_admitted" {
		return false, fmt.Errorf("cloud operation %s ended %s: %s", run.operationID, standing.State, progress.Reason)
	}
	return standing.State == "succeeded", nil
}

// Persist actionable categories only. Owner diagnostics can include private
// deployment data. Input is supplied to the owner under the original key.
func cloudOperationProgress(state string) CloudStepProgress {
	progress := CloudStepProgress{State: state}
	switch state {
	case "admitted", "running", "verifying", "reconciling", "recovering", "cancel_requested", "succeeded":
		progress.State = "operation_admitted"
	case "waiting_input":
		progress.Reason = "Provide the requested input in Scenario to Cloud using the original request key. Then resume this operation here."
	case "cancelled":
		progress.Reason = "Scenario to Cloud canceled this operation. Check the deployment for changes before preparing a new release."
	case "failed":
		progress.Reason = "Inspect the failed operation in Scenario to Cloud before preparing another release."
	case "failed_recovery":
		progress.Reason = "Recovery failed. Inspect the target in Scenario to Cloud before making further changes."
	default:
		progress.State = "reconciliation_required"
		progress.Reason = "Scenario to Cloud returned an unknown operation state. Check the saved operation before continuing."
	}
	return progress
}

func (progress *CloudStepProgress) withManagedDNS(standing cloudOperationStanding) {
	projection := projectManagedDNSStanding(standing)
	if projection.EvidenceSHA256 == "" {
		projection.EvidenceSHA256 = managedDNSStandingDigest(standing)
	}
	progress.ManagedDNSState = projection.State
	progress.ManagedDNSReason = projection.Reason
	progress.ManagedDNSEvidenceSHA256 = projection.EvidenceSHA256
}

func (run cloudDeploymentRun) unconfirmed(reason string, cause error) error {
	update := CloudStepProgress{State: "reconciliation_required", Reason: reason}
	if run.managedDNS {
		update.ManagedDNSState = "ambiguous"
		update.ManagedDNSReason = "The saved operation could not confirm the managed DNS result."
	}
	return errors.Join(fmt.Errorf("%w: %s", ErrCloudOperationAmbiguous, reason), cause, run.progress(update))
}

func (run cloudDeploymentRun) wait(ctx context.Context) error {
	// A release worker has a detached context. Bound its observation to one
	// owner worker attempt. This does not cancel or resubmit the operation.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	ticker := run.client.cloudPollTicker()
	defer ticker.Stop()
	// A buffered tick and cancellation can arrive together. Never start a
	// cancelled read that could replace the last confirmed DNS receipt.
	for ctx.Err() == nil {
		ready, err := run.observeOperation(ctx)
		if err != nil {
			return err
		}
		if ready && ctx.Err() == nil {
			done, err := run.deployed(ctx)
			if done || err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return fmt.Errorf("%w: wait for cloud operation %s: %w", ErrCloudOperationAmbiguous, run.operationID, ctx.Err())
}

func (run cloudDeploymentRun) deployed(ctx context.Context) (bool, error) {
	status, err := run.client.cloudDeploymentStatus(ctx, run.deploymentID)
	if err != nil {
		if ctx.Err() != nil {
			return false, errors.Join(ErrCloudOperationAmbiguous, ctx.Err())
		}
		return false, run.unconfirmed("Couldn’t confirm the deployment after the operation succeeded. Resume this operation to check again.", err)
	}
	switch status.Status {
	case "failed", "stopped":
		return false, fmt.Errorf("cloud deployment %s ended %s: %s", run.deploymentID, status.Status, status.ErrorMessage)
	case "deployed":
		return true, nil
	case "pending", "setup_running", "setup_complete", "deploying":
		return false, nil
	default:
		return false, run.unconfirmed("Scenario to Cloud returned an unknown deployment status. Check the saved operation before continuing.", nil)
	}
}

func (run cloudDeploymentRun) readCloudReceipt(ctx context.Context) (*CloudDeploymentReceipt, error) {
	receipt, err := run.fetchCloudReceipt(ctx, false)
	if !errors.Is(err, errExpiredCloudReceipt) {
		return receipt, err
	}
	// Re-read the exact target once. The owner signs a current observation
	// only if the same operation still owns the active release and archive.
	return run.fetchCloudReceipt(ctx, true)
}

func (run cloudDeploymentRun) fetchCloudReceipt(ctx context.Context, observe bool) (*CloudDeploymentReceipt, error) {
	c, deploymentID, request := run.client, run.deploymentID, run.request
	if strings.TrimSpace(run.operationID) == "" {
		return nil, fmt.Errorf("signed receipt requires the admitted operation")
	}
	var envelope struct {
		Receipt CloudDeploymentReceipt `json:"receipt"`
	}
	q := url.Values{"operation_id": {run.operationID}}
	if expected := strings.TrimSpace(request.ExpectedReleaseDigest); expected != "" {
		q.Set("release_digest", expected)
	}
	if observe {
		if q.Get("release_digest") == "" {
			return nil, fmt.Errorf("cloud deployment cannot be observed without a reviewed release digest")
		}
		q.Set("observe_active", "true")
	}
	receiptPath := "/api/v1/deployments/" + url.PathEscape(deploymentID) + "/receipt?" + q.Encode()
	if err := c.cloudJSON(ctx, http.MethodGet, receiptPath, nil, http.StatusOK, &envelope); err != nil {
		return nil, fmt.Errorf("read cloud deployment receipt %s: %w", deploymentID, err)
	}
	return run.confirmCloudReceipt(ctx, &envelope.Receipt)
}

// Validate incomplete replies before requesting signature verification.
// Only a verified, otherwise matching receipt may trigger a fresh observation.
func (run cloudDeploymentRun) confirmCloudReceipt(ctx context.Context, receipt *CloudDeploymentReceipt) (*CloudDeploymentReceipt, error) {
	c, deploymentID := run.client, run.deploymentID
	validation := validateCloudReceipt(*receipt, deploymentID, run.request)
	if validation != nil && !errors.Is(validation, errExpiredCloudReceipt) {
		return nil, validation
	}
	if receipt.OperationID != run.operationID {
		return nil, fmt.Errorf("cloud deployment %s receipt does not match the admitted operation", deploymentID)
	}
	if c.receiptVerificationStrict {
		if c.receiptVerifier == nil {
			return nil, fmt.Errorf("cloud deployment %s receipt verifier is unavailable", deploymentID)
		}
		if err := receipt.VerifySignature(ctx, c.receiptVerifier); err != nil {
			return nil, fmt.Errorf("cloud deployment %s receipt signature is invalid: %w", deploymentID, err)
		}
	}
	if validation != nil {
		return nil, validation
	}
	return receipt, nil
}

func (run cloudDeploymentRun) verify(ctx context.Context) (*CloudDeploymentReceipt, error) {
	c, deploymentID := run.client, run.deploymentID
	receipt, err := run.readCloudReceipt(ctx)
	if err != nil {
		return nil, run.unconfirmed("Couldn't confirm the signed receipt for this operation. Resume to check it again.", err)
	}
	// The receipt's health field is derived from the deployment
	// record's status; only the typed observation proves the
	// target is running the delivered release now.
	health, err := c.CheckDeploymentHealth(ctx, DeploymentHealthRequest{
		DeploymentID:          deploymentID,
		ExpectedReleaseDigest: receipt.BundleSHA256,
	})
	if err != nil {
		return nil, fmt.Errorf("observe cloud deployment %s health: %w", deploymentID, err)
	}
	if !health.Healthy {
		return nil, fmt.Errorf("cloud deployment %s receipt is not backed by a healthy current observation: %s", deploymentID, health.Explain())
	}
	receipt.Evidence, receipt.Publication, err = c.cloudEvidence(ctx, receipt)
	if err != nil {
		return nil, run.unconfirmed("Couldn't confirm the publication for this operation. Resume to check it again.", err)
	}
	encodedReceipt, _ := json.Marshal(struct {
		Receipt     CloudDeploymentReceipt `json:"receipt"`
		Evidence    *CloudEvidenceSummary  `json:"evidence,omitempty"`
		Publication *CloudPublication      `json:"publication,omitempty"`
	}{Receipt: *receipt, Evidence: receipt.Evidence, Publication: receipt.Publication})
	if err := run.progress(CloudStepProgress{State: "receipt_verified", Receipt: encodedReceipt}); err != nil {
		return nil, fmt.Errorf("persist verified cloud receipt: %w", err)
	}
	return receipt, nil
}
