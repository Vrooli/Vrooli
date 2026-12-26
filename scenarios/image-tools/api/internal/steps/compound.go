package steps

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"image-tools/internal/capability"
	"image-tools/internal/opid"
	"image-tools/internal/ops"
)

// Followups projects a preset's declared post-processing into normal,
// individually editable steps. Validate print dimensions before admitting
// generation so a bad page size cannot waste a model run.
func Followups(m capability.Manifest, width, height float64) ([]Step, error) {
	if m.Preset == nil {
		return nil, nil
	}
	var out []Step
	for i, stage := range m.Preset.PostSteps {
		values := map[string]any{}
		if len(stage.Params) > 0 {
			if err := json.Unmarshal(stage.Params, &values); err != nil {
				return nil, err
			}
		}
		if stage.Operation == opid.PrintPrep {
			values["width_in"], values["height_in"] = width, height
			raw, err := json.Marshal(values)
			if err != nil {
				return nil, err
			}
			print, err := ops.ParseSettings(stage.Operation, raw)
			if err != nil {
				return nil, err
			}
			if err = ops.ValidatePrintPrepParams(print); err != nil {
				return nil, err
			}
		}
		out = append(out, Step{ID: strconv.Itoa(i + 1), Tool: stage.Operation, Params: values})
	}
	return out, nil
}

// Only the initial expansion uses the preset's page defaults. Later edits
// can move, save, duplicate or delete each generated step independently.
func expandFollowups(in *Input) error {
	if in.Kind == "tool" {
		return nil
	}
	out := make([]Step, 0, len(in.Steps))
	for _, s := range in.Steps {
		m, ok := capability.Get(s.Tool)
		if !ok || m.Preset == nil || len(m.Preset.PostSteps) == 0 || s.GenerationOnly {
			out = append(out, s)
			continue
		}
		s.Params = maps.Clone(s.Params)
		dimension := func(id string) (float64, error) {
			v, ok := s.Params[id]
			delete(s.Params, id)
			if !ok {
				for _, setting := range m.Settings {
					if setting.ID == id {
						v = string(setting.Default)
						break
					}
				}
			}
			size, err := strconv.ParseFloat(fmt.Sprint(v), 64)
			if err != nil {
				return 0, fmt.Errorf("choose a valid %s", id)
			}
			return size, nil
		}
		width, err := dimension("width_in")
		if err != nil {
			return err
		}
		height, err := dimension("height_in")
		if err != nil {
			return err
		}
		post, err := Followups(m, width, height)
		if err != nil {
			return err
		}
		s.GenerationOnly = true
		out = append(out, s)
		for _, stage := range post {
			stage.ID = s.ID + "-post-" + stage.ID
			stage.Off = s.Off
			out = append(out, stage)
		}
	}
	in.Steps = out
	return nil
}
