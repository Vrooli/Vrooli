package releasedesk

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func validTier(tier string) (string, error) {
	switch tier {
	case "", TierFast:
		return TierFast, nil
	case TierStrong:
		return TierStrong, nil
	}
	return "", inputErr("tier must be %q or %q", TierFast, TierStrong)
}

func validRequestKey(key string) error {
	if key = strings.TrimSpace(key); key == "" || len(key) > 160 || strings.ContainsAny(key, "\x00\n") {
		return inputErr("a request key of at most 160 characters is required")
	}
	return nil
}

func (s *Service) currentFingerprints(snap *Snapshot) map[string]string {
	out := make(map[string]string, len(snap.Areas))
	for _, a := range snap.Areas {
		out[a.Key] = a.Fingerprint
	}
	return out
}

// StartAreaSummaries queues area summaries. With explicit keys (Redo, Retry,
// Retry on the strong model) the cache is skipped for those areas; otherwise
// every included area without a current summary is queued and areas whose
// content fingerprint already has a summary are counted as cached. Nothing
// starts unless the operator asks: this is the only entry point.
func (s *Service) StartAreaSummaries(ctx context.Context, repoID, id, requestKey, tier string, keys []string, explicit bool) (*Desk, error) {
	if err := validRequestKey(requestKey); err != nil {
		return nil, err
	}
	tier, err := validTier(tier)
	if err != nil {
		return nil, err
	}
	err = s.mutate(ctx, repoID, id, 0, func(d *Desk, snap *Snapshot) error {
		run := &d.Run.Areas
		if run.RequestKey == requestKey {
			return nil // retried request: already admitted
		}
		targets, err := summaryTargets(snap, keys, explicit)
		if err != nil {
			return err
		}
		current := s.currentFingerprints(snap)
		cached, err := s.Store.LatestSummaries(ctx, repoID, current)
		if err != nil {
			return err
		}
		run.start(requestKey, tier, s.now())
		queueSummaryTargets(d, targets, explicit, tier, current, cached)
		if len(run.Pending) == 0 && len(run.Active) == 0 {
			s.finishAreaRun(run)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.advance(ctx, repoID, id)
	desk, _, err := s.LoadDesk(ctx, repoID, id)
	return desk, err
}

func (s *Service) finishAreaRun(run *AreaRun) {
	if run.State == "cancelling" {
		run.State = "cancelled"
	} else {
		run.State = "succeeded"
		for _, key := range run.Requested {
			if j := run.Jobs[key]; j.State == "failed" {
				run.State = "partial"
				break
			}
		}
	}
	run.FinishedAt = s.now()
}

// CancelAreaSummaries drops queued areas and cancels running jobs with their
// owner. Finished summaries are kept.
func (s *Service) CancelAreaSummaries(ctx context.Context, repoID, id string) (*Desk, error) {
	var active []AreaJob
	err := s.mutate(ctx, repoID, id, 0, func(d *Desk, _ *Snapshot) error {
		run := &d.Run.Areas
		if run.State != "running" && run.State != "cancelling" {
			return nil
		}
		for _, key := range run.Pending {
			j := run.Jobs[key]
			j.State = "cancelled"
			run.Jobs[key] = j
		}
		run.Pending = nil
		active = active[:0]
		for _, j := range run.Active {
			active = append(active, j)
		}
		run.State = "cancelling"
		if len(run.Active) == 0 {
			s.finishAreaRun(run)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, j := range active {
		if job, err := s.Runner.GetJob(ctx, j.JobID); err == nil {
			_, _ = s.Runner.Cancel(ctx, job)
		}
	}
	if _, err := s.Pump(ctx, repoID, id); err != nil {
		return nil, err
	}
	desk, _, err := s.LoadDesk(ctx, repoID, id)
	return desk, err
}

// startStage admits one strong-model job for themes, the draft or a section.
func (s *Service) startStage(ctx context.Context, repoID, id, requestKey, stage string, build func(*Desk, *Snapshot, map[string]CachedSummary) (Task, error), note string) (*Desk, error) {
	if err := validRequestKey(requestKey); err != nil {
		return nil, err
	}
	desk, snap, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return nil, err
	}
	current := stageRun(desk, stage)
	if current.RequestKey == requestKey {
		return desk, nil
	}
	if current.State == "running" {
		return nil, inputErr("this step is already running; wait for it or cancel it first")
	}
	summaries, err := s.Store.LatestSummaries(ctx, repoID, s.currentFingerprints(snap))
	if err != nil {
		return nil, err
	}
	task, err := build(desk, snap, summaries)
	if err != nil {
		return nil, inputErr("%s", err.Error())
	}
	job, err := s.Runner.Admit(ctx, task, requestKey)
	if err != nil {
		return nil, err
	}
	if err := s.attachStageJob(ctx, desk, stage, job.ID, requestKey, note); err != nil {
		return nil, err
	}
	s.advance(ctx, repoID, id)
	desk, _, err = s.LoadDesk(ctx, repoID, id)
	return desk, err
}

// ProposeThemes asks the strong model to group included areas into sections.
func (s *Service) ProposeThemes(ctx context.Context, repoID, id, requestKey, note string) (*Desk, error) {
	return s.startStage(ctx, repoID, id, requestKey, "themes",
		func(d *Desk, snap *Snapshot, sums map[string]CachedSummary) (Task, error) {
			return ThemesTask(d, snap, sums, note)
		}, note)
}

// WriteDraft writes the release text. Sections the operator edited are kept;
// their new text arrives as a proposal to compare.
func (s *Service) WriteDraft(ctx context.Context, repoID, id, requestKey, note string) (*Desk, error) {
	return s.startStage(ctx, repoID, id, requestKey, "draft",
		func(d *Desk, snap *Snapshot, sums map[string]CachedSummary) (Task, error) {
			version := d.Version
			return DraftTask(d, snap, sums, StyleFor(snap), version, note)
		}, note)
}

// RegenerateSection rewrites one section as a proposal; the current text is
// never replaced until the operator accepts the compare.
func (s *Service) RegenerateSection(ctx context.Context, repoID, id, sectionID, requestKey, note string) (*Desk, error) {
	desk, _, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return nil, err
	}
	if _, ok := desk.section(sectionID); !ok {
		return nil, inputErr("section %q is not in the draft", sectionID)
	}
	return s.startStage(ctx, repoID, id, requestKey, "section:"+sectionID, func(d *Desk, snap *Snapshot, sums map[string]CachedSummary) (Task, error) {
		section, ok := d.section(sectionID)
		if !ok {
			return Task{}, fmt.Errorf("section %q is not in the draft", sectionID)
		}
		if section.Kind == "retired" || section.Kind == "contributors" {
			return Task{}, fmt.Errorf("the %s section is built from the comparison, not written by AI", section.Heading)
		}
		return SectionTask(d, snap, sums, StyleFor(snap), section, d.Version, note)
	}, note)
}

// stageRun reads a stage by key: "themes", "draft" or "section:<id>".
func stageRun(d *Desk, key string) StageRun {
	switch {
	case key == "themes":
		return d.Run.Themes
	case key == "draft":
		return d.Run.Draft
	case strings.HasPrefix(key, "section:"):
		return d.Run.Sections[strings.TrimPrefix(key, "section:")]
	}
	return StageRun{}
}

func setStageRun(d *Desk, key string, r StageRun) {
	switch {
	case key == "themes":
		d.Run.Themes = r
	case key == "draft":
		d.Run.Draft = r
	case strings.HasPrefix(key, "section:"):
		if d.Run.Sections == nil {
			d.Run.Sections = map[string]StageRun{}
		}
		d.Run.Sections[strings.TrimPrefix(key, "section:")] = r
	}
}

func (s *Service) attachStageJob(ctx context.Context, desk *Desk, stage, jobID, requestKey, note string) error {
	var superseded bool
	err := s.mutate(ctx, desk.RepositoryID, desk.ID, 0, func(d *Desk, _ *Snapshot) error {
		superseded = d.SnapshotID != desk.SnapshotID || (stageRun(d, stage).State == "running" && stageRun(d, stage).JobID != jobID)
		if superseded {
			d.Run.Superseded = append(d.Run.Superseded, jobID)
			return nil
		}
		if stageRun(d, stage).RequestKey == requestKey {
			return nil
		}
		setStageRun(d, stage, StageRun{JobID: jobID, State: "running", RequestKey: requestKey, Note: boundText(note, 2000), StartedAt: s.now()})
		return nil
	})
	if err != nil {
		return err
	}
	if superseded {
		return ErrConflict
	}
	return nil
}

func summaryTargets(snap *Snapshot, keys []string, explicit bool) ([]string, error) {
	targets := keys
	if !explicit {
		targets = nil
		for _, a := range snap.Areas {
			targets = append(targets, a.Key)
		}
	}
	for _, key := range targets {
		if _, ok := snap.AreaByKey(key); !ok {
			return nil, inputErr("area %q is not in this comparison", key)
		}
	}

	return targets, nil
}

func (run *AreaRun) start(requestKey, tier string, now time.Time) {
	if run.State != "running" {
		run.Requested, run.Cached, run.StartedAt, run.FinishedAt = nil, 0, now, time.Time{}
	}
	run.State, run.Tier, run.RequestKey = "running", tier, requestKey
	if run.Active == nil {
		run.Active = map[string]AreaJob{}
	}
	if run.Jobs == nil {
		run.Jobs = map[string]AreaJob{}
	}
}

func queueSummaryTargets(d *Desk, targets []string, explicit bool, tier string, current map[string]string, cached map[string]CachedSummary) {
	run := &d.Run.Areas
	requested, pending := keySet(run.Requested), keySet(run.Pending)
	for _, key := range targets {
		mark := d.mark(key)
		fp := current[key]
		if !explicit && mark.skipAutoSummary() {
			continue
		}
		if _, busy := run.Active[key]; busy || pending[key] {
			continue
		}
		if !requested[key] {
			requested[key] = true
			run.Requested = append(run.Requested, key)
		}
		if c, ok := cached[key]; ok && !explicit && c.Fingerprint == fp {
			run.Jobs[key] = AreaJob{JobID: c.JobID, Fingerprint: fp, Tier: c.Tier, State: "succeeded"}
			run.Cached++
			continue
		}
		pending[key] = true
		run.Pending = append(run.Pending, key)
		run.Jobs[key] = AreaJob{Fingerprint: fp, Tier: tier, State: "queued", Force: explicit}
	}
}

func keySet(keys []string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, key := range keys {
		out[key] = true
	}
	return out
}
