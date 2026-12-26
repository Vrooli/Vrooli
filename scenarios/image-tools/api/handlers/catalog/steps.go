package catalog

import (
	"context"
	"encoding/json"
	"errors"

	"connectrpc.com/connect"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/handlers/api/recipes"
	"image-tools/internal/capability"
)

// A preset with post-processing follows the same saved steps as the upload
// command. Print dimensions belong to the final step, never to the generator.
func (h *runner) runSteps(ctx context.Context, m capability.Manifest, in *catalogv1.RunToolRequest, values map[string]any, key string) (*connect.Response[catalogv1.RunToolResponse], error) {
	if h.engine == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("saved tools are unavailable"))
	}
	if len(in.Inputs) > 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("this preset takes words only"))
	}
	size := func(id string) float64 {
		if v, ok := values[id].(float64); ok {
			delete(values, id)
			return v
		}
		for _, s := range m.Settings {
			if s.ID == id {
				var d float64
				_ = json.Unmarshal(s.Default, &d)
				return d
			}
		}
		return 0
	}
	req := recipes.CreateRequest{PresetID: m.ID, OperationID: key, WidthIn: size("width_in"), HeightIn: size("height_in"), Params: &sharedv1.AIParams{}}
	body, err := toolParams(m, in, values)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := protojson.Unmarshal(body, req.Params); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	result, err := recipes.Submit(h.engine, ctx, req)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&catalogv1.RunToolResponse{Outcome: &catalogv1.RunToolResponse_Steps{Steps: receipt(result)}}), nil
}

func (h *runner) GetToolRun(ctx context.Context, req *connect.Request[catalogv1.GetToolRunRequest]) (*connect.Response[catalogv1.ToolRun], error) {
	if h.engine == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("saved tools are unavailable"))
	}
	result, err := recipes.Read(h.engine, ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("unknown tool run"))
	}
	return connect.NewResponse(receipt(result)), nil
}

func receipt(r recipes.Recipe) *catalogv1.ToolRun {
	return &catalogv1.ToolRun{Id: r.ID, Revision: r.Revision, OperationId: r.OperationID, Status: r.Status, StepCount: int32(len(r.Stages)), CurrentStage: int32(r.CurrentStage), FinalResultRef: r.FinalResultRef, Error: r.Error}
}
