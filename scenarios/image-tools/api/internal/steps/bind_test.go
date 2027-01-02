package steps

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"image-tools/internal/opid"
)

func TestDraftSavesWithoutProbingAndBindsEachRealInputBeforeSubmission(t *testing.T) {
	root := t.TempDir()
	e, _, stop := fixture(t, root)
	defer func() { stop() }()
	ctx := t.Context()
	var probes atomic.Int32
	var ready atomic.Bool
	submitted := make(chan Submission, 2)
	probed := make(chan Submission, 2)
	e.SelectAI = func(ctx context.Context, s Submission) (string, error) {
		probes.Add(1)
		if !ready.Load() {
			return "", errors.New("model is not installed")
		}
		probed <- s
		if s.ReferenceRef == "" {
			return "first", nil
		}
		return "second", nil
	}
	run := e.AI
	e.AI = func(ctx context.Context, s Submission) (string, error) {
		submitted <- s
		return run(ctx, s)
	}
	input := Input{Kind: "draft", InputRef: upload(t, e, false), Steps: []Step{
		{ID: "light", Tool: opid.Adjust, Params: map[string]any{"brightness": 20}},
		{ID: "scale", Tool: opid.Upscale},
		{ID: "scale2", Tool: opid.Upscale, ReferenceStep: "light"},
		{ID: "finish", Tool: opid.Adjust, Params: map[string]any{"contrast": 6}},
	}}
	p, err := e.Edit(ctx, "", input)
	if err != nil {
		t.Fatal(err)
	}
	input.Title = "First idea"
	p, err = e.Edit(ctx, p.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if probes.Load() != 0 {
		t.Fatal("saving a draft probed the host")
	}
	if _, err = e.Render(ctx, p.ID, p.Revision, false); err != nil {
		t.Fatal(err)
	}
	failed := wait(t, e, p.ID, "failed")
	if failed.Steps[1].Error == "" || probes.Load() != 1 || failed.Steps[0].ResultRef == "" {
		t.Fatalf("unavailable model should leave a retryable draft: %+v", failed)
	}
	ready.Store(true)
	if _, err = e.Render(ctx, p.ID, p.Revision, true); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, p.ID, "completed")
	if probes.Load() != 3 || len(submitted) != 2 || len(probed) != 2 {
		t.Fatal(probes.Load(), len(submitted), len(probed))
	}
	for i, model := range []string{"first", "second"} {
		probe, submission := <-probed, <-submitted
		if probe.InputRef != done.Steps[i].ResultRef || submission.InputRef != probe.InputRef || submission.ReferenceRef != probe.ReferenceRef || submission.Model != model {
			t.Fatal("probe and submission diverged", probe, submission)
		}
	}
	if done.Steps[0].Recipe != p.Steps[0].Recipe || done.Steps[3].Recipe == p.Steps[3].Recipe || done.Steps[1].Model != "first" || done.Steps[2].Model != "second" {
		t.Fatalf("incorrect recipe invalidation or missing model binding: %+v", done.Steps)
	}
	stop()
	e, _, stop = fixture(t, root)
	reopened, err := e.Get(ctx, p.ID, p.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range reopened.Steps {
		if s.Model != done.Steps[i].Model || s.Recipe != done.Steps[i].Recipe || s.ResultRef != done.Steps[i].ResultRef {
			t.Fatalf("step %d changed on restart", i)
		}
	}
}
