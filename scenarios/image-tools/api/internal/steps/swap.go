package steps

import (
	"encoding/json"
	"fmt"

	"image-tools/internal/capability"
	"image-tools/internal/opid"
)

// Swap is a private strip. Its declaration is frozen in the accepted job so a
// restart cannot pick up different regions, instructions or model choices.
type Swap []capability.ExtentStage

func ResolveSwap(op string, params map[string]string) (Swap, error) {
	m, ok := capability.Get(op)
	if !ok || m.Extent == nil {
		return nil, nil
	}
	var match []string
	if raw := params["match"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &match); err != nil {
			return nil, fmt.Errorf("%s match: %w", op, err)
		}
	}
	if params["extent"] == "" && len(match) == 0 {
		return nil, nil
	}
	stages, err := m.Extent.Resolve(params["extent"], match)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return capability.ChooseVariants(stages, params)
}

func (s Swap) Defaults(override string, params map[string]string) string {
	for _, stage := range s {
		if stage.Kind != capability.ExtentSwap {
			continue
		}
		if override == "" {
			override = stage.Model
		}
		if params["prompt"] == "" && stage.Prompt != "" && override == stage.Model {
			params["prompt"] = stage.Prompt
		}
		break
	}
	return override
}

func (s Swap) Strip(operation, reference string) []Planned {
	out := make([]Planned, len(s))
	for i, stage := range s {
		tool := operation
		switch stage.Kind {
		case capability.ExtentRecolour:
			tool = opid.ColorTransfer
		case capability.ExtentRestyle:
			tool = opid.MaskComposite
		}
		out[i] = Planned{Step: Step{ID: stage.ID, Tool: tool, ReferenceRef: reference, Model: stage.Model}}
	}
	return out
}
