package stagedmessages

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"git-control-tower/internal/reviewjobs"
	"google.golang.org/protobuf/encoding/protojson"
)

const ownerFailureUnclassified = "owner_failure_unclassified"

// applyExecutionReceipt projects one authoritative owner receipt into the next
// durable job value. The caller keeps revision-checked persistence in reconcile.
func (s *Service) applyExecutionReceipt(ctx context.Context, job reviewjobs.Job, input *DraftInput, ex Execution) (reviewjobs.Job, error) {
	next := job
	maintenanceRefusal := ex.ErrorCode == "provider_admission_maintenance" && (!ex.ExecutionStartedKnown || !ex.ExecutionStarted)
	applyExecutionReceiptFields(&next, job, ex, maintenanceRefusal)
	if next.ExecutionID == "" {
		next, err := transitionWithoutExecution(next, job, maintenanceRefusal)
		if err != nil {
			return reviewjobs.Job{}, err
		}
		classifyUncodedOwnerFailure(&next)
		return next, nil
	}

	target := executionReceiptState(job, ex, &next, maintenanceRefusal)
	if target == reviewjobs.Succeeded {
		valid, err := s.prepareSuccessfulExecutionResult(ctx, job, input, ex, &next)
		if err != nil {
			return reviewjobs.Job{}, err
		}
		if !valid {
			target = reviewjobs.Failed
		}
	}
	if err := next.Transition(target); err != nil {
		return reviewjobs.Job{}, err
	}
	classifyUncodedOwnerFailure(&next)
	return next, nil
}

func classifyUncodedOwnerFailure(job *reviewjobs.Job) {
	if job.State != reviewjobs.Failed || strings.TrimSpace(job.ErrorCode) != "" {
		return
	}
	job.ErrorCode = ownerFailureUnclassified
	if strings.TrimSpace(job.Error) == "" {
		job.Error = "Agent Manager reported a failure without a classified reason."
	}
}

func applyExecutionReceiptFields(next *reviewjobs.Job, job reviewjobs.Job, ex Execution, maintenanceRefusal bool) {
	if strings.TrimSpace(ex.Phase) != "" {
		next.Phase = ex.Phase
	}
	next.ExecutionID = ex.ID
	if next.ExecutionID == "" {
		next.ExecutionID = job.ExecutionID
	}
	next.Error = ex.Error
	// A later authoritative owner read supersedes a prior transient projection
	// error. Do not leave a recovered job carrying a stale failure category.
	next.ErrorCode = ex.ErrorCode
	next.Retryable = ex.Retryable
	applyKnownExecutionUsage(next, ex)
	if !ex.ExecutionStartedKnown {
		switch {
		case ex.ErrorCode == "provider_admission_maintenance":
			// Older prelaunch refusals lack an explicit execution-started bit.
			next.ExecutionStarted, next.ExecutionStartedKnown = false, true
		case ex.Status == "succeeded":
			next.ExecutionStarted, next.ExecutionStartedKnown = true, true
		}
	}
	if maintenanceRefusal {
		// A typed prelaunch refusal proves that no child work or charge occurred.
		next.ChargeMicroUSD, next.ChargeKnown = 0, true
	}
}

func transitionWithoutExecution(next reviewjobs.Job, job reviewjobs.Job, maintenanceRefusal bool) (reviewjobs.Job, error) {
	target := reviewjobs.Failed
	if maintenanceRefusal && !job.CancelRequested {
		target = reviewjobs.AwaitingProvider
	}
	if err := next.Transition(target); err != nil {
		return reviewjobs.Job{}, err
	}
	if target == reviewjobs.Failed {
		next.Error = "execution owner returned no handle"
	}
	return next, nil
}

func (s *Service) prepareSuccessfulExecutionResult(ctx context.Context, job reviewjobs.Job, input *DraftInput, ex Execution, next *reviewjobs.Job) (bool, error) {
	if input.supportsDeepEvidence() {
		current, err := s.store.Get(ctx, job.ID)
		if err != nil {
			return false, err
		}
		input.EvidenceEligibility = suppliedEvidence(current.Checks, input.Snapshot.Digest, ex.ID)
		input.InventoryEligibility = suppliedInventory(current.Checks, input.Snapshot.Digest, ex.ID)
	}
	if len(ex.SuppliedEvidenceIDs) != 0 || len(ex.SuppliedInventoryIDs) != 0 {
		if input.FormatVersion != 4 {
			return false, fmt.Errorf("captured workflow evidence is unsupported for draft format %d", input.FormatVersion)
		}
		seenPatches := map[int]bool{}
		for _, id := range ex.SuppliedEvidenceIDs {
			if id < 1 || id > len(input.Snapshot.Files) || seenPatches[id] {
				return false, fmt.Errorf("workflow supplied an invalid captured patch ID %d", id)
			}
			file := input.Snapshot.Files[id-1]
			if file == nil || file.Patch == "" || file.Binary || file.OmissionReason != "" {
				return false, fmt.Errorf("workflow captured patch %d is not complete in the immutable snapshot", id)
			}
			seenPatches[id] = true
			input.EvidenceEligibility[id] = true
		}
		seenInventory := map[int]bool{}
		for _, id := range ex.SuppliedInventoryIDs {
			if id < 1 || id > len(input.Snapshot.Files) || seenInventory[id] {
				return false, fmt.Errorf("workflow supplied an invalid inventory ID %d", id)
			}
			seenInventory[id] = true
			input.InventoryEligibility[id] = true
		}
		if len(ex.SuppliedInventoryIDs) != 0 && len(seenInventory) != len(input.Snapshot.Files) {
			return false, fmt.Errorf("workflow supplied an incomplete captured inventory")
		}
	}
	ConstrainSynthesisScope(*input, ex.Result)
	if err := validateResult(*input, ex.Result); err != nil {
		next.ErrorCode = "invalid_structured_output"
		next.Retryable = true
		next.Error = err.Error()
		return false, nil
	}
	if len(ex.SuppliedEvidenceIDs) != 0 || len(ex.SuppliedInventoryIDs) != 0 {
		receipt := evidenceReceipt{Execution: ex.ID, Snapshot: input.Snapshot.Digest, IDs: append([]int(nil), ex.SuppliedEvidenceIDs...), InventoryIDs: append([]int(nil), ex.SuppliedInventoryIDs...)}
		detail, err := json.Marshal(receipt)
		if err != nil {
			return false, err
		}
		if err := s.store.RecordAdvisoryEvidence(ctx, job.ID, job.RepositoryID, ex.ID, reviewjobs.Check{
			Name: "workflow-patches:" + ex.ID, Availability: "supplied", Verdict: "immutable_staged_evidence", Detail: string(detail),
		}); err != nil {
			return false, err
		}
	}
	data, _ := protojson.Marshal(ex.Result)
	next.ResultJSON = string(data)
	return true, nil
}

func executionReceiptState(job reviewjobs.Job, ex Execution, next *reviewjobs.Job, maintenanceRefusal bool) reviewjobs.State {
	var target reviewjobs.State
	if job.CancelRequested {
		switch ex.Status {
		case "succeeded":
			target = reviewjobs.Cancelled
			next.Error = "Execution completed after cancellation request; result discarded"
			next.ResultJSON = ""
		case "failed":
			target = reviewjobs.Failed
		case "cancelled":
			target = reviewjobs.Cancelled
		default:
			target = reviewjobs.Cancelling
		}
	} else {
		switch ex.Status {
		case "queued", "running", "awaiting_input", string(reviewjobs.Cancelling), "succeeded", "failed", "cancelled":
			target = reviewjobs.State(ex.Status)
		default:
			// Unknown owner status is not evidence of a failed run. Keep the last
			// durable state and expose the unsupported receipt.
			target = job.State
			next.ErrorCode = "unknown_owner_status"
			next.Error = "Agent Manager returned an unsupported execution state. The last confirmed job state is retained."
			next.Retryable = true
		}
	}
	if !job.CancelRequested && maintenanceRefusal {
		target = reviewjobs.AwaitingProvider
	}
	return target
}
