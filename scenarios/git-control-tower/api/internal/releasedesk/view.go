package releasedesk

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
)

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// Summary states shown on area rows.
const (
	StateSummarized = "summarized"
	StateStale      = "stale"
	StateRunning    = "running"
	StateQueued     = "queued"
	StateFailed     = "failed"
	StateManual     = "manual"
	StateExcluded   = "excluded"
	StateCancelled  = "cancelled"
	StateNone       = "none"
)

type areaStatus struct {
	state   string
	tagline string
	cached  *CachedSummary
	job     AreaJob
	hasJob  bool
}

func statusOf(d *Desk, area *Area, cached map[string]CachedSummary) areaStatus {
	mark := d.mark(area.Key)
	st := areaStatus{state: StateNone, tagline: area.Facts.Readme.Tagline}
	if c, ok := cached[area.Key]; ok && mark.ManualSummary == "" {
		c := c
		st.cached = &c
	}
	st.job, st.hasJob = d.Run.Areas.Jobs[area.Key]
	_, active := d.Run.Areas.Active[area.Key]
	pending := slices.Contains(d.Run.Areas.Pending, area.Key)
	switch {
	case mark.Excluded:
		st.state = StateExcluded
	case active && st.job.State == "queued":
		st.state = StateQueued
	case active:
		st.state = StateRunning
	case pending:
		st.state = StateQueued
	case mark.ManualSummary != "":
		st.state = StateManual
		st.tagline = firstSentence(mark.ManualSummary)
	default:
		st.state = st.settledState(area.Fingerprint)
	}
	if st.cached != nil && slices.Contains([]string{StateSummarized, StateStale, StateRunning, StateQueued, StateFailed}, st.state) {
		st.tagline = st.cached.Result.Tagline
	}
	return st
}

func firstSentence(text string) string {
	text = clean(text)
	if i := strings.IndexAny(text, ".!?"); i > 0 && i < 140 {
		return text[:i+1]
	}
	return boundText(text, 120)
}

func pinView(p Pin) *pb.ReleaseRefPin {
	return &pb.ReleaseRefPin{Ref: p.Ref, Commit: p.Commit, Version: p.Version}
}

// DeskView renders the desk for the UI. Summaries come from the fingerprint
// cache, so a reopened desk shows earlier work without reading job rows.
func (s *Service) DeskView(ctx context.Context, d *Desk, snap *Snapshot) (*pb.ReleaseDesk, error) {
	current := s.currentFingerprints(snap)
	cached, err := s.Store.LatestSummaries(ctx, d.RepositoryID, current)
	if err != nil {
		return nil, err
	}
	themeOf, affected := areaMembership(d)
	view := &pb.ReleaseDesk{
		Id: d.ID, RepositoryId: d.RepositoryID, Revision: d.Revision,
		Base: pinView(snap.Base), Head: pinView(snap.Head), MergeBase: snap.MergeBase, MergeState: snap.MergeState, MergeDetail: snap.MergeDetail,
		Totals: &pb.ReleaseTotals{
			Commits: int32(snap.Totals.Commits), Areas: int32(snap.Totals.Areas), NewAreas: int32(snap.Totals.NewAreas), ChangedAreas: int32(snap.Totals.ChangedAreas),
			RemovedAreas: int32(snap.Totals.RemovedAreas), FilesChanged: int32(snap.Totals.FilesChanged), LinesAdded: snap.Totals.LinesAdded, LinesRemoved: snap.Totals.LinesRemoved,
			CommitsWithoutDescription: int32(snap.Totals.WithoutDescription), BehindCommits: int32(snap.Totals.Behind),
		},
		SnapshotId: d.SnapshotID, SnapshotMillis: snap.Millis, PinnedAt: stamp(d.PinnedAt), Version: d.Version, UpdatedAt: stamp(d.UpdatedAt),
	}
	included := map[string]bool{}
	for i := range snap.Areas {
		a := &snap.Areas[i]
		mark := d.mark(a.Key)
		st := statusOf(d, a, cached)
		if !mark.Excluded {
			included[a.Key] = true
		}
		view.Areas = append(view.Areas, &pb.ReleaseAreaRow{
			Key: a.Key, Path: a.Path, Label: a.Label, Kind: a.Kind, Change: a.Change, FilesChanged: int32(len(a.Files)),
			LinesAdded: a.Facts.LinesAdded, LinesRemoved: a.Facts.LinesRemoved, Commits: int32(a.Facts.Commits), Tagline: st.tagline,
			SummaryState: st.state, Highlighted: mark.Highlighted, Excluded: mark.Excluded, Fingerprint: a.Fingerprint,
			Stale: st.state == StateStale || affected[a.Key], ThemeId: themeOf[a.Key], Impact: a.Impact,
		})
	}
	view.Run = s.runView(d, snap)
	view.Themes = themeSetView(d, snap, included, themeOf)
	view.Draft = s.draftView(d, current)
	view.Privacy = s.privacyView(d)
	for _, e := range StyleFor(snap).Examples {
		view.StyleExamples = append(view.StyleExamples, &pb.ReleaseStyleExample{Version: e.Version, Source: e.Source, Description: e.Description})
	}
	if d.Movement != nil {
		view.Movement = MovementView(d, d.Movement)
	}
	s.annotateWaiting(ctx, d, view)
	return view, nil
}

func stageView(r StageRun) *pb.ReleaseStage {
	state := r.State
	if state == "" {
		state = "idle"
	}
	return &pb.ReleaseStage{State: state, StartedAt: stamp(r.StartedAt), FinishedAt: stamp(r.FinishedAt), JobId: r.JobID, Error: r.Error, ErrorCode: r.ErrorCode, Retryable: r.Retryable, Detail: r.Note}
}

func (s *Service) runView(d *Desk, snap *Snapshot) *pb.ReleaseRun {
	run := d.Run.Areas
	state := run.State
	if state == "" {
		state = "idle"
	}
	progress := &pb.AreaRunProgress{State: state, Total: int32(len(run.Requested)), Cached: int32(run.Cached), Concurrency: int32(s.concurrency()), Tier: run.Tier, StartedAt: stamp(run.StartedAt), FinishedAt: stamp(run.FinishedAt), ChargeKnown: true}
	var finishedMs int64
	var finished int
	for _, key := range run.Requested {
		j := run.Jobs[key]
		countRunState(progress, j.State)
		progress.TokensUsed += j.Tokens
		progress.ChargeMicroUsd += j.Charge
		if j.State == "succeeded" && j.ExecutionMillis > 0 {
			finishedMs += j.ExecutionMillis
			finished++
		}
		if !j.FinishedAt.IsZero() && !j.ChargeKnown && slices.Contains([]string{"succeeded", "failed"}, j.State) {
			progress.ChargeKnown = false
		}
	}
	estimateRemaining(progress, state, finished, finishedMs, s.concurrency())
	snapStage := &pb.ReleaseStage{State: "succeeded", Detail: fmt.Sprintf("%d areas · %d commits · built in %.1f s", snap.Totals.Areas, snap.Totals.Commits, float64(snap.Millis)/1000), FinishedAt: stamp(snap.BuiltAt)}
	return &pb.ReleaseRun{Snapshot: snapStage, Areas: progress, Themes: stageView(d.Run.Themes), Draft: stageView(d.Run.Draft)}
}

func blockViews(blocks []Block) []*pb.ReleaseDraftBlock {
	out := make([]*pb.ReleaseDraftBlock, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, &pb.ReleaseDraftBlock{Id: b.ID, Kind: b.Kind, Label: b.Label, Text: b.Text, SourceIds: b.Sources})
	}
	return out
}

func sectionEvidenceChanged(d *Desk, section Section, current map[string]string) bool {
	for key, fp := range section.Basis {
		if cur, ok := current[key]; !ok || evidenceBasis(cur, d.mark(key).ManualSummary) != fp {
			return true
		}
	}
	// Older overview and tail sections stored citations without their basis.
	for _, block := range section.Blocks {
		for _, source := range block.Sources {
			key, _, _ := strings.Cut(source, "#")
			if _, recorded := section.Basis[key]; !recorded && d.mark(key).ManualSummary != "" {
				return true
			}
		}
	}
	return false
}

func (s *Service) draftView(d *Desk, current map[string]string) *pb.ReleaseDraft {
	view := &pb.ReleaseDraft{Title: d.Draft.Title, StyleVersion: d.Draft.Style, WrittenAt: stamp(d.Draft.WrittenAt)}
	for _, sec := range d.Draft.Sections {
		sv := &pb.ReleaseDraftSection{
			Id: sec.ID, Kind: sec.Kind, ThemeId: sec.ThemeID, Heading: sec.Heading, Markdown: sec.Markdown, Blocks: blockViews(sec.Blocks),
			EditedByOperator: sec.Edited, EditedAt: stamp(sec.EditedAt), GeneratedAt: stamp(sec.GeneratedAt), AreaKeys: sec.AreaKeys,
		}
		sv.Stale = sectionEvidenceChanged(d, sec, current)
		if sec.Proposal != nil {
			sv.Proposal = &pb.ReleaseSectionProposal{Heading: sec.Proposal.Heading, Markdown: sec.Proposal.Markdown, Blocks: blockViews(sec.Proposal.Blocks), CreatedAt: stamp(sec.Proposal.CreatedAt), Note: sec.Proposal.Note}
		}
		if r, ok := d.Run.Sections[sec.ID]; ok {
			sv.RegenerateState, sv.RegenerateError = r.State, r.Error
		}
		if sec.Edited {
			view.EditedSections++
		}
		view.Sections = append(view.Sections, sv)
	}
	view.WordCount = int32(WordCount(DraftMarkdown(&d.Draft)))
	for _, v := range d.Draft.Versions {
		view.Versions = append(view.Versions, &pb.ReleaseDraftVersion{Number: int32(v.Number), Author: v.Author, CreatedAt: stamp(v.CreatedAt), Label: v.Label})
	}
	return view
}

func (s *Service) privacyView(d *Desk) *pb.ReleasePrivacy {
	view := &pb.ReleasePrivacy{CheckedAt: stamp(s.now()), BodyDigest: digestOf([]byte(DraftMarkdown(&d.Draft)))}
	seen := map[string]bool{}
	for _, f := range ScanPrivacy(&d.Draft, d.Privacy.Terms) {
		seen[f.ID] = true
		resolution := "open"
		if _, kept := d.Privacy.Kept[f.ID]; kept {
			resolution = "kept"
		} else {
			view.Open++
		}
		view.Findings = append(view.Findings, &pb.ReleasePrivacyFinding{Id: f.ID, Category: f.Category, Excerpt: f.Excerpt, SectionId: f.Section, SectionHeading: f.Heading, Message: f.Message, Resolution: resolution, SuggestedAction: f.Action})
	}
	for id, r := range d.Privacy.Removed {
		if !seen[id] {
			view.Findings = append(view.Findings, &pb.ReleasePrivacyFinding{Id: id, Category: r.Category, Excerpt: r.Excerpt, SectionId: r.Section, SectionHeading: r.Heading, Message: r.Message, Resolution: "removed"})
		}
	}
	view.Passed = view.Open == 0 && len(d.Draft.Sections) > 0
	return view
}

// MovementView renders a branch-movement check.
func MovementView(d *Desk, m *Movement) *pb.DeskMovement {
	return &pb.DeskMovement{Moved: m.Moved, HeadRef: d.HeadRef, PinnedHead: m.PinnedHead, CurrentHead: m.CurrentHead, NewCommits: int32(m.NewCommits), AffectedAreaKeys: m.AffectedAreas,
		BaseMoved: m.BaseMoved, PinnedBase: m.PinnedBase, CurrentBase: m.CurrentBase, CheckedAt: stamp(m.CheckedAt), Rewritten: m.Rewritten, Detail: m.Detail}
}

func countView(c CountDelta) *pb.ReleaseCountDelta {
	return &pb.ReleaseCountDelta{Before: int32(c.Before), After: int32(c.After), Added: c.Added, Removed: c.Removed}
}

func docView(doc DocDelta) *pb.ReleaseDocDelta {
	return &pb.ReleaseDocDelta{Path: doc.Path, Change: doc.Change, Tagline: doc.Tagline, HeadingsAdded: doc.HeadingsAdded, HeadingsRemoved: doc.HeadingsRemoved, Excerpt: doc.Excerpt, LinesAdded: int32(doc.LinesAdded), LinesRemoved: int32(doc.LinesRemoved)}
}

func sourceViews(sources []Source) []*pb.ReleaseSource {
	out := make([]*pb.ReleaseSource, 0, len(sources))
	for _, src := range sources {
		out = append(out, &pb.ReleaseSource{Id: src.ID, Kind: src.Kind, Reference: src.Reference, Title: src.Title, Detail: src.Detail, Excerpt: src.Excerpt})
	}
	return out
}

// AreaView renders one area with its fact sheet, summary and sources.
func (s *Service) AreaView(ctx context.Context, d *Desk, snap *Snapshot, key string) (*pb.ReleaseArea, error) {
	area, ok := snap.AreaByKey(key)
	if !ok {
		return nil, inputErr("area %q is not in this comparison", key)
	}
	current := s.currentFingerprints(snap)
	cached, err := s.Store.LatestSummaries(ctx, d.RepositoryID, current)
	if err != nil {
		return nil, err
	}
	desk, err := s.DeskView(ctx, d, snap)
	if err != nil {
		return nil, err
	}
	row := findAreaRow(desk.Areas, key)
	view := areaFactsView(row, d.mark(key).ManualSummary, area.Facts)
	st := statusOf(d, area, cached)
	summary := cachedAreaSummary(view, area, snap, st)
	if st.hasJob && (st.state == StateFailed || st.state == StateRunning || st.state == StateQueued) {
		summary.JobId, summary.Error, summary.ErrorCode, summary.Retryable = st.job.JobID, st.job.Error, st.job.ErrorCode, st.job.Retryable
		if st.state != StateFailed {
			summary.Tier = st.job.Tier
		}
	}
	summary.Manual = view.ManualSummary != ""
	if summary.Manual {
		summary.Tagline = firstSentence(view.ManualSummary)
	}
	view.Summary = summary
	return view, nil
}

// Evidence pages the full file or commit list behind an area.
type Evidence struct {
	Files     []FileChange
	Commits   []Commit
	NextToken string
	Total     int
}

func (s *Service) AreaEvidence(snap *Snapshot, key, kind, token string, size int) (Evidence, error) {
	area, ok := snap.AreaByKey(key)
	if !ok {
		return Evidence{}, inputErr("area %q is not in this comparison", key)
	}
	var total int
	switch kind {
	case "", "files":
		total = len(area.Files)
	case "commits":
		total = len(area.Commits)
	default:
		return Evidence{}, inputErr("evidence kind must be files or commits")
	}
	offset, end, next, err := evidencePage(total, token, size)
	if err != nil {
		return Evidence{}, err
	}
	out := Evidence{Total: total, NextToken: next}
	if kind == "commits" {
		for _, idx := range area.Commits[offset:end] {
			out.Commits = append(out.Commits, snap.Commits[idx])
		}
	} else if offset < end {
		out.Files = area.Files[offset:end]
	}
	return out, nil
}

func evidencePage(total int, token string, size int) (int, int, string, error) {
	if size <= 0 || size > 500 {
		size = 100
	}
	offset := 0
	if token != "" {
		n, err := strconv.Atoi(token)
		if err != nil || n < 0 {
			return 0, 0, "", inputErr("invalid page token")
		}
		offset = n
	}
	offset = min(offset, total)
	end := offset + min(size, total-offset)
	next := ""
	if end < total {
		next = strconv.Itoa(end)
	}
	return offset, end, next, nil
}

func cachedAreaSummary(view *pb.ReleaseArea, area *Area, snap *Snapshot, st areaStatus) *pb.ReleaseAreaSummary {
	summary := &pb.ReleaseAreaSummary{State: st.state, Fingerprint: area.Fingerprint}
	if st.cached != nil {
		c := st.cached
		summary.Tier, summary.Tagline, summary.Unknowns, summary.JobId = c.Tier, c.Result.Tagline, c.Result.Unknowns, c.JobID
		summary.CompletedAt, summary.Fingerprint = stamp(c.CreatedAt), c.Fingerprint
		for _, claim := range c.Result.Claims {
			summary.Claims = append(summary.Claims, &pb.ReleaseClaim{Text: claim.Text, SourceIds: claim.Sources})
		}
		view.Sources = sourceViews(c.Result.Sources)
		// A summary reused from the fingerprint cache did no new work in
		// this desk's run; one this run produced reports its duration.
		if st.hasJob && st.job.JobID == c.JobID && !st.job.FinishedAt.IsZero() {
			summary.DurationMs = st.job.DurationMs
		} else {
			summary.Cached = true
		}
	} else {
		view.Sources = sourceViews(AreaSources(area, snap, nil))
	}

	return summary
}

func countRunState(progress *pb.AreaRunProgress, state string) {
	switch state {
	case "succeeded":
		progress.Succeeded++
	case "failed":
		progress.Failed++
	case "cancelled":
		progress.Cancelled++
	case "queued":
		progress.Queued++
	case "running":
		progress.Running++
	}
}

func (st areaStatus) settledState(fingerprint string) string {
	switch {
	case st.cached != nil && st.cached.Fingerprint == fingerprint:
		return StateSummarized
	case st.hasJob && st.job.Fingerprint == fingerprint && st.job.State == "failed":
		return StateFailed
	case st.cached != nil:
		return StateStale
	case st.hasJob && st.job.State == "cancelled":
		return StateCancelled
	}

	return StateNone
}

func areaMembership(d *Desk) (map[string]string, map[string]bool) {
	themeOf := map[string]string{}
	for _, t := range d.Themes.Themes {
		for _, k := range t.AreaKeys {
			themeOf[k] = t.ID
		}
	}
	affected := map[string]bool{}
	if d.Movement != nil {
		for _, k := range d.Movement.AffectedAreas {
			affected[k] = true
		}
	}

	return themeOf, affected
}

func themeSetView(d *Desk, snap *Snapshot, included map[string]bool, themeOf map[string]string) *pb.ReleaseThemeSet {
	view := &pb.ReleaseThemeSet{ProposedAt: stamp(d.Themes.ProposedAt), Note: d.Themes.Note, OperatorMoves: int32(d.Themes.OperatorMoves)}
	for _, t := range d.Themes.Themes {
		view.Themes = append(view.Themes, &pb.ReleaseTheme{Id: t.ID, Name: t.Name, Tagline: t.Tagline, AreaKeys: t.AreaKeys, Edited: t.Edited})
	}
	if len(d.Themes.Themes) > 0 {
		for _, a := range snap.Areas {
			if included[a.Key] && themeOf[a.Key] == "" {
				view.UnassignedAreaKeys = append(view.UnassignedAreaKeys, a.Key)
			}
		}
	}

	return view
}

func (s *Service) annotateWaiting(ctx context.Context, d *Desk, view *pb.ReleaseDesk) {
	if d.active() && !s.canDispatch(ctx) && view.Run != nil {
		if view.Run.Areas == nil {
			view.Run.Areas = &pb.AreaRunProgress{}
		}
		view.Run.Areas.Waiting = WaitingForCredentials
	}
}

func areaFactsView(row *pb.ReleaseAreaRow, manual string, f Facts) *pb.ReleaseArea {
	view := &pb.ReleaseArea{Row: row, ManualSummary: manual, Facts: &pb.ReleaseFactSheet{
		FilesAdded: int32(f.FilesAdded), FilesModified: int32(f.FilesModified), FilesDeleted: int32(f.FilesDeleted), FilesRenamed: int32(f.FilesRenamed),
		LinesAdded: f.LinesAdded, LinesRemoved: f.LinesRemoved, Commits: int32(f.Commits), CommitsWithoutDescription: int32(f.WithoutDescription),
		CliCommands: countView(f.CLICommands), ApiMethods: countView(f.APIMethods), UiPages: countView(f.UIPages), Tests: countView(f.Tests),
		Readme: docView(f.Readme), Prd: docView(f.PRD), FirstCommitAt: f.FirstCommitAt, LastCommitAt: f.LastCommitAt,
	}}
	for _, se := range f.Series {
		view.Facts.Series = append(view.Facts.Series, &pb.ReleaseCommitSeries{Title: se.Title, Count: int32(se.Count), FirstCommit: se.FirstCommit, LastCommit: se.LastCommit, FirstAt: se.FirstAt, LastAt: se.LastAt, WithoutDescription: int32(se.WithoutDescription)})
	}
	for _, b := range f.Activity {
		view.Facts.Activity = append(view.Facts.Activity, &pb.ReleaseActivityBucket{WeekStart: b.WeekStart, Commits: int32(b.Commits)})
	}
	for _, o := range f.Omissions {
		view.Omissions = append(view.Omissions, &pb.ReleaseOmission{Reason: o})
	}

	return view
}

func estimateRemaining(progress *pb.AreaRunProgress, state string, finished int, finishedMs int64, concurrency int) {
	remaining := int(progress.Queued + progress.Running)
	if state == "running" && finished > 0 && remaining > 0 {
		avg := finishedMs / int64(finished)
		lanes := int64(concurrency)
		progress.EtaSeconds = int32((avg*int64(remaining) + lanes - 1) / lanes / 1000)
	}
}

func findAreaRow(rows []*pb.ReleaseAreaRow, key string) *pb.ReleaseAreaRow {
	for _, row := range rows {
		if row.Key == key {
			return row
		}
	}
	return nil
}
