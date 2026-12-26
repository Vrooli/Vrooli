package capability

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"image-tools/internal/paramschema"
)

// Stage returns the declared stage with this id.
func (s ExtentSpec) Stage(id string) (ExtentStage, bool) {
	for _, st := range s.Stages {
		if st.ID == id {
			return st, true
		}
	}
	return ExtentStage{}, false
}

// Resolve returns the stages a request runs, in execution order: the preset's
// stages (the default preset when none is named) plus any extra stages, minus
// those another selected stage replaces. Ids may use dashes or underscores.
func (s ExtentSpec) Resolve(preset string, match []string) ([]ExtentStage, error) {
	selected, err := s.selectStages(preset, match)
	if err != nil {
		return nil, err
	}
	// Mark replacements against the whole selection before filtering. A
	// replaced stage still suppresses its own predecessor.
	replaced := map[string]bool{}
	for _, st := range s.Stages {
		if selected[st.ID] {
			replaced[st.Replaces] = true
		}
	}
	swaps := 0
	var out []ExtentStage
	for _, st := range s.Stages {
		if !selected[st.ID] || replaced[st.ID] {
			continue
		}
		out = append(out, st)
		if st.Kind == ExtentSwap {
			swaps++
		}
	}
	if swaps != 1 {
		return nil, errors.New("a swap extent needs exactly one swap stage (the face or the whole head)")
	}
	return out, nil
}

func (s ExtentSpec) selectStages(preset string, match []string) (map[string]bool, error) {
	base := normaliseID(preset)
	if base == "" {
		base = s.DefaultPreset
		if len(match) > 0 && len(s.Presets) > 0 {
			base = s.Presets[0].ID
		}
	}
	selected := map[string]bool{}
	if base != "" {
		idx := slices.IndexFunc(s.Presets, func(p ExtentPreset) bool { return p.ID == base })
		if idx < 0 {
			return nil, fmt.Errorf("unknown swap extent %q; choose one of: %s", preset, strings.Join(s.presetIDs(), ", "))
		}
		for _, id := range s.Presets[idx].Stages {
			selected[id] = true
		}
	}
	for _, raw := range match {
		id := normaliseID(raw)
		if _, ok := s.Stage(id); !ok {
			return nil, fmt.Errorf("unknown match option %q; choose from: %s", raw, strings.Join(s.stageIDs(), ", "))
		}
		selected[id] = true
	}
	return selected, nil
}

// ChooseVariants applies each stage's declared option to the request's params:
// the named variant (or the stage's default) overrides the stage's own fields. A
// stage without an option is returned unchanged.
func ChooseVariants(stages []ExtentStage, params map[string]string) ([]ExtentStage, error) {
	out := make([]ExtentStage, len(stages))
	for i, st := range stages {
		out[i] = st
		if st.Option == "" {
			continue
		}
		name := normaliseID(cmp.Or(params[st.Option], st.DefaultVariant))
		v, ok := st.Variants[name]
		if !ok {
			names := slices.Sorted(maps.Keys(st.Variants))
			return nil, fmt.Errorf("unknown %s %q; choose one of: %s", st.Option, params[st.Option], strings.Join(names, ", "))
		}
		out[i].Region = cmp.Or(v.Region, st.Region)
		out[i].ReferenceRegion = cmp.Or(v.ReferenceRegion, st.ReferenceRegion)
		out[i].ReferenceFrom = cmp.Or(v.ReferenceFrom, st.ReferenceFrom, ReferenceImage)
		out[i].DefaultVariant = name // the variant that ran
		if len(v.Transfer) > 0 {
			merged := make(map[string]float64, len(st.Transfer)+len(v.Transfer))
			maps.Copy(merged, st.Transfer)
			maps.Copy(merged, v.Transfer)
			out[i].Transfer = merged
		}
	}
	return out, nil
}

func (s ExtentSpec) stageIDs() []string {
	ids := make([]string, 0, len(s.Stages))
	for _, st := range s.Stages {
		ids = append(ids, st.ID)
	}
	return ids
}

func (s ExtentSpec) presetIDs() []string {
	ids := make([]string, 0, len(s.Presets))
	for _, p := range s.Presets {
		ids = append(ids, p.ID)
	}
	return ids
}

func normaliseID(id string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(id)), "-", "_")
}

// validateExtent binds stage and preset selectors to the very same property
// definitions the submit edge uses.
func validateExtent(opID string, schema *paramschema.Schema, e *ExtentSpec) error {
	if e == nil {
		return nil
	}
	if len(e.Stages) == 0 || e.Stages[0].Kind != ExtentSwap {
		return fmt.Errorf("%s: the first extent stage must be a swap", opID)
	}
	if err := e.checkStages(opID, schema); err != nil {
		return err
	}
	if err := e.checkPresets(opID); err != nil {
		return err
	}
	if err := checkChoices(opID, schema, "extent", e.presetIDs()); err != nil {
		return err
	}
	return checkChoices(opID, schema, "match", e.stageIDs())
}

func checkChoices(opID string, schema *paramschema.Schema, field string, want []string) error {
	for _, option := range want {
		if option != normaliseID(option) {
			return fmt.Errorf("%s selector %q: %q must be lower-case with underscores", opID, field, option)
		}
	}
	got := schema.Property(field).Choices()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		return fmt.Errorf("%s: params_schema %q offers %v but the extent declares %v", opID, field, got, want)
	}
	return nil
}

func (e ExtentSpec) checkStages(opID string, schema *paramschema.Schema) error {
	seen := map[string]bool{}
	for _, st := range e.Stages {
		if st.ID == "" || seen[st.ID] {
			return fmt.Errorf("%s: extent stage id %q is empty or repeated", opID, st.ID)
		}
		seen[st.ID] = true
		if err := st.checkInputs(); err != nil {
			return fmt.Errorf("%s: stage %q: %w", opID, st.ID, err)
		}
		if st.Replaces != "" {
			if _, ok := e.Stage(st.Replaces); !ok {
				return fmt.Errorf("%s: extent stage %q replaces unknown stage %q", opID, st.ID, st.Replaces)
			}
		}
		if st.StrengthParam != "" && schema.Property(st.StrengthParam) == nil {
			return fmt.Errorf("%s: stage %q strength_param %q is not in params_schema", opID, st.ID, st.StrengthParam)
		}
		if err := st.checkOptions(opID, schema); err != nil {
			return err
		}
	}
	return nil
}

func (st ExtentStage) checkInputs() error {
	if missing(st.LabelKey, st.DescKey) {
		return fmt.Errorf("needs label_key and desc_key")
	}
	switch st.Kind {
	case ExtentSwap:
	case ExtentRecolour:
		if st.MaskModel == "" {
			return fmt.Errorf("recolour needs a mask_model")
		}
		if st.Option == "" && missing(st.Region, st.ReferenceRegion) {
			return fmt.Errorf("recolour needs region and reference_region")
		}
	case ExtentRestyle:
		if missing(st.Region, st.MaskModel, st.Model, st.Prompt) {
			return fmt.Errorf("restyle needs region, mask_model, model and prompt")
		}
	default:
		return fmt.Errorf("unknown kind %q", st.Kind)
	}
	return nil
}

func (e ExtentSpec) checkPresets(opID string) error {
	seen := map[string]bool{}
	for _, p := range e.Presets {
		if p.ID == "" || seen[p.ID] {
			return fmt.Errorf("%s: extent preset id %q is empty or repeated", opID, p.ID)
		}
		seen[p.ID] = true
		if missing(p.LabelKey, p.DescKey) {
			return fmt.Errorf("%s: extent preset %q needs label_key and desc_key", opID, p.ID)
		}
		for _, id := range p.Stages {
			if _, ok := e.Stage(id); !ok {
				return fmt.Errorf("%s: extent preset %q names unknown stage %q", opID, p.ID, id)
			}
		}
		if _, err := e.Resolve(p.ID, nil); err != nil {
			return fmt.Errorf("%s: extent preset %q: %w", opID, p.ID, err)
		}
	}
	if !seen[e.DefaultPreset] {
		return fmt.Errorf("%s: default_preset %q is not a declared preset", opID, e.DefaultPreset)
	}
	return nil
}

func (st ExtentStage) checkOptions(opID string, schema *paramschema.Schema) error {
	if st.Option == "" {
		if len(st.Variants) > 0 || st.DefaultVariant != "" {
			return fmt.Errorf("%s: stage %q declares variants without an option", opID, st.ID)
		}
		return nil
	}
	if _, ok := st.Variants[st.DefaultVariant]; !ok {
		return fmt.Errorf("%s: stage %q default_variant %q is not a declared variant", opID, st.ID, st.DefaultVariant)
	}
	for name, v := range st.Variants {
		if missing(name, v.LabelKey, v.DescKey) {
			return fmt.Errorf("%s: stage %q has an invalid or incomplete variant %q", opID, st.ID, name)
		}
		if !slices.Contains([]string{"", ReferenceImage, ReferenceWorking}, v.ReferenceFrom) {
			return fmt.Errorf("%s: stage %q variant %q has unknown reference_from %q", opID, st.ID, name, v.ReferenceFrom)
		}
		if st.Kind == ExtentRecolour && missing(cmp.Or(v.Region, st.Region), cmp.Or(v.ReferenceRegion, st.ReferenceRegion)) {
			return fmt.Errorf("%s: recolour stage %q variant %q needs region and reference_region", opID, st.ID, name)
		}
	}
	return checkChoices(opID, schema, st.Option, slices.Collect(maps.Keys(st.Variants)))
}
