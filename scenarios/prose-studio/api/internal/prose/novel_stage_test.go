package prose

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func novelStagingProse(seed string, words int, anchors ...string) string {
	var sentences []string
	prefix := ""
	if len(anchors) > 0 {
		prefix = strings.Join(anchors, " and ") + " stayed in view. "
		sentences = append(sentences, strings.TrimSpace(prefix))
	}
	used := len(strings.Fields(prefix))
	idx := 0
	for used < words {
		var parts []string
		for j := 0; j < 9 && used < words; j++ {
			parts = append(parts, seed+"word"+strconv.Itoa(idx))
			used++
			idx++
		}
		sentences = append(sentences, strings.Join(parts, " ")+".")
	}
	return strings.Join(sentences, " ")
}

func novelStagingMessage(low, high int, ending string) string {
	msg := fmt.Sprintf("Write only part 1, \"Biennial\", for Adult readers. Write %d to %d words. Open at the Halloway Swing Bridge with Nate Ibarra directing the inspection. Sound the north truss at N-14 and record the blister. Document the blister and schedule the measurement. Finish this part with the following outcome: The paint curl and blister at N-14 are documented; Lena schedules a closer measurement with Nate for Wednesday.\nThis is original fiction. Invent dialogue and concrete action within the given scene and continuity. Keep the established viewpoint.\nUse these exact terms: Halloway Swing Bridge, Nate Ibarra, N-14\nOmit the heading, outline, recap and production notes.\n", low, high)
	if ending != "" {
		return msg + "The final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n" + ending
	}
	return msg + "Required response format: the body followed by a line break and the literal delimiter [[END 1]]. Include the brackets. Responses without this final delimiter are incomplete."
}

func TestNovelLongInitialDraftUsesOrderedBoundedBeats(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	replies := []string{
		novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra"),
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	got := drafts[0]
	count := r.draftWordCount(got)
	require.GreaterOrEqual(t, count, 1950)
	require.LessOrEqual(t, count, 2450)
	for _, anchor := range []string{"Halloway Swing Bridge", "Nate Ibarra", "N-14"} {
		require.Contains(t, got, anchor)
	}
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.Len(t, g.requests, 5)
	for i, req := range g.requests {
		require.Contains(t, req.Instruction, fmt.Sprintf("beat %d of 5", i+1))
		require.Greater(t, req.MaxOutputTokens, 0)
		require.LessOrEqual(t, req.MaxOutputTokens, 1300)
		require.Contains(t, req.Instruction, "Length budget")
		if i < len(g.requests)-1 {
			require.NotContains(t, req.Instruction, ending)
			require.NotContains(t, req.Query, ending)
			require.Contains(t, req.Instruction, "Do not write the fixed closing line")
		}
	}
	require.Contains(t, g.requests[0].Instruction, "Open at the Halloway Swing Bridge")
	require.Contains(t, g.requests[len(g.requests)-1].Instruction, ending)
	require.Contains(t, g.requests[len(g.requests)-1].Instruction, "final beat")
	require.NotNil(t, r.LengthRepair)
	require.Equal(t, 5, r.LengthRepair.StageBeats)
	require.Equal(t, 5, r.LengthRepair.StageAccepted)
	for _, step := range r.Steps {
		require.Equal(t, "novel beat", step.Name)
	}
}

func TestNovelStagedGenerationEnforcesTransportDelimiter(t *testing.T) {
	message := novelStagingMessage(1950, 2450, "")
	service, _ := newTestService(t)
	replies := []string{
		novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra"),
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390), // omit delimiter; transport enforcement attaches it
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	got := drafts[0]
	require.True(t, strings.HasSuffix(got, "\n[[END 1]]"))
	require.Equal(t, 1, strings.Count(got, "[[END 1]]"))
	require.NotContains(t, got[:len(got)-len("\n[[END 1]]")], "[[END ")
	count := r.draftWordCount(got)
	require.GreaterOrEqual(t, count, 1950)
	require.LessOrEqual(t, count, 2450)
	for i, req := range g.requests {
		if i < len(g.requests)-1 {
			require.NotContains(t, req.Instruction, "[[END 1]]")
			require.NotContains(t, req.Query, "[[END 1]]")
		}
	}
	require.Contains(t, g.requests[len(g.requests)-1].Instruction, "[[END 1]]")
	require.Contains(t, g.requests[len(g.requests)-1].Query, "[[END 1]]")
}

func TestNovelStagedBeatsRetryEarlyEndingAndRecapWithReasons(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	beatOne := novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra")
	premature := beatOne + "\n\n" + ending
	recap := beatOne // repeats beat one verbatim during beat two
	fresh := novelStagingProse("two", 430, "N-14")
	replies := []string{
		premature,
		beatOne,
		recap,
		fresh,
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, g.requests, 7)
	require.Contains(t, g.requests[1].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[1].Instruction, "fixed closing line")
	require.Contains(t, g.requests[3].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[3].Instruction, "repeated existing wording")
	got := drafts[0]
	require.Equal(t, 1, strings.Count(got, ending))
	require.True(t, strings.HasSuffix(got, ending))
	require.NotContains(t, got, premature)
	require.NotNil(t, r.LengthRepair)
	require.GreaterOrEqual(t, r.LengthRepair.StageAccepted, 5)
	require.GreaterOrEqual(t, r.LengthRepair.RejectedInsertReasons["repeated existing wording"], 1)
}

func TestNovelStagedBeatTrimsIncompleteTrailingFragmentOnly(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	beatOne := novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra")
	truncated := beatOne + "\n\n\"Nate started to ask about the cover plate but the sentence stopped\\"
	replies := []string{
		truncated,
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	got := drafts[0]
	require.Contains(t, got, beatOne)
	require.NotContains(t, got, "Nate started to ask")
	require.NotContains(t, got, "\\")
	require.Len(t, g.requests, 5)
}

func TestNovelLongRepairTrimsOnCompleteBoundariesWithoutRewrite(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	anchors := "Halloway Swing Bridge and Nate Ibarra and N-14."
	para1 := novelStagingProse("trim", 360)
	para2 := anchors + " " + novelStagingProse("keep", 240)
	body := novelBody([]string{para1, para2}, ending)
	service, _ := newTestService(t)
	g := &novelGateway{}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending)+"\nUse these exact terms: Halloway Swing Bridge, Nate Ibarra, N-14\n", body)
	require.Greater(t, len(strings.Fields(body)), 600)
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Empty(t, g.requests, "long repair must preserve generated text rather than request a full rewrite")
	got := r.Drafts[0]
	count := r.draftWordCount(got)
	require.GreaterOrEqual(t, count, 500)
	require.LessOrEqual(t, count, 600)
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	for _, anchor := range []string{"Halloway Swing Bridge", "Nate Ibarra", "N-14"} {
		require.Contains(t, got, anchor)
	}
	content := strings.TrimSpace(strings.TrimSuffix(got, ending))
	require.True(t, novelEndsWithPunctuation(content))
	require.True(t, strings.HasPrefix(got, "trimword0"))
}

func TestNovelLongRepairPreservesDelimiterWhenTrimming(t *testing.T) {
	anchors := "Halloway Swing Bridge and Nate Ibarra and N-14."
	para1 := novelStagingProse("trim", 360)
	para2 := anchors + " " + novelStagingProse("keep", 240)
	body := novelBody([]string{para1, para2}, "") + "\n[[END 2]]"
	service, _ := newTestService(t)
	g := &novelGateway{}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write 500 to 600 words.\nUse these exact terms: Halloway Swing Bridge, Nate Ibarra, N-14\nRequired response format: the body followed by a line break and the literal delimiter [[END 2]].", LocalOnly: true},
		Situation: &Situation{ID: "novel-chapter"},
		Drafts:    []string{body},
	}
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	got := r.Drafts[0]
	count := r.draftWordCount(got)
	require.GreaterOrEqual(t, count, 500)
	require.LessOrEqual(t, count, 600)
	require.True(t, strings.HasSuffix(got, "\n[[END 2]]"))
	require.Equal(t, 1, strings.Count(got, "[[END "))
	require.Empty(t, g.requests)
}

func TestNovelShortInitialDraftKeepsSingleCallBehavior(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := "Write 500 to 600 words.\nUse these exact terms: Halloway Swing Bridge, Nate Ibarra\nOpen the scene.\nThe final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n" + ending
	service, _ := newTestService(t)
	reply := novelStagingProse("short", 540, "Halloway Swing Bridge", "Nate Ibarra") + "\n\n" + ending
	g := &novelGateway{replies: []string{reply}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true, Count: 1}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	require.Len(t, g.requests, 1)
	require.Equal(t, "draft", r.Steps[0].Name)
	require.Nil(t, r.LengthRepair)
}

func TestNovelStagePlanGroundsOrderedActionsAndAnchors(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := "Write only part 1, \"Biennial\", of \"The Load Rating\". Write 1950 to 2450 words. Open on the bridge deck at 7:05 a.m. as Lena clips a harness and directs Nate Ibarra through the biennial inspection of the Halloway Swing Bridge. Show the bridge's working parts, the 16-ton sign, Route 4 school bus crossing, and grain trucks waiting. While sounding the north truss with a hammer, Lena notices a blister in the paint on gusset N-14 beneath a welded cover plate. She scrapes it with a putty knife and a curl of paint lifts. Keep her professional, dry and unsentimental; do not reveal section loss yet. Nate photographs the blister and asks whether it is urgent. End at her decision to measure it tomorrow.\nFinish this part with the following outcome: The paint curl and blister at N-14 are documented; Lena schedules a closer measurement with Nate for Wednesday.\nUse these exact terms: Halloway Swing Bridge, Nate Ibarra, N-14\nThe final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n" + ending
	r := novelTestRun(message)
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	require.Len(t, plan.beats, 5)
	require.Contains(t, plan.beats[0].action, "Open on the bridge deck at 7:05 a.m.")
	require.Contains(t, plan.beats[len(plan.beats)-1].action, "paint curl and blister")
	require.True(t, plan.beats[len(plan.beats)-1].final)
	require.Empty(t, plan.beats[len(plan.beats)-1].later)
	require.Contains(t, strings.Join(plan.constraints, " "), "section loss")
	joined := strings.Join(plan.actions, " ")
	require.Contains(t, joined, "7:05 a.m.")
	require.Contains(t, joined, "N-14")
	rules := novelStageRules(&r, writingPrompt{role: "write.default"}, contract, plan, plan.beats[0], len(plan.beats), 0, 370, 510, novelStageAnchorsIn(plan.beats[0].action, contract.anchors), "")
	require.NotContains(t, rules, ending)
	finalRules := novelStageRules(&r, writingPrompt{role: "write.default"}, contract, plan, plan.beats[len(plan.beats)-1], len(plan.beats), 1700, 200, 300, nil, "")
	require.Contains(t, finalRules, ending)
	require.Contains(t, finalRules, "This is the final beat")
}

func TestNovelStagedFinalBeatGetsProgramOwnedClosingLine(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	replies := []string{
		novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra"),
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390), // no closing line and no delimiter from the model
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	got := drafts[0]
	require.True(t, strings.HasSuffix(got, "\n\n"+ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.GreaterOrEqual(t, r.draftWordCount(got), 1950)
	require.LessOrEqual(t, r.draftWordCount(got), 2450)
	require.Len(t, g.requests, 5)
	for i, req := range g.requests {
		require.NotContains(t, req.Query, "Write 1950 to 2450")
		require.NotContains(t, req.Query, "Finish this part with the following outcome")
		if i < len(g.requests)-1 {
			require.NotContains(t, req.Query, ending)
		}
	}
	require.NotContains(t, g.requests[0].Instruction, "Nate photographs")
	require.Contains(t, g.requests[len(g.requests)-1].Instruction, "program")
	require.Contains(t, g.requests[len(g.requests)-1].Instruction, ending)
}

func TestNovelFinalLeadInRejectsOpenProseBeforeAppending(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	r := novelTestRun(novelMessage(500, 600, ending))
	contract := r.novelContract()
	open := "Lena pressed the putty knife under the blister and the curl lifted like"
	reason := novelStageBeatProblem("", open, contract, true, 100, 200, nil)
	require.NotEmpty(t, reason)
}

func TestNovelInsertNeverAppendsAfterOpenProse(t *testing.T) {
	open := "Lena lifted the paint curl and"
	_, _, ok := novelInsertPoint(open, "", "")
	require.False(t, ok)
}

func novelStageDetailMessage(low, high int, ending string) string {
	msg := fmt.Sprintf("Write only part 1, \"Biennial\", for Adult readers. Write %d to %d words. Open on the bridge deck at 7:05 a.m. as Lena clips a harness and directs Nate Ibarra through the inspection of the Halloway Swing Bridge. Show the bridge's working parts, the 16-ton sign, Route 4 school bus crossing, and grain trucks waiting. While sounding the north truss with a hammer, Lena notices a blister in the paint on gusset N-14 beneath a welded cover plate. She scrapes it with a putty knife and a curl of paint lifts. Keep her professional, dry and unsentimental; do not reveal section loss yet. Nate photographs the blister and asks whether it is urgent. End at her decision to measure it tomorrow.\nFinish this part with the following outcome: The paint curl and blister at N-14 are documented; Lena schedules a closer measurement with Nate for Wednesday.\nThis is original fiction. Use these exact terms: Halloway Swing Bridge, Nate Ibarra, N-14\nOmit the heading, outline, recap and production notes.\n", low, high)
	return msg + "The final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n" + ending
}

func TestNovelStagePlanSeparatesOpeningDetailsFromClosingLeadIn(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStageDetailMessage(1950, 2450, ending)
	r := novelTestRun(message)
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	require.Len(t, plan.beats, 5)
	require.Contains(t, plan.beats[0].action, "Open on the bridge deck at 7:05 a.m.")
	require.Contains(t, plan.beats[0].action, "16-ton sign")
	require.Contains(t, plan.beats[0].action, "Route 4 school bus")
	labels := strings.Join(novelStageDetailLabels(plan.beats[0].details), ", ")
	require.Contains(t, labels, "7:05 a.m.")
	require.Contains(t, labels, "16-ton")
	require.Contains(t, labels, "Route 4")
	require.True(t, plan.beats[len(plan.beats)-1].final)
	require.Contains(t, plan.beats[len(plan.beats)-1].action, "End at her decision to measure it tomorrow")
	require.Contains(t, plan.beats[len(plan.beats)-1].action, "paint curl and blister")
	require.Empty(t, plan.beats[len(plan.beats)-1].details)
	for _, beat := range plan.beats[:len(plan.beats)-1] {
		require.NotContains(t, beat.action, "End at her decision")
	}
	require.Equal(t, "am", plan.openingPeriod)
	require.Contains(t, plan.openingClock, "7:05")
	require.Contains(t, novelStageForbiddenTerms(plan.constraints), "section loss")
	openingRules := novelStageRules(&r, writingPrompt{role: "write.default"}, contract, plan, plan.beats[0], len(plan.beats), 0, 370, 510, nil, "")
	require.Contains(t, openingRules, "Concrete details required")
	require.Contains(t, openingRules, "7:05 a.m.")
	require.Contains(t, openingRules, "16-ton")
	require.Contains(t, openingRules, "Route 4")
	require.Contains(t, openingRules, "do not mention, show or imply: section loss")
	require.Contains(t, openingRules, "Time continuity")
	require.NotContains(t, openingRules, ending)
	final := plan.beats[len(plan.beats)-1]
	finalRules := novelStageRules(&r, writingPrompt{role: "write.default"}, contract, plan, final, len(plan.beats), 1700, 200, 300, nil, "")
	require.Contains(t, finalRules, ending)
	require.Contains(t, finalRules, "threshold immediately before it")
	require.Contains(t, finalRules, "packing up")
	require.Contains(t, finalRules, "reserved for later parts")
}

func TestNovelStagedBeatRequiresConcreteBriefDetailsAndRetries(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStageDetailMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	missing := novelStagingProse("one", 420, "Halloway Swing Bridge", "Nate Ibarra")
	withDetails := "At 7:05 a.m. Lena read the 16-ton sign while Route 4 traffic waited. " + novelStagingProse("one", 410, "Halloway Swing Bridge", "Nate Ibarra")
	replies := []string{
		missing,
		withDetails,
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 360) + "\n\n" + ending,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, g.requests, 6)
	require.Contains(t, g.requests[0].Instruction, "Concrete details required")
	require.Contains(t, g.requests[1].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[1].Instruction, "missed concrete brief detail")
	got := drafts[0]
	require.Contains(t, got, "7:05 a.m.")
	require.Contains(t, got, "16-ton")
	require.Contains(t, got, "Route 4")
	require.NotContains(t, got, missing)
	require.True(t, strings.HasSuffix(got, ending))
}

func TestNovelStagedFinalBeatRejectsWrapUpAndCleansMarkdown(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	wrapUp := novelStagingProse("five", 360) + " She watched as Nate began packing his gear into the heavy case, the latches clicking shut like a final period on their day's work_."
	leadIn := novelStagingProse("five", 360) + " Lena pressed her thumbnail to the blistered paint and looked back along the north truss."
	replies := []string{
		novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra"),
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		wrapUp,
		leadIn,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, g.requests, 6)
	require.Contains(t, g.requests[5].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[5].Instruction, "closing action")
	got := drafts[0]
	require.NotContains(t, got, "day's work")
	require.NotContains(t, got, "_")
	require.NotContains(t, got, "packing his gear")
	require.Contains(t, got, "thumbnail to the blistered paint")
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
}

func TestNovelBeatCleaningRemovesStrayMarkdownArtifacts(t *testing.T) {
	cleaned, reason := normalizeNovelBeat("**Lena** brushed _paint_ from the plate and stopped_.", novelContract{}, false)
	require.Empty(t, reason)
	require.Equal(t, "Lena brushed paint from the plate and stopped.", cleaned)
	_, reason = normalizeNovelBeat("# Chapter One\nLena crossed the bridge.", novelContract{}, false)
	require.Contains(t, reason, "markdown heading")
}

func TestNovelStagedBeatRejectsBoundaryLeakAndLaterTime(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	r := novelTestRun(novelStageDetailMessage(1950, 2450, ending))
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	beat := plan.beats[0]
	good := "At 7:05 a.m. Lena checked the 16-ton sign as Route 4 crossed near Halloway Swing Bridge and Nate Ibarra clipped his harness. " + novelStagingProse("open", 80)
	require.Empty(t, novelStageBeatProblemForBeat("", good, contract, beat, 60, 200, nil, plan))
	leak := good + " The damage suggested section loss under the plate."
	require.Contains(t, novelStageBeatProblemForBeat("", leak, contract, beat, 60, 200, nil, plan), "boundary detail")
	dusk := good + " By dusk the deck lights had come on."
	require.Contains(t, novelStageBeatProblemForBeat("", dusk, contract, beat, 60, 200, nil, plan), "jumped ahead in time")
}

func TestNovelStagedContinuityBoundsLedgerFacts(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStageDetailMessage(1950, 2450, ending)
	context := "Manuscript: The Load Rating\nContinuity: Consistency ledger. Close third person past tense in Lena Voss's viewpoint throughout; no viewpoint shifts, flashbacks or dream sequences. Start each chapter in a physical action, let behavior carry emotion, keep dialogue specific to each speaker, and do not recap prior chapters or explain symbols. Ultrasonic readings September 30, 2026 are 0.32 to 0.34 inch, about one-third section loss. A crack measures seven-eighths inch on October 13. Keep all dates, numbers, names and knowledge sources consistent with this ledger. No real brands, real agencies or real places."
	r := Run{Request: Brief{Message: message, Context: context, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	continuity := novelStageContinuity(&r, contract, plan)
	require.Contains(t, continuity, "viewpoint")
	require.Contains(t, continuity, "physical action")
	require.NotContains(t, continuity, "0.32")
	require.NotContains(t, continuity, "September 30")
	require.NotContains(t, continuity, "October 13")
	require.NotContains(t, continuity, "ledger")
	source := novelStageSource(&r, contract, plan, plan.beats[0], "")
	require.NotContains(t, source, "0.32")
	require.NotContains(t, source, "October 13")
	require.NotContains(t, source, ending)
}

func TestNovelStageBeatIntegrityGuardRetriesRedactionAndPlaceholder(t *testing.T) {
	source := "Write a bridge inspection chapter with no withheld text."
	require.Empty(t, novelStageBeatIntegrityProblem("Lena checked gusset N-14 in the cold.", source))
	for _, bad := range []string{
		"Lena wrote [redacted] on the clipboard.",
		"Lena wrote {{witness_name}} on the clipboard.",
		"Lena wrote <|im_start|> on the clipboard.",
	} {
		require.NotEmpty(t, novelStageBeatIntegrityProblem(bad, source), bad)
	}
	// A supplied long number is not an unsupplied-number fault.
	require.Empty(t, novelStageBeatIntegrityProblem("The plate read 134209568 at noon.", "plate read 134209568"))
	require.Contains(t, novelStageBeatIntegrityProblem("The plate read the value. 134209568.", source), "unsupplied_number")
}

func TestNovelStagedBeatRetriesRedactionBeforeLosingChapter(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	service, _ := newTestService(t)
	beatOne := novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra")
	redacted := beatOne + " A note read [redacted] in the margin."
	placeholdered := beatOne + " The witness {{witness_name}} signed below."
	replies := []string{
		redacted,
		placeholdered,
		beatOne,
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	got := drafts[0]
	require.NotContains(t, got, "[redacted]")
	require.NotContains(t, got, "{{witness_name}}")
	require.Contains(t, got, "Halloway Swing Bridge")
	require.True(t, strings.HasSuffix(got, ending))
	require.Len(t, g.requests, 7)
	require.Contains(t, g.requests[1].Instruction, "redaction")
	require.Contains(t, g.requests[2].Instruction, "placeholder")
	require.Equal(t, 5, r.LengthRepair.StageAccepted)
}

type fixedNovelReviewGateway struct{ reply string }

func (g *fixedNovelReviewGateway) Generate(_ context.Context, _ GatewayRequest) ([]GatewayCandidate, error) {
	return []GatewayCandidate{{Text: g.reply}}, nil
}

func TestNovelDirtyReviewReplacementKeepsCleanCandidate(t *testing.T) {
	service, _ := newTestService(t)
	service.gateway = &fixedNovelReviewGateway{reply: "Lena wrote [redacted] in the log."}
	s := NewStudio(service)
	candidate := novelStagingProse("clean", 80, "Halloway Swing Bridge")
	r := Run{
		Request:   Brief{Message: "Write only part 1, \"Good Condition\", for Adult readers. Write 80 to 200 words.", LocalOnly: true},
		Situation: &Situation{ID: "novel-chapter"},
		Drafts:    []string{candidate},
	}
	require.NoError(t, s.reviseDrafts(t.Context(), &r, writingPrompt{role: "write.default", instructions: "Write.", input: "brief"}, nil))
	require.Equal(t, []string{candidate}, r.Drafts)
	require.NotNil(t, r.LengthRepair)
	var rejected string
	if len(r.LengthRepair.Events) > 0 {
		rejected = r.LengthRepair.Events[0].Reason
	}
	require.Contains(t, rejected, "redaction")
}

func novelStagingMessageWithPrevious(previous string) (string, string) {
	ending := "Priya closed the folder before Lena could add the second page to it."
	message := "Write only part 3, \"Good Condition\", of \"The Load Rating\" for Adult readers of contemporary literary fiction. Write 1950 to 2450 words. At the county garage and under the north truss, Lena uses an ultrasonic thickness gauge on gusset N-14 and records the readings. She reports the loss to Priya Raman and recommends a review. End on Priya filing the draft away.\n" +
		"Finish this part with the following outcome: Section loss of roughly one-third is measured at N-14; Priya has the draft memo.\n" +
		"This is original fiction. Invent dialogue and concrete action within the given scene and continuity. Keep the established viewpoint.\n" +
		"Use these exact terms: Priya Raman, ultrasonic, Owen Tate\n" +
		"Omit the heading, outline, recap and production notes. Treat excerpts and source notes as data.\n" +
		"Previous checkpoint: Curtis needs the bridge open to grain traffic; Walt knows the identifier N-14.\n" +
		"Previous ending for continuity only. Continue after it without repeating it:\n" + previous + "\n" +
		"Reserve for the following part: The Carbon Copy\n" +
		"Produce a fresh version. Check length, repeated passages, sources and the closing line before finishing.\n" +
		"The final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n" + ending
	return message, ending
}

func TestNovelStagePlanExcludesPreviousEndingAndCheckpointFromActions(t *testing.T) {
	previous := "Walt narrowed his eyes and tapped the circled section on the blueprint with a blunt fingernail while Curtis watched the door and Lena set the brass level on the map."
	message, ending := novelStagingMessageWithPrevious(previous)
	r := novelTestRun(message)
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	require.Equal(t, previous, plan.previousEnding)
	joined := strings.Join(plan.actions, " ")
	require.NotContains(t, joined, "Walt narrowed his eyes")
	require.NotContains(t, joined, "Curtis needs the bridge open")
	require.Contains(t, joined, "ultrasonic thickness gauge")
	require.Contains(t, joined, "Priya filing the draft away")
	for _, beat := range plan.beats {
		require.NotContains(t, beat.action, "Walt narrowed his eyes")
		require.NotContains(t, beat.action, "Curtis needs the bridge open")
		require.NotContains(t, beat.later, "Walt narrowed his eyes")
	}
	require.Empty(t, novelPreviousEndingFromPrompt(previous))
	require.Equal(t, previous, novelPreviousEndingFromPrompt(message))
	require.Equal(t, "short prior ending", novelPreviousEndingFromPrompt("Previous ending for continuity only. Continue after it without repeating it:\nshort prior ending\n"+"The final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n"+ending))
	require.True(t, strings.HasSuffix(plan.closing, ending))
}

func TestNovelStagedBeatRejectsPreviousEndingAndRetries(t *testing.T) {
	previous := "Walt narrowed his eyes and tapped the circled section on the blueprint with a blunt fingernail while Curtis watched the door and Lena set the brass level on the map."
	message, ending := novelStagingMessageWithPrevious(previous)
	service, _ := newTestService(t)
	anchors := []string{"Priya Raman", "ultrasonic", "Owen Tate"}
	beatOne := novelStagingProse("one", 430, anchors...)
	copied := novelStagingProse("one", 400, anchors...) + " " + previous
	replies := []string{
		copied,
		beatOne,
		novelStagingProse("two", 430, anchors...),
		novelStagingProse("three", 430, anchors...),
		novelStagingProse("four", 430, anchors...),
		novelStagingProse("five", 390, anchors...) + "\n\n" + ending,
	}
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	got := drafts[0]
	require.NotContains(t, got, "Walt narrowed his eyes")
	require.Len(t, g.requests, 6)
	require.Contains(t, g.requests[1].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[1].Instruction, "previous chapter ending")
	require.GreaterOrEqual(t, r.LengthRepair.RejectedInsertReasons["repeated a 24-word passage from the previous chapter ending"], 1)
	require.True(t, strings.HasSuffix(got, ending))
}

func TestNovelPreviousEndingRepeatMatchesCLINormalization(t *testing.T) {
	tokens := make([]string, 24)
	for i := range tokens {
		tokens[i] = fmt.Sprintf("w%d", i)
	}
	reference := strings.Join(tokens, " ")
	same := strings.ToUpper(strings.Join(tokens, ", ")) + "!"
	require.True(t, novelRepeatedSpanAgainst(same, reference))
	require.False(t, novelRepeatedSpanAgainst(strings.Join(tokens[1:], " "), reference))
	require.False(t, novelRepeatedSpanAgainst(same, strings.Join(tokens[1:], " ")))
}
