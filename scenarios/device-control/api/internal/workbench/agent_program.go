package workbench

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	workflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Operator partitions are hashes. This separate namespace comes from a
// trusted active run, never a label, URL, request body or personal project.
// The broker has no access here to credentials, grants or target leases.
type agentPrograms struct{ workspace *service }

var _ agentaccess.RunProgramStore = agentPrograms{}

func runOwner(run uuid.UUID) string { return "run:" + run.String() }

func (a agentPrograms) ReadRunProgram(ctx context.Context, run, id uuid.UUID, version int32) (*workflows.WorkflowDefinitionV2, error) {
	if run == uuid.Nil || id == uuid.Nil || version < 1 {
		return nil, missing
	}
	p, err := a.workspace.revision(ctx, runOwner(run), id.String(), int(version))
	if err != nil || p.Kind != "browser" {
		return nil, missing
	}
	var def workflows.WorkflowDefinitionV2
	if protojson.Unmarshal(p.Definition, &def) != nil {
		return nil, missing
	}
	return &def, nil
}

func (a agentPrograms) CheckRunProgram(ctx context.Context, before, def *workflows.WorkflowDefinitionV2) error {
	if a.workspace.browser == nil {
		return errors.New("browser validator unavailable")
	}
	if err := validator.ValidatePromotionChecks(before, def); err != nil {
		return err
	}
	for _, step := range def.GetNodes() {
		if step.GetAction().GetInput().GetIsSensitive() {
			return errors.New("private input must remain under human control")
		}
	}
	result := a.workspace.browser.ValidateDefinition(ctx, def)
	if issues := result.GetErrors(); len(issues) > 0 {
		return fmt.Errorf("workflow validation failed at %s: %s", issues[0].GetNodeId(), issues[0].GetMessage())
	}
	if !result.GetValid() {
		return errors.New("the browser owner could not verify this workflow")
	}
	return nil
}

func (a agentPrograms) SaveRunProgram(ctx context.Context, run, id uuid.UUID, expected int32, def *workflows.WorkflowDefinitionV2) (int32, error) {
	if run == uuid.Nil || id == uuid.Nil || expected < 0 || expected >= math.MaxInt32 || def == nil {
		return 0, missing
	}
	data, err := protojson.Marshal(def)
	if err != nil || len(data) > 1<<20 {
		return 0, invalid("Split the trace into shorter sections.")
	}
	item := program{ID: id.String(), Version: int(expected), Name: def.GetMetadata().GetName(), Kind: "browser", Definition: data}
	saved, err := a.workspace.saveProgram(ctx, runOwner(run), item)
	if err == nil {
		return int32(saved.Version), nil
	}
	// If the client lost a response, return only an identical accepted
	// revision. A competing repair cannot replace a newer saved draft.
	var failed problem
	if errors.As(err, &failed) && failed.Status == 409 {
		previous, readErr := a.ReadRunProgram(ctx, run, id, expected+1)
		if readErr == nil && proto.Equal(previous, def) {
			return expected + 1, nil
		}
	}
	return 0, err
}
