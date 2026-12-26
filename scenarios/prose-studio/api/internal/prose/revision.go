package prose

import (
	"context"
	"errors"
	"strings"
)

// A revision uses the source run as the authority for evidence, voice and
// situation. It never consults a mutable job record or sends a new web query.
func (s *Studio) revise(ctx context.Context, change Brief, manual bool) (Run, error) {
	var r Run
	if change.Research || change.ResearchQuery != "" || len(change.SourceURLs)+len(change.BrowserSources)+len(change.FactIDs) > 0 || change.Voice != "" || change.OpeningID != "" || change.Model != "" || change.Context != "" || change.Situation != "" || change.Preview {
		return r, errors.New("a revision reuses the saved brief settings and evidence. Start a new run to change them")
	}
	if manual && strings.TrimSpace(change.Draft) == "" {
		return r, errors.New("a draft is required")
	}
	if !manual && strings.TrimSpace(change.Message) == "" {
		return r, ErrEmptyQuery
	}
	if change.Count < 0 || change.Count > 2 || (change.Mode != "" && change.Mode != "agent" && change.Mode != "completion") {
		return r, errors.New("choose one or two drafts and completion or agent mode")
	}
	old, err := s.Run(ctx, change.RevisionOf)
	if err != nil {
		return r, err
	}
	if change.Version == 0 {
		change.Version = 1
	}
	if old.Status != "done" || old.Request.Preview || change.Version < 1 || change.Version > len(old.Drafts) {
		return r, errors.New("select a completed writing run and an available draft version")
	}
	b := old.Request
	b.RevisionOf, b.Version = old.ID, change.Version
	b.LocalOnly, b.Research, b.ResearchQuery, b.SourceURLs = true, false, "", nil
	b.Draft = old.Drafts[change.Version-1]
	if change.Draft != "" {
		b.Draft = change.Draft
	}
	if strings.TrimSpace(b.Draft) == "" {
		return r, errors.New("cannot revise a blank draft")
	}
	b.Passage = change.Passage
	if b.Passage != nil {
		if manual {
			return r, errors.New("passage is only for generated revisions")
		}
		if err := validatePassage(b.Draft, *b.Passage); err != nil {
			return r, err
		}
	}
	if change.Message != "" {
		b.Message = change.Message
	}
	b.Count = max(1, change.Count)
	if change.Mode != "" {
		b.Mode = change.Mode
	}
	r = Run{OriginalBrief: old.OriginalBrief, Situation: old.Situation, Material: old.Material, VoiceVersions: old.VoiceVersions, Guidance: old.Guidance, Evidence: old.Evidence, Sources: old.Sources}
	if old.Request.RevisionOf == "" {
		r.OriginalBrief = old.Request.Message
	}
	if old.Situation != nil {
		b.Situation = old.Situation.ID
	}
	// Generated plans and beat outlines describe one specific draft. Never
	// promote them to reusable instructions or accumulate them across edits.
	for _, step := range old.Steps {
		if (step.Name == "plan" || step.Name == "outline") && len(r.Guidance) > 0 {
			r.Guidance = r.Guidance[:len(r.Guidance)-1]
			break
		}
	}
	if old.Timing != nil {
		timing := *old.Timing
		timing.Completed, timing.Planned = 0, 0
		r.Timing = &timing
	}
	return s.enqueue(ctx, r, b, manual)
}
