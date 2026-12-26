package steps

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"image-tools/internal/access"
	"image-tools/internal/jobs"
)

// Older releases stored one workflow per preset request. Read that schema only
// on upgrades. Nothing creates or writes those tables on a new installation.
// Each committed picture is its own migration marker and keeps its public id.
func (e *Engine) importRecipes(ctx context.Context) error {
	var have bool
	if err := e.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='photo_recipe')").Scan(&have); err != nil || !have {
		return err
	}
	var scoped bool
	if err := e.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('photo_recipe') WHERE name='owner_key')").Scan(&scoped); err != nil {
		return err
	}
	owner := "''"
	if scoped {
		owner = "r.owner_key"
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT r.id,`+owner+`,r.operation_id,r.request_fingerprint,r.preset_id,r.snapshot_json,
		r.status,r.current_stage,r.error_text,r.created_at FROM photo_recipe r
		WHERE NOT EXISTS(SELECT 1 FROM step_picture p WHERE p.id=r.id) ORDER BY r.created_at,r.id`)
	if err != nil {
		return err
	}
	var pending []oldReceipt
	for rows.Next() {
		var old oldReceipt
		var raw string
		if err = rows.Scan(&old.ID, &old.owner, &old.OperationID, &old.Fingerprint, &old.PresetID, &raw, &old.Status, &old.Cursor, &old.Error, &old.CreatedAt); err != nil {
			rows.Close()
			return err
		}
		old.Snapshot = json.RawMessage(raw)
		pending = append(pending, old)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, old := range pending {
		work := access.WithOwner(ctx, old.owner)
		if e.ResumeContext != nil {
			work = e.ResumeContext(work)
		}
		if err = e.importRecipe(work, old); err != nil {
			return fmt.Errorf("import preset request %s: %w", old.ID, err)
		}
	}
	return nil
}

type oldReceipt struct {
	Receipt
	owner string
}

func (e *Engine) importRecipe(ctx context.Context, old oldReceipt) error {
	var snapshot struct {
		Effective map[string]any `json:"effective_params"`
	}
	if err := json.Unmarshal(old.Snapshot, &snapshot); err != nil {
		return err
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT stage_index,operation,params_json,job_id,state,output_ref,result_meta_json
		FROM photo_recipe_stage WHERE recipe_id=? ORDER BY stage_index`, old.ID)
	if err != nil {
		return err
	}
	var made []Result
	input := Input{Kind: "draft", Title: old.PresetID}
	for rows.Next() {
		var index int
		var s Step
		var raw, state, meta string
		var result Result
		if err = rows.Scan(&index, &s.Tool, &raw, &result.JobID, &state, &result.Ref, &meta); err != nil {
			rows.Close()
			return err
		}
		s.ID = strconv.Itoa(index)
		if index == 0 && len(snapshot.Effective) > 0 {
			s.Params = snapshot.Effective
		} else if err = json.Unmarshal([]byte(raw), &s.Params); err != nil {
			rows.Close()
			return err
		}
		var facts map[string]string
		if err = json.Unmarshal([]byte(meta), &facts); err != nil {
			rows.Close()
			return err
		}
		s.Model = facts["model_id"]
		result.Cover = facts["cover"] != "false"
		if state == "succeeded" {
			// The previous contract treated an omitted seed as zero. Preserve
			// that choice for historical results, never invent a fresh seed.
			if _, set := s.Params["seed"]; !set {
				seed, _ := strconv.ParseInt(facts["seed"], 10, 64)
				s.Seed = &seed
			}
		} else {
			result.Ref = ""
		}
		input.Steps = append(input.Steps, s)
		made = append(made, result)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	planned, err := e.plan(ctx, input, nil, Picture{})
	if err != nil {
		return err
	}
	p := old.Picture
	p.Revision = uuid.NewString()
	p.Title, p.Kind, p.Steps = input.Title, input.Kind, planned
	if p.Status == "cancelled" {
		p.Status = "failed"
	}
	jobs.OutputClaims.RLock()
	defer jobs.OutputClaims.RUnlock()
	last := -1
	for i, r := range made {
		if r.Ref == "" {
			continue
		}
		key, err := e.resolve(ctx, r.Ref)
		if err == nil {
			reader, _, err := e.Blobs.Get(ctx, key)
			if err == nil {
				reader.Close()
				last = i
				// Prior releases did not record a renderer or checkpoint digest.
				// Keep their pixels without treating them as a hit for a new run.
				planned[i].Recipe = digest([]byte("historic:" + p.ID + ":" + r.JobID + ":" + r.Ref))
				continue
			}
		}
		made[i].Ref = ""
	}
	if p.Status == "completed" && last >= 0 && last == len(made)-1 {
		p.ResultRef = made[last].Ref
		p.Kind = "picture"
	} else if p.Status == "completed" || old.Cursor > last+1 {
		p.Status = "failed"
		p.Error = "The saved result is missing. Restore it from backup or retry this step."
		old.Cursor = last + 1
	}
	spec, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	owner := access.Owner(ctx)
	_, err = tx.ExecContext(ctx, `INSERT INTO step_picture(id,owner_key,photo_id,kind,head,updated_at) VALUES(?,?,'',?,?,?)`, p.ID, owner, p.Kind, p.Revision, p.CreatedAt)
	if err != nil {
		return err
	}
	if err = saveRevision(ctx, tx, p, "", spec, &old.Request, old.Cursor, p.Error); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO step_attempt(revision_id,position,attempt,operation_id,job_id,state,input_ref,output_ref,meta,error_text)
		SELECT ?,stage_index,attempt,operation_id,job_id,
			CASE WHEN state IN ('queued','running') THEN 'submitting' ELSE state END,input_ref,output_ref,result_meta_json,error_text
		FROM photo_recipe_stage_attempt WHERE recipe_id=?`, p.Revision, p.ID)
	if err != nil {
		return err
	}
	for i, r := range made {
		if r.Ref == "" {
			// Retain the attempt metadata without offering a missing file.
			if _, err = tx.ExecContext(ctx, `UPDATE step_attempt SET output_ref='' WHERE revision_id=? AND position=?`, p.Revision, i); err != nil {
				return err
			}
			continue
		}
		r.Recipe, r.Model, r.Seed = planned[i].Recipe, planned[i].Model, *planned[i].Seed
		if err = pick(ctx, tx, p.Revision, planned[i].ID, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}
