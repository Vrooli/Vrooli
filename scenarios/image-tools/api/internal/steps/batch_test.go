package steps

import (
	"context"
	"errors"
	"image-tools/internal/opid"
	"testing"
)

func TestBatchRequiresAccessAndKeepsIndividualUndo(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	e.Photos = sharedSource(upload(t, e, false))
	e.BatchAllowed = func(context.Context) bool { return false }
	strip := []Step{{ID: "first", Tool: opid.Adjust, Params: map[string]any{"brightness": 8}}}
	if _, err := e.Batch(ctx, "a", strip); !errors.Is(err, ErrLicense) {
		t.Fatal(err)
	}
	list, err := e.List(ctx, "a", "picture")
	if err != nil || len(list) != 0 {
		t.Fatal("denied batch changed library", err)
	}
	e.BatchAllowed = nil
	if _, err := e.Batch(ctx, "", strip); err == nil {
		t.Fatal("missing photo")
	}
	a, err := e.Batch(ctx, "a", strip)
	if err != nil {
		t.Fatal(err)
	}
	first := wait(t, e, a.Picture.ID, "completed")
	if first.Revision == a.Before || len(first.Steps) != 1 {
		t.Fatal(first)
	}
	e.BatchAllowed = func(context.Context) bool { return true }
	strip[0].ID = "second"
	b, err := e.Batch(ctx, "a", strip)
	if err != nil {
		t.Fatal(err)
	}
	second := wait(t, e, b.Picture.ID, "completed")
	if b.Before != first.Revision || second.ID != first.ID || len(second.Steps) != 2 {
		t.Fatal("did not append", second)
	}
	e.BatchAllowed = func(context.Context) bool { return false }
	restored, err := e.Restore(ctx, second.ID, b.Before)
	if err != nil || restored.ResultRef != first.ResultRef {
		t.Fatal("undo should remain free", restored, err)
	}
}

func TestBatchDoesNotStartAnUnfinishedDestination(t *testing.T) {
	e, queue, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	e.Photos = sharedSource(upload(t, e, false))
	template := []Step{{ID: "brightness", Tool: opid.Adjust, Params: map[string]any{"brightness": 8}}}
	for _, state := range []string{"draft", "running", "failed", "stale"} {
		t.Run(state, func(t *testing.T) {
			prior, err := e.Edit(ctx, "", Input{PhotoID: state, Steps: []Step{
				{ID: "earlier", Tool: "edit_instruct", Model: "synthetic", Params: map[string]any{
					"prompt": "colored squares", "allow_byok": true, "auto_acquire": true,
					"consent_affirmed": true, "fallback_policy": "cloud_allowed",
				}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.DB.ExecContext(ctx, "UPDATE step_run SET status=? WHERE revision_id=?", state, prior.Revision); err != nil {
				t.Fatal(err)
			}
			if _, err = e.Batch(ctx, state, template); err == nil {
				t.Fatal("appended to unfinished work")
			}
			head, err := e.Get(ctx, prior.ID, "")
			if err != nil || head.Revision != prior.Revision || head.Status != state || len(head.Versions) != 1 {
				t.Fatalf("destination changed: %+v, %v", head, err)
			}
		})
	}
	if jobs, err := queue.List(ctx, 20); err != nil || len(jobs) > 0 {
		t.Fatalf("admitted children: %d %v", len(jobs), err)
	}
}

func TestBatchAndRenderRejectInheritedAuthority(t *testing.T) {
	e, queue, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	e.Photos = sharedSource(upload(t, e, false))
	for _, key := range []string{"allow_byok", "allowByok", "away_ok", "awayOk", "cost_ok", "costOk", "terms_ok", "termsOk", "private_ok", "privateOk", "auto_acquire", "autoAcquire", "allow_reclaim", "allowReclaim", "fallback_policy", "fallbackPolicy", "consent_affirmed", "consentAffirmed", "license_terms_accepted", "licenseTermsAccepted"} {
		t.Run(key, func(t *testing.T) {
			params := map[string]any{"prompt": "Harbor", "public": true}
			switch key {
			case "fallback_policy", "fallbackPolicy":
				params[key] = "cloud_allowed"
			case "license_terms_accepted", "licenseTermsAccepted":
				params["adapters"] = []any{map[string]any{"adapter_id": "ink", key: true}}
			default:
				params[key] = true
			}
			strip := []Step{{ID: "edit", Tool: "edit_instruct", Model: "synthetic", Params: params}}
			if _, err := e.Batch(ctx, key, strip); err == nil {
				t.Fatal("inherited approval in a batch")
			}
			if found, err := e.List(ctx, key, "picture"); err != nil || len(found) > 0 {
				t.Fatalf("batch mutated %q, %v", key, err)
			}
			p, err := e.Edit(ctx, "", Input{PhotoID: key, Steps: strip})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.Render(ctx, p.ID, p.Revision, true); err == nil {
				t.Fatal("render accepted an inherited approval")
			}
			head, err := e.Get(ctx, p.ID, "")
			if err != nil || head.Status != "draft" {
				t.Fatalf("changed render state %q: %v", head.Status, err)
			}
		})
	}
	if jobs, err := queue.List(ctx, 20); err != nil || len(jobs) > 0 {
		t.Fatalf("admitted children: %d %v", len(jobs), err)
	}
}

func TestBatchUsesMadePixelsWithoutReplayingAnEarlierGrant(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	e.Photos = sharedSource(upload(t, e, false))
	prior := Step{ID: "made", Tool: "edit_instruct", Model: "synthetic", Params: map[string]any{
		"prompt": "Harbor", "host": true, "private_ok": true, "allow_byok": true,
		"adapters": []any{map[string]any{"adapter_id": "ink", "scale": 0.5, "licenseTermsAccepted": true}},
	}}
	tool, err := e.Edit(ctx, "", Input{Kind: "tool", Steps: []Step{prior}})
	if err != nil {
		t.Fatal(err)
	}
	preserved := func(step Step) {
		t.Helper()
		a := step.Params["adapters"].([]any)[0].(map[string]any)
		if step.Params["prompt"] != "Harbor" || step.Params["host"] != true || a["scale"] != 0.5 || a["adapter_id"] != "ink" {
			t.Fatalf("lost the creative settings or intended use: %+v", step.Params)
		}
		if step.Params["allow_byok"] != nil || step.Params["private_ok"] != nil || a["licenseTermsAccepted"] != nil {
			t.Fatalf("carried permission forward: %+v", step.Params)
		}
	}
	preserved(tool.Steps[0].Step)
	if prior.Params["allow_byok"] != true || prior.Params["adapters"].([]any)[0].(map[string]any)["licenseTermsAccepted"] != true {
		t.Fatal("mutated the source declaration")
	}
	// A direct, explicitly submitted request runs through the local CPU test double.
	receipt, err := e.Apply(ctx, Input{PhotoID: "art", Kind: "picture", Steps: []Step{prior}},
		Request{OperationID: "first", Fingerprint: "first", PresetID: "synthetic", Snapshot: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, receipt.ID, "completed")
	e.AI = func(context.Context, Submission) (string, error) { return "", errors.New("unexpected repeat") }
	e.ModelDigest = func(string) string { return "changed" }
	item, err := e.Batch(ctx, "art", []Step{{ID: "adjust", Tool: opid.Adjust, Params: map[string]any{"brightness": 9}}})
	if err != nil {
		t.Fatal(err)
	}
	after := wait(t, e, item.Picture.ID, "completed")
	if item.Before != done.Revision || len(after.Steps) != 2 || after.Steps[0].ResultRef != done.ResultRef || after.Steps[0].JobID != done.Steps[0].JobID {
		t.Fatalf("lost or reran previous result: %+v", after)
	}
	preserved(after.Steps[0].Step)
}
