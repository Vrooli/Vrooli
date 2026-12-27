package ai

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"image-tools/internal/backends"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/opid"
	"image-tools/internal/safety"
)

// run accepts a scheduler-owned admission. Direct callers use the same
// admission and return its release receipt, even after a partial acquisition.
func (e *Engine) run(ctx context.Context, op string, job internaljobs.Job, emit func(int, string)) (result internaljobs.Result, runErr error) {
	var record executionRecord
	defer func() {
		if runErr != nil {
			if cause := context.Cause(ctx); cause != nil && cause != context.Canceled && !errors.Is(runErr, cause) {
				runErr = errors.Join(runErr, cause)
			}
			result = record.failure(result)
		}
	}()
	if job.Operation == "" {
		job.Operation = op
	}
	p, _ := ctx.Value(executionAdmissionKey{}).(*preparedExecution)
	if p == nil {
		admission, err := e.Admit(ctx, job)
		defer func() { runErr = errors.Join(runErr, releaseDirect(ctx, admission, &result)) }()
		if err != nil {
			return internaljobs.Result{}, err
		}
		ctx = admission.Context
		p, _ = ctx.Value(executionAdmissionKey{}).(*preparedExecution)
	}
	if p == nil {
		return internaljobs.Result{}, errors.New("ai: execution was not admitted")
	}
	record.init(e.deps.Route, p.payload)
	return e.execute(ctx, *p, op, job, &record, emit)
}

func releaseDirect(ctx context.Context, a internaljobs.Admission, result *internaljobs.Result) error {
	if a.Release == nil {
		return nil
	}
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	err := a.Release(cleanup)
	if len(a.Meta) > 0 {
		if result.Meta == nil {
			result.Meta = map[string]string{}
		}
		maps.Copy(result.Meta, a.Meta)
	}
	return err
}

// execute owns temporary files and unreviewed variations until the whole
// batch is ready for review. No earlier output survives a later worker failure.
func (e *Engine) execute(ctx context.Context, p preparedExecution, op string, job internaljobs.Job, r *executionRecord, emit func(int, string)) (result internaljobs.Result, runErr error) {
	emit(5, fmt.Sprintf("selected %s on %s", p.model.ID, p.selection.Tier))
	dir, err := os.MkdirTemp("", "imgtools-ai-*")
	if err != nil {
		return result, fmt.Errorf("ai: temp dir: %w", err)
	}
	p.markDiskCleanupVerified(false)
	defer func() {
		err := removeVerifiedAITempDir(dir, os.RemoveAll)
		p.markDiskCleanupVerified(err == nil)
		if err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	pl := &p.payload
	if op == opid.EditInstruct {
		params, meta := editPromptParams(pl.Params, pl.PreserveIdentity)
		pl.Params = params
		maps.Copy(r.prompt, meta)
	}
	if params, meta := colourPromptParams(op, pl.Params); meta != nil {
		pl.Params = params
		maps.Copy(r.prompt, meta)
	}
	in, err := e.materializeInputs(ctx, dir, *pl)
	if err != nil {
		return result, err
	}
	pl.Adapters, err = e.materializeConditioningImages(ctx, dir, job.ID, pl, in.image, emit)
	if err != nil {
		return result, err
	}
	if err := e.produce(ctx, p, op, dir, in, r, emit); err != nil {
		return result, errors.Join(err, e.deleteOutputs(ctx, r.keys))
	}
	return e.finish(ctx, p, op, job, r, emit)
}

func (e *Engine) produce(ctx context.Context, p preparedExecution, op, dir string, in inputFiles, r *executionRecord, emit func(int, string)) error {
	lo := 5
	for i := 0; i < r.requested; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		hi := 10 + (i+1)*80/r.requested
		progress := func(frac float64, message string) { emit(lo+int(min(1, max(0, frac))*float64(hi-lo)), message) }
		key, meta, err := e.runOnce(ctx, op, p.model, p.selection, dir, in, p.payload, i, progress)
		r.record(p.selection, meta, key, err)
		if err != nil {
			if i == 0 && p.selection.Tier == backends.TierBYOK {
				if code, refused := cloudRefusal(err); refused {
					if back := e.fellBackLocal(p.payload, code, err); back != nil {
						return back
					}
					maps.Copy(r.route, e.refusalMeta(code, err))
				}
			}
			return err
		}
		emit(hi, fmt.Sprintf("produced %d/%d", i+1, r.requested))
		lo = hi
	}
	return ctx.Err()
}

// afterInference keeps the job owner, cancellation and disk lease alive
// across a model release. The scheduler sets its timeout *after* admission.
func (p *preparedExecution) afterInference(worker context.Context) (context.Context, context.CancelFunc) {
	if p == nil || p.jobContext == nil {
		return worker, func() {}
	}
	if deadline, ok := worker.Deadline(); ok {
		return context.WithDeadline(p.jobContext, deadline)
	}
	return p.jobContext, func() {}
}

func (p *preparedExecution) releaseModel(ctx context.Context) error {
	if p == nil || p.finishInference == nil {
		return nil
	}
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	return p.finishInference(cleanup)
}

func (e *Engine) finish(ctx context.Context, p preparedExecution, op string, job internaljobs.Job, r *executionRecord, emit func(int, string)) (internaljobs.Result, error) {
	meta := r.completed(p.payload)
	required, scan := e.outputChecks(op, p.payload.AutoScanNSFW)
	if required || scan {
		next, stop := p.afterInference(ctx)
		defer stop()
		if err := p.releaseModel(ctx); err != nil {
			return internaljobs.Result{}, errors.Join(err, e.deleteOutputs(next, r.keys))
		}
		ctx = next
	}
	keys := r.keys
	if required {
		emit(92, "Checking the picture before release")
		ctx = safety.WithReviewJob(ctx, job.Priority.Tier(), func(message string) { emit(92, message) })
		source := ReviewSource{NSFWCapable: p.model.CapabilityLabels.NSFWCapable, InstalledOnly: p.payload.InstalledOnly}
		report, allowed, err := e.reviewOutputs(ctx, job.ID, keys, source, emit)
		report.addTo(meta)
		if err != nil {
			return internaljobs.Result{Meta: meta}, err
		}
		keys = allowed
	}
	if scan {
		emit(96, "auto-scanning output for NSFW content")
		if msg := e.autoScan(ctx, keys[0]); msg != "" {
			emit(97, msg)
		}
	}
	if len(keys) > 1 {
		meta["result_refs"] = strings.Join(keys, ",")
		emit(98, fmt.Sprintf("variations: %v", keys))
	}
	return internaljobs.Result{Ref: keys[0], Meta: meta}, nil
}
