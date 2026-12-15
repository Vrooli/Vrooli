package prose

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"prose-studio/internal/jobs"
)

func setupApplication(t *testing.T) (*Studio, Brief) {
	service, _ := newTestService(t)
	_, err := service.db.Exec(jobs.Schema())
	require.NoError(t, err)
	bank := jobs.New(service.db, nil)
	o, err := bank.CreateOpening(t.Context(), jobs.Opening{Company: "Orchard Studio", Title: "Accessibility reviewer", Description: "Review checkout on mobile. Desired: 8 years of experience and a certification."})
	require.NoError(t, err)
	f, err := bank.CreateFact(t.Context(), jobs.Fact{Label: "Internal sample", Content: "I tested 12 checkout flows using keyboard navigation and documented focus order defects."})
	require.NoError(t, err)
	_, err = bank.CreateFact(t.Context(), jobs.Fact{Label: "Private", Content: "This unselected entry is confidential."})
	require.NoError(t, err)
	return NewStudio(service), Brief{Situation: "cover-letter", OpeningID: o.ID, FactIDs: []string{f.ID}, Message: "Write an application letter in under 100 words. Use the specific number of checkout flows tested. Omit qualifications without proof. No greeting or signature.", Count: 1, LocalOnly: true}
}

func TestSelectedMaterial(t *testing.T) {
	s, b := setupApplication(t)
	ctx := t.Context()
	g := &storyGateway{}
	s.service.gateway = g
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	run, err := s.Submit(ctx, b, false)
	require.NoError(t, err)
	_, err = s.service.db.Exec("DELETE FROM job_facts")
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	got, err := s.Run(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "done", got.Status, got.Error)
	require.Len(t, g.calls, 1)
	require.Contains(t, g.calls[0].Query, "Orchard Studio")
	require.Contains(t, g.calls[0].Query, "12 checkout flows")
	require.NotContains(t, g.calls[0].Query, "confidential")
	require.NotContains(t, g.calls[0].Query, b.FactIDs[0])
	require.NotContains(t, g.calls[0].Query, "Internal sample")
	_, err = s.Submit(ctx, b, false)
	require.ErrorContains(t, err, "selected fact")
}

func TestManualClaimReview(t *testing.T) {
	s, b := setupApplication(t)
	b.Draft = "I tested 12 checkout flows. I tested 18 checkout flows. I have 8 years of experience. I identified 12 distinct checkout flow issues. I found 12 checkout failures. I fixed 12 checkout flows."
	run, err := s.Submit(t.Context(), b, true)
	require.NoError(t, err)
	require.Len(t, run.Claims[0], 6)
	require.Equal(t, b.FactIDs, run.Claims[0][0].FactIDs)
	require.Empty(t, run.Claims[0][1].FactIDs)
	require.Empty(t, run.Claims[0][2].FactIDs)
	require.Empty(t, run.Claims[0][3].FactIDs)
	require.Empty(t, run.Claims[0][4].FactIDs)
	require.Empty(t, run.Claims[0][5].FactIDs)
}

func TestLiveApplications(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_LIVE_TEST") != "1" {
		t.Skip("local-only live drafting")
	}
	s, b := setupApplication(t)
	s.service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	for _, id := range []string{"cover-letter", "proposal"} {
		t.Run(id, func(t *testing.T) {
			b.Situation = id
			if id == "proposal" {
				b.Message = "Write a short freelance proposal for a mobile checkout review for this client. Include the number of flows in my previous work, an acceptance check and one question. Do not quote fees or time."
			}
			run, err := s.Submit(t.Context(), b, false)
			require.NoError(t, err)
			require.NoError(t, s.next(t.Context()))
			result, err := s.Run(t.Context(), run.ID)
			require.NoError(t, err)
			require.Equal(t, "done", result.Status, result.Error)
			draft := result.Drafts[0]
			t.Log(result.Model, draft)
			require.Contains(t, strings.ToLower(draft), "tested 12 checkout flows")
			require.Empty(t, jobs.UnmatchedQuantities(result.Drafts, result.Material))
			require.NotContains(t, strings.ToLower(draft), "confidential")
			require.NotContains(t, draft, "8 years")
			require.NotContains(t, draft, "$")
		})
	}
}

func TestNewFormatReusesOnlySavedApplicationMaterial(t *testing.T) {
	s, b := setupApplication(t)
	ctx := t.Context()
	b.Draft = "Private draft"
	b.Context = "Private context"
	b.Message = "Private first brief"
	first, err := s.Submit(ctx, b, true)
	require.NoError(t, err)
	_, err = s.service.db.Exec("DELETE FROM job_facts")
	require.NoError(t, err)
	g := &storyGateway{}
	s.service.gateway = g
	s.skills = func(context.Context, []string) ([]string, error) { return []string{"fresh guidance"}, nil }
	next, err := s.Submit(ctx, Brief{MaterialFrom: first.ID, Situation: "resume", Message: "Write an experience bullet", Count: 1}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	result, err := s.Run(ctx, next.ID)
	require.NoError(t, err)
	require.Equal(t, "done", result.Status, result.Error)
	require.Equal(t, first.Material, result.Material)
	require.Equal(t, "resume", result.Situation.ID)
	require.Equal(t, "local_only", g.calls[0].Locality)
	require.Contains(t, g.calls[0].Instruction, "fresh guidance")
	require.Contains(t, g.calls[0].Query, "12 checkout flows")
	require.Contains(t, g.calls[0].Query, "Orchard Studio")
	require.NotContains(t, g.calls[0].Query, "Private")
	history, err := s.History(ctx)
	require.NoError(t, err)
	require.Equal(t, first.ID, history[0].Request.MaterialFrom)
	for _, bad := range []Brief{{Research: true}, {FactIDs: b.FactIDs}, {OpeningID: b.OpeningID}, {RevisionOf: first.ID}} {
		bad.MaterialFrom = first.ID
		bad.Message = "test"
		_, err = s.Submit(ctx, bad, false)
		require.Error(t, err)
	}
}
