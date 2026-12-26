package releasedesk

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"git-control-tower/internal/reviewjobs"
)

func areaJobState(state reviewjobs.State) string {
	switch state {
	case reviewjobs.Queued, reviewjobs.Dispatching:
		return "queued"
	case reviewjobs.Succeeded:
		return "succeeded"
	case reviewjobs.Cancelled, reviewjobs.Interrupted:
		return "cancelled"
	case reviewjobs.Failed, reviewjobs.Stale, reviewjobs.Partial:
		return "failed"
	default:
		return "running"
	}
}

type admission struct {
	key string
	job AreaJob
	err error
}

// Pump advances one desk: settles active jobs, admits queued areas up to the
// concurrency cap and applies finished stage results. It reports whether AI
// work is still in flight.
func (s *Service) Pump(ctx context.Context, repoID, id string) (bool, error) {
	unlock := s.lockDesk(id)
	defer unlock()
	return s.pumpLocked(ctx, repoID, id)
}

func (s *Service) pumpLocked(ctx context.Context, repoID, id string) (bool, error) {
	desk, snap, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return false, err
	}
	if !s.canDispatch(ctx) {
		return desk.active(), nil
	}
	finished, cancelling, err := s.settleSuperseded(ctx, desk.Run.Superseded)
	if err != nil {
		return true, err
	}
	updates, running, err := s.settleAreas(ctx, desk)
	if err != nil {
		return true, err
	}
	var admitted []admission
	if desk.Run.Areas.State == "running" {
		pending := desk.Run.Areas.Pending
		slots := max(0, s.concurrency()-running-cancelling)
		admitted = s.admitAreas(ctx, desk, snap, pending[:min(slots, len(pending))])
	}
	stages := s.advanceStages(ctx, desk)
	if len(finished)+len(updates)+len(admitted)+len(stages) == 0 {
		return desk.active(), nil
	}
	var active bool
	err = s.mutate(ctx, repoID, id, 0, func(d *Desk, snap *Snapshot) error {
		d.Run.Superseded = slices.DeleteFunc(d.Run.Superseded, func(id string) bool { return finished[id] })
		if d.SnapshotID != desk.SnapshotID {
			recordSupersededAdmissions(d, admitted)
		} else {
			s.applyAreaUpdates(&d.Run.Areas, updates, admitted)
			for name, job := range stages {
				if err := s.applyStage(ctx, d, snap, name, job); err != nil {
					return err
				}
			}
		}
		active = d.active()
		return nil
	})
	s.cancelObsoleteAdmissions(ctx, repoID, id, admitted)
	return active, err
}

func (s *Service) settleSuperseded(ctx context.Context, ids []string) (map[string]bool, int, error) {
	finished := map[string]bool{}
	running := 0
	for _, id := range ids {
		job, err := s.Runner.GetJob(ctx, id)
		if err != nil {
			return nil, 0, err
		}
		job, err = s.Runner.Cancel(ctx, job)
		if err != nil {
			return nil, 0, err
		}
		finished[id] = job.State.Terminal()
		if !finished[id] && job.Operation == OpAreaSummary {
			running++
		}
	}
	return finished, running, nil
}

func (s *Service) settleAreas(ctx context.Context, desk *Desk) (map[string]AreaJob, int, error) {
	updates := map[string]AreaJob{}
	running := 0
	for key, aj := range desk.Run.Areas.Active {
		job, err := s.Runner.Advance(ctx, aj.JobID)
		if err != nil {
			running++
			continue
		}
		aj.State = areaJobState(job.State)
		aj.Error, aj.ErrorCode, aj.Retryable = job.Error, job.ErrorCode, job.Retryable
		if job.State.Terminal() {
			if err := s.settleArea(ctx, desk.RepositoryID, key, &aj, job); err != nil {
				return nil, 0, err
			}
		} else {
			running++
		}
		updates[key] = aj
	}
	return updates, running, nil
}

func (s *Service) settleArea(ctx context.Context, repoID, key string, aj *AreaJob, job reviewjobs.Job) error {
	aj.Tokens, aj.Charge, aj.ChargeKnown = job.TokensUsed, job.ChargeMicroUSD, job.ChargeKnown
	aj.DurationMs, aj.FinishedAt = jobDuration(job).Milliseconds(), s.now()
	if job.State != reviewjobs.Succeeded {
		aj.Error, aj.ErrorCode, aj.Retryable = job.Error, job.ErrorCode, job.Retryable
		return nil
	}
	var result AreaSummaryResult
	if err := json.Unmarshal([]byte(job.ResultJSON), &result); err != nil {
		aj.State, aj.Error, aj.ErrorCode, aj.Retryable = "failed", "The stored summary could not be read.", "invalid_result", true
		return nil
	}
	task, err := decodeTask(job)
	if err != nil {
		return err
	}
	aj.ExecutionMillis = result.WallTimeMillis
	version := task.PromptVersion
	if version == "" {
		version = "release-prompts-v1"
	}
	if err := s.Store.PutSummary(ctx, repoID, version, CachedSummary{AreaKey: key, Fingerprint: aj.Fingerprint, Tier: aj.Tier, JobID: job.ID, Result: result, CreatedAt: s.now()}); err != nil {
		return fmt.Errorf("persist area summary for %s: %w", key, err)
	}
	return nil
}

func (s *Service) advanceStages(ctx context.Context, desk *Desk) map[string]reviewjobs.Job {
	stageJobs := map[string]reviewjobs.Job{}
	advanceStage := func(name string, r StageRun) {
		if r.State != "running" || r.JobID == "" {
			return
		}
		if job, err := s.Runner.Advance(ctx, r.JobID); err == nil {
			stageJobs[name] = job
		}
	}
	advanceStage("themes", desk.Run.Themes)
	advanceStage("draft", desk.Run.Draft)
	for sid, r := range desk.Run.Sections {
		advanceStage("section:"+sid, r)
	}
	return stageJobs
}

func recordSupersededAdmissions(d *Desk, admitted []admission) {
	for _, a := range admitted {
		if a.err == nil && d.Run.Areas.Active[a.key].JobID != a.job.JobID {
			d.Run.Superseded = append(d.Run.Superseded, a.job.JobID)
		}
	}
}

func (s *Service) applyAreaUpdates(r *AreaRun, updates map[string]AreaJob, admitted []admission) {
	if r.Active == nil {
		r.Active = map[string]AreaJob{}
	}
	if r.Jobs == nil {
		r.Jobs = map[string]AreaJob{}
	}
	for key, aj := range updates {
		if cur, ok := r.Active[key]; !ok || cur.JobID != aj.JobID {
			continue
		}
		r.Jobs[key] = aj
		if aj.State == "running" || aj.State == "queued" {
			r.Active[key] = aj
		} else {
			delete(r.Active, key)
		}
	}
	s.recordAdmissions(r, admitted)
	if len(r.Pending)+len(r.Active) == 0 {
		switch r.State {
		case "running", "cancelling":
			s.finishAreaRun(r)
		}
	}
}

func (s *Service) recordAdmissions(r *AreaRun, admitted []admission) {
	taken := map[string]bool{}
	for _, a := range admitted {
		taken[a.key] = true
		if a.err != nil {
			r.Jobs[a.key] = AreaJob{Fingerprint: a.job.Fingerprint, Tier: a.job.Tier, State: "failed", Error: boundText(a.err.Error(), 400), ErrorCode: "admission_failed", Retryable: true, FinishedAt: s.now()}
			continue
		}
		if r.State == "cancelling" || r.State == "cancelled" {
			continue
		}
		r.Active[a.key] = a.job
		r.Jobs[a.key] = a.job
	}
	r.Pending = slices.DeleteFunc(r.Pending, func(key string) bool { return taken[key] })
}

func (s *Service) cancelObsoleteAdmissions(ctx context.Context, repoID, id string, admitted []admission) {
	if len(admitted) == 0 {
		return
	}
	d, _, err := s.LoadDesk(ctx, repoID, id)
	if err != nil || (d.Run.Areas.State != "cancelled" && d.Run.Areas.State != "cancelling") {
		return
	}
	for _, a := range admitted {
		if a.err != nil {
			continue
		}
		if job, err := s.Runner.GetJob(ctx, a.job.JobID); err == nil {
			_, _ = s.Runner.Cancel(ctx, job)
		}
	}
}

// admitAreas builds packets (with bounded context search) and admits and
// dispatches each area's job in parallel.
func (s *Service) admitAreas(ctx context.Context, desk *Desk, snap *Snapshot, keys []string) []admission {
	out := make([]admission, len(keys))
	var wg sync.WaitGroup
	for i, key := range keys {
		wg.Add(1)
		go func(i int, key string) {
			defer wg.Done()
			planned := desk.Run.Areas.Jobs[key]
			tier := planned.Tier
			if tier == "" {
				tier = desk.Run.Areas.Tier
			}
			out[i] = admission{key: key, job: AreaJob{Tier: tier}}
			area, ok := snap.AreaByKey(key)
			if !ok {
				out[i].err = fmt.Errorf("the area is no longer in this comparison")
				return
			}
			out[i].job.Fingerprint = area.Fingerprint
			var extra []Source
			var omissions []string
			if s.Context != nil {
				extra, omissions = s.Context.AreaContext(ctx, desk.RepositoryID, area, snap)
			}
			task, err := AreaTask(desk, snap, area, extra, omissions, tier)
			if err != nil {
				out[i].err = err
				return
			}
			job, err := s.Runner.Admit(ctx, task, desk.Run.Areas.RequestKey+":"+key+":"+area.Fingerprint+":"+tier)
			if err != nil {
				out[i].err = err
				return
			}
			if advanced, err := s.Runner.Advance(ctx, job.ID); err == nil {
				job = advanced
			}
			out[i].job = AreaJob{JobID: job.ID, Fingerprint: area.Fingerprint, Tier: tier, State: areaJobState(job.State), Force: planned.Force}
			if job.State.Terminal() {
				// Settled on the first step (for example, the provider is
				// unavailable); keep it active so the next pump records it.
				out[i].job.State = "running"
			}
		}(i, key)
	}
	wg.Wait()
	return out
}

// advance moves a desk's AI work forward inside the caller's request: it
// records finished jobs and admits queued areas up to the concurrency cap.
// Runs advance only on requests because Agent Manager accepts work only with
// the caller's own credentials, which GCT never stores. Started jobs keep
// running in Agent Manager between requests; the UI reads the desk every two
// seconds while work is active, and `release get` advances it once.
func (s *Service) advance(ctx context.Context, repoID, id string) {
	m := s.deskMutex(id)
	if !m.TryLock() {
		return // another request is advancing this desk now
	}
	defer m.Unlock()
	// Errors are recorded on the jobs themselves; a failed advance leaves the
	// desk as it was for the next reader.
	_, _ = s.pumpLocked(ctx, repoID, id)
}

// Observe returns a desk after advancing any AI work in flight. It is the
// read path behind GetDesk, so an open desk keeps its run moving.
func (s *Service) Observe(ctx context.Context, repoID, id string) (*Desk, *Snapshot, error) {
	desk, snap, err := s.LoadDesk(ctx, repoID, id)
	if err != nil || !desk.active() {
		return desk, snap, err
	}
	s.advance(ctx, repoID, id)
	return s.LoadDesk(ctx, repoID, id)
}
