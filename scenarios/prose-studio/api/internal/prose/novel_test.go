package prose

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type novelGateway struct {
	replies  []string
	requests []GatewayRequest
}

func (g *novelGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	g.requests = append(g.requests, req)
	reply := ""
	if len(g.replies) > 0 {
		reply, g.replies = g.replies[0], g.replies[1:]
	}
	return []GatewayCandidate{{Text: reply, Model: "local", Provider: "test"}}, nil
}

func novelWords(n int, seed string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = seed + strconv.Itoa(i)
	}
	return strings.Join(parts, " ")
}

func novelTestRun(message string, drafts ...string) Run {
	return Run{
		Request:   Brief{Message: message, LocalOnly: true},
		Situation: &Situation{ID: "novel-chapter"},
		Drafts:    drafts,
	}
}

func novelMessage(low, high int, ending string) string {
	return fmt.Sprintf("Write %d to %d words.\nUse these exact terms: Halloway Swing Bridge, N-14\n", low, high) +
		"The final sentence is fixed by the author. Finish with these exact words and stop immediately after them:\n" + ending
}

func novelBody(paragraphs []string, ending string) string {
	parts := append([]string{}, paragraphs...)
	if ending != "" {
		parts = append(parts, ending)
	}
	return strings.Join(parts, "\n\n")
}

func TestNovelExpansionSplicesMissingBeatAndKeepsEnding(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Lena checked the Halloway Swing Bridge with Nate Ibarra and marked N-14 before the traffic arrived. " + novelWords(60, "detail"),
		"The bus crossed while grain trucks waited at the gate. " + novelWords(65, "sound"),
		"She sounded the north truss and photographed the blister. " + novelWords(65, "inspect"),
		"The morning light moved across the cover plate. " + novelWords(60, "report"),
		"Lena closed her notebook and looked at the welded plate again.",
	}, ending)
	addition := "Nate leaned over the rail and asked what the change in tone meant. Lena struck the same rivet twice and showed him where the hammer answered flat. " + novelWords(180, "measure")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{addition}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	require.Less(t, len(strings.Fields(body)), 500)
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	got := r.Drafts[0]
	require.GreaterOrEqual(t, len(strings.Fields(got)), 500)
	require.LessOrEqual(t, len(strings.Fields(got)), 600)
	require.Contains(t, got, addition)
	require.True(t, strings.HasPrefix(got, "Lena checked the Halloway Swing Bridge"))
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.Less(t, strings.Index(got, addition), strings.Index(got, ending))
	require.Len(t, g.requests, 1)
	require.Contains(t, g.requests[0].Instruction, "missing passage")
	require.Contains(t, g.requests[0].Instruction, "Do not repeat")
	require.Contains(t, g.requests[0].Instruction, "Never summarize")
}

func TestNovelEndingRepairReplacesOnlyClosingParagraph(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	wrongEnding := "She closed the log, and the paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold at N-14 while Lena worked. " + novelWords(200, "section"),
		"Nate recorded the measurement in the log. " + novelWords(150, "entry"),
		"At the gate she paused with the putty knife in her hand. " + novelWords(120, "pause"),
		wrongEnding,
	}, "")
	contractRun := novelTestRun(novelMessage(500, 600, ending), body)
	require.Equal(t, ending, contractRun.novelContract().ending)
	replacement := "At the gate she paused with the putty knife in her hand and looked back at the plate. " + novelWords(25, "closing") + " " + ending
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{replacement}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	require.GreaterOrEqual(t, len(strings.Fields(r.Drafts[0])), 500)
	require.LessOrEqual(t, len(strings.Fields(r.Drafts[0])), 600)
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	got := r.Drafts[0]
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.NotContains(t, got, "She closed the log")
	require.Contains(t, got, "Halloway Swing Bridge")
	require.Contains(t, got, "N-14")
	require.Len(t, g.requests, 1)
	require.Contains(t, g.requests[0].Instruction, "fixed closing line")
}

func TestNovelExpansionRejectsRepeatedPassage(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold at N-14 while Lena worked. " + novelWords(80, "section"),
		"Nate recorded the measurement in the log. " + novelWords(80, "entry"),
		"She closed the notebook and listened to the river.",
	}, ending)
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{"Halloway Swing Bridge held the cold at N-14 while Lena worked. " + novelWords(80, "section") + "\n\n" + novelWords(100, "more")}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	got, err := s.expandNovelScene(t.Context(), &r, writingPrompt{role: "write.default"}, body, wordRange{500, 600}, len(strings.Fields(body)))
	require.NoError(t, err)
	require.Equal(t, body, got)
}

func TestNovelRewriteCannotDropPlannedEnding(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold at N-14 while Lena worked. " + novelWords(350, "section"),
		"Nate recorded the measurement in the log. " + novelWords(350, "entry"),
	}, ending)
	broken := novelWords(540, "trimmed")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{broken, broken}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	require.Greater(t, len(strings.Fields(body)), 600)
	err := s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"})
	require.ErrorContains(t, err, "received")
	require.Equal(t, body, r.Drafts[0])
	require.True(t, strings.HasSuffix(r.Drafts[0], ending))
}

func TestNovelInstructionsNameEndingAnchorsAndSceneBudget(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	r := novelTestRun(novelMessage(500, 600, ending), "draft")
	instructions := r.novelChapterInstructions()
	require.Contains(t, instructions, "requested length")
	require.Contains(t, instructions, "Halloway Swing Bridge")
	require.Contains(t, instructions, "N-14")
	require.Contains(t, instructions, ending)
	require.Contains(t, instructions, "never paraphrase, merge, lowercase, repeat")
}

func TestNovelExpansionAccumulatesAcceptedBeatsWithoutRewriting(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold at N-14 while Lena worked with Nate Ibarra. " + novelWords(55, "open"),
		"She sounded the north truss and marked the paint blister. " + novelWords(45, "inspect"),
	}, ending)
	first := "Nate leaned over the rail and photographed the blister while trucks idled below. " + novelWords(165, "beatone")
	second := "Lena scraped the paint with her putty knife and planned Wednesday's measurement. " + novelWords(180, "beattwo")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{first, second}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	got := r.Drafts[0]
	require.GreaterOrEqual(t, len(strings.Fields(got)), 500)
	require.LessOrEqual(t, len(strings.Fields(got)), 600)
	require.Contains(t, got, first)
	require.Contains(t, got, second)
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.Len(t, g.requests, 2)
	for _, req := range g.requests {
		require.Contains(t, req.Instruction, "missing passage")
		require.NotContains(t, req.Instruction, "Rewrite the complete chapter")
	}
	require.NotNil(t, r.LengthRepair)
	require.Equal(t, 2, r.LengthRepair.InsertAttempts)
	require.Equal(t, 2, r.LengthRepair.InsertsAccepted)
	require.Empty(t, r.LengthRepair.RejectedInsertReasons)
}

func TestNovelExpansionRecordsRejectedReasonsAndRetriesWithFeedback(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	repeatedPara := "Halloway Swing Bridge held the cold at N-14 while Lena worked with Nate Ibarra. " + novelWords(90, "open")
	body := novelBody([]string{
		repeatedPara,
		"She sounded the north truss and marked the paint blister. " + novelWords(80, "inspect"),
	}, ending)
	repeated := repeatedPara
	valid := "Nate asked whether the blister was urgent and Lena scheduled a Wednesday measurement. " + novelWords(300, "fresh")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{repeated, valid}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	got := r.Drafts[0]
	require.GreaterOrEqual(t, len(strings.Fields(got)), 500)
	require.LessOrEqual(t, len(strings.Fields(got)), 600)
	require.Contains(t, got, valid)
	require.Equal(t, 1, strings.Count(got, repeated))
	require.Len(t, g.requests, 2)
	require.Contains(t, g.requests[1].Instruction, "previous insertion was rejected")
	require.Contains(t, g.requests[1].Instruction, "repeated existing wording")
	require.NotNil(t, r.LengthRepair)
	require.Equal(t, 2, r.LengthRepair.InsertAttempts)
	require.Equal(t, 1, r.LengthRepair.InsertsAccepted)
	require.Equal(t, 1, r.LengthRepair.RejectedInsertReasons["repeated existing wording"])
}

func TestNovelExpansionRejectsOvershootAndMissingContract(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold while Lena worked. " + novelWords(120, "open"),
		"She sounded the north truss and marked the paint blister. " + novelWords(110, "inspect"),
	}, ending)
	overshoot := "Nate leaned over the rail and asked what the change meant. " + novelWords(360, "tooLong")
	missingAnchor := "Lena scraped the blister and wrote the date in her notebook. " + novelWords(120, "noAnchor")
	valid := "Lena asked Nate Ibarra to photograph N-14 on Halloway Swing Bridge before Wednesday. " + novelWords(280, "valid")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{overshoot, missingAnchor, valid}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Contains(t, r.Drafts[0], valid)
	require.NotContains(t, r.Drafts[0], overshoot)
	require.NotContains(t, r.Drafts[0], missingAnchor)
	require.NotNil(t, r.LengthRepair)
	require.Equal(t, 1, r.LengthRepair.RejectedInsertReasons["overshot the requested length range"])
	require.Equal(t, 1, r.LengthRepair.RejectedInsertReasons["broke the required terms or closing line"])
	require.Equal(t, 1, r.LengthRepair.InsertsAccepted)
}

func TestNovelExpansionKeepsCumulativeProgressWhenStillShort(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold at N-14 while Lena worked with Nate Ibarra. " + novelWords(90, "open"),
		"She sounded the north truss and marked the paint blister. " + novelWords(90, "inspect"),
	}, ending)
	replies := make([]string, 0, 8)
	for i := 0; i < 8; i++ {
		replies = append(replies, "Nate wrote the Halloway Swing Bridge note at N-14 for Lena. "+novelWords(22, "step"+strconv.Itoa(i)))
	}
	service, _ := newTestService(t)
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	err := s.checkLength(t.Context(), &r, writingPrompt{role: "write.default"})
	require.ErrorContains(t, err, "received")
	got := r.Drafts[0]
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.Greater(t, len(strings.Fields(got)), len(strings.Fields(body)))
	require.Len(t, g.requests, 8)
	for _, req := range g.requests {
		require.Contains(t, req.Instruction, "missing passage")
		require.NotContains(t, req.Instruction, "Rewrite the complete chapter")
	}
	require.NotNil(t, r.LengthRepair)
	require.Equal(t, 8, r.LengthRepair.InsertsAccepted)
}

func TestNovelExpansionReturnsModelError(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	body := novelBody([]string{
		"Halloway Swing Bridge held the cold at N-14 while Lena worked. " + novelWords(100, "open"),
		"She marked the blister.",
	}, ending)
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{"", ""}}
	service.gateway = g
	s := NewStudio(service)
	r := novelTestRun(novelMessage(500, 600, ending), body)
	got, err := s.expandNovelScene(t.Context(), &r, writingPrompt{role: "write.default"}, body, wordRange{500, 600}, len(strings.Fields(body)))
	require.ErrorContains(t, err, "empty text")
	require.Equal(t, body, got)
}

func novelReviewChapter(words int, ending string) string {
	paras := []string{
		"Walt set the pie box on the laminate table while Curtis watched the Halloway Swing Bridge road. " + novelWords(words/5, "a"),
		"Curtis talked about the terminal expansion, the hauler loan and the county inspection report. " + novelWords(words/5, "b"),
		"Lena kept her hand over the blister and said nothing about the county report. " + novelWords(words/5, "c"),
		"Walt wrote on an index card with his left hand and turned it toward her. " + novelWords(words/5, "d"),
		"The kitchen clock ticked over the sink as the three voices lowered. " + novelWords(words/5-20, "e"),
	}
	return novelBody(paras, ending)
}

func TestNovelReviewPreservesValidStagedChapter(t *testing.T) {
	ending := "He turned the card around with one finger. In block capitals he had written: N-14."
	chapter := novelReviewChapter(2050, ending)
	r := novelTestRun(novelMessage(1950, 2450, ending), chapter)
	r.Request.Mode = "agent"
	require.True(t, r.novelCompleteDraft(chapter))
	short := "Curtis set the pie box down and talked about money. " + novelWords(900, "cut")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{short}}
	service.gateway = g
	s := NewStudio(service)
	prompt := writingPrompt{role: "write.default"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	require.Equal(t, chapter, r.Drafts[0])
	require.True(t, r.novelCompleteDraft(r.Drafts[0]))
	require.NoError(t, s.checkLength(t.Context(), &r, prompt))
	require.Len(t, g.requests, 1)
	require.Contains(t, g.requests[0].Instruction, "Keep the complete chapter within 1950 to 2450 words")
	require.Contains(t, g.requests[0].Instruction, ending)
	require.NotNil(t, r.LengthRepair)
	var reviewEvent *LengthRepairEvent
	for i := range r.LengthRepair.Events {
		if r.LengthRepair.Events[i].Kind == "review" {
			reviewEvent = &r.LengthRepair.Events[i]
		}
	}
	require.NotNil(t, reviewEvent)
	require.Equal(t, "rejected", reviewEvent.Outcome)
	require.Contains(t, reviewEvent.Reason, "words; requested 1950–2450")
	require.Equal(t, 910, reviewEvent.Words)
}

func TestNovelReviewAcceptsValidCompleteRevision(t *testing.T) {
	ending := "He turned the card around with one finger. In block capitals he had written: N-14."
	chapter := novelReviewChapter(2000, ending)
	better := novelReviewChapter(2100, ending)
	better = strings.Replace(better, "The kitchen clock ticked", "Curtis tapped the table once and the kitchen clock ticked", 1)
	r := novelTestRun(novelMessage(1950, 2450, ending), chapter)
	r.Request.Mode = "agent"
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{better}}
	service.gateway = g
	s := NewStudio(service)
	prompt := writingPrompt{role: "write.default"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	require.Equal(t, better, r.Drafts[0])
	require.True(t, r.novelCompleteDraft(r.Drafts[0]))
	require.NoError(t, s.checkLength(t.Context(), &r, prompt))
}

func TestNovelReviewCleansModelFormattingArtifacts(t *testing.T) {
	ending := "He turned the card around with one finger. In block capitals he had written: N-14."
	chapter := novelReviewChapter(2000, ending)
	better := novelReviewChapter(2100, ending)
	better = strings.Replace(better, "The kitchen clock ticked", "**The** kitchen_ clock ticked", 1)
	better = strings.Replace(better, "\n\n", "\\n\n\n", 1)
	r := novelTestRun(novelMessage(1950, 2450, ending), chapter)
	r.Request.Mode = "agent"
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{better}}
	service.gateway = g
	s := NewStudio(service)
	prompt := writingPrompt{role: "write.default"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	got := r.Drafts[0]
	require.NotContains(t, got, "**")
	require.NotContains(t, got, "\\n")
	require.NotContains(t, got, "kitchen_")
	require.True(t, r.novelCompleteDraft(got))
	require.NoError(t, s.checkLength(t.Context(), &r, prompt))
}
