package recipes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"image-tools/internal/capability"
	internaljobs "image-tools/internal/jobs"
	internalops "image-tools/internal/ops"
	"image-tools/internal/wireops"
)

type Coordinator struct {
	db           RecipeDatabase
	jobs         JobManager
	submitAI     SubmitStoredAI
	submitPrint  SubmitPrintPrep
	expandPreset ExpandPresetRequest
	mu           sync.Mutex
	logger       *log.Logger
}

type childLinkPersistenceError struct{ err error }

func (e *childLinkPersistenceError) Error() string { return e.err.Error() }
func (e *childLinkPersistenceError) Unwrap() error { return e.err }

func NewCoordinator(db RecipeDatabase, jobs JobManager, submitAI SubmitStoredAI, submitPrint SubmitPrintPrep, expandPreset ExpandPresetRequest) *Coordinator {
	return &Coordinator{db: db, jobs: jobs, submitAI: submitAI, submitPrint: submitPrint, expandPreset: expandPreset, logger: log.Default()}
}

func (c *Coordinator) Create(ctx context.Context, req CreateRequest) (Recipe, error) {
	return c.createRecipe(ctx, "", req, false)
}

// CreateOwned scopes an HTTP recipe submission to the identity partition chosen
// by the photo-library owner policy. Background reconciliation remains internal
// and continues to use the unscoped coordinator methods.
func (c *Coordinator) CreateOwned(ctx context.Context, ownerKey string, req CreateRequest) (Recipe, error) {
	if ownerKey == "" {
		return Recipe{}, errors.New("recipe owner is required")
	}
	return c.createRecipe(ctx, ownerKey, req, true)
}

func (c *Coordinator) createRecipe(ctx context.Context, ownerKey string, req CreateRequest, scoped bool) (Recipe, error) {
	if c.db == nil || c.jobs == nil || c.submitAI == nil || c.submitPrint == nil || c.expandPreset == nil {
		return Recipe{}, errors.New("recipe coordinator is not fully configured")
	}
	req.OperationID = strings.TrimSpace(req.OperationID)
	req.PresetID = strings.TrimSpace(req.PresetID)
	if _, err := uuid.Parse(req.OperationID); err != nil {
		return Recipe{}, errors.New("operation_id must be a UUID")
	}
	snapshot, stages, params, err := buildSnapshot(req, c.expandPreset)
	if err != nil {
		return Recipe{}, err
	}
	snapshotBytes, err := json.Marshal(snapshot)
	if err != nil {
		return Recipe{}, err
	}
	fingerprintBytes := append([]byte(req.PresetID+"\x00"), snapshotBytes...)
	sum := sha256.Sum256(fingerprintBytes)
	fingerprint := hex.EncodeToString(sum[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	recipeID := uuid.NewString()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return Recipe{}, fmt.Errorf("begin recipe transaction: %w", err)
	}
	defer tx.Rollback()
	var priorID, priorFingerprint string
	lookup := `SELECT id, request_fingerprint FROM photo_recipe WHERE operation_id=?`
	lookupArgs := []any{req.OperationID}
	if scoped {
		lookup += ` AND owner_key=?`
		lookupArgs = append(lookupArgs, ownerKey)
	}
	err = tx.QueryRowContext(ctx, lookup, lookupArgs...).Scan(&priorID, &priorFingerprint)
	if err == nil {
		if priorFingerprint != fingerprint {
			return Recipe{}, errors.New("operation_id is already bound to a different recipe request")
		}
		if err := tx.Commit(); err != nil {
			return Recipe{}, err
		}
		r, err := c.get(ctx, priorID, ownerKey, scoped)
		if err == nil {
			c.reconcileRecipe(ctx, r.ID)
			r, err = c.get(ctx, priorID, ownerKey, scoped)
		}
		return r, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, fmt.Errorf("look up recipe idempotency: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO photo_recipe(id,operation_id,request_fingerprint,owner_key,preset_id,snapshot_json,status,current_stage,created_at,updated_at) VALUES(?,?,?,?,?,?,'running',0,?,?)`, recipeID, req.OperationID, fingerprint, ownerKey, req.PresetID, string(snapshotBytes), now, now); err != nil {
		return Recipe{}, fmt.Errorf("save recipe: %w", err)
	}
	for i := range stages {
		stages[i].OperationID = uuid.NewString()
		stageParams, _ := json.Marshal(stages[i].paramsValue())
		state := "pending"
		if i == 0 {
			state = "submitting"
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO photo_recipe_stage(recipe_id,stage_index,operation,params_json,input_ref,attempt,operation_id,state,created_at,updated_at) VALUES(?,?,?,?,?,1,?,?,?,?)`, recipeID, i, stages[i].Operation, string(stageParams), "", stages[i].OperationID, state, now, now); err != nil {
			return Recipe{}, fmt.Errorf("save recipe stage %d: %w", i, err)
		}
		attemptState := "submitting"
		if i != 0 {
			attemptState = "submitting"
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO photo_recipe_stage_attempt(recipe_id,stage_index,attempt,operation_id,state,created_at,updated_at) VALUES(?,?,1,?,?,?,?)`, recipeID, i, stages[i].OperationID, attemptState, now, now); err != nil {
			return Recipe{}, fmt.Errorf("save recipe stage attempt %d: %w", i, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return Recipe{}, fmt.Errorf("commit recipe: %w", err)
	}
	if err = c.submitStage(ctx, recipeID, 0, params); err != nil {
		var linkErr *childLinkPersistenceError
		if errors.As(err, &linkErr) {
			c.logf("child admitted but recipe link persistence failed; startup reconciliation will look up its operation UUID: %v", err)
			return c.get(ctx, recipeID, ownerKey, scoped)
		}
		if persistErr := c.failStage(ctx, recipeID, 0, err); persistErr != nil {
			c.logf("persist failed initial recipe stage: %v", persistErr)
		}
		return c.get(ctx, recipeID, ownerKey, scoped)
	}
	r, err := c.get(ctx, recipeID, ownerKey, scoped)
	if err == nil {
		c.watchCurrent(ctx, r)
	}
	return r, err
}

type stagePlan struct {
	Operation   string          `json:"operation"`
	Params      json.RawMessage `json:"params"`
	OperationID string          `json:"operation_id,omitempty"`
	InputRef    string          `json:"input_ref,omitempty"`
}

func (s stagePlan) paramsValue() any { var v any; _ = json.Unmarshal(s.Params, &v); return v }

func buildSnapshot(req CreateRequest, expandPreset ExpandPresetRequest) (map[string]any, []stagePlan, *aiv1.AIParams, error) {
	if !isBookArtPreset(req.PresetID) {
		return nil, nil, nil, fmt.Errorf("unsupported book-art preset %q", req.PresetID)
	}
	manifest, ok := capability.Get(req.PresetID)
	if !ok || manifest.Preset == nil {
		return nil, nil, nil, errors.New("book-art preset declaration is unavailable")
	}
	preset := manifest.Preset
	if len(preset.PostSteps) != 2 || preset.PostSteps[0].Operation != "upscale" || preset.PostSteps[1].Operation != "print_prep" {
		return nil, nil, nil, errors.New("preset post-step shape is unsupported; expected upscale followed by print_prep")
	}
	var upscale map[string]any
	var print map[string]any
	if json.Unmarshal(preset.PostSteps[0].Params, &upscale) != nil || len(upscale) != 1 || upscale["scale"] != float64(2) {
		return nil, nil, nil, errors.New("preset upscale parameters are unsupported")
	}
	if json.Unmarshal(preset.PostSteps[1].Params, &print) != nil {
		return nil, nil, nil, errors.New("preset print_prep parameters are invalid")
	}
	inkMode, _ := print["ink_mode"].(string)
	if !sameKeys(print, []string{"dpi", "ink_mode", "threshold", "gravity"}) || print["dpi"] != float64(300) ||
		(inkMode != "1bit" && inkMode != "colour") || print["threshold"] != float64(.5) || print["gravity"] != "center" {
		return nil, nil, nil, errors.New("preset print_prep parameters are unsupported")
	}
	if req.WidthIn <= 0 || req.HeightIn <= 0 {
		return nil, nil, nil, errors.New("width_in and height_in are required for print_prep")
	}
	params := &aiv1.AIParams{}
	if req.Params != nil {
		params = proto.Clone(req.Params).(*aiv1.AIParams)
	}
	callerPrompt := params.GetPrompt()
	callerParams, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(params)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("snapshot caller AI params: %w", err)
	}
	if params.GetPrompt() == "" {
		return nil, nil, nil, errors.New("params.prompt is required")
	}
	// Every child has an explicit local-only policy, no BYOK, and no reclaim.
	params.FallbackPolicy = "local_only"
	params.AllowByok = false
	no := false
	params.AllowReclaim = &no
	requestParams, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(params)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("snapshot preset request params: %w", err)
	}
	runOperation, effectiveParams := expandPreset(req.PresetID, proto.Clone(params).(*aiv1.AIParams), "", "")
	if runOperation != "text_to_image" {
		return nil, nil, nil, fmt.Errorf("preset %q resolves to unsupported AI operation %q", req.PresetID, runOperation)
	}
	print["width_in"], print["height_in"] = req.WidthIn, req.HeightIn
	upscaleJSON, _ := json.Marshal(upscale)
	printJSON, _ := json.Marshal(print)
	var wirePrint opsv1.OpParams
	if err := protojson.Unmarshal([]byte(`{"print_prep":`+string(printJSON)+`}`), &wirePrint); err != nil {
		return nil, nil, nil, errors.New("preset print_prep parameters do not match the typed contract")
	}
	internalPrint, err := wireops.Translate("print_prep", &wirePrint)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("translate print_prep parameters: %w", err)
	}
	if err := internalops.ValidatePrintPrepParams(internalPrint); err != nil {
		return nil, nil, nil, fmt.Errorf("invalid print_prep dimensions: %w", err)
	}
	effective, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(effectiveParams)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("snapshot effective AI params: %w", err)
	}
	steps := []stagePlan{{Operation: runOperation, Params: requestParams}, {Operation: "upscale", Params: upscaleJSON}, {Operation: "print_prep", Params: printJSON}}
	snapshot := map[string]any{"preset_id": req.PresetID, "preset": preset, "caller_prompt": callerPrompt, "caller_params": json.RawMessage(callerParams), "request_params": json.RawMessage(requestParams), "effective_params": json.RawMessage(effective), "post_steps": []any{map[string]any{"operation": "upscale", "params": upscale}, map[string]any{"operation": "print_prep", "params": print}}}
	return snapshot, steps, params, nil
}

func isBookArtPreset(s string) bool {
	return strings.HasPrefix(s, "book_art_")
}
func sameKeys(m map[string]any, keys []string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}

func (c *Coordinator) submitStage(ctx context.Context, recipeID string, index int, generation *aiv1.AIParams) error {
	var op, opID, input string
	var raw string
	err := c.db.QueryRowContext(ctx, `SELECT operation,operation_id,input_ref,params_json FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?`, recipeID, index).Scan(&op, &opID, &input, &raw)
	if err != nil {
		return fmt.Errorf("read stage %d: %w", index, err)
	}
	var jobID string
	switch op {
	case "text_to_image", "upscale":
		var params *aiv1.AIParams
		if index == 0 {
			params = proto.Clone(generation).(*aiv1.AIParams)
		} else {
			params = &aiv1.AIParams{Scale: 2, FallbackPolicy: "local_only", AllowByok: false}
			no := false
			params.AllowReclaim = &no
		}
		requestOperation := op
		if index == 0 {
			var snapshot string
			if err := c.db.QueryRowContext(ctx, `SELECT snapshot_json FROM photo_recipe WHERE id=?`, recipeID).Scan(&snapshot); err != nil {
				return fmt.Errorf("read preset request identity: %w", err)
			}
			var identity struct {
				PresetID string `json:"preset_id"`
			}
			if err := json.Unmarshal([]byte(snapshot), &identity); err != nil || identity.PresetID == "" {
				return errors.New("saved preset request identity is invalid")
			}
			requestOperation = identity.PresetID
		}
		resp, err := c.submitAI(ctx, &aiv1.SubmitStoredAIRequest{Operation: requestOperation, Params: params, InputRef: input, OperationId: opID})
		if err != nil {
			return fmt.Errorf("submit %s child: %w", op, err)
		}
		if resp == nil || resp.JobId == "" {
			return errors.New("AI admission returned no child job id")
		}
		jobID = resp.JobId
	case "print_prep":
		var wire opsv1.OpParams
		if err := protojson.Unmarshal([]byte(`{"print_prep":`+raw+`}`), &wire); err != nil {
			return fmt.Errorf("decode print-prep stage params: %w", err)
		}
		job, err := c.submitPrint(ctx, opID, input, &wire)
		if err != nil {
			return fmt.Errorf("submit print_prep child: %w", err)
		}
		jobID = job.ID
	default:
		return fmt.Errorf("unsupported recipe stage operation %q", op)
	}
	if jobID == "" {
		return errors.New("child admission returned no job id")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage SET job_id=?,state='queued',progress=0,updated_at=? WHERE recipe_id=? AND stage_index=? AND operation_id=?`, jobID, now, recipeID, index, opID); err != nil {
		return &childLinkPersistenceError{err: fmt.Errorf("save child job link: %w", err)}
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET job_id=?,state='queued',progress=0,updated_at=? WHERE recipe_id=? AND stage_index=? AND operation_id=?`, jobID, now, recipeID, index, opID); err != nil {
		return &childLinkPersistenceError{err: fmt.Errorf("save child attempt link: %w", err)}
	}
	return nil
}

func (c *Coordinator) failStage(ctx context.Context, recipeID string, index int, cause error) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	msg := cause.Error()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin failed-stage persistence: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE photo_recipe_stage SET state='failed',error_text=?,updated_at=? WHERE recipe_id=? AND stage_index=?`, msg, now, recipeID, index); err != nil {
		return fmt.Errorf("save failed stage: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET state='failed',error_text=?,updated_at=? WHERE recipe_id=? AND stage_index=? AND attempt=(SELECT attempt FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?)`, msg, now, recipeID, index, recipeID, index); err != nil {
		return fmt.Errorf("save failed attempt: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_recipe SET status='failed',error_text=?,updated_at=? WHERE id=?`, msg, now, recipeID); err != nil {
		return fmt.Errorf("save failed recipe: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit failed-stage persistence: %w", err)
	}
	return nil
}

func (c *Coordinator) logf(format string, args ...any) {
	if c.logger != nil {
		c.logger.Printf("recipes: "+format, args...)
	}
}

func (c *Coordinator) watchCurrent(ctx context.Context, r Recipe) {
	if r.Status != "running" || r.CurrentStage < 0 || r.CurrentStage >= len(r.Stages) {
		return
	}
	stage := r.Stages[r.CurrentStage]
	if stage.JobID == "" {
		c.reconcileRecipe(ctx, r.ID)
		return
	}
	go func() {
		events, unsub, err := c.jobs.Subscribe(stage.JobID)
		if err != nil {
			c.logf("subscribe to child job %s: %v", stage.JobID, err)
			c.reconcileRecipe(context.Background(), r.ID)
			return
		}
		defer unsub()
		for ev := range events {
			if err := c.recordChildState(context.Background(), r.ID, stage.Index, ev.State, ev.Progress); err != nil {
				c.logf("persist child progress: %v", err)
			}
			if ev.State.Terminal() {
				if err := c.handleTerminal(context.Background(), r.ID, stage.Index); err != nil {
					c.logf("advance recipe after terminal child: %v", err)
				}
				return
			}
		}
	}()
}

func (c *Coordinator) recordChildState(ctx context.Context, recipeID string, index int, state internaljobs.State, progress int) error {
	if state.Terminal() {
		return nil
	}
	value := string(state)
	if value == "admitting" {
		value = "queued"
	}
	if value == "canceling" {
		value = "running"
	}
	if value != "queued" && value != "running" {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage SET state=?,progress=?,updated_at=? WHERE recipe_id=? AND stage_index=?`, value, progress, now, recipeID, index); err != nil {
		return fmt.Errorf("save stage progress: %w", err)
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET state=?,progress=?,updated_at=? WHERE recipe_id=? AND stage_index=? AND attempt=(SELECT attempt FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?)`, value, progress, now, recipeID, index, recipeID, index); err != nil {
		return fmt.Errorf("save attempt progress: %w", err)
	}
	return nil
}

func (c *Coordinator) handleTerminal(ctx context.Context, recipeID string, index int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var jobID string
	if err := c.db.QueryRowContext(ctx, `SELECT job_id FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?`, recipeID, index).Scan(&jobID); errors.Is(err, sql.ErrNoRows) || jobID == "" {
		return nil
	} else if err != nil {
		return fmt.Errorf("read terminal child link: %w", err)
	}
	job, err := c.jobs.Get(ctx, jobID)
	if err != nil {
		return fmt.Errorf("read terminal child job: %w", err)
	}
	if !job.State.Terminal() {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	meta, _ := json.Marshal(job.Meta)
	state := string(job.State)
	if job.State == internaljobs.StateSucceeded {
		if job.ResultRef == "" {
			return c.failStage(ctx, recipeID, index, errors.New("successful child job has no retained result reference"))
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage SET state='succeeded',progress=100,output_ref=?,result_meta_json=?,error_text='',updated_at=? WHERE recipe_id=? AND stage_index=?`, job.ResultRef, string(meta), now, recipeID, index); err != nil {
			return fmt.Errorf("save succeeded stage: %w", err)
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET state='succeeded',progress=100,output_ref=?,result_meta_json=?,updated_at=? WHERE recipe_id=? AND stage_index=? AND attempt=(SELECT attempt FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?)`, job.ResultRef, string(meta), now, recipeID, index, recipeID, index); err != nil {
			return fmt.Errorf("save succeeded attempt: %w", err)
		}
		if index == 2 {
			if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe SET status='completed',current_stage=3,final_result_ref=?,error_text='',updated_at=? WHERE id=?`, job.ResultRef, now, recipeID); err != nil {
				return fmt.Errorf("complete recipe: %w", err)
			}
			return nil
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe SET current_stage=?,updated_at=? WHERE id=?`, index+1, now, recipeID); err != nil {
			return fmt.Errorf("advance recipe stage: %w", err)
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage SET input_ref=?,state='submitting',progress=0,updated_at=? WHERE recipe_id=? AND stage_index=?`, job.ResultRef, now, recipeID, index+1); err != nil {
			return fmt.Errorf("prepare next stage: %w", err)
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET input_ref=?,state='submitting',progress=0,updated_at=? WHERE recipe_id=? AND stage_index=? AND attempt=(SELECT attempt FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?)`, job.ResultRef, now, recipeID, index+1, recipeID, index+1); err != nil {
			return fmt.Errorf("prepare next stage attempt: %w", err)
		}
		var nextOperation string
		var nextOpID string
		var raw string
		if err := c.db.QueryRowContext(ctx, `SELECT operation,operation_id,params_json FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?`, recipeID, index+1).Scan(&nextOperation, &nextOpID, &raw); err != nil {
			return c.failStage(ctx, recipeID, index+1, err)
		}
		_ = nextOperation
		_ = nextOpID
		_ = raw
		// The generation request is frozen in the recipe snapshot and reused only
		// to build the generation child. Later stages derive parameters from rows.
		if err := c.submitStage(ctx, recipeID, index+1, nil); err != nil {
			var linkErr *childLinkPersistenceError
			if errors.As(err, &linkErr) {
				return err
			}
			return c.failStage(ctx, recipeID, index+1, err)
		}
		if r, err := c.Get(ctx, recipeID); err == nil {
			c.watchCurrent(ctx, r)
		}
		return nil
	}
	if state == "canceled" {
		state = "cancelled"
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage SET state=?,error_text=?,updated_at=? WHERE recipe_id=? AND stage_index=?`, state, job.Error, now, recipeID, index); err != nil {
		return fmt.Errorf("save terminal stage: %w", err)
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET state=?,error_text=?,updated_at=? WHERE recipe_id=? AND stage_index=? AND attempt=(SELECT attempt FROM photo_recipe_stage WHERE recipe_id=? AND stage_index=?)`, state, job.Error, now, recipeID, index, recipeID, index); err != nil {
		return fmt.Errorf("save terminal attempt: %w", err)
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe SET status=?,error_text=?,updated_at=? WHERE id=?`, state, job.Error, now, recipeID); err != nil {
		return fmt.Errorf("save terminal recipe: %w", err)
	}
	return nil
}

func (c *Coordinator) reconcileRecipe(ctx context.Context, id string) {
	r, err := c.Get(ctx, id)
	if err != nil || r.Status != "running" || r.CurrentStage >= len(r.Stages) {
		return
	}
	stage := r.Stages[r.CurrentStage]
	if stage.JobID == "" {
		job, err := c.jobs.GetByClientOperation(ctx, stage.OperationID)
		if errors.Is(err, internaljobs.ErrNotFound) {
			// A process can stop after saving the recipe but before child admission.
			// Retry the same immutable request under its original child UUID.
			if stage.Index == 0 {
				var raw string
				var snap struct {
					Request json.RawMessage `json:"request_params"`
				}
				if c.db.QueryRowContext(ctx, `SELECT snapshot_json FROM photo_recipe WHERE id=?`, id).Scan(&raw) == nil && json.Unmarshal([]byte(raw), &snap) == nil {
					var p aiv1.AIParams
					if protojson.Unmarshal(snap.Request, &p) == nil {
						c.mu.Lock()
						submitErr := c.submitStage(ctx, id, 0, &p)
						c.mu.Unlock()
						if submitErr == nil {
							if r, err := c.Get(ctx, id); err == nil {
								c.watchCurrent(ctx, r)
							}
						}
					}
				}
			} else if stage.InputRef != "" {
				c.mu.Lock()
				submitErr := c.submitStage(ctx, id, stage.Index, nil)
				c.mu.Unlock()
				if submitErr == nil {
					if r, err := c.Get(ctx, id); err == nil {
						c.watchCurrent(ctx, r)
					}
				}
			}
			return
		}
		if err != nil {
			return
		}
		jobState := string(job.State)
		if jobState == "admitting" {
			jobState = "queued"
		}
		if jobState == "canceling" {
			jobState = "running"
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage SET job_id=?,state=?,progress=?,updated_at=? WHERE recipe_id=? AND stage_index=?`, job.ID, jobState, job.Progress, now, id, stage.Index); err != nil {
			c.logf("link recovered child job %s to stage %d: %v", job.ID, stage.Index, err)
			return
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE photo_recipe_stage_attempt SET job_id=?,state=?,progress=?,updated_at=? WHERE recipe_id=? AND stage_index=? AND operation_id=?`, job.ID, jobState, job.Progress, now, id, stage.Index, stage.OperationID); err != nil {
			c.logf("link recovered child job %s to stage attempt %d: %v", job.ID, stage.Index, err)
			return
		}
		stage.JobID = job.ID
		stage.State = jobState
	}
	job, err := c.jobs.Get(ctx, stage.JobID)
	if err != nil {
		return
	}
	if job.State.Terminal() {
		if err := c.handleTerminal(ctx, id, stage.Index); err != nil {
			c.logf("reconcile terminal recipe child: %v", err)
		}
		return
	}
	if stage.State == "submitting" { // callback may have been interrupted after durable recipe commit.
		if stage.Index == 0 {
			c.mu.Lock()
			defer c.mu.Unlock()
			var raw string
			_ = c.db.QueryRowContext(ctx, `SELECT snapshot_json FROM photo_recipe WHERE id=?`, id).Scan(&raw)
			var snap struct {
				Request json.RawMessage `json:"request_params"`
			}
			_ = json.Unmarshal([]byte(raw), &snap)
			var p aiv1.AIParams
			if protojson.Unmarshal(snap.Request, &p) == nil {
				if err := c.submitStage(ctx, id, 0, &p); err == nil {
					if r, err := c.Get(ctx, id); err == nil {
						c.watchCurrent(ctx, r)
					}
				}
			}
		}
		return
	}
	if current, err := c.Get(ctx, id); err == nil {
		c.watchCurrent(ctx, current)
	}
}

func (c *Coordinator) Reconcile(ctx context.Context) {
	rows, err := c.db.QueryContext(ctx, `SELECT id FROM photo_recipe WHERE status='running' ORDER BY created_at,id`)
	if err != nil {
		c.logf("scan active recipes: %v", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			c.logf("scan active recipe id: %v", err)
			return
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		c.logf("iterate active recipes: %v", err)
		return
	}
	if err := rows.Close(); err != nil {
		c.logf("close active recipes: %v", err)
		return
	}
	for _, id := range ids {
		c.reconcileRecipe(ctx, id)
	}
}

func (c *Coordinator) Get(ctx context.Context, id string) (Recipe, error) {
	return c.get(ctx, id, "", false)
}

// GetOwned returns a recipe only when it belongs to ownerKey.
func (c *Coordinator) GetOwned(ctx context.Context, ownerKey, id string) (Recipe, error) {
	if ownerKey == "" {
		return Recipe{}, errors.New("recipe owner is required")
	}
	return c.get(ctx, id, ownerKey, true)
}

func (c *Coordinator) get(ctx context.Context, id, ownerKey string, scoped bool) (Recipe, error) {
	var r Recipe
	var snapshot string
	query := `SELECT id,operation_id,request_fingerprint,preset_id,snapshot_json,status,current_stage,final_result_ref,error_text FROM photo_recipe WHERE id=?`
	args := []any{id}
	if scoped {
		query += ` AND owner_key=?`
		args = append(args, ownerKey)
	}
	err := c.db.QueryRowContext(ctx, query, args...).Scan(&r.ID, &r.OperationID, &r.RequestFingerprint, &r.PresetID, &snapshot, &r.Status, &r.CurrentStage, &r.FinalResultRef, &r.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, internaljobs.ErrNotFound
	}
	if err != nil {
		return Recipe{}, fmt.Errorf("read recipe: %w", err)
	}
	r.Snapshot = json.RawMessage(snapshot)
	rows, err := c.db.QueryContext(ctx, `SELECT stage_index,operation,params_json,input_ref,attempt,operation_id,job_id,state,progress,output_ref,result_meta_json,error_text FROM photo_recipe_stage WHERE recipe_id=? ORDER BY stage_index`, id)
	if err != nil {
		return Recipe{}, fmt.Errorf("read recipe stages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s Stage
		var params, meta string
		if err := rows.Scan(&s.Index, &s.Operation, &params, &s.InputRef, &s.Attempt, &s.OperationID, &s.JobID, &s.State, &s.Progress, &s.OutputRef, &meta, &s.Error); err != nil {
			return Recipe{}, fmt.Errorf("read recipe stage: %w", err)
		}
		s.Params = json.RawMessage(params)
		s.ResultMeta = map[string]string{}
		if meta != "" {
			_ = json.Unmarshal([]byte(meta), &s.ResultMeta)
		}
		r.Stages = append(r.Stages, s)
	}
	if err := rows.Err(); err != nil {
		return Recipe{}, fmt.Errorf("iterate recipe stages: %w", err)
	}
	if err := rows.Close(); err != nil {
		return Recipe{}, fmt.Errorf("close recipe stages: %w", err)
	}
	attemptRows, err := c.db.QueryContext(ctx, `SELECT stage_index,attempt,operation_id,job_id,state,progress,input_ref,output_ref,result_meta_json,error_text FROM photo_recipe_stage_attempt WHERE recipe_id=? ORDER BY stage_index,attempt`, id)
	if err != nil {
		return Recipe{}, fmt.Errorf("read recipe attempts: %w", err)
	}
	for attemptRows.Next() {
		var stageIndex int
		var attempt Attempt
		var attemptMeta string
		if err := attemptRows.Scan(&stageIndex, &attempt.Number, &attempt.OperationID, &attempt.JobID, &attempt.State, &attempt.Progress, &attempt.InputRef, &attempt.OutputRef, &attemptMeta, &attempt.Error); err != nil {
			attemptRows.Close()
			return Recipe{}, fmt.Errorf("read recipe attempt: %w", err)
		}
		attempt.ResultMeta = map[string]string{}
		if attemptMeta != "" {
			_ = json.Unmarshal([]byte(attemptMeta), &attempt.ResultMeta)
		}
		for i := range r.Stages {
			if r.Stages[i].Index == stageIndex {
				r.Stages[i].Attempts = append(r.Stages[i].Attempts, attempt)
				break
			}
		}
	}
	if err := attemptRows.Err(); err != nil {
		attemptRows.Close()
		return Recipe{}, fmt.Errorf("iterate recipe attempts: %w", err)
	}
	if err := attemptRows.Close(); err != nil {
		return Recipe{}, fmt.Errorf("close recipe attempts: %w", err)
	}
	return r, nil
}

func (c *Coordinator) Retry(ctx context.Context, id string, index int) (Recipe, error) {
	return c.retryRecipe(ctx, "", id, index, false)
}

// RetryOwned scopes the retry command and its parent-state transition to the
// owner supplied by the authenticated HTTP boundary.
func (c *Coordinator) RetryOwned(ctx context.Context, ownerKey, id string, index int) (Recipe, error) {
	if ownerKey == "" {
		return Recipe{}, errors.New("recipe owner is required")
	}
	return c.retryRecipe(ctx, ownerKey, id, index, true)
}

func (c *Coordinator) retryRecipe(ctx context.Context, ownerKey, id string, index int, scoped bool) (Recipe, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, err := c.get(ctx, id, ownerKey, scoped)
	if err != nil {
		return Recipe{}, err
	}
	if r.Status != "failed" || index < 0 || index >= len(r.Stages) {
		return Recipe{}, errors.New("only a failed recipe stage can be retried")
	}
	stage := r.Stages[index]
	if stage.State != "failed" {
		return Recipe{}, errors.New("only a failed child stage can be retried")
	}
	newOpID := uuid.NewString()
	nextAttempt := stage.Attempt + 1
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return Recipe{}, fmt.Errorf("begin retry: %w", err)
	}
	defer tx.Rollback()
	updateRecipe := `UPDATE photo_recipe SET status='running',current_stage=?,error_text='',updated_at=? WHERE id=?`
	updateArgs := []any{index, now, id}
	if scoped {
		updateRecipe += ` AND owner_key=?`
		updateArgs = append(updateArgs, ownerKey)
	}
	result, execErr := tx.ExecContext(ctx, updateRecipe, updateArgs...)
	if execErr != nil {
		return Recipe{}, execErr
	}
	if changed, rowsErr := result.RowsAffected(); rowsErr != nil {
		return Recipe{}, rowsErr
	} else if changed != 1 {
		return Recipe{}, internaljobs.ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_recipe_stage SET attempt=?,operation_id=?,job_id='',state='submitting',progress=0,output_ref='',result_meta_json='{}',error_text='',updated_at=? WHERE recipe_id=? AND stage_index=?`, nextAttempt, newOpID, now, id, index); err != nil {
		return Recipe{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO photo_recipe_stage_attempt(recipe_id,stage_index,attempt,operation_id,state,input_ref,created_at,updated_at) VALUES(?,?,?,?,'submitting',?,?,?)`, id, index, nextAttempt, newOpID, stage.InputRef, now, now); err != nil {
		return Recipe{}, err
	}
	if err = tx.Commit(); err != nil {
		return Recipe{}, fmt.Errorf("commit retry: %w", err)
	}
	var params *aiv1.AIParams
	if index == 0 {
		var snap struct {
			Request json.RawMessage `json:"request_params"`
		}
		generation := &aiv1.AIParams{}
		if json.Unmarshal(r.Snapshot, &snap) != nil || protojson.Unmarshal(snap.Request, generation) != nil {
			return Recipe{}, errors.New("saved generation parameters are invalid")
		}
		params = generation
	}
	if err := c.submitStage(ctx, id, index, params); err != nil {
		var linkErr *childLinkPersistenceError
		if errors.As(err, &linkErr) {
			c.logf("retried child admitted but recipe link persistence failed; reconciliation will look up its operation UUID: %v", err)
			return c.get(ctx, id, ownerKey, scoped)
		}
		if persistErr := c.failStage(ctx, id, index, err); persistErr != nil {
			c.logf("persist failed retry stage: %v", persistErr)
		}
		return c.get(ctx, id, ownerKey, scoped)
	}
	out, err := c.get(ctx, id, ownerKey, scoped)
	if err == nil {
		c.watchCurrent(ctx, out)
	}
	return out, err
}
