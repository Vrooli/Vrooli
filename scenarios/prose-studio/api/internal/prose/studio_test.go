package prose

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	skillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills"
)

type storyGateway struct{ calls []GatewayRequest }

func (g *storyGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	if q.Role == "classify.fast" {
		return []GatewayCandidate{{Text: `"email"`, Model: "verified-model", Provider: "test"}}, nil
	}
	if q.K > 1 {
		result := make([]GatewayCandidate, 0, q.K)
		for _, text := range []string{"Outcome first", "Risk first"}[:q.K] {
			result = append(result, GatewayCandidate{Text: text, Model: "verified-model", Provider: "test"})
		}
		return result, nil
	}
	text := "Outcome first"
	if strings.Contains(q.Instruction, "second complete alternative") || strings.Contains(q.Query, `"Risk first"`) {
		text = "Risk first"
	}
	return []GatewayCandidate{{Text: text, Model: "verified-model", Provider: "test"}}, nil
}
func TestStudioDraftLifecycle(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(_ context.Context, names []string) ([]string, error) {
		return []string{"active " + strings.Join(names, " active ")}, nil
	}
	s.research = func(_ context.Context, q string, urls []string) (*ResearchEvidence, error) {
		require.Empty(t, urls)
		require.Equal(t, "public question", q)
		return &ResearchEvidence{Summary: "Finding", Citations: []ResearchCitation{{URL: "https://example.org"}}}, nil
	}
	r, err := s.Submit(ctx, Brief{Message: "Write a follow-up", Draft: "Prior version", Context: "Private notes", Research: true, ResearchQuery: "public question", Mode: "agent"}, false)
	require.NoError(t, err)
	require.Equal(t, "queued", r.Status)
	require.NoError(t, s.next(ctx))
	got, err := NewStudio(service).Run(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, "done", got.Status, got.Error)
	require.Equal(t, "email", got.Situation.ID)
	require.Len(t, got.Steps, 6)
	require.Len(t, got.Drafts, 2)
	require.Equal(t, []string{"Outcome first", "Risk first"}, got.Drafts)
	require.Equal(t, "verified-model", got.Model)
	require.Contains(t, gateway.calls[2].Instruction, "active writing-standards")
	require.Contains(t, gateway.calls[2].Query, "Prior version")
	require.Contains(t, gateway.calls[2].Query, "https://example.org")
	require.Contains(t, gateway.calls[2].Query, `Generated editorial plan (structure suggestions only; not factual evidence):`)
	require.Contains(t, gateway.calls[2].Query, `"Outcome first"`)
	require.Contains(t, gateway.calls[2].Instruction, "verify every factual claim against the original request and supplied evidence")
	require.Contains(t, gateway.calls[2].Instruction, "preserve its qualifications, dates and uncertainty")
	require.Contains(t, gateway.calls[2].Instruction, "omit it or briefly identify the gap rather than guessing")
	require.Contains(t, gateway.calls[3].Instruction, "second complete alternative")
	require.Contains(t, gateway.calls[3].Instruction, "Each draft is a complete standalone deliverable")
	require.Contains(t, gateway.calls[4].Query, "Candidate:")
	require.Contains(t, gateway.calls[4].Query, `"Outcome first"`)
	require.Contains(t, gateway.calls[5].Query, "Candidate:")
	require.Contains(t, gateway.calls[5].Query, `"Risk first"`)
	require.Contains(t, gateway.calls[4].Instruction, "The candidate is a generated draft, not independent evidence")
	require.NotContains(t, gateway.calls[0].Query, "Private notes")
}
func TestStudioManualPreviewAndFailure(t *testing.T) {
	ctx := context.Background()
	service, g := newTestService(t)
	s := NewStudio(service)
	_, err := s.Submit(ctx, Brief{Message: "private", LocalOnly: true, Research: true}, false)
	require.Error(t, err)
	_, err = s.PutSituation(ctx, Situation{Title: "Broken", Instructions: "test", Skills: []string{"--bad"}})
	require.Error(t, err)
	v, err := s.PutSituation(ctx, Situation{Title: "Outreach", Instructions: "Be direct"})
	require.NoError(t, err)
	b := Brief{Situation: v.ID, Message: "Revise", Preview: true}
	r, err := s.Submit(ctx, b, false)
	require.NoError(t, err)
	v.Instructions = "New version"
	v.Skills = []string{"missing"}
	_, err = s.PutSituation(ctx, v)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	got, err := s.Run(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"Be direct", creativeDirections["adaptive"]}, got.Guidance)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, errors.New("missing skill") }
	failed, err := s.Submit(ctx, b, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	got, err = s.Run(ctx, failed.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
	saved, err := s.Submit(ctx, Brief{Draft: "Final copy"}, true)
	require.NoError(t, err)
	require.Equal(t, []string{"Final copy"}, saved.Drafts)
	require.Empty(t, g.calls)
	history, err := s.Runs(ctx)
	require.NoError(t, err)
	require.Len(t, history, 3)
}
func TestStudioLocalityAndSkillScope(t *testing.T) {
	service, _ := newTestService(t)
	g := &storyGateway{}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: "Write", LocalOnly: true, Count: 1}, Situation: &Situation{Instructions: "Only facts"}}
	require.NoError(t, s.compose(context.Background(), &r))
	require.Equal(t, "local_only", g.calls[0].Locality)
	excerpt, err := skillExcerpt("creative-pairs", "### Design the comparison\nUse one variable\n### Handoff and learning\nDo not include")
	require.NoError(t, err)
	require.Contains(t, excerpt, "one variable")
	require.NotContains(t, excerpt, "Do not include")
}

func TestStudioLiveLocal(t *testing.T) {
	if testing.Short() || os.Getenv("PROSE_STUDIO_LIVE_TEST") != "1" {
		t.Skip("opt-in local writing smoke")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	s := NewStudio(service)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	list, err := s.Situations(ctx)
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, v := range list {
		for _, name := range v.Skills {
			if !seen[name] {
				body, err := s.skills(ctx, []string{name})
				require.NoError(t, err)
				t.Log(name, len(body))
				seen[name] = true
			}
		}
	}
	r := Run{Request: Brief{Message: "Write a two-sentence follow-up email asking Ada to review the attached design by Friday.", Count: 1, LocalOnly: true}}
	require.NoError(t, s.compose(ctx, &r))
	require.Equal(t, "email", r.Situation.ID)
	require.Len(t, r.Drafts, 1)
	t.Log(r.Model, r.Drafts[0])
}

type narrationGateway struct{ beats int }

func (g *narrationGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	if q.SchemaJSON == outlineSchema {
		var outline []OutlineSection
		for i := 0; i < 10; i++ {
			outline = append(outline, OutlineSection{Intent: "Explain", Summary: "One idea", TargetWords: 210})
		}
		raw, _ := json.Marshal(outline)
		return []GatewayCandidate{{Text: string(raw)}}, nil
	}
	g.beats++
	return []GatewayCandidate{{Text: strings.Repeat("spoken ", 210)}}, nil
}
func TestTimedNarration(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &narrationGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return []string{"Use an example"}, nil }
	ctx := context.Background()
	r, err := s.Submit(ctx, Brief{Message: "Write a 15-minute script explaining prime numbers", Situation: "educational-video", Count: 1}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	result, err := s.Run(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, "done", result.Status, result.Error)
	require.Equal(t, 10, gateway.beats)
	require.Equal(t, 10, result.Timing.Completed)
	require.Equal(t, result.Timing.Planned, result.Timing.Completed)
	require.Len(t, strings.Fields(result.Drafts[0]), 2100)
}

func TestOrderedGuidance(t *testing.T) {
	names := []string{"one", "two"}
	skills := []*skillsv1.Skill{{Id: "two", Content: "second"}, {Id: "one", Content: "first"}}
	out, err := orderedGuidance(names, skills)
	require.NoError(t, err)
	require.Equal(t, []string{"one\nfirst", "two\nsecond"}, out)
	_, err = orderedGuidance(names, skills[:1])
	require.ErrorContains(t, err, "one")
}

func TestShortNarrationAndRedaction(t *testing.T) {
	require.Equal(t, 70, narrationWords("A 30-second educational video", 140))
	require.Equal(t, 210, narrationWords("A 1.5 minute script", 140))
	require.True(t, unexpectedRedaction([]string{"a secret [redacted] of colors"}, "explain leaves"))
	require.False(t, unexpectedRedaction([]string{"[redacted]"}, "keep [redacted] anonymous"))
}

func TestNarrationProductionCredits(t *testing.T) {
	require.True(t, wantsCredits("Credit the sources in a production note."))
	require.False(t, wantsCredits("Do not include sources in the transcript"))
	r := Run{Drafts: []string{"A", "B"}, Evidence: &ResearchEvidence{Citations: []ResearchCitation{{URL: "https://first.example"}, {URL: "https://second.example"}}}}
	appendCredits(&r)
	for _, draft := range r.Drafts {
		require.Contains(t, draft, "[1] https://first.example\n[2] https://second.example")
	}
}

func TestTimingPreviewAndReview(t *testing.T) {
	service, _ := newTestService(t)
	g := &storyGateway{}
	service.gateway = g
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	b := Brief{Situation: "educational-video", Message: "At least 15 minutes on prime numbers", Preview: true, Count: 1}
	preview := Run{Request: b, Situation: &Situation{WordsPerMinute: 140}}
	require.NoError(t, s.compose(t.Context(), &preview))
	require.Equal(t, &NarrationTiming{Pace: 140, Target: 2100, Min: 2100, Max: 2310}, preview.Timing)
	require.Empty(t, g.calls)
	require.Equal(t, 70, narrationTiming("Up to 30 seconds on this topic", 140).Max)
	require.Equal(t, 63, narrationTiming("At least 3 examples in a 30-second sketch", 140).Min)
	require.Equal(t, 70, narrationTiming("30 seconds or longer", 140).Min)
	b.Preview = false
	b.Message = "A 30 second script with a hook"
	run, err := s.Submit(t.Context(), b, false)
	require.NoError(t, err)
	require.NoError(t, s.next(t.Context()))
	saved, err := s.Run(t.Context(), run.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", saved.Status)
	require.Contains(t, saved.Error, "70-word target")
	require.NotEmpty(t, saved.Drafts)
	require.Len(t, g.calls, 2)
	require.Contains(t, g.calls[1].Instruction, "63 and 77")
}

func TestCatalogChoiceAndProfile(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	ctx := t.Context()
	_, err := studio.PutSituation(ctx, Situation{Title: "bad", Instructions: "test", ReaderProfile: "unsupported"})
	require.ErrorContains(t, err, "profile")
	_, err = studio.PutSituation(ctx, Situation{ID: "incident-report", Title: "Incident postmortem", Description: "Engineering outage timeline", Instructions: "Use supplied logs", ReaderProfile: "general", Pinned: true})
	require.NoError(t, err)
	list, err := studio.Situations(ctx)
	require.NoError(t, err)
	rankSituations(list, "Give me a postmortem of this outage")
	require.Equal(t, "incident-report", list[0].ID)
	require.True(t, list[0].Pinned)
	require.Equal(t, "general", list[0].ReaderProfile)
	rankSituations(list, "Write an email")
	require.Equal(t, "email", list[0].ID)
	rankSituations(list, "XYZ")
	require.Equal(t, "general", list[0].ID)
	require.Greater(t, len(list), 1)
}

type guardedNarration struct {
	narrationGateway
	retryInput string
}

func (g *guardedNarration) Generate(ctx context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	if q.SchemaJSON == "" && g.beats == 0 {
		g.beats++
		return []GatewayCandidate{{Text: "Originating phrase [redacted]"}}, nil
	}
	if g.beats == 1 {
		g.retryInput = q.Query
	}
	return g.narrationGateway.Generate(ctx, q)
}

func TestNarrationFreshRetry(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &guardedNarration{}
	service.gateway = gateway
	studio := NewStudio(service)
	r := Run{Request: Brief{Count: 1}, Timing: narrationTiming("15 minutes", 140)}
	require.NoError(t, studio.narrate(t.Context(), &r, "write.default", "Spoken script", "Approved observations", 2100))
	require.Equal(t, 11, gateway.beats)
	require.NotContains(t, gateway.retryInput, "Originating phrase")
	require.NotContains(t, gateway.retryInput, "[redacted]")
	require.Contains(t, gateway.retryInput, "Approved observations")
	require.NotContains(t, r.Drafts[0], "[redacted]")
}

type closingGateway struct {
	content string
	calls   int
}

func (g *closingGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls++
	return []GatewayCandidate{{Text: g.content}}, nil
}
func TestCompleteOnlyShortVersions(t *testing.T) {
	for _, tc := range []struct {
		ending string
		ok     bool
	}{
		{strings.Repeat("answer ", 160), true},
		{"Too short.", false},
		{strings.Repeat("answer ", 400), false},
		{strings.Repeat("answer ", 160) + "[redacted]", false},
	} {
		service, _ := newTestService(t)
		gateway := &closingGateway{content: tc.ending}
		service.gateway = gateway
		s := NewStudio(service)
		short := strings.Repeat("Question ", 1977)
		full := strings.Repeat("Complete ", 2100)
		r := Run{Drafts: []string{full, short}, Timing: narrationTiming("at least 15 minutes", 140)}
		err := s.finishNarration(t.Context(), &r, "write.default", "Teach", "Practice")
		require.Equal(t, 1, gateway.calls)
		require.Equal(t, full, r.Drafts[0])
		if tc.ok {
			require.NoError(t, err)
			require.Len(t, strings.Fields(r.Drafts[1]), 2137)
		} else {
			require.ErrorContains(t, err, "draft saved")
			require.Equal(t, short, r.Drafts[1])
		}
	}
}

func TestClosingRevisionTracksEachExerciseSeparately(t *testing.T) {
	prior := "Try a challenge. Could 17 tiles make a rectangle with several rows and columns? No."
	repeated := "Your turn. Can you make a rectangle with 17 tiles?"
	require.Empty(t, closingRevision([]string{prior}, []string{"Here is why 17 works."}))
	require.Empty(t, closingRevision([]string{prior}, []string{"Your turn. What about 117 tiles?"}))
	versions := []string{repeated, repeated}
	fix := closingRevision([]string{"", prior}, versions)
	require.Equal(t, []string{repeated, ""}, versions)
	require.Contains(t, fix, "Version 2")
	require.NotContains(t, fix, "Version 1")
}

type longPostGateway struct{ text string }

func (g longPostGateway) Generate(context.Context, GatewayRequest) ([]GatewayCandidate, error) {
	return []GatewayCandidate{{Text: g.text, Model: "test", Provider: "local"}}, nil
}

func TestExpandablePostKeepsFullPayoff(t *testing.T) {
	service, _ := newTestService(t)
	post := "The probe was green. It checked the login page.\n\n" +
		"Following the redirect hid the failed request behind a perfectly good HTML response. " +
		"The next time you set up a health check, log the final URL and check the content type before parsing the body. " +
		"Then make the test fail if a required field is missing. Try it against a signed-out session."
	require.Greater(t, len(post), 280)
	encoded, err := json.Marshal(map[string]string{"completeDraft": post})
	require.NoError(t, err)
	service.gateway = longPostGateway{string(encoded)}
	studio := NewStudio(service)
	studio.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	r, err := studio.Submit(t.Context(), Brief{Message: "One long X post about a health probe", Situation: "social-post", Count: 1}, false)
	require.NoError(t, err)
	require.NoError(t, studio.next(t.Context()))
	got, err := studio.Run(t.Context(), r.ID)
	require.NoError(t, err)
	require.Equal(t, "done", got.Status)
	require.Equal(t, []string{post}, got.Drafts)
	require.Len(t, got.Steps, 2)
	require.Equal(t, "review", got.Steps[1].Name)
}

func TestLocalAudienceSkillRecovery(t *testing.T) {
	cause := errors.New("offline")
	out, err := checkoutGuidance("../..", []string{"prose-studio", "launch-video"}, cause)
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Contains(t, out[0], "Opening and payoff")
	require.NotContains(t, out[0], "Choose the next step")
	require.Contains(t, out[1], "Output expectations")
	_, err = checkoutGuidance("../..", []string{"prose-studio", "custom"}, cause)
	require.ErrorIs(t, err, cause)
}

type twoDraftGateway struct{ calls []GatewayRequest }

func (g *twoDraftGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := "First complete draft."
	if strings.Contains(q.Instruction, "second complete alternative") {
		text = "Second complete draft."
	}
	return []GatewayCandidate{{Text: text, Model: "local-writer", Provider: "ollama"}}, nil
}

func TestTwoDraftGenerationUsesOneCompleteDraftPerCall(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &twoDraftGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	run := &Run{Request: Brief{Message: "Write a note", Count: 2}, Situation: &Situation{ID: "custom", Title: "Note", Instructions: "Be direct"}}
	require.NoError(t, studio.compose(t.Context(), run))
	require.Equal(t, []string{"First complete draft.", "Second complete draft."}, run.Drafts)
	require.Len(t, gateway.calls, 2)
	for _, call := range gateway.calls {
		require.Equal(t, 1, call.K)
		require.Equal(t, samplerDirect, call.Strategy)
		require.Empty(t, call.SchemaJSON)
	}
	require.Contains(t, gateway.calls[0].Instruction, "Include every requested part")
	require.Contains(t, gateway.calls[1].Instruction, "second complete alternative")
}

type namedDraftGateway struct{ calls []GatewayRequest }

func (g *namedDraftGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := "First complete draft."
	if strings.Contains(q.Instruction, "second complete alternative") {
		text = "Second complete draft."
	}
	raw, _ := json.Marshal(map[string]string{"completeDraft": text})
	return []GatewayCandidate{{Text: string(raw), Model: "local-writer", Provider: "ollama"}}, nil
}

func TestNamedTwoDraftUsesSingleCompleteFieldPerCall(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &namedDraftGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	run := &Run{Request: Brief{Message: "Write a note", Count: 2}, Situation: &Situation{ID: "custom-named", Title: "Named", Instructions: "Be direct", NamedDraft: true}}
	require.NoError(t, studio.compose(t.Context(), run))
	require.Equal(t, []string{"First complete draft.", "Second complete draft."}, run.Drafts)
	require.Len(t, gateway.calls, 2)
	for _, call := range gateway.calls {
		require.Equal(t, 1, call.K)
		require.Equal(t, samplerDirect, call.Strategy)
		require.Contains(t, call.SchemaJSON, `"completeDraft"`)
		require.NotContains(t, call.SchemaJSON, "alternativeDraft")
	}
}

func TestShowcase(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	s := NewStudio(service)
	private, err := s.Submit(ctx, Brief{Draft: "private"}, true)
	require.NoError(t, err)
	_, err = s.Submit(ctx, Brief{Draft: "example", Showcase: true}, true)
	require.Error(t, err)
	example, err := s.Submit(ctx, Brief{Draft: "example", Situation: "email", Showcase: true}, true)
	require.NoError(t, err)
	example.Drafts = append(example.Drafts, "other")
	example.Steps = []WritingStep{{Name: "draft", Provider: "provider", Model: "writer"}}
	require.NoError(t, s.persist(ctx, example))
	for _, bad := range []Rating{{Run: private.ID, Version: 1, Score: 4}, {Run: example.ID, Version: 3, Score: 4}, {Run: example.ID, Version: 1, Score: 6}} {
		require.Error(t, s.Rate(ctx, bad))
	}
	for _, score := range []int{2, 5} {
		require.NoError(t, s.Rate(ctx, Rating{Run: example.ID, Version: 1, Score: score, Note: "specific"}))
	}
	all, err := s.Showcase(ctx)
	require.NoError(t, err)
	var email *Collection
	for _, c := range all {
		if c.Situation == "email" {
			email = c
		}
	}
	require.NotNil(t, email)
	require.Len(t, email.Examples, 2)
	require.Equal(t, 1, email.Rated)
	require.Equal(t, 5., email.Mean)
	require.Equal(t, "writer", email.Examples[0].Steps[0].Model)
	require.Equal(t, "specific", email.Examples[0].Note)
	for _, tc := range []struct {
		id          string
		local, want bool
	}{{"email", true, true}, {"email", false, false}, {"other", true, false}} {
		r := Run{Situation: &Situation{ID: tc.id}, Request: Brief{Preview: true, LocalOnly: tc.local}}
		require.NoError(t, s.compose(ctx, &r))
		require.Equal(t, tc.want, strings.Contains(strings.Join(r.Guidance, " "), "specific"))
	}
	history, err := s.History(ctx)
	require.NoError(t, err)
	require.Len(t, history, 1)
	runs, err := s.Runs(ctx)
	require.NoError(t, err)
	require.Equal(t, private.ID, runs[0].ID)
	require.Len(t, runs, 1)
}

func TestCreativeFreedomPreview(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	s := NewStudio(service)
	v, err := s.PutSituation(ctx, Situation{Title: "Article", Instructions: "Be precise"})
	require.NoError(t, err)
	for _, mode := range []string{"strict", "open"} {
		r, err := s.Submit(ctx, Brief{Situation: v.ID, Message: "Edit", Preview: true, CreativeFreedom: mode}, false)
		require.NoError(t, err)
		require.NoError(t, s.next(ctx))
		r, err = s.Run(ctx, r.ID)
		require.NoError(t, err)
		require.Contains(t, r.Guidance, creativeDirections[mode])
	}
	_, err = s.Submit(ctx, Brief{Situation: v.ID, Message: "Edit", Preview: true, CreativeFreedom: "unknown"}, false)
	require.Error(t, err)
}
