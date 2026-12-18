package executor

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/state"
)

func TestEphemeralTranscriptHasProofWithoutReflectedInputs(t *testing.T) {
	const sentinel = "private-form-content"
	root := t.TempDir()
	plan := contracts.ExecutionPlan{ExecutionID: uuid.New(), WorkflowID: uuid.New(), Instructions: []contracts.CompiledInstruction{{}, {}}}
	recorder := &checkpointRecorder{FileWriter: executionwriter.NewFileWriter(nil, nil, nil, executionwriter.NewStaticRoot(root))}
	req := Request{Plan: plan, Recorder: recorder, EphemeralInputs: true}
	runtime := state.NewFromStore(map[string]any{"note": sentinel})
	e := NewSimpleExecutor(nil)
	step := contracts.StepOutcome{SchemaVersion: contracts.StepOutcomeSchemaVersion, PayloadVersion: contracts.PayloadVersion, ExecutionID: plan.ExecutionID, StepType: "assert", NodeID: "verify", Attempt: 1, StartedAt: time.Now().UTC(), Success: true,
		Assertion: &contracts.AssertionOutcome{Success: true, Message: sentinel, Actual: sentinel, Expected: sentinel}, SelectorAttempted: true, UsedSelector: sentinel, FinalURL: sentinel, Instruction: sentinel, ExtractedData: map[string]any{"a": sentinel}}
	require.NoError(t, e.recordOutcome(t.Context(), req, step, runtime))
	require.True(t, privateTranscript(step).Assertion.Success)
	require.True(t, privateTranscript(step).SelectorAttempted)
	step.NodeID = "reconcile"
	step.StepIndex = 1
	step.Success = false
	step.Failure = &contracts.StepFailure{Message: sentinel, Code: contracts.FailureCodeInstructionOutcomeUncertain}
	require.NoError(t, e.recordOutcome(t.Context(), req, step, runtime))
	require.Empty(t, recorder.nodes)
	require.Equal(t, contracts.FailureCodeInstructionOutcomeUncertain, privateTranscript(step).Failure.Code)
	raw, err := json.Marshal(privateTranscript(step))
	require.NoError(t, err)
	require.NotContains(t, string(raw), sentinel)
	cause := errors.New(sentinel)
	wrapped := privateStepError{cause}
	require.ErrorIs(t, wrapped, cause)
	require.NotContains(t, wrapped.Error(), sentinel)
	files := 0
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		require.NotEqual(t, executionwriter.CheckpointFileName, d.Name())
		data, err := os.ReadFile(path)
		require.NotContains(t, string(data), sentinel)
		return err
	}))
	require.Positive(t, files)
}

func TestReleaseReceiptHasNoResumeCursorEvenWithoutInputs(t *testing.T) {
	plan := contracts.ExecutionPlan{ExecutionID: uuid.New(), WorkflowID: uuid.New(), Instructions: []contracts.CompiledInstruction{{}}}
	recorder := &checkpointRecorder{FileWriter: executionwriter.NewFileWriter(nil, nil, nil, executionwriter.NewStaticRoot(t.TempDir()))}
	req := Request{Plan: plan, Recorder: recorder, DisableCheckpoints: true}
	step := contracts.StepOutcome{SchemaVersion: contracts.StepOutcomeSchemaVersion, PayloadVersion: contracts.PayloadVersion, ExecutionID: plan.ExecutionID,
		StepType: "click", NodeID: "book", Attempt: 1, StartedAt: time.Now().UTC(), Success: true}
	require.NoError(t, NewSimpleExecutor(nil).recordOutcome(t.Context(), req, step, state.NewFromStore(nil)))
	require.Empty(t, recorder.nodes)
}
