package releases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"deployment-manager/shared"
	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	checkRetirement   = "check"
	cancelReservation = "cancel-reservation"
	retryRetirement   = "retry"
	importRetirement  = "import-retirement"
)

var (
	ErrRetirementMissing = errors.New("retirement receipt not found")
	ErrRetirementTarget  = errors.New("retirement target does not match")
)

// RequestCloudTeardown only authorizes dispatch on a first confirmation or
// an explicit retry. Replaying a saved submission only reads its receipt.
func (h *Handler) RequestCloudTeardown(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	intent, ok := retirementIntent(r.URL.RawQuery)
	if !ok || r.Method != http.MethodPost {
		shared.JSONError(w, "unknown retirement action", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(mux.Vars(r)["operation_id"])
	if h.computeOperation(w, r, id) == nil {
		return
	}
	ctx, fenced, lease := h.claimCloudOperation(w, r, id, 30*time.Minute, "another release worker still owns this operation")
	if lease == nil {
		return
	}
	defer func() { _ = fenced.ReleaseOperationLease(context.WithoutCancel(ctx), lease) }()
	op := h.computeOperation(w, r.WithContext(ctx), id)
	if op == nil {
		return
	}
	request := op.computeSnapshot(w)
	if request == nil {
		return
	}
	h.teardownTarget(w, r.WithContext(ctx), op, request, intent)
}

func retirementIntent(raw string) (string, bool) {
	if raw == "" {
		return "", true
	}
	params, err := url.ParseQuery(raw)
	if err != nil || len(params) != 1 || len(params["intent"]) != 1 {
		return "", false
	}
	intent := params.Get("intent")
	return intent, intent == checkRetirement || intent == cancelReservation || intent == retryRetirement || intent == importRetirement
}

func (h *Handler) computeOperation(w http.ResponseWriter, r *http.Request, operationID string) *Operation {
	if operationID == "" {
		shared.JSONError(w, "canonical release operation ID is required", http.StatusBadRequest)
		return nil
	}
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil {
		shared.JSONError(w, "release operation was not found", http.StatusNotFound)
		return nil
	}
	if operation.ID != operationID || operation.ID != operationIDForRelease(operation.ReleaseID) {
		shared.JSONError(w, "release operation identity is not canonical", http.StatusConflict)
		return nil
	}
	return operation
}

func (operation *Operation) computeSnapshot(w http.ResponseWriter) *durableDeployRequest {
	var request durableDeployRequest
	if len(operation.RequestSnapshot) == 0 || json.Unmarshal(operation.RequestSnapshot, &request) != nil || request.ReleaseID != operation.ReleaseID || request.ProfileID != operation.ProfileID {
		shared.JSONError(w, "durable release target is unavailable", http.StatusConflict)
		return nil
	}
	return &request
}

func (h *Handler) teardownTarget(w http.ResponseWriter, r *http.Request, op *Operation, request *durableDeployRequest, intent string) {
	if intent == importRetirement {
		h.importRetirement(w, r, op, request)
		return
	}
	fresh := request.CloudTeardownReceipt == nil
	if fresh && !h.prepareRetirement(w, r, op, request, intent) {
		return
	}
	if !op.validRetirement(w, request) {
		return
	}
	switch request.CloudTeardownReceipt.State {
	case "pending", "ambiguous":
		if intent == retryRetirement && !h.confirmRetirementRetry(w, r, op, *request) {
			return
		}
		if !h.releaseTarget(w, r.Context(), op, request, fresh, intent) {
			return
		}
	}
	hydrateOperationCloudComputeRefs(op)
	shared.JSONOK(w, op)
}

func (op *Operation) validRetirement(w http.ResponseWriter, request *durableDeployRequest) bool {
	if request == nil {
		return false
	}
	if validateCloudAcquireReceipt(op.ID, *request) != nil || validateCloudTeardownReceipt(op.ID, *request) != nil {
		shared.JSONError(w, "The saved retirement does not match this server order. Check the original receipts in Compute Manager.", http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) prepareRetirement(w http.ResponseWriter, r *http.Request, op *Operation, request *durableDeployRequest, intent string) bool {
	if intent == checkRetirement || intent == retryRetirement {
		shared.JSONError(w, "No retirement request is saved for this operation.", http.StatusConflict)
		return false
	}
	if !h.requireRecoveryAuthorization(w, r) {
		return false
	}
	if intent == cancelReservation {
		return h.cancelReservation(w, r.Context(), op, request)
	}
	receipt, err := pendingCloudTeardown(op.ID, *request, time.Now().UTC())
	if err != nil {
		shared.JSONError(w, "teardown refused before effect: "+err.Error(), http.StatusConflict)
		return false
	}
	// An adopted server only detaches from Compute Manager. A canceled
	// managed order requires the explicit pre-deployment decision above.
	if op.Status != OperationComplete && !(op.Status == OperationCanceled && receipt.Provider == "adopted-vps") {
		shared.JSONError(w, "Only a completed release can retire a server here. For an unused staging server, confirm cancellation of its reservation.", http.StatusConflict)
		return false
	}
	return saveCloudTeardown(r.Context(), h, op.ID, request, op, receipt, w)
}

func (h *Handler) releaseTarget(w http.ResponseWriter, ctx context.Context, op *Operation, request *durableDeployRequest, fresh bool, intent string) bool {
	if h.cloudComputeReleaser == nil {
		if intent == checkRetirement || intent == retryRetirement {
			shared.JSONError(w, "Compute Manager is unavailable. Check the receipt again later.", http.StatusServiceUnavailable)
			return false
		}
		return true
	}
	receipt := request.CloudTeardownReceipt
	result, err := h.cloudComputeReleaser.ReleaseCloudCompute(ctx, CloudReleaseRequest{
		AllowRelease: fresh || intent == retryRetirement, IdempotencyKey: receipt.TeardownKey, InstanceID: receipt.InstanceID,
		Provider: receipt.Provider, ProviderInstanceID: receipt.ProviderInstanceID,
	})
	owner := &instancev1.ReleaseReceipt{}
	if err != nil || result == nil || !decodeReleaseOwner(result.Receipt, owner, receipt) {
		if !receipt.unconfirmed(w, err, fresh) {
			return false
		}
	} else {
		receipt.applyRetirement(owner, result.Receipt)
	}
	if err := validateCloudTeardownReceipt(op.ID, *request); err != nil {
		shared.JSONError(w, "Compute Manager receipt failed exact validation: "+err.Error(), http.StatusConflict)
		return false
	}
	return saveCloudTeardown(ctx, h, op.ID, request, op, receipt, w)
}

func (receipt *CloudTeardownReceipt) unconfirmed(w http.ResponseWriter, err error, fresh bool) bool {
	message, status := "Compute Manager could not confirm retirement. Check the saved request before retrying.", http.StatusServiceUnavailable
	switch {
	case errors.Is(err, ErrRetirementMissing):
		message, status = "Compute Manager has no retirement receipt for this request.", http.StatusConflict
		if len(receipt.OwnerReceipt) > 0 {
			message += " The earlier receipt is still saved. Check the server in Compute Manager."
		}
	case errors.Is(err, ErrRetirementTarget):
		message, status = "The server details no longer match this order. Check the original server in Compute Manager.", http.StatusConflict
	}
	// A failed read cannot supersede any earlier owner evidence.
	if !fresh {
		shared.JSONError(w, message, status)
		return false
	}
	receipt.State, receipt.Reason = "ambiguous", message
	return true
}

func (receipt *CloudTeardownReceipt) applyRetirement(owner *instancev1.ReleaseReceipt, raw json.RawMessage) {
	state := map[instancev1.ReleaseState]string{
		instancev1.ReleaseState_RELEASE_STATE_PENDING:   "pending",
		instancev1.ReleaseState_RELEASE_STATE_RELEASED:  "released",
		instancev1.ReleaseState_RELEASE_STATE_REFUSED:   "refused",
		instancev1.ReleaseState_RELEASE_STATE_FAILED:    "failed",
		instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS: "ambiguous",
	}[owner.GetState()]
	receipt.State, receipt.Reason, receipt.OwnerReceipt = state, owner.GetReason(), append(json.RawMessage(nil), raw...)
	if receipt.Reason == "" {
		receipt.Reason = "Compute Manager release state: " + state
	}
}

func decodeReleaseOwner(raw json.RawMessage, owner *instancev1.ReleaseReceipt, receipt *CloudTeardownReceipt) bool {
	return protojson.Unmarshal(raw, owner) == nil && receipt.matchesOwner(owner, "deployment-manager")
}

func saveCloudTeardown(ctx context.Context, h *Handler, operationID string, request *durableDeployRequest, operation *Operation, receipt *CloudTeardownReceipt, w http.ResponseWriter) bool {
	request.CloudTeardownReceipt = receipt
	snapshot, err := json.Marshal(request)
	if err != nil {
		shared.JSONError(w, "could not encode teardown standing", http.StatusInternalServerError)
		return false
	}
	snapshots, ok := h.repo.(OperationSnapshotRepository)
	if !ok {
		shared.JSONError(w, "fenced operation snapshot storage is unavailable", http.StatusServiceUnavailable)
		return false
	}
	if err := snapshots.UpdateOperationSnapshot(ctx, operationID, snapshot); err != nil {
		shared.JSONError(w, "could not persist teardown receipt safely: "+err.Error(), http.StatusConflict)
		return false
	}
	operation.RequestSnapshot = append(json.RawMessage(nil), snapshot...)
	operation.CloudTeardownReceipt = cloneCloudTeardownReceipt(receipt)
	return true
}
