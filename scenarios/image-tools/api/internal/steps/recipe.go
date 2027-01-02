package steps

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"image-tools/internal/capability"
	"image-tools/internal/ops"
)

// Tool version covers the manifest plus a renderer version for pixel changes
// that do not change settings or ports. JSON maps marshal in key order.
func identity(tool string, settings any, base, maker string, uses []string) string {
	manifest, _ := capability.Get(tool)
	data, err := json.Marshal([]any{"steps.v1", tool, manifest, settings, base, maker, uses})
	if err != nil {
		panic(err)
	} // inputs are already decoded JSON and static manifests
	return digest(data)
}

func stateOf(off, slow bool, recipe, made string) string {
	switch {
	case off:
		return "off"
	case !slow:
		return "quick"
	case made == "":
		return "waiting"
	case made == recipe:
		return "good"
	default:
		return "old"
	}
}

// NewSeed supplies a missing model seed once, before the recipe is persisted.
// Keep the non-negative 31-bit range accepted by every local runner.
func NewSeed() int64 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return int64(binary.BigEndian.Uint32(b[:]) >> 1)
}

func seedFor(s Step, slow bool) (int64, error) {
	if s.Seed != nil {
		return *s.Seed, nil
	}
	if value, ok := s.Params["seed"]; ok {
		seed, err := strconv.ParseInt(fmt.Sprint(value), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("seed must be an integer")
		}
		return seed, nil
	}
	if slow {
		return NewSeed(), nil
	}
	return 0, nil
}

// An explicit branch or independent file replaces the implicit strip edge.
// Both the dependency digest and the actual input ref use this same lookup.
func source(step Step, previous string, values map[string]string, external func(string) string) string {
	switch {
	case step.InputRef != "":
		return external(step.InputRef)
	case step.From != "":
		return values[step.From]
	default:
		return previous
	}
}

func reference(step Step, values map[string]string, external func(string) string) string {
	if step.ReferenceStep != "" {
		return values[step.ReferenceStep]
	}
	return external(step.ReferenceRef)
}

func (e *Engine) plan(ctx context.Context, input Input, assets map[string]string, base Picture) ([]Planned, error) {
	return e.planFrom(input, assets, base, 0)
}

func (e *Engine) planFrom(input Input, assets map[string]string, base Picture, first int) ([]Planned, error) {
	if len(input.Steps) > 128 {
		return nil, fmt.Errorf("choose up to 128 steps")
	}
	prior := map[string]Planned{}
	for _, p := range base.Steps {
		prior[p.ID] = p
	}
	external := func(key string) string { return assets[key] }
	previous := assets[input.InputRef]
	values := map[string]string{"original": previous}
	out := make([]Planned, 0, len(input.Steps))
	for i, s := range input.Steps {
		if i < first {
			committed := base.Steps[i]
			out = append(out, committed)
			previous = committed.Recipe
			values[s.ID] = previous
			continue
		}
		_, dup := values[s.ID]
		if dup || strings.TrimSpace(s.ID) == "" || len(s.ID) > 128 {
			return nil, fmt.Errorf("step %d needs its own id", i+1)
		}
		if s.From != "" && s.InputRef != "" || s.ReferenceRef != "" && s.ReferenceStep != "" {
			return nil, fmt.Errorf("choose a single source for each input")
		}
		for _, id := range []string{s.From, s.ReferenceStep} {
			if _, ok := values[id]; id != "" && !ok {
				return nil, fmt.Errorf("step %s needs an earlier step named %s", s.ID, id)
			}
		}
		manifest, ok := capability.Get(s.Tool)
		if !ok || (manifest.Engine != capability.EngineAI && manifest.Engine != capability.EngineVideo && !ops.Has(s.Tool)) {
			return nil, fmt.Errorf("unknown editing tool %q", s.Tool)
		}
		slow := manifest.Engine == capability.EngineAI || manifest.Engine == capability.EngineVideo
		before := prior[s.ID]
		if before.Tool != s.Tool {
			before = Planned{}
		}
		if _, set := s.Params["seed"]; s.Seed == nil && !set && before.Seed != nil {
			s.Seed = before.Seed
		}
		if s.Seed == nil && manifest.Preset != nil && manifest.Preset.Seed != 0 {
			if _, set := s.Params["seed"]; !set {
				seed := manifest.Preset.Seed
				s.Seed = &seed
			}
		}
		seed, err := seedFor(s, slow && (manifest.Engine == capability.EngineAI || manifest.Requires.Weights) && input.Kind != "tool")
		if err != nil {
			return nil, err
		}
		_, specified := s.Params["seed"]
		if input.Kind != "tool" || specified || s.Seed != nil {
			s.Seed = &seed
		}
		s.Params = maps.Clone(s.Params)
		delete(s.Params, "seed")
		if len(s.Params) == 0 {
			s.Params = nil
		}
		if s.Model == "" {
			if m, ok := s.Params["model_override"].(string); ok {
				s.Model = m
			}
		}
		if s.Model == "" && manifest.Preset != nil && manifest.Preset.Model != "auto" {
			s.Model = manifest.Preset.Model
		}
		if s.Model == "" && manifest.Engine == capability.EngineVideo {
			if model, ok := s.Params["model_id"].(string); ok {
				s.Model = model
			}
			if s.Model == "" && e.VideoModel != nil {
				s.Model = e.VideoModel(s.Tool)
			}
		}
		if s.Model == "" && slow {
			s.Model = before.Model
		}
		maker := s.Model
		if e.ModelDigest != nil && s.Model != "" {
			maker += ":" + e.ModelDigest(s.Model)
		}
		src := source(s, previous, values, external)
		other := reference(s, values, external)
		p := Planned{Step: s, Slow: slow}
		switch {
		case s.Off:
			p.Recipe = previous
		case s.UseRef != "":
			if before.ResultRef == s.UseRef && before.State != "old" {
				p.Recipe = before.Recipe
			}
			for _, r := range before.Results {
				if r.Ref == s.UseRef {
					p.Recipe = r.Recipe
					break
				}
			}
			if p.Recipe == "" {
				return nil, fmt.Errorf("choose a result of this step")
			}
			p.ResultRef = s.UseRef
		default:
			uses := []string{other, assets[s.MaskRef]}
			for _, plate := range s.Plates {
				uses = append(uses, assets[plate.Ref])
			}
			adapters, _ := s.Params["adapters"].([]any)
			for _, a := range adapters {
				adapter, _ := a.(map[string]any)
				if e.AdapterDigest != nil {
					id, _ := adapter["adapter_id"].(string)
					if id == "" {
						id, _ = adapter["adapterId"].(string)
					}
					if id != "" {
						uses = append(uses, e.AdapterDigest(id))
					}
				}
				for _, name := range []string{"conditioning_image_key", "conditioningImageKey"} {
					if ref, _ := adapter[name].(string); ref != "" {
						uses = append(uses, assets[ref])
					}
				}
			}
			p.Recipe = identity(s.Tool, []any{s.Params, seed, s.Plates}, src, maker, uses)
		}
		made := ""
		if !s.Off && slow && before.ResultRef != "" {
			p.ResultRef = before.ResultRef
			made = before.Recipe
			if before.State == "old" {
				made = "stale"
			}
		}
		if s.UseRef != "" && !s.Off {
			p.ResultRef = s.UseRef
			made = p.Recipe
		}
		p.State = stateOf(s.Off, slow, p.Recipe, made)
		previous = p.Recipe
		values[s.ID] = p.Recipe
		out = append(out, p)
	}
	return out, nil
}
