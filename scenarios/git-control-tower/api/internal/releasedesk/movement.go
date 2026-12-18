package releasedesk

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CheckDesk compares the pinned commits with the current local refs. It
// reads local refs only: nothing is fetched, so "moved" means the local
// branch moved.
func (s *Service) CheckDesk(ctx context.Context, repoID, id string) (*Movement, error) {
	desk, snap, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return nil, err
	}
	repo, err := s.Repos(ctx, repoID)
	if err != nil {
		return nil, err
	}
	m := &Movement{PinnedHead: snap.Head.Commit, PinnedBase: snap.Base.Commit, CheckedAt: s.now()}
	head, headErr := ResolveRef(ctx, s.Git, repo.Dir, desk.HeadRef)
	base, baseErr := ResolveRef(ctx, s.Git, repo.Dir, desk.BaseRef)
	if headErr != nil || baseErr != nil {
		m.Detail = "A pinned branch no longer exists locally. The pinned comparison is unchanged."
		m.CurrentHead, m.CurrentBase = head, base
		return m, s.saveMovement(ctx, desk, m)
	}
	m.CurrentHead, m.CurrentBase = head, base
	m.BaseMoved = base != snap.Base.Commit
	m.Moved = m.BaseMoved || head != snap.Head.Commit
	if err := s.checkHeadMovement(ctx, repo, desk, snap, head, m); err != nil {
		return nil, err
	}
	if m.Moved {
		if err := s.compareMovedAreas(ctx, repo, desk, snap, m); err != nil {
			return nil, err
		}
	}
	return m, s.saveMovement(ctx, desk, m)
}

func (s *Service) saveMovement(ctx context.Context, desk *Desk, m *Movement) error {
	// Rechecking identical pins should not invalidate an operator's edit revision.
	known := desk.Movement
	if known == nil && !m.Moved && m.Detail == "" {
		return nil
	}
	if known != nil && known.CurrentBase == m.CurrentBase && known.CurrentHead == m.CurrentHead && known.Detail == m.Detail {
		return nil
	}
	return s.mutate(ctx, desk.RepositoryID, desk.ID, 0, func(d *Desk, _ *Snapshot) error {
		if d.SnapshotID != desk.SnapshotID {
			return ErrConflict
		}
		d.Movement = m
		return nil
	})
}

// MovedCommits lists the commits added to the head ref since it was pinned.
func (s *Service) MovedCommits(ctx context.Context, repoID, id string, limit int) ([]Commit, bool, error) {
	desk, snap, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return nil, false, err
	}
	repo, err := s.Repos(ctx, repoID)
	if err != nil {
		return nil, false, err
	}
	head, err := ResolveRef(ctx, s.Git, repo.Dir, desk.HeadRef)
	if err != nil || head == snap.Head.Commit {
		return nil, false, nil
	}
	out, err := s.Git.Read(ctx, repo.Dir, nil, 4<<20, "log", fmt.Sprintf("--max-count=%d", limit+1), "--format=%H%x1f%an%x1f%aI%x1f%s%x1f%b%x1e", snap.Head.Commit+".."+head)
	if err != nil {
		return nil, false, err
	}
	var commits []Commit
	for _, rec := range strings.Split(string(out), "\x1e") {
		fields := strings.Split(strings.TrimLeft(rec, "\n"), "\x1f")
		if len(fields) < 5 {
			continue
		}
		commits = append(commits, Commit{SHA: fields[0], Author: fields[1], AuthoredAt: fields[2], Title: fields[3], HasBody: strings.TrimSpace(fields[4]) != ""})
	}
	truncated := len(commits) > limit
	if truncated {
		commits = commits[:limit]
	}
	return commits, truncated, nil
}

// RefreshDesk re-pins both refs at their current local commits and carries
// the operator's work over. Area summaries are cached by content
// fingerprint, so only areas whose content changed need new summaries; when
// a summary run already happened, those areas are queued again.
func (s *Service) RefreshDesk(ctx context.Context, repoID, id string, expected uint64) (*Desk, *Snapshot, error) {
	desk, _, err := s.LoadDesk(ctx, repoID, id)
	if err != nil {
		return nil, nil, err
	}
	if expected != 0 && desk.Revision != expected {
		return nil, nil, ErrConflict
	}
	snapID, snap, err := s.repinSnapshot(ctx, desk)
	if err != nil {
		return nil, nil, err
	}
	unlock := s.lockDesk(id)
	defer unlock()
	err = s.mutate(ctx, repoID, id, expected, func(d *Desk, previous *Snapshot) error {
		if d.SnapshotID != desk.SnapshotID {
			return ErrConflict
		}
		if d.SnapshotID == snapID {
			d.Movement = nil
			return nil
		}
		d.SnapshotID = snapID
		d.PinnedAt = s.now()
		d.Movement = nil
		pruneThemeAreas(d, snap)
		if err := s.refreshJobs(ctx, d, previous, snap); err != nil {
			return err
		}
		d.addVersion("system", fmt.Sprintf("Updated to %s", short(snap.Head.Commit)), s.now())
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.pumpLocked(ctx, repoID, id); err != nil {
		return nil, nil, err
	}
	return s.LoadDesk(ctx, repoID, id)
}

// refreshJobs replaces obsolete work in the same transaction that changes the
// pins. Surviving active jobs can finish against their original content.
func (s *Service) refreshJobs(ctx context.Context, d *Desk, previous, snap *Snapshot) error {
	current := s.currentFingerprints(snap)
	s.supersedeStages(d)
	run := &d.Run.Areas
	if run.State == "" {
		return nil
	}
	previousTier := retireStaleAreaJobs(d, current)
	if run.State == "cancelled" || run.State == "cancelling" {
		if len(run.Active) == 0 {
			run.State = "cancelled"
		}
		return nil
	}
	cached, err := s.Store.LatestSummaries(ctx, d.RepositoryID, current)
	if err != nil {
		return err
	}
	run.RequestKey = NewID("refresh-")
	run.Pending, run.Requested, run.Cached = nil, nil, 0
	if run.Jobs == nil {
		run.Jobs = map[string]AreaJob{}
	}
	previousAreas := s.currentFingerprints(previous)
	queueChangedAreas(d, snap, previousAreas, previousTier, cached)
	run.State, run.StartedAt, run.FinishedAt = "running", s.now(), time.Time{}
	if len(run.Pending) == 0 && len(run.Active) == 0 {
		s.finishAreaRun(run)
	}
	return nil
}

func (s *Service) checkHeadMovement(ctx context.Context, repo Repo, desk *Desk, snap *Snapshot, head string, m *Movement) error {
	var err error
	if head != snap.Head.Commit {
		if _, err := s.Git.Read(ctx, repo.Dir, nil, 4096, "merge-base", "--is-ancestor", snap.Head.Commit, head); err != nil {
			var gitErr *GitError
			if !errors.As(err, &gitErr) || gitErr.ExitCode() != 1 {
				return err
			}
			m.Rewritten = true
			m.Detail = fmt.Sprintf("%s was rewritten since you pinned it. Updating rebuilds the comparison; your summaries for unchanged areas are kept.", desk.HeadRef)
		}
		m.NewCommits, err = (Builder{Git: s.Git}).count(ctx, repo.Dir, snap.Head.Commit+".."+head)
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *Service) changedAreaKeys(snap, next *Snapshot) []string {
	var affected []string
	current := s.currentFingerprints(next)
	for _, area := range snap.Areas {
		if current[area.Key] != area.Fingerprint {
			affected = append(affected, area.Key)
		}
		delete(current, area.Key)
	}
	for key := range current {
		affected = append(affected, key)
	}
	sort.Strings(affected)
	return affected
}

func isMissingMergeBase(err error) bool {
	var ge *GitError
	return errors.As(err, &ge) && len(ge.Args) > 0 && ge.Args[0] == "merge-base" && ge.ExitCode() == 1
}

func pruneThemeAreas(d *Desk, snap *Snapshot) {
	present := map[string]bool{}
	for _, a := range snap.Areas {
		present[a.Key] = true
	}
	for i := range d.Themes.Themes {
		var kept []string
		for _, key := range d.Themes.Themes[i].AreaKeys {
			if present[key] {
				kept = append(kept, key)
			}
		}
		d.Themes.Themes[i].AreaKeys = kept
	}
}

func (s *Service) repinSnapshot(ctx context.Context, desk *Desk) (string, *Snapshot, error) {
	repo, err := s.Repos(ctx, desk.RepositoryID)
	if err != nil {
		return "", nil, err
	}
	base, err := s.pin(ctx, repo, desk.BaseRef)
	if err != nil {
		return "", nil, err
	}
	head, err := s.pin(ctx, repo, desk.HeadRef)
	if err != nil {
		return "", nil, err
	}
	return s.buildSnapshot(ctx, repo, base, head)
}

func (s *Service) supersedeStages(d *Desk) {
	cancelStage := func(run *StageRun) {
		if run.State == "running" {
			d.Run.Superseded = append(d.Run.Superseded, run.JobID)
			run.State, run.FinishedAt = "cancelled", s.now()
		}
	}
	cancelStage(&d.Run.Themes)
	cancelStage(&d.Run.Draft)
	for key, run := range d.Run.Sections {
		cancelStage(&run)
		d.Run.Sections[key] = run
	}
	for i := range d.Draft.Sections {
		d.Draft.Sections[i].Proposal = nil
	}
}

func retireStaleAreaJobs(d *Desk, current map[string]string) map[string]string {
	run := &d.Run.Areas
	for key, job := range run.Active {
		if current[key] != job.Fingerprint {
			d.Run.Superseded = append(d.Run.Superseded, job.JobID)
			delete(run.Active, key)
		}
	}
	previousTier := make(map[string]string, len(run.Jobs))
	for key, job := range run.Jobs {
		previousTier[key] = job.Tier
		if current[key] != job.Fingerprint {
			delete(run.Jobs, key)
		}
	}

	return previousTier
}

func queueChangedAreas(d *Desk, snap *Snapshot, previousAreas, previousTier map[string]string, cached map[string]CachedSummary) {
	run := &d.Run.Areas
	for _, area := range snap.Areas {
		key := area.Key
		if mark := d.mark(key); mark.skipAutoSummary() {
			continue
		}
		if _, requested := previousTier[key]; !requested && previousAreas[key] == area.Fingerprint {
			continue
		}
		run.Requested = append(run.Requested, key)
		if keepPreviousJob(run, key) {
			continue
		}
		if c, ok := cached[key]; ok && c.Fingerprint == area.Fingerprint {
			run.Jobs[key] = AreaJob{JobID: c.JobID, Fingerprint: c.Fingerprint, Tier: c.Tier, State: "succeeded"}
			run.Cached++
			continue
		}
		run.Pending = append(run.Pending, key)
		tier := previousTier[key]
		if tier == "" {
			tier = TierFast
		}
		run.Jobs[key] = AreaJob{Fingerprint: area.Fingerprint, Tier: tier, State: "queued"}
	}
}

func keepPreviousJob(run *AreaRun, key string) bool {
	if _, ok := run.Active[key]; ok {
		return true
	}
	if job, ok := run.Jobs[key]; ok {
		switch job.State {
		case "queued":
			run.Pending = append(run.Pending, key)
			return true
		case "failed", "cancelled":
			return true
		}
	}

	return false
}

func (mark AreaMark) skipAutoSummary() bool { return mark.Excluded || mark.ManualSummary != "" }

func (s *Service) compareMovedAreas(ctx context.Context, repo Repo, desk *Desk, snap *Snapshot, m *Movement) error {
	if m.BaseMoved && !m.Rewritten {
		m.Detail = fmt.Sprintf("%s moved since you pinned it. Updating uses the current merge base.", desk.BaseRef)
	}
	// Compare the same content fingerprints used by refresh. A base
	// advance off the head's ancestry need not affect any release area.
	_, next, err := s.buildSnapshot(ctx, repo, Pin{Ref: desk.BaseRef, Commit: m.CurrentBase}, Pin{Ref: desk.HeadRef, Commit: m.CurrentHead})
	if err != nil {
		if isMissingMergeBase(err) {
			m.Detail = "The current branches have no common history. Choose branches with a shared ancestor to build a new comparison."
			return nil
		}
		return err
	}

	m.AffectedAreas = s.changedAreaKeys(snap, next)
	return nil
}
