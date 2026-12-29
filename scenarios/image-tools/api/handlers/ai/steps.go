package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	internalai "image-tools/internal/ai"
	"image-tools/internal/capability"
	"image-tools/internal/models"
	"image-tools/internal/steps"
)

// Step settings are flat on a card. Move only declared operation-specific
// fields to op_params. Unknown fields still fail typed admission.
func stepParams(s steps.Submission) (*sharedv1.AIParams, error) {
	var fields map[string]any
	d := json.NewDecoder(bytes.NewReader(s.Params))
	d.UseNumber()
	if err := d.Decode(&fields); err != nil {
		return nil, err
	}
	manifest, _ := capability.Get(s.Operation)
	settings := map[string]any{}
	for _, field := range manifest.Settings {
		if v, ok := fields[field.ID]; ok {
			settings[field.ID] = v
			delete(fields, field.ID)
		}
	}
	raw, err := manifest.AISettings(settings, fields)
	if err != nil {
		return nil, err
	}
	var p sharedv1.AIParams
	if err := protojson.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("invalid tool settings: %w", err)
	}
	if s.Model != "" {
		p.ModelOverride = s.Model
	}
	p.Seed = proto.Int64(s.Seed)
	if p.FallbackPolicy == "" {
		p.FallbackPolicy = "local_only"
	}
	if p.Priority == "" {
		p.Priority = "interactive"
	}
	if p.AllowReclaim == nil {
		p.AllowReclaim = proto.Bool(false)
	}
	if p.AutoAcquire == nil {
		p.AutoAcquire = proto.Bool(false)
	}
	return &p, nil
}

// SelectStep binds an automatically chosen model to its immutable definition.
// Unavailable models do not prevent saving an unfinished draft.
func (h *Deps) SelectStep(ctx context.Context, s steps.Submission) (string, error) {
	params, err := stepParams(s)
	if err != nil {
		return "", err
	}
	op, p := steps.ExpandPreset(s.Operation, params, s.InputRef, s.ReferenceRef)
	values := paramsMap(p)
	swap, err := steps.ResolveSwap(op, values)
	if err != nil {
		return "", err
	}
	request := planRequest(op, p, swap.Defaults(p.GetModelOverride(), values))
	request.InputFaces = h.newInputFaces(s.InputRef, s.ReferenceRef).Func()
	plan, err := h.Engine.Plan(ctx, request)
	return plan.ModelID, err
}

func (h *Deps) SubmitStep(ctx context.Context, s steps.Submission) (string, error) {
	p, err := stepParams(s)
	if err != nil {
		return "", err
	}
	resp, err := h.SubmitStoredAI(ctx, &aiv1.SubmitStoredAIRequest{
		Operation: s.Operation, OperationId: s.OperationID, Params: p, InputRef: s.InputRef,
		MaskRef: s.MaskRef, ReferenceRef: s.ReferenceRef,
	})
	if err != nil {
		return "", err
	}
	return resp.JobId, nil
}

func planRequest(op string, params *sharedv1.AIParams, modelOverride string) internalai.PlanRequest {
	return internalai.PlanRequest{Use: intendedUse(params), Operation: op, ModelOverride: modelOverride,
		AllowBYOK: allowBYOKForParams(params), QualityPolicy: qualityPolicyForParams(params),
		FallbackPolicy: fallbackPolicyForParams(params), Priority: priorityForParams(params),
		AllowReclaim: allowReclaimForParams(params), RequireGPU: params.GetRequireGpu(),
		ForceCPU: params.GetForceCpu(), Role: params.GetOpenrouterRole(), Adapters: adapterRequests(params),
		AutoAcquire: autoAcquireForParams(params), Prompt: params.GetPrompt(), Variations: int(params.GetVariations()),
		EditStyle: params.GetEditStyle(), MaxWaitSeconds: maxWaitForParams(params), MaxCostUSD: maxCostForParams(params),
		Canvas:          models.Canvas{Width: params.GetWidth(), Height: params.GetHeight()},
		ConsentAffirmed: params.GetConsentAffirmed()}
}
