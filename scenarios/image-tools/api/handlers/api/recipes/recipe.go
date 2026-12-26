package recipes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"image-tools/internal/capability"
	"image-tools/internal/steps"
)

// Compile the manifest once and store its concrete operations. By pinning the
// expanded prompt and defaults, an old retry cannot pick up a new preset.
func buildSnapshot(in CreateRequest) (steps.Request, steps.Input, error) {
	var req steps.Request
	var input steps.Input
	req.OperationID = strings.TrimSpace(in.OperationID)
	req.PresetID = strings.TrimSpace(in.PresetID)
	if _, err := uuid.Parse(req.OperationID); err != nil {
		return req, input, errors.New("operation_id must be a UUID")
	}
	m, ok := capability.Get(req.PresetID)
	if !ok || m.Preset == nil || len(m.Preset.PostSteps) == 0 {
		return req, input, errors.New("choose an installed recipe preset")
	}
	if strings.TrimSpace(in.Params.GetPrompt()) == "" {
		return req, input, errors.New("params.prompt is required")
	}
	p := proto.Clone(in.Params).(*sharedv1.AIParams)
	wire := protojson.MarshalOptions{UseProtoNames: true}
	caller, err := wire.Marshal(p)
	if err != nil {
		return req, input, err
	}
	p.FallbackPolicy = "local_only"
	p.AllowByok = false
	p.AllowReclaim = proto.Bool(false)
	request, err := wire.Marshal(p)
	if err != nil {
		return req, input, err
	}
	operation, effective := steps.ExpandPreset(req.PresetID, p, "", "")
	raw, err := wire.Marshal(effective)
	if err != nil {
		return req, input, err
	}
	var first map[string]any
	if err = json.Unmarshal(raw, &first); err != nil {
		return req, input, err
	}
	input = steps.Input{Title: m.Name, Kind: "draft", Steps: []steps.Step{{ID: "0", Tool: operation, Params: first}}}
	postSteps, err := steps.Followups(m, in.WidthIn, in.HeightIn)
	if err != nil {
		return req, input, err
	}
	post := make([]map[string]any, 0, len(postSteps))
	for _, stage := range postSteps {
		post = append(post, map[string]any{"operation": stage.Tool, "params": stage.Params})
	}
	input.Steps = append(input.Steps, postSteps...)
	req.Snapshot, err = json.Marshal(map[string]any{"preset_id": req.PresetID, "preset": m.Preset, "caller_prompt": p.GetPrompt(), "caller_params": json.RawMessage(caller), "request_params": json.RawMessage(request), "effective_params": json.RawMessage(raw), "post_steps": post})
	if err != nil {
		return req, input, err
	}
	sum := sha256.Sum256(append([]byte(req.PresetID+"\x00"), req.Snapshot...))
	req.Fingerprint = hex.EncodeToString(sum[:])
	return req, input, nil
}

// Submit accepts a typed preset for the verified owner in ctx. Both the
// original recipe API and the manifest-generated run route project this receipt.
func Submit(engine *steps.Engine, ctx context.Context, in CreateRequest) (Recipe, error) {
	req, input, err := buildSnapshot(in)
	if err != nil {
		return Recipe{}, err
	}
	r, err := engine.Apply(ctx, input, req)
	if err != nil {
		return Recipe{}, err
	}
	return project(r)
}

// Read projects the saved request, including stage attempts, for the owner.
func Read(engine *steps.Engine, ctx context.Context, id string) (Recipe, error) {
	r, err := engine.Receipt(ctx, id)
	if err != nil {
		return Recipe{}, err
	}
	return project(r)
}

func (h handler) repeat(ctx context.Context, id string, index int) (Recipe, error) {
	r, err := h.engine.Receipt(ctx, id)
	if err != nil {
		return Recipe{}, err
	}
	if r.Status != "failed" || index != r.Cursor || index >= len(r.Steps) {
		return Recipe{}, errors.New("retry the failed stage")
	}
	if _, err = h.engine.Render(ctx, id, r.Revision, true); err != nil {
		return Recipe{}, err
	}
	return Read(h.engine, ctx, id)
}

func project(r steps.Receipt) (Recipe, error) {
	out := Recipe{ID: r.ID, Revision: r.Revision, OperationID: r.OperationID, PresetID: r.PresetID, RequestFingerprint: r.Fingerprint, Snapshot: r.Snapshot,
		Status: r.Status, CurrentStage: r.Cursor, FinalResultRef: r.ResultRef, Error: r.Error}
	for i, s := range r.Steps {
		raw, err := json.Marshal(s.Params)
		if err != nil {
			return Recipe{}, err
		}
		stage := Stage{Index: i, Operation: s.Tool, Params: raw, Attempt: 1, State: "pending", Attempts: []Attempt{}}
		out.Stages = append(out.Stages, stage)
	}
	for _, a := range r.Attempts {
		if a.Position < 0 || a.Position >= len(out.Stages) {
			return Recipe{}, fmt.Errorf("unknown saved stage %d", a.Position)
		}
		s := &out.Stages[a.Position]
		s.Attempts = append(s.Attempts, a)
		s.Attempt, s.OperationID, s.JobID, s.State, s.Progress = a.Number, a.OperationID, a.JobID, a.State, a.Progress
		s.InputRef, s.OutputRef, s.ResultMeta, s.Error = a.InputRef, a.OutputRef, a.ResultMeta, a.Error
		if a.State == "cancelled" && r.Status == "failed" && r.Cursor == a.Position {
			out.Status = "cancelled"
		}
	}
	return out, nil
}
