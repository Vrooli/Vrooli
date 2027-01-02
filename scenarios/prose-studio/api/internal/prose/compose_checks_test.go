package prose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type authorChecksGateway struct{ text string }

func (g *authorChecksGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	text := g.text
	if strings.Contains(q.SchemaJSON, "completeDraft") {
		text = `{"completeDraft":` + mustJSON(text) + `}`
	}
	return []GatewayCandidate{{Text: text, Model: "test", Provider: "test"}}, nil
}

func mustJSON(text string) string {
	data, _ := json.Marshal(text)
	return string(data)
}

func overBudgetScript() string {
	return "[0:00-0:05] Host: " + strings.Repeat("word ", 14) + "\n[0:05-0:15] Host: Done."
}

func TestAuthorChecksApplyScriptTimingToExactCandidate(t *testing.T) {
	message := "Write a 15-second vertical script with a host."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	draft := overBudgetScript()
	r := Run{
		Request:      Brief{Message: message},
		Situation:    &Situation{ID: "ai-ugc", TimedScript: true},
		ScriptTiming: timing,
		Drafts:       []string{draft},
	}
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	require.Equal(t, draft, r.AuthorChecks[0].Text)
	require.NotEmpty(t, r.AuthorChecks[0].Checks)
	var found bool
	for _, check := range r.AuthorChecks[0].Checks {
		if check.Kind == "script-timing" && strings.Contains(check.Message, "too long: timed beat 0-5s") {
			require.NotEmpty(t, check.Advice)
			require.Contains(t, check.Advice, "Shorten")
			found = true
		}
	}
	require.True(t, found, "%v", r.AuthorChecks)
	data, err := json.Marshal(r)
	require.NoError(t, err)
	require.Contains(t, string(data), `"authorChecks"`)
	require.Contains(t, string(data), `"advice"`)
}

func TestAuthorChecksCoverLiteralsStructureAndLength(t *testing.T) {
	message := "Write an 800–1100 word comparison with a heading and a scannable list, ending with 'Share one tab, not your session.'"
	r := Run{
		Request:   Brief{Message: message, Context: "Run `" + "prose-studio write manuscript --plan \"$PLAN\"" + "` first."},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{"A short paragraph."},
	}
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	checks := r.AuthorChecks[0].Checks
	var literal, structure, length bool
	for _, check := range checks {
		require.NotEmpty(t, check.Advice, "%+v", check)
		switch check.Kind {
		case "literal":
			if check.Literal == "Share one tab, not your session." ||
				strings.Contains(check.Literal, "prose-studio write manuscript") {
				literal = true
			}
		case "structure":
			structure = strings.Contains(check.Message, "Markdown heading")
		case "length":
			if check.Actual == 3 && check.Min == 800 && check.Max == 1100 {
				require.Contains(t, check.Advice, "Add at least")
				length = true
			}
		}
	}
	require.True(t, literal, "%+v", checks)
	require.True(t, structure, "%+v", checks)
	require.True(t, length, "%+v", checks)
}

func TestAuthorChecksWarnOnSpokenNarrationLength(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write a short spoken line."},
		Situation: &Situation{ID: "email"},
		Timing:    &NarrationTiming{Pace: 140, Target: 20, Min: 18, Max: 22},
		Drafts:    []string{"A short paragraph."},
	}
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	checks := r.AuthorChecks[0].Checks
	require.Len(t, checks, 1)
	require.Equal(t, "length", checks[0].Kind)
	require.Equal(t, 3, checks[0].Actual)
	require.Equal(t, 18, checks[0].Min)
	require.Equal(t, 22, checks[0].Max)
	require.Contains(t, checks[0].Advice, "spoken")
}

func TestAuthorChecksLeaveCompliantDraftEmptyWithoutApproval(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write a short note ending with 'Keep it exact.'"},
		Situation: &Situation{ID: "email"},
		Drafts:    []string{"Keep it exact."},
	}
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	require.NotNil(t, r.AuthorChecks[0].Checks)
	require.Empty(t, r.AuthorChecks[0].Checks)
}

func TestPersistedCandidateAndEditorialRequestExposeAuthorChecks(t *testing.T) {
	service, _ := newTestService(t)
	service.gateway = &authorChecksGateway{text: overBudgetScript()}
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	ctx := t.Context()
	v, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Video", Pieces: []DeskNewPiece{{Title: "Launch", Text: "Start.", Situation: "ai-ugc"}}}})
	require.NoError(t, err)
	p := v.(DeskProject).Pieces[0]
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "checks", Feedback{Message: "Write a 15-second vertical script with a host."})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))

	stored, err := s.Run(ctx, req.RunID)
	require.NoError(t, err)
	require.Equal(t, "done", stored.Status, stored.Error)
	require.Len(t, stored.AuthorChecks, len(stored.Drafts))
	require.Equal(t, stored.Drafts[0], stored.AuthorChecks[0].Text)
	require.NotEmpty(t, stored.AuthorChecks[0].Checks)

	read, err := s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, stored.AuthorChecks, read.AuthorChecks)
	require.Equal(t, read.Candidates[0], read.AuthorChecks[0].Text)
}
