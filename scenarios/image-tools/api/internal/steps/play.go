package steps

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"image-tools/internal/access"
	"image-tools/internal/capability"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
)

// Render accepts work durably before returning. The cursor and selected result
// move in a single transaction. Replaying after a crash reuses completed
// recipes and rejoins an admitted child by its operation ID.
func (e *Engine) Render(ctx context.Context, id, revision string, remake bool) (Picture, error) {
	return e.RenderWithConsent(ctx, id, revision, remake, "")
}

// Consent is specific to one accepted render and one immutable step. It
// never enters the recipe. Recovery can join an admitted job, but a crash
// before admission requires a fresh decision from the user.
type likenessKey struct{}

func (e *Engine) RenderWithConsent(ctx context.Context, id, revision string, remake bool, consentStep string) (Picture, error) {
	if consentStep != "" && revision == "" {
		return Picture{}, ErrApproval
	}
	p, err := e.Get(ctx, id, revision)
	if err != nil {
		return Picture{}, err
	}
	if p.Kind == "tool" {
		return Picture{}, errors.New("choose a photo before running this saved tool")
	}
	if p.Status == "running" || p.Status == "completed" {
		return p, nil
	}
	for _, s := range p.Steps {
		if s.Off || s.UseRef != "" || (s.State == "good" && s.ResultRef != "") {
			continue
		}
		if _, granted := withoutApprovals(s.Step, p.Status == "draft"); granted {
			return Picture{}, ErrApproval
		}
	}
	if consentStep != "" {
		approved := false
		for _, s := range p.Steps {
			if s.ID != consentStep || s.Off || s.UseRef != "" {
				continue
			}
			m, ok := capability.Get(s.Tool)
			approved = ok && m.Engine == capability.EngineAI && m.Likeness == "yes"
			break
		}
		if !approved {
			return Picture{}, ErrApproval
		}
		ctx = context.WithValue(ctx, likenessKey{}, consentStep)
	}
	actor := access.Caller(ctx)
	res, err := e.DB.ExecContext(ctx, `UPDATE step_run SET status='running',cursor=CASE status WHEN 'failed' THEN cursor ELSE 0 END,remake=?,job_id='',error_text='',attempt=attempt+1,actor=?,app=?
		WHERE revision_id=? AND status NOT IN ('running','completed')`, remake, actor.Kind, actor.App, p.Revision)
	if err != nil {
		return Picture{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		e.launch(ctx, id, p.Revision)
	}
	return e.Get(ctx, id, p.Revision)
}

// Recover runs once after native jobs recover. Owner and caller are restored
// from the accepted run, never from a query argument or a worker default.
func (e *Engine) Recover(ctx context.Context) error {
	if err := e.importRecipes(ctx); err != nil {
		return err
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT p.owner_key,p.id,v.id,u.actor,u.app
	FROM step_picture p JOIN step_revision v ON v.picture_id=p.id
	JOIN step_run u ON u.revision_id=v.id WHERE u.status='running'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var owner, id, rev string
		var actor access.Actor
		if err = rows.Scan(&owner, &id, &rev, &actor.Kind, &actor.App); err != nil {
			return err
		}
		work := access.WithCaller(access.WithOwner(ctx, owner), actor)
		if e.ResumeContext != nil {
			work = e.ResumeContext(work)
		}
		e.launch(work, id, rev)
	}
	return rows.Err()
}

func (e *Engine) launch(request context.Context, id, revision string) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(request))
	var stop func() bool
	if e.Lifetime != nil {
		stop = context.AfterFunc(e.Lifetime, cancel)
	}
	go func() {
		defer cancel()
		if stop != nil {
			defer stop()
		}
		err := e.play(ctx, id, revision)
		if err == nil || ctx.Err() != nil {
			return
		}
		if _, fail := e.DB.ExecContext(ctx, `UPDATE step_run SET status='failed',error_text=? WHERE revision_id=? AND status='running'`, err.Error(), revision); fail != nil {
			slog.Warn("steps: could not record failure", "revision", revision, "error", fail)
		}
	}()
}

func (e *Engine) play(ctx context.Context, id, rev string) error {
	p, err := e.Get(ctx, id, rev)
	if err != nil {
		return err
	}
	var cursor int
	var remake bool
	err = e.DB.QueryRowContext(ctx, "SELECT cursor,remake FROM step_run WHERE revision_id=?", rev).Scan(&cursor, &remake)
	if err != nil {
		return err
	}
	previous, stale, err := Play(ctx, p.InputRef, p.Steps, cursor, remake, func(index int, s Planned, src, other string) (string, error) {
		if _, err := e.DB.ExecContext(ctx, `UPDATE step_run SET cursor=?,job_id='' WHERE revision_id=?`, index, rev); err != nil {
			return "", err
		}
		opID, err := e.startAttempt(ctx, rev, index, src)
		if err != nil {
			return "", err
		}
		var result Result
		if err = e.bind(ctx, &p, index, opID, src, other); err == nil {
			result, err = e.perform(ctx, rev, index, opID, p.Steps[index], src, other)
		}
		if err != nil {
			return "", fmt.Errorf("step %d (%s): %w", index+1, s.Tool, e.failAttempt(ctx, rev, index, err))
		}
		return result.Ref, nil
	})
	if err != nil {
		return err
	}
	if stale {
		_, err = e.DB.ExecContext(ctx, `UPDATE step_run SET status='stale',result_ref='',job_id='' WHERE revision_id=?`, rev)
		return err
	}
	if previous == "" {
		return errors.New("choose a picture or add a step to make one")
	}
	return e.finish(ctx, p, previous)
}

func (e *Engine) perform(ctx context.Context, rev string, index int, opID string, s Planned, input, other string) (Result, error) {
	// Equal recipes share one queue admission. A bounded set of locks prevents
	// abandoned drafts from retaining a lock or result in process memory.
	key, err := hex.DecodeString(s.Recipe)
	if err != nil || len(key) == 0 {
		return Result{}, errors.New("invalid saved recipe")
	}
	lock := &e.locks[key[0]]
	lock.Lock()
	defer lock.Unlock()
	owner := access.Owner(ctx)
	job := jobs.Job{}
	res := Result{Recipe: s.Recipe, Model: s.Model, Seed: *s.Seed}
	err = e.DB.QueryRowContext(ctx, `SELECT ref,job_id,model,seed,cover FROM step_result WHERE owner_key=? AND recipe=?`, owner, s.Recipe).Scan(&res.Ref, &res.JobID, &res.Model, &res.Seed, &res.Cover)
	if errors.Is(err, sql.ErrNoRows) {
		if s.UseRef != "" || (s.State == "good" && s.ResultRef != "") {
			return Result{}, errors.New("that version is unavailable. Choose another result")
		}
		prior, lookupErr := e.Jobs.GetByClientOperation(ctx, opID)
		if lookupErr != nil && !errors.Is(lookupErr, jobs.ErrNotFound) {
			return Result{}, lookupErr
		}
		if s.Slow || prior.ID != "" {
			job, err = e.submitAndWait(ctx, rev, index, opID, prior.ID, s, input, other)
		} else {
			var in Instant
			in, err = e.instant(ctx, s.Step, input, other)
			if err == nil {
				in.Recipe, in.OperationID = s.Recipe, opID
				// A Studio edit has a durable cursor even when the pixel
				// operation is instant. Wait for a busy reviewer with the
				// result still held, without launching another edit.
				check := safety.WithReviewJob(ctx, "interactive", func(message string) {
					e.reviews.Store(rev, publicReviewStage(message))
				})
				defer e.reviews.Delete(rev)
				_, job, err = in.Run(check, e.Blobs, e.Jobs)
			}
		}
		if err != nil {
			return Result{}, err
		}
		res.JobID, res.Ref = job.ID, job.ResultRef
		res.Cover = job.Meta["cover"] == "true"
		if model := job.Meta["model_id"]; model != "" {
			res.Model = model
		}
	} else if err != nil {
		return Result{}, err
	}
	if res.Ref == "" {
		return Result{}, errors.New("the runner returned no picture")
	}
	jobs.OutputClaims.RLock()
	defer jobs.OutputClaims.RUnlock()
	reader, _, err := e.Blobs.Get(ctx, res.Ref)
	if err != nil {
		return Result{}, fmt.Errorf("result is missing. Restore the picture from backup")
	}
	reader.Close()
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	if err = pick(ctx, tx, rev, s.ID, res); err != nil {
		return Result{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE step_attempt SET state='succeeded',job_id=?,output_ref=?,
		meta=COALESCE((SELECT NULLIF(meta,'') FROM jobs WHERE id=? AND owner_key=?),'{}')
		WHERE revision_id=? AND position=? AND operation_id=?`, res.JobID, res.Ref, res.JobID, owner, rev, index, opID); err != nil {
		return Result{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE step_run SET cursor=?,job_id='' WHERE revision_id=?`, index+1, rev); err != nil {
		return Result{}, err
	}
	return res, tx.Commit()
}

func (e *Engine) submitAndWait(ctx context.Context, rev string, index int, opID, id string, s Planned, input, other string) (jobs.Job, error) {
	if id == "" {
		manifest, _ := capability.Get(s.Tool)
		submit := e.AI
		if manifest.Engine == capability.EngineVideo {
			submit = e.Video
		}
		if manifest.Engine == capability.EngineAI && e.SelectAI != nil && s.Model == "" {
			if s.Error != "" {
				return jobs.Job{}, errors.New(s.Error)
			}
			return jobs.Job{}, errors.New("choose an available model")
		}

		if submit == nil {
			return jobs.Job{}, errors.New("this tool is unavailable on this computer")
		}
		raw, err := submissionParams(ctx, s)
		if err != nil {
			return jobs.Job{}, err
		}
		req := Submission{Operation: s.Tool, Params: raw, Seed: *s.Seed, Model: s.Model, InputRef: input, ReferenceRef: other, MaskRef: s.MaskRef}
		req.OperationID = opID
		id, err = submit(ctx, req)
		if err != nil {
			return jobs.Job{}, err
		}
		if id == "" {
			return jobs.Job{}, errors.New("the queue returned no job id")
		}
	}
	var err error
	if _, err = e.DB.ExecContext(ctx, `UPDATE step_attempt SET job_id=? WHERE revision_id=? AND position=? AND operation_id=?`, id, rev, index, opID); err != nil {
		return jobs.Job{}, err
	}
	if _, err = e.DB.ExecContext(ctx, `UPDATE step_run SET job_id=? WHERE revision_id=?`, id, rev); err != nil {
		return jobs.Job{}, err
	}
	job, err := e.Jobs.Wait(ctx, id)
	if err != nil {
		return jobs.Job{}, err
	}
	if job.State != jobs.StateSucceeded {
		msg := strings.TrimSpace(job.Error)
		if msg == "" {
			msg = "the job was " + string(job.State)
		}
		return jobs.Job{}, errors.New(msg)
	}
	return job, nil
}

func (e *Engine) finish(ctx context.Context, p Picture, ref string) error {
	owner := access.Owner(ctx)
	photo := p.PhotoID
	if photo == "" && e.KeepMade != nil {
		var err error
		photo, err = e.KeepMade(ctx, owner, ref, p.Title)
		if err != nil {
			return fmt.Errorf("could not add this picture to Photos: %w", err)
		}
	} else if photo != "" && e.ProtectMade != nil {
		if err := e.ProtectMade(ctx, owner, photo, ref); err != nil {
			return fmt.Errorf("could not check photo privacy: %w", err)
		}
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE step_run SET status='completed',result_ref=?,job_id='' WHERE revision_id=?`, ref, p.Revision); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE step_picture SET kind='picture',photo_id=?,updated_at=? WHERE id=? AND head=? AND owner_key=?`, photo, now(), p.ID, p.Revision, owner); err != nil {
		return err
	}
	return tx.Commit()
}

// Play is the single ordered interpreter. The caller supplies the execution
// boundary for each step. A picture checkpoints results durably. A private
// operation can instead release temporary pixels when its job completes.
func Play(ctx context.Context, original string, strip []Planned, cursor int, remake bool, apply func(int, Planned, string, string) (string, error)) (string, bool, error) {
	previous := original
	refs := map[string]string{"original": original}
	asRef := func(ref string) string { return ref }
	stale := false
	for i, s := range strip {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		switch {
		case s.Off:
		case i < cursor && s.ResultRef != "" && s.State != "old":
			previous = s.ResultRef
		default:
			src, other := source(s.Step, previous, refs, asRef), reference(s.Step, refs, asRef)
			blocked := s.From != "" && src == "" || s.ReferenceStep != "" && other == "" || i > 0 && src == "" && s.InputRef == "" && s.From == ""
			if !remake && (s.State == "old" || blocked) {
				stale = true
				previous = ""
			} else {
				next, err := apply(i, s, src, other)
				if err != nil {
					return "", false, err
				}
				previous = next
			}
		}
		refs[s.ID] = previous
	}
	return previous, stale, nil
}
