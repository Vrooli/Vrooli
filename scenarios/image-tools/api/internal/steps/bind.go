package steps

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"image-tools/internal/capability"
	"image-tools/internal/jobs"
)

type binding struct {
	ID     string `json:"id"`
	Model  string `json:"model,omitempty"`
	Recipe string `json:"recipe"`
}

// Model discovery is part of rendering. Wait until the actual input and
// reference are available and persist the choice before child admission.
func (e *Engine) bind(ctx context.Context, p *Picture, i int, opID, src, other string) error {
	s := p.Steps[i]
	if e.SelectAI == nil || !s.Slow || s.Model != "" || s.UseRef != "" {
		return nil
	}
	m, _ := capability.Get(s.Tool)
	if m.Engine != capability.EngineAI {
		return nil
	}
	// An older release may have admitted a job without saving its model.
	// Rejoin that exact job even when no new work could be admitted.
	if _, err := e.Jobs.GetByClientOperation(ctx, opID); err == nil || !errors.Is(err, jobs.ErrNotFound) {
		return err
	}
	raw, err := json.Marshal(s.Params)
	if err != nil {
		return err
	}
	if len(s.Params) == 0 {
		raw = []byte("{}")
	}
	probe, cancel := context.WithTimeout(ctx, 90*time.Second)
	model, err := e.SelectAI(probe, Submission{Operation: s.Tool, Params: raw, Seed: *s.Seed, InputRef: src, ReferenceRef: other, MaskRef: s.MaskRef})
	cancel()
	if err != nil {
		return err
	}
	if model == "" {
		return errors.New("choose an available model")
	}
	input := Input{InputRef: p.InputRef, Kind: p.Kind, Steps: make([]Step, len(p.Steps))}
	for k, stage := range p.Steps {
		input.Steps[k] = stage.Step
	}
	input.Steps[i].Model = model
	assets, err := e.sources(ctx, &input)
	if err != nil {
		return err
	}
	resolved, err := e.planFrom(input, assets, *p, i)
	if err != nil {
		return err
	}
	choices := make([]binding, len(resolved))
	for i, s := range resolved {
		choices[i] = binding{ID: s.ID, Model: s.Model, Recipe: s.Recipe}
	}
	raw, err = json.Marshal(choices)
	if err != nil {
		return err
	}
	if _, err = e.DB.ExecContext(ctx, `INSERT INTO step_binding(revision_id,choices) VALUES(?,?) ON CONFLICT(revision_id) DO UPDATE SET choices=excluded.choices`, p.Revision, string(raw)); err != nil {
		return err
	}
	// Play is iterating this same strip. Keep the committed prefix intact.
	copy(p.Steps[i:], resolved[i:])
	return e.cached(ctx, p)
}

func (p *Picture) applyBinding(raw string) error {
	if raw == "" {
		return nil
	}
	var choices []binding
	if err := json.Unmarshal([]byte(raw), &choices); err != nil {
		return err
	}
	if len(choices) != len(p.Steps) {
		return errors.New("incomplete saved model choices")
	}
	for i, b := range choices {
		s := &p.Steps[i]
		if s.ID != b.ID {
			return errors.New("invalid saved model choice")
		}
		s.Model, s.Recipe = b.Model, b.Recipe
	}
	return nil
}
