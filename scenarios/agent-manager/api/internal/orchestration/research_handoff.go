// Binds managed research handoffs to admitted contracts and verifies them.
package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"agent-manager/internal/domain"
)

const handoffContractID = "research-handoffs:v1"

// Only routing metadata crosses this boundary. The Desk owns the proof rules
// and resolves them against the packet bytes approved at manager dispatch.
type handoffPlan struct {
	CommissionID string   `json:"commission_id"`
	PacketSHA    string   `json:"packet_sha256"`
	Consumers    []string `json:"consumers"`
}

func researchHandoffPlan(contracts []domain.AdmissionContractSnapshot, commission string) (*handoffPlan, error) {
	metadata, ok := findAdmissionContract(contracts, handoffContractID)
	if !ok {
		return nil, nil
	}
	var plan handoffPlan
	if validateAdmissionContracts([]domain.AdmissionContractSnapshot{metadata}) != nil ||
		json.Unmarshal(metadata.JSONSnapshot, &plan) != nil || plan.CommissionID != commission || len(plan.Consumers) == 0 ||
		(ResearchDispatchRequest{CommissionID: commission, Revision: plan.PacketSHA}).Validate() != nil {
		return nil, errors.New("invalid frozen research handoff plan")
	}
	for _, id := range plan.Consumers {
		if _, declared := findAdmissionContract(contracts, id); !declared || !strings.HasPrefix(id, "research:") {
			return nil, errors.New("research handoff consumer has no matching worker contract")
		}
	}
	return &plan, nil
}

func (o *Orchestrator) SetResearchHandoffVerifier(verify func(context.Context, string, string, string) error) {
	o.researchHandoff = verify
}

func (f *createRunFlow) admitResearchHandoff(ctx context.Context) error {
	return f.o.checkResearchHandoff(ctx, f.parent, f.contractBinding)
}

func (o *Orchestrator) recheckWorkerHandoff(ctx context.Context, run *domain.Run) error {
	binding := run.AdmissionContractBinding
	if binding == nil || !strings.HasPrefix(binding.ContractID, "research:") {
		return nil
	}
	if run.ParentRunID == nil || run.ParentRunID.String() != binding.ParentRunID {
		return domain.NewValidationError("parentContractId", "worker no longer has its original parent")
	}
	parent, err := o.runs.Get(ctx, *run.ParentRunID)
	if err != nil || parent == nil {
		return domain.NewValidationError("parentContractId", "cannot read the worker's original parent")
	}
	selected, err := selectedParentContract(parent, binding.ContractID)
	if err != nil {
		return err
	}
	if err := validateSelectedParentContractReplay(run, selected); err != nil {
		return err
	}
	return o.checkResearchHandoff(ctx, parent, selected)
}

// A verifier hold can clear as producer evidence is repaired. A missing
// parent or changed contract is a different failure and cannot be retried here.
type researchEvidenceHold struct{ *domain.ValidationError }

func (e *researchEvidenceHold) Unwrap() error { return e.ValidationError }

func (o *Orchestrator) checkResearchHandoff(ctx context.Context, parent *domain.Run, binding *domain.AdmissionContractBinding) error {
	if parent == nil || parent.ResolvedConfig == nil || parent.ResolvedConfig.Admission == nil ||
		parent.ResolvedConfig.Admission.CreateCaller == nil || parent.ResolvedConfig.Admission.CreateCaller.Kind != researchDispatchCallerKind {
		return nil
	}
	plan, err := researchHandoffPlan(parent.AdmissionContracts, filepath.Base(filepath.Dir(parent.CharterPath)))
	if err != nil {
		return domain.NewValidationError("parentContractId", err.Error())
	}
	if plan == nil {
		return nil
	}
	if binding == nil || !strings.HasPrefix(binding.ContractID, "research:") {
		return domain.NewValidationError("parentContractId", "this managed plan requires a declared workstream contract")
	}
	id := binding.ContractID
	if !slices.Contains(plan.Consumers, id) {
		return nil
	}
	if o.researchHandoff == nil {
		return domain.NewConfigMissingError("researchHandoff", "Research Desk handoff verifier unavailable", nil)
	}
	if err := o.researchHandoff(ctx, plan.CommissionID, plan.PacketSHA, id); err != nil {
		return &researchEvidenceHold{domain.NewValidationErrorWithHint("parentContractId", "Research Desk has not verified the prerequisites for "+id,
			"check the producer receipts with model_checks.py handoff and retry the same request after verification")}
	}
	return nil
}
