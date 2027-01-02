package prose

import (
	"context"
	"errors"
	"strings"
)

// A revision uses the source run as the authority for evidence, voice and
// situation. It never consults a mutable job record or sends a new web query.
func (s *Studio) revise(ctx context.Context, change Brief, manual bool) (Run, error) {
	r, err := s.prepareRevision(ctx, change, manual)
	if err != nil {
		return r, err
	}
	return s.enqueue(ctx, r, manual)
}

func (s *Studio) prepareRevision(ctx context.Context, change Brief, manual bool) (Run, error) {
	var r Run
	if err := validateRevision(change, manual); err != nil {
		return r, err
	}
	old, err := s.Run(ctx, change.RevisionOf)
	if err != nil {
		return r, err
	}
	if change.Version == 0 {
		change.Version = 1
	}
	b, err := revisionBrief(old, change)
	if err != nil {
		return r, err
	}
	if err := validateRevisionScope(b, manual); err != nil {
		return r, err
	}
	return s.prepareRun(inheritRevision(old), b, manual)
}

func changesEvidence(b Brief) bool {
	return b.Research || b.ResearchQuery != "" || len(b.SourceURLs)+len(b.BrowserSources)+len(b.FactIDs) > 0 || b.OpeningID != "" || b.Context != ""
}

func validateRevision(change Brief, manual bool) error {
	if changesEvidence(change) || change.Voice != "" || change.Model != "" || change.Situation != "" || change.Preview {
		return errors.New("a revision reuses the saved brief settings and evidence. Start a new run to change them")
	}
	if !validRewriteRoute(change.Route) {
		return errors.New("unknown rewrite route")
	}
	if change.Route == RewriteRouteInstructional && change.Passage != nil {
		return errors.New("the instructional rewrite route applies to the whole piece, not a passage")
	}
	if manual && strings.TrimSpace(change.Draft) == "" {
		return errors.New("a draft is required")
	}
	if !manual && strings.TrimSpace(change.Message) == "" {
		return ErrEmptyQuery
	}
	return validateRevisionOptions(change)
}
func validateRevisionOptions(change Brief) error {
	if change.Count < 0 || change.Count > 2 || (change.Mode != "" && change.Mode != "agent" && change.Mode != "completion") {
		return errors.New("choose one or two drafts and completion or agent mode")
	}
	return nil
}
func revisionBrief(old Run, change Brief) (Brief, error) {
	if old.Status != "done" || old.Request.Preview || change.Version < 1 || change.Version > len(old.Drafts) {
		return Brief{}, errors.New("select a completed writing run and an available draft version")
	}
	b := old.Request
	b.RevisionOf, b.Version = old.ID, change.Version
	b.LocalOnly, b.Research, b.ResearchQuery, b.SourceURLs = true, false, "", nil
	b.Draft = old.Drafts[change.Version-1]
	if change.Draft != "" {
		b.Draft = change.Draft
	}
	if strings.TrimSpace(b.Draft) == "" {
		return Brief{}, errors.New("cannot revise a blank draft")
	}
	b.Passage = change.Passage
	if change.Message != "" {
		b.Message = change.Message
	}
	b.Count = max(1, change.Count)
	if change.Mode != "" {
		b.Mode = change.Mode
	}
	if change.Route != "" {
		b.Route = change.Route
	}
	if old.Situation != nil {
		b.Situation = old.Situation.ID
	}
	return b, nil
}

func validateRevisionScope(b Brief, manual bool) error {
	if b.Passage == nil {
		return nil
	}
	if manual {
		return errors.New("passage is only for generated revisions")
	}
	return validatePassage(b.Draft, *b.Passage)
}

func inheritRevision(old Run) Run {
	r := Run{OriginalBrief: old.OriginalBrief, Situation: old.Situation, Material: old.Material, VoiceVersions: old.VoiceVersions, Guidance: old.Guidance, Evidence: old.Evidence, Sources: old.Sources}
	if old.Request.RevisionOf == "" {
		r.OriginalBrief = old.Request.Message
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
	return r
}
