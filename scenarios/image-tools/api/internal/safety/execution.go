package safety

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"image-tools/internal/capability"
)

type execution struct {
	op, job, act, before string
	parts                []Part
	artifacts            []Artifact
	request              Facts
	origin               Origin
	mu                   sync.Mutex
	observed             map[string]Facts
	frames               Facts
	pending              map[string]bool
	visual, video        bool
}

// Read only server-populated fields of the job. Caller knobs are a separate
// typed object, never a bag of facts.
type work struct {
	Use          Use           `json:"use"`
	Tier         string        `json:"tier"`
	Model        string        `json:"model_id"`
	Generator    string        `json:"generator_model_id"`
	InputKey     string        `json:"input_key"`
	InputRef     string        `json:"input_ref"`
	ReferenceKey string        `json:"reference_key"`
	Plates       []string      `json:"plates"`
	MaskKey      string        `json:"mask_key"`
	Input        string        `json:"input"`
	Next         string        `json:"next_input"`
	Reference    string        `json:"reference"`
	Consent      bool          `json:"consent_affirmed"`
	Face         *confirmation `json:"face"`
	Continue     *confirmation `json:"continue"`
	Adapters     []struct {
		ID     string `json:"id"`
		Image  string `json:"conditioning_image_key"`
		Weight Weight `json:"weight"`
	} `json:"adapters"`
}
type confirmation struct {
	Consent bool `json:"consent_affirmed"`
}

// BeginJob runs before resources are acquired. Non-tool maintenance jobs
// share the service but never present a fabricated tool identity.
func (d *Decisions) BeginJob(ctx context.Context, id, op string, payload []byte) (context.Context, error) {
	ctx = WithDecisions(ctx, d)
	if _, ok := capability.Get(op); !ok {
		return ctx, nil
	}
	var w work
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &w); err != nil {
			return ctx, fmt.Errorf("read job inputs: %w", err)
		}
	}
	return d.begin(ctx, id, op, w, nil)
}

func BeginEdit(ctx context.Context, op string, inputs ...[]byte) (context.Context, error) {
	d := FromContext(ctx)
	if d == nil {
		// Standalone edit callers still take both decisions without a durable store.
		d = &Decisions{}
		ctx = WithDecisions(ctx, d)
	}
	return d.begin(ctx, "", op, work{}, inputs)
}

func FinishEdit(ctx context.Context, raw []byte) ([]byte, string, error) {
	d, e := FromContext(ctx), current(ctx)
	if d == nil || e == nil {
		return nil, "", errors.New("an edit requires a before decision")
	}
	a, data, err := d.release(ctx, e, raw, "")
	return data, a.ID, err
}

func (w work) use() Use {
	if w.Face != nil && w.Face.Consent || w.Continue != nil && w.Continue.Consent || w.Consent {
		w.Use.OK = addUnique(w.Use.OK, "likeness")
	}
	return w.Use
}

func (w work) remote() bool { return w.Tier != "" && LocalityOfTier(w.Tier) == LocalityRemote }

func (w work) usesLikeness(when string) bool {
	return when == "yes" || when == "if-brought" && (w.ReferenceKey != "" || w.Reference != "" || len(w.Adapters) > 0)
}

func (d *Decisions) begin(ctx context.Context, id, op string, w work, inputs [][]byte) (context.Context, error) {
	tool, _ := capability.Get(op)
	if tool.Act == "" || tool.Made == "" {
		return ctx, fmt.Errorf("unregistered tool %q", op)
	}

	settings, err := d.Settings(ctx)
	if err != nil {
		return ctx, err
	}
	e := &execution{
		job: id, op: op, act: tool.Act, request: settings.facts(ctx, w.use()),
		observed: map[string]Facts{}, pending: map[string]bool{},
		video:  tool.IO.Output.Kind == "video",
		visual: slices.Contains([]string{"video", "image", "mask"}, tool.IO.Output.Kind),
	}
	if w.remote() {
		e.request.online()
	}

	if err := d.addModel(ctx, e, w, tool.Made); err != nil {
		return ctx, err
	}
	inputs, weight, err := d.inputs(ctx, e, w, inputs)
	if err != nil {
		return ctx, err
	}
	d.confirmation(ctx, e, w, weight, inputs)
	if err := d.addParents(ctx, e, inputs); err != nil {
		return ctx, err
	}
	e.addTool(w, tool)
	f := e.facts("before", nil)
	a, err := d.record(ctx, op, id, f, Decide(f))
	if err != nil {
		return ctx, err
	}
	if err := a.Err(); err != nil {
		return ctx, err
	}
	e.before = a.ID
	return context.WithValue(ctx, runKey{}, e), nil
}

func (e *execution) addTool(w work, tool capability.Manifest) {
	e.origin.Steps = addUnique(e.origin.Steps, e.op)
	likeness := w.usesLikeness(tool.Likeness)
	e.origin.Likeness = e.origin.Likeness || likeness
	if likeness && len(e.origin.Parents) == 0 {
		e.parts = append(e.parts, Part{"learned", Facts{"person.real": "maybe", "person.agreed": "no", "person.agreed_sexual": "no", "source.sell": "ask"}})
	}
	e.parts = append(e.parts, Part{"tool", Facts{"picture.made": tool.Made, "step.likeness": yes(likeness)}})
}

func (d *Decisions) addModel(ctx context.Context, e *execution, w work, made string) error {
	model := cmp.Or(w.Model, w.Generator)
	if model == "" && d.ModelFor != nil {
		model = d.ModelFor(e.op)
	}
	if model != "" {
		if d.ModelFacts == nil {
			return errors.New("missing model rights resolver")
		}
		m, err := d.ModelFacts(ctx, model)
		if err != nil {
			return err
		}
		e.artifacts = append(e.artifacts, m)
		e.request["model.adult"] = yes(m.Adult)
		e.parts = append(e.parts, Part{"model", Facts{"model.run": m.Run, "model.sell": m.Sell, "model.host": m.Host, "picture.made": made}})
	}

	return nil
}

func (d *Decisions) inputs(ctx context.Context, e *execution, w work, inputs [][]byte) ([][]byte, Weight, error) {
	weight := OpWeight(e.op)
	keys := addUnique(nil, w.InputKey, w.InputRef, w.ReferenceKey, w.MaskKey, w.Input, w.Next, w.Reference)
	keys = addUnique(keys, w.Plates...)
	for _, a := range w.Adapters {
		keys = addUnique(keys, a.Image)
		weight = MaxWeight(weight, a.Weight)
		if d.AdapterFacts == nil {
			return nil, WeightNone, errors.New("missing style rights resolver")
		}
		m, err := d.AdapterFacts(ctx, a.ID)
		if err != nil {
			return nil, WeightNone, err
		}
		e.artifacts = append(e.artifacts, m)
		e.parts = append(e.parts, Part{"source", Facts{"source.sell": m.Sell}})
	}
	for _, key := range keys {
		raw, err := d.read(ctx, key)
		if err != nil {
			return nil, WeightNone, err
		}
		inputs = append(inputs, raw)
	}

	return inputs, weight, nil
}

func (d *Decisions) confirmation(ctx context.Context, e *execution, w work, weight Weight, inputs [][]byte) {
	// The receipt of a route plan is insufficient to prove a clean
	// source. Recheck the actual bytes on a recovered or re-routed job.
	tier := cmp.Or(w.Tier, "local-cpu")
	gate := d.Gate
	if gate == nil {
		gate = NewGate(TierLocal)
	}
	need := gate.Confirmation(ctx, weight, e.op, tier, func(ctx context.Context) (int, error) {
		if len(inputs) == 0 {
			return 0, ErrNoFaceCounter
		}
		return gate.CountFaces(ctx, inputs)
	})
	e.request["step.confirm"] = yes(need.Required || w.Face != nil || w.Continue != nil || weight == WeightHigh && e.video)
}

func (d *Decisions) addParents(ctx context.Context, e *execution, inputs [][]byte) error {
	for _, raw := range inputs {
		if len(raw) == 0 {
			continue
		}
		hash := digest(raw)
		f, parent, err := d.picture(ctx, hash, nil, raw)
		if err != nil {
			return err
		}
		if f["model.adult"] == "yes" {
			e.request["model.adult"] = "yes"
		}
		e.origin.inherit(parent)
		if !slices.Contains(e.origin.Parents, hash) {
			e.origin.ParentCount++
		}
		e.origin.Parents = addUnique(e.origin.Parents, hash)

		e.parts = append(e.parts, Part{"picture", f})
	}

	return nil
}

func (e *execution) facts(stage string, observed Facts) Facts {
	parts := e.parts
	if stage == "after" {
		parts = append(slices.Clone(parts), Part{"result", observed})
	}
	f := Derive(stage, parts...)
	maps.Copy(f, e.request)
	f["act"] = e.act
	// A mesh or measurement contains no picture to inspect. Its input
	// restrictions were already applied at admission.
	if stage == "after" && !e.visual {
		f["act"] = "look"
	}
	if observed["checker.refused"] == "yes" {
		f["checker.refused"] = "yes"
	}
	return f
}

func (d *Decisions) read(ctx context.Context, key string) ([]byte, error) {
	if d.Blobs == nil || strings.HasPrefix(key, "quarantine/") {
		return nil, errors.New("unknown source")
	}
	rc, _, err := d.Blobs.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("open source: %w", err)
	}
	defer rc.Close()
	const maxBytes = 256 << 20
	b, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if len(b) > maxBytes {
		return nil, errors.New("picture exceeds the processing limit")
	}
	return b, err
}
