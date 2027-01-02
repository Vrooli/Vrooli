package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type characterReplyGateway struct {
	calls   []GatewayRequest
	replies []string
}

func (g *characterReplyGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := ""
	if len(g.replies) > 0 {
		text, g.replies = g.replies[0], g.replies[1:]
	}
	if strings.Contains(q.SchemaJSON, "completeDraft") {
		text = `{"completeDraft":` + mustJSON(text) + `}`
	}
	return []GatewayCandidate{{Text: text, Model: "test", Provider: "test"}}, nil
}

func TestCharacterBoundsParseGeneralUserLimits(t *testing.T) {
	cases := []struct {
		message string
		want    charRange
		ok      bool
	}{
		{"Write one compact social post, at most 280 characters, with no hashtags.", charRange{max: 280}, true},
		{"Write one compact X post under 320 characters for authors.", charRange{max: 319}, true},
		{"Keep the piece between 100 and 140 characters.", charRange{min: 100, max: 140}, true},
		{"Use 100–140 characters.", charRange{min: 100, max: 140}, true},
		{"Use at least 131 characters and no more than 280 characters.", charRange{min: 131, max: 280}, true},
		{"A 280 character limit applies.", charRange{max: 280}, true},
		{"280 characters or fewer.", charRange{max: 280}, true},
		{"Character limit: 280", charRange{max: 280}, true},
		{"The post must not exceed 280 characters.", charRange{max: 280}, true},
		{"The post cannot exceed 280 characters.", charRange{max: 280}, true},
		{"Write over 20 characters.", charRange{min: 21}, true},
		{"At least 1,200 characters.", charRange{min: 1200}, true},
		{"Write 800–1100 words.", charRange{}, false},
		{"Include 3 characters in the example.", charRange{}, false},
		{"Use between 300 and 100 characters.", charRange{}, false},
	}
	for _, tc := range cases {
		got, ok := parseCharacterRange(tc.message)
		require.Equal(t, tc.ok, ok, tc.message)
		require.Equal(t, tc.want, got, tc.message)
	}
}

func TestCharacterTargetIsWholePieceOnly(t *testing.T) {
	r := Run{Request: Brief{Message: "Keep the post to at most 280 characters."}}
	target, ok := r.characterTarget()
	require.True(t, ok)
	require.Equal(t, charRange{max: 280}, target)
	r.Request.Passage = new(string)
	_, ok = r.characterTarget()
	require.False(t, ok)
}

func TestCharacterAuthorChecksWarnWithActionableAdvice(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write a compact social post, at most 280 characters."},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{strings.Repeat("a", 284)},
	}
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	checks := r.AuthorChecks[0].Checks
	require.NotEmpty(t, checks)
	check := checks[0]
	require.Equal(t, "length", check.Kind)
	require.Equal(t, 284, check.Actual)
	require.Equal(t, 280, check.Max)
	require.Contains(t, check.Message, "maximum 280")
	require.Contains(t, check.Advice, "Cut at least 4 characters")
	require.Contains(t, check.Advice, "commands")
	require.Contains(t, check.Advice, "instead of truncating")

	short := Run{
		Request:   Brief{Message: "Write a compact social post, at least 131 characters."},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{"Too short."},
	}
	short.refreshAuthorChecks()
	require.Len(t, short.AuthorChecks, 1)
	require.Len(t, short.AuthorChecks[0].Checks, 1)
	require.Contains(t, short.AuthorChecks[0].Checks[0].Advice, "Add at least")

	ok := Run{
		Request:   Brief{Message: "Write a compact social post, at most 280 characters."},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{strings.Repeat("a", 280)},
	}
	ok.refreshAuthorChecks()
	require.Len(t, ok.AuthorChecks, 1)
	require.Empty(t, ok.AuthorChecks[0].Checks)
}

func TestSocialCharacterRepairPreservesCommandsAndEvidence(t *testing.T) {
	service, _ := newTestService(t)
	g := &characterReplyGateway{replies: []string{
		"Short version without the command.",
		"Run tool status --json once and follow nextAction, not poll.",
	}}
	service.gateway = g
	s := NewStudio(service)
	body := "Lost the terminal after the quiet wait attachment? Run tool status --json once for durable state and follow nextAction, not poll."
	r := Run{
		Request: Brief{
			Message:   "Write one compact social post, at most 80 characters. Explain the attachment and how to check status.",
			Context:   "Read `tool status --json` once for durable state.",
			LocalOnly: true,
		},
		Situation: &Situation{ID: "social-post", NamedDraft: true},
		Drafts:    []string{body},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the post."}
	require.NoError(t, s.fitCharacterBounds(t.Context(), &r, prompt))
	require.Len(t, g.calls, 2, "repair is bounded to two attempts")
	require.Contains(t, g.calls[0].SchemaJSON, "completeDraft")
	require.Equal(t, "Run tool status --json once and follow nextAction, not poll.", r.Drafts[0])
	require.LessOrEqual(t, r.characterCount(r.Drafts[0]), 80)
	require.Contains(t, r.Drafts[0], "tool status --json")
	require.NotNil(t, r.LengthRepair)
	require.Len(t, r.LengthRepair.Events, 2)
	require.Equal(t, "rejected", r.LengthRepair.Events[0].Outcome)
	require.Contains(t, r.LengthRepair.Events[0].Reason, "dropped required command")
	require.Equal(t, "accepted", r.LengthRepair.Events[1].Outcome)
	require.Contains(t, g.calls[0].Instruction, "at most 80 characters")
}

func TestSocialCharacterRepairDoesNotRequireUnrelatedMissingLiterals(t *testing.T) {
	service, _ := newTestService(t)
	g := &characterReplyGateway{replies: []string{"Run tool status --json once, then follow nextAction."}}
	service.gateway = g
	s := NewStudio(service)
	body := "Run tool status --json once for durable state, then follow nextAction rather than polling the output."
	r := Run{
		Request: Brief{
			Message:   "Write one compact social post, at most 70 characters.",
			Context:   "Read `tool status --json` once. JSON also carries `doNotPoll=true` and `kind=wait`.",
			LocalOnly: true,
		},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{body},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the post."}
	require.NoError(t, s.fitCharacterBounds(t.Context(), &r, prompt))
	require.Equal(t, "Run tool status --json once, then follow nextAction.", r.Drafts[0])
	require.LessOrEqual(t, r.characterCount(r.Drafts[0]), 70)
}

func TestSocialCharacterRepairDoesNotClipWhenRepairsFail(t *testing.T) {
	service, _ := newTestService(t)
	g := &characterReplyGateway{replies: []string{
		"Short version without command.",
		strings.Repeat("z", 90),
	}}
	service.gateway = g
	s := NewStudio(service)
	body := "Run tool status --json once for durable state, then follow nextAction rather than polling the command output."
	r := Run{
		Request: Brief{
			Message:   "Write one compact social post, at most 60 characters.",
			Context:   "Read `tool status --json` once.",
			LocalOnly: true,
		},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{body},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the post."}
	require.NoError(t, s.fitCharacterBounds(t.Context(), &r, prompt))
	require.Len(t, g.calls, 2)
	require.Equal(t, body, r.Drafts[0], "failed repair preserves the complete draft without clipping")
	require.Greater(t, r.characterCount(r.Drafts[0]), 60)

	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	require.NotEmpty(t, r.AuthorChecks[0].Checks)
	check := r.AuthorChecks[0].Checks[0]
	require.Equal(t, "length", check.Kind)
	require.Contains(t, check.Advice, "Cut at least")
}

func TestSocialCharacterRepairRequiresLocalStandalonePost(t *testing.T) {
	service, _ := newTestService(t)
	g := &characterReplyGateway{replies: []string{"x"}}
	service.gateway = g
	s := NewStudio(service)
	prompt := writingPrompt{role: "write.default", instructions: "Write the post."}
	body := "Write tool status --json and keep going until the post is long enough."
	remote := Run{
		Request:   Brief{Message: "Write one social post, at most 20 characters.", Context: "Read `tool status --json`."},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{body},
	}
	require.NoError(t, s.fitCharacterBounds(t.Context(), &remote, prompt))
	require.Empty(t, g.calls)
	require.Equal(t, body, remote.Drafts[0])

	passage := new(string)
	scoped := Run{
		Request:   Brief{Message: "Write one social post, at most 20 characters.", Context: "Read `tool status --json`.", LocalOnly: true, Passage: passage},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{body},
	}
	require.NoError(t, s.fitCharacterBounds(t.Context(), &scoped, prompt))
	require.Empty(t, g.calls)
	require.Equal(t, body, scoped.Drafts[0])
}

func TestRevisionInstructionAndGuardCarryCharacterLimit(t *testing.T) {
	service, _ := newTestService(t)
	g := &characterReplyGateway{replies: []string{strings.Repeat("word ", 40)}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write one compact social post, at most 60 characters."},
		Situation: &Situation{ID: "social-post"},
		Drafts:    []string{"Short draft."},
	}
	instructions := r.revisionInstructions("Base instructions.", nil, "input")
	require.Contains(t, instructions, "at most 60 characters")
	replacement, err := s.reviseCandidate(t.Context(), &r, "Short draft.", "write.default", "Revise tightly.", "input", "")
	require.NoError(t, err)
	require.Equal(t, "Short draft.", replacement)
	require.Len(t, g.calls, 1)
}

func TestCharacterCountCountsUnicodeCodePoints(t *testing.T) {
	r := Run{}
	require.Equal(t, 3, r.characterCount(" 🙂🙂🙂 "))
	require.True(t, charRange{max: 3}.allows(r.characterCount("🙂🙂🙂")))
	require.False(t, charRange{max: 2}.allows(r.characterCount("🙂🙂🙂")))
}
