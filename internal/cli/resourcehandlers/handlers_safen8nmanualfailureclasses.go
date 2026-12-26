package resourcehandlers

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/resources"
	n8nresource "github.com/vrooli/vrooli/internal/resources/n8n"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

var safeN8NManualFailureClasses = map[string]struct{}{
	"cli-command-unavailable": {}, "database-unavailable": {}, "engine-execution-error": {},
	"engine-exit-no-diagnostic": {}, "engine-exit-with-result": {}, "execution-permission-denied": {},
	"execution-result-shape-unsupported": {}, "execution-timeout": {}, "node-api-error": {},
	"node-execution-error": {}, "node-operation-error": {}, "node-type-unavailable": {},
	"owner-initialization": {}, "instance-owner-initialization-error": {}, "instance-owner-missing": {},
	"instance-owner-not-found": {}, "owner-user-not-found": {}, "user-management-uninitialized": {},
	"runtime-dependency-missing": {}, "task-runner-broker-port-conflict": {},
	"workflow-invalid": {}, "workflow-not-found": {}, "workflow-project-unavailable": {},
	"workflow-returned-no-data": {}, "workflow-run-error": {}, "workflow-start-node-unavailable": {},
	"workflow-state-invalid": {}, "workflow-user-error": {},
	"server-cli-import-error": {}, "import-diagnostic-exceeded": {}, "workflow-credential-invalid": {},
}

// n8nManualExecutionFailure carries only the owner's bounded classification and
// diagnostic digest through the stable CLI error envelope. Raw engine output,
// workflow values and node messages never cross this boundary.
func n8nManualExecutionFailure(receipt n8nresource.ManualWorkflowExecutionReceipt, cause error) error {
	if cause == nil || receipt.Status != "failed" {
		return cause
	}
	hint := ""
	_, knownClass := safeN8NManualFailureClasses[receipt.FailureClass]
	validDigest := isLowerSHA256(receipt.FailureDiagnosticSHA256)
	if !knownClass && !validDigest {
		// Preserve preflight validation errors when the owner did not produce
		// an execution classification or diagnostic digest.
		return cause
	}
	if knownClass {
		hint = "failure_class=" + receipt.FailureClass
	}
	if validDigest {
		if hint == "" {
			hint = "failure_class=unknown"
		}
		hint += " diagnostic_sha256=" + receipt.FailureDiagnosticSHA256
	}
	return &vroolierr.Error{
		Code:     "n8n_manual_execution_failed",
		Category: rootcli.ErrorCategoryRuntime,
		Message:  "synthetic Manual Trigger execution failed",
		Hint:     hint,
		Err:      nil,
	}
}

func n8nWorkflowExecutionFailure(receipt n8nresource.WorkflowExecutionReceipt, cause error) error {
	if cause == nil || receipt.Status != "failed" {
		return cause
	}
	return n8nExecutionFailureEnvelope("n8n_workflow_execution_failed", "synthetic workflow execution failed", receipt.FailureClass, receipt.FailureDiagnosticSHA256, cause)
}

var safeN8NWebhookFailureClasses = map[string]struct{}{
	"tmpfs-prepare-error": {}, "workflow-export-error": {}, "workflow-export-read-error": {},
	"workflow-export-read-limit": {}, "workflow-route-invalid": {},
	"webhook-dispatch-error": {}, "workflow-publish-error": {}, "workflow-publish-cli-unavailable": {},
	"workflow-publish-workflow-missing": {}, "workflow-publish-ownership-rejected": {},
	"workflow-publish-runtime-error": {}, "workflow-publish-output-limit": {},
}

func n8nWebhookDispatchFailure(receipt n8nresource.SyntheticWebhookReceipt, cause error) error {
	if cause == nil || receipt.Status == "completed" || receipt.Status == "completed-with-http-error" {
		return cause
	}
	_, knownClass := safeN8NWebhookFailureClasses[receipt.FailureClass]
	validDigest := isLowerSHA256(receipt.FailureDiagnosticSHA256)
	if !knownClass && !validDigest {
		return cause
	}
	hint := ""
	if knownClass {
		hint = "failure_class=" + receipt.FailureClass
	}
	if validDigest {
		if hint == "" {
			hint = "failure_class=unknown"
		}
		hint += " diagnostic_sha256=" + receipt.FailureDiagnosticSHA256
	}
	return &vroolierr.Error{
		Code: "n8n_webhook_dispatch_failed", Category: rootcli.ErrorCategoryRuntime,
		Message: "synthetic Webhook dispatch failed", Hint: hint,
	}
}

func n8nExecutionFailureEnvelope(code, message, failureClass, digest string, cause error) error {
	_, knownClass := safeN8NManualFailureClasses[failureClass]
	validDigest := isLowerSHA256(digest)
	if !knownClass && !validDigest {
		return cause
	}
	hint := ""
	if knownClass {
		hint = "failure_class=" + failureClass
	}
	if validDigest {
		if hint == "" {
			hint = "failure_class=unknown"
		}
		hint += " diagnostic_sha256=" + digest
	}
	return &vroolierr.Error{Code: code, Category: rootcli.ErrorCategoryRuntime, Message: message, Hint: hint}
}

func n8nWorkflowImportFailure(receipt n8nresource.WorkflowImportReceipt, cause error) error {
	if cause == nil || !strings.HasPrefix(receipt.Status, "import-failed") {
		return cause
	}
	return n8nExecutionFailureEnvelope("n8n_workflow_import_failed", "synthetic workflow import failed", receipt.FailureClass, receipt.FailureDiagnosticSHA256, cause)
}

func isLowerSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func newN8NResourceOwner(controller *resources.Controller) (*n8nresource.Owner, error) {
	manifest, err := controller.LoadManifest(filepath.Join(controller.Root, "resources", "n8n", "resource.json"))
	if err != nil {
		return nil, err
	}
	if manifest.Name != "n8n" || manifest.ManagedService == nil || !manifest.ManagedService.TaskScopedContainer || manifest.Runtime.Image != n8nresource.ImageRef {
		return nil, fmt.Errorf("n8n runtime manifest does not match the owner contract")
	}
	owner := n8nresource.NewOwner(controller.Home)
	owner.Image = manifest.Runtime.Image
	return owner, nil
}
