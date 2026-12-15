package prose

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// ResearchHandoff is an allowlist. The evidence query may contain the
// private brief when no distinct public research question was supplied.
type ResearchHandoff struct {
	RunID          string         `json:"runId"`
	Question       string         `json:"question,omitempty"`
	Steps          []RecoveryStep `json:"steps"`
	Retained       int            `json:"retainedPages"`
	Remaining      int            `json:"remainingPages"`
	AcceptsExcerpt bool           `json:"acceptsExcerpt"`
}

type RecoveryRequest struct {
	Sources        []BrowserSource `json:"browserSources"`
	RetryRemaining bool            `json:"retryRemaining,omitempty"`
}

func (r Run) Handoff() (ResearchHandoff, error) {
	if r.Status != "failed" || !r.Request.Research || r.Evidence == nil || len(r.Evidence.Recovery) == 0 || !strings.HasPrefix(r.Error, "research:") {
		return ResearchHandoff{}, errors.New("this run has no failed research lookup with recovery instructions")
	}
	h := ResearchHandoff{RunID: r.ID, Question: r.Request.ResearchQuery}
	if pages := r.Request.SourceURLs; len(pages) > 0 {
		// Exact lookups stop at the first failure. A redirect may have changed
		// the failed URL, so verify the pinned prefix instead of matching the redirect.
		h.Retained = len(r.Evidence.Citations)
		if h.Retained >= len(pages) || len(r.Evidence.Recovery) != 1 {
			return ResearchHandoff{}, errors.New("could not determine which exact page failed")
		}
		for i, c := range r.Evidence.Citations {
			if c.URL != pages[i] || c.ReceiptID == "" || c.PassageID == "" || strings.TrimSpace(c.Excerpt) == "" || c.Origin != "" {
				return ResearchHandoff{}, errors.New("saved passages do not match the selected pages. Start a new lookup")
			}
		}
		h.Remaining = len(pages) - h.Retained - 1
	}
	for _, step := range r.Evidence.Recovery {
		// Keep private query parameters, fragments and credentials out of the handoff.
		if u, err := url.Parse(step.URL); err == nil && sourceHost(step.URL) != "" {
			u.RawQuery = ""
			u.ForceQuery = false
			u.Fragment = ""
			step.URL = u.String()
		} else {
			step.URL = ""
		}
		if step.Skill == "browser-agent-access" && (step.Action == "source_discovery" || step.Action == "browser_review" || step.Action == "user_review" || step.Action == "check_locator") {
			h.AcceptsExcerpt = true
		}
		h.Steps = append(h.Steps, step)
	}
	return h, nil
}

func (s *Studio) Recover(ctx context.Context, id string, in RecoveryRequest) (Run, error) {
	old, err := s.Run(ctx, id)
	if err != nil {
		return Run{}, err
	}
	handoff, err := old.Handoff()
	if err != nil {
		return Run{}, err
	}
	if !handoff.AcceptsExcerpt || len(in.Sources) == 0 {
		return Run{}, errors.New("recovery requires a permitted browser excerpt and an eligible lookup")
	}
	b := old.Request
	if handoff.Remaining > 0 && !in.RetryRemaining {
		return Run{}, errors.New("unread selected pages remain. Use --retry-remaining to authorize fetching them")
	}
	if handoff.Remaining == 0 && in.RetryRemaining {
		return Run{}, errors.New("no unread selected pages remain")
	}
	b.ResearchQuery = ""
	b.BrowserSources = append(b.BrowserSources, in.Sources...)
	if len(b.SourceURLs) > 0 {
		failed := handoff.Retained
		b.SourceURLs = append(b.SourceURLs[:failed:failed], b.SourceURLs[failed+1:]...)
		// Enforce the shared four-source and duplicate limits including saved
		// pins, even when no further web access is necessary.
		if err := b.validateResearch(); err != nil {
			return Run{}, err
		}
	}
	b.Research = handoff.Remaining > 0
	b.LocalOnly = !b.Research
	if !b.Research {
		b.SourceURLs = nil
	}
	if old.Situation != nil {
		b.Situation = old.Situation.ID
	}
	return s.submit(ctx, b, false, &old)
}
