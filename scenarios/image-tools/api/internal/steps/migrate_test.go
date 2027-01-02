package steps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"image-tools/internal/access"
	"image-tools/internal/jobs"
	"image-tools/internal/opid"
	"image-tools/internal/storage"
)

func TestUpgradePreservesHistoryAndResumesTheAdmittedChild(t *testing.T) {
	e, m, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	old, err := os.ReadFile("testdata/legacy-recipes.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.DB.ExecContext(ctx, string(old)); err != nil {
		t.Fatal(err)
	}
	input := upload(t, e, false)
	op := uuid.NewString()
	id, err := e.AI(ctx, Submission{Operation: opid.Upscale, OperationID: op, InputRef: input})
	if err != nil {
		t.Fatal(err)
	}
	child, err := m.Wait(ctx, id)
	if err != nil || child.State != jobs.StateSucceeded {
		t.Fatal(err, child.State)
	}
	save := func(key, status, childID, operation, output string) {
		t.Helper()
		position, stage := 1, "succeeded"
		if status == "running" {
			position, stage = 0, "running"
		}
		_, err := e.DB.ExecContext(ctx, `INSERT INTO photo_recipe(id,operation_id,request_fingerprint,preset_id,snapshot_json,status,current_stage,created_at,updated_at)
			VALUES(?,?,?,'poster','{"effective_params":{"scale":2}}',?,?,'2022','2022')`, key, uuid.NewString(), key, status, position)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.DB.ExecContext(ctx, `INSERT INTO photo_recipe_stage(recipe_id,stage_index,operation,params_json,operation_id,job_id,state,output_ref,created_at,updated_at)
			VALUES(?,0,?,'{}',?,?,?,?,'2022','2022')`, key, opid.Upscale, operation, childID, stage, output)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.DB.ExecContext(ctx, `INSERT INTO photo_recipe_stage_attempt(recipe_id,stage_index,attempt,operation_id,job_id,state,output_ref,created_at,updated_at)
			VALUES(?,0,1,?,?,?,?,'2022','2022')`, key, operation, childID, stage, output)
		if err != nil {
			t.Fatal(err)
		}
	}
	save("exists", "completed", "prior", uuid.NewString(), child.ResultRef)
	save("evicted", "completed", "old", uuid.NewString(), "out/missing")
	save("midway", "running", "", op, "")
	e.SelectAI = func(context.Context, Submission) (string, error) { return "", errors.New("host unavailable") }
	e.AI = func(context.Context, Submission) (string, error) {
		return "", errors.New("a second submission was attempted")
	}
	if err := e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	done := wait(t, e, "midway", "completed")
	if done.ResultRef != child.ResultRef {
		t.Fatal(done)
	}
	if err := e.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"exists", "midway", "evicted"} {
		r, err := e.Receipt(ctx, key)
		if err != nil || len(r.Attempts) != 1 || len(r.Versions) != 1 {
			t.Fatal(key, r, err)
		}
		if key == "evicted" {
			if r.Status != "failed" || r.ResultRef != "" || r.Attempts[0].OutputRef != "" || r.Error == "" {
				t.Fatal(key, r)
			}
		} else if r.Status != "completed" || r.ResultRef != child.ResultRef || r.Attempts[0].OutputRef != child.ResultRef {
			t.Fatal(key, r)
		}
	}
	before, err := m.List(ctx, 5)
	if err != nil || len(before) != 1 {
		t.Fatal(err, len(before))
	}
	if err = m.OutputUsage(ctx, before); err != nil || before[0].Meta["retention_pinned"] != "true" {
		t.Fatal(err, before)
	}
}

func TestSavedToolRequestIdempotencyAttemptsAndOwner(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	input := Input{InputRef: upload(t, e, false), Steps: []Step{{ID: "a", Tool: opid.Adjust, Params: map[string]any{"brightness": 2}}, {ID: "b", Tool: opid.Upscale, Model: "fixture"}}}
	snapshot := Request{OperationID: uuid.NewString(), PresetID: "fixture", Fingerprint: "v1", Snapshot: json.RawMessage("{}")}
	submit := e.AI
	e.AI = func(context.Context, Submission) (string, error) { return "", errors.New("try again") }
	r, err := e.Apply(ctx, input, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID, "failed")
	again, err := e.Apply(ctx, input, snapshot)
	if err != nil || again.ID != r.ID || again.Cursor != 1 || len(again.Attempts) != 2 || again.Attempts[0].State != "succeeded" || again.Attempts[1].State != "failed" {
		t.Fatal(again, err)
	}
	if _, err = e.Receipt(access.WithOwner(ctx, "different"), r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	snapshot.Fingerprint = "different"
	if _, err = e.Apply(ctx, input, snapshot); err == nil {
		t.Fatal("accepted changed request key")
	}
	e.AI = submit
	if _, err = e.Render(ctx, r.ID, r.Revision, true); err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID, "completed")
	receipt, err := e.Receipt(ctx, r.ID)
	if err != nil || receipt.Cursor != 2 || len(receipt.Attempts) != 3 || receipt.Attempts[2].Number != 2 || receipt.Attempts[2].OperationID == receipt.Attempts[1].OperationID {
		t.Fatal(receipt, err)
	}
	if _, err = e.Edit(ctx, r.ID, Input{BaseRevision: r.Revision}); err != nil {
		t.Fatal(err)
	}
	reopened, err := e.Receipt(ctx, r.ID)
	if err != nil || reopened.ResultRef != receipt.ResultRef || reopened.Revision != r.Revision {
		t.Fatal(reopened, err)
	}
}

func TestFirstGenerationPublishesAndRetainsItsPhoto(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	ctx := t.Context()
	key, err := e.Blobs.Write(ctx, storage.OutputTarget{BlobKey: "out/original.png"}, bytes.NewReader(pixels(t, false)), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	e.KeepMade = func(ctx context.Context, owner, ref, title string) (string, error) {
		if owner != access.LocalOwner || key != ref || title != "poster" {
			return "", errors.New("wrong publication")
		}
		return "made-1", nil
	}
	p, err := e.Edit(ctx, "", Input{Title: "poster", Kind: "draft", InputRef: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Render(ctx, p.ID, p.Revision, true); err != nil {
		t.Fatal(err)
	}
	ready := wait(t, e, p.ID, "completed")
	if ready.Kind != "picture" || ready.PhotoID != "made-1" {
		t.Fatal(ready)
	}
	e.ProtectMade = func(ctx context.Context, owner, id, ref string) error {
		if id != "made-1" || ref == "" {
			return errors.New("missing privacy projection")
		}
		return nil
	}
	v2, err := e.Edit(ctx, p.ID, Input{Steps: []Step{{ID: "size", Tool: opid.Resize, Params: map[string]any{"width": 11}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Render(ctx, p.ID, v2.Revision, false); err != nil {
		t.Fatal(err)
	}
	final := wait(t, e, p.ID, "completed")
	var ref string
	if err = e.DB.QueryRowContext(ctx, "SELECT result_ref FROM step_current_result WHERE photo_id='made-1'").Scan(&ref); err != nil || ref != final.ResultRef {
		t.Fatal(err, ref)
	}
}
