package drivertest

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Run binds a generated instruction to its HTTP lease and operation.
type Run struct {
	ExecutionID       string                              `json:"execution_id"`
	LeaseID           string                              `json:"lease_id"`
	InvocationID      string                              `json:"invocation_id"`
	OperationSequence uint64                              `json:"operation_sequence"`
	Attempt           int32                               `json:"attempt"`
	IdempotencyKey    string                              `json:"-"`
	Instruction       *contracts.ProtoCompiledInstruction `json:"-"`
}

// ReadRun lets a fixture inspect the actual typed action before it replies.
func ReadRun(r *http.Request) (*Run, error) {
	var wire struct {
		Run
		Payload json.RawMessage `json:"instruction"`
	}
	if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
		return nil, err
	}
	wire.Instruction = &contracts.ProtoCompiledInstruction{}
	if err := protojson.Unmarshal(wire.Payload, wire.Instruction); err != nil {
		return nil, err
	}
	wire.IdempotencyKey = r.Header.Get("X-Idempotency-Key")
	if r.Header.Get("Accept") != "application/protobuf" || wire.ExecutionID == "" || wire.LeaseID == "" ||
		wire.InvocationID == "" || wire.OperationSequence == 0 || wire.Attempt < 1 || wire.Instruction.Action == nil ||
		wire.IdempotencyKey != wire.LeaseID+":"+strconv.FormatUint(wire.OperationSequence, 10) {
		return nil, errors.New("invalid driver operation")
	}
	return &wire.Run, nil
}

// Reply fills the operation identity and returns one generated binary receipt.
func (run *Run) Reply(w http.ResponseWriter, result *contracts.ProtoStepOutcome) {
	result.SchemaVersion = contracts.StepOutcomeSchemaVersion
	result.PayloadVersion = contracts.PayloadVersion
	result.ExecutionId = &run.ExecutionID
	result.StepIndex = run.Instruction.Index
	result.NodeId = run.Instruction.NodeId
	result.StepType = enums.ActionTypeToString(run.Instruction.Action.Type)
	result.Attempt = run.Attempt
	result.StartedAt = timestamppb.Now()
	result.CompletedAt = result.StartedAt
	if result.Notes == nil {
		result.Notes = map[string]string{}
	}
	result.Notes["invocation_id"] = run.InvocationID
	result.Notes["operation_sequence"] = strconv.FormatUint(run.OperationSequence, 10)
	data, err := proto.Marshal(result)
	if err != nil {
		http.Error(w, "invalid receipt", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/protobuf")
	_, _ = w.Write(data)
}

// Reply handles a fixture whose result does not depend on the action.
func Reply(w http.ResponseWriter, r *http.Request, result *contracts.ProtoStepOutcome) {
	run, err := ReadRun(r)
	if err != nil {
		http.Error(w, "invalid instruction", http.StatusBadRequest)
		return
	}
	run.Reply(w, result)
}
