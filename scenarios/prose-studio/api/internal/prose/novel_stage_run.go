package prose

import (
	"context"
	"fmt"
	"strings"
)

type novelStageProgress struct {
	assembled     string
	count         int
	acceptedBeats int
}

func (s *Studio) stageNovelChapter(ctx context.Context, r *Run, role, instructions, input string, w wordRange) (string, bool, error) {
	contract := r.novelContract()
	plan := buildNovelStagePlan(r, w, contract)
	if len(plan.beats) == 0 {
		return "", false, nil
	}
	endingWords := len(strings.Fields(contract.ending))
	r.LengthRepairStage(len(plan.beats))
	progress, aborted, err := s.novelStageRunBeats(ctx, r, role, input, w, contract, plan, endingWords)
	if err != nil {
		return "", true, err
	}
	if aborted {
		return "", false, nil
	}
	text, complete, err := s.novelStageFinish(ctx, r, role, progress.assembled, contract)
	if err != nil {
		return "", true, err
	}
	if complete {
		r.AcceptedProse = ""
	}
	return text, complete, nil
}

func (s *Studio) novelStageRunBeats(ctx context.Context, r *Run, role, input string, w wordRange, contract novelContract, plan novelStagePlan, endingWords int) (novelStageProgress, bool, error) {
	progress := novelStageProgress{}
	for _, beat := range plan.beats {
		if err := ctx.Err(); err != nil {
			return progress, false, err
		}
		next, reason, accepted, err := s.novelStageAcceptBeatAt(ctx, r, role, input, w, contract, plan, beat, endingWords, progress)
		if err != nil {
			return progress, false, err
		}
		if accepted {
			progress = next
			continue
		}
		// A failed opening beat has nothing to preserve; let the original
		// complete-draft path try once as a fallback. Later failures must
		// stop the chapter: skipping a required beat or appending the ending
		// after a failed final beat would expose incomplete prose as a draft.
		if strings.TrimSpace(progress.assembled) == "" {
			return progress, true, nil
		}
		r.Drafts = nil
		return progress, false, novelStageBeatFailureError(beat, len(plan.beats), reason, progress.acceptedBeats)
	}
	return progress, false, nil
}

func (s *Studio) novelStageAcceptBeatAt(ctx context.Context, r *Run, role, input string, w wordRange, contract novelContract, plan novelStagePlan, beat novelStageBeat, endingWords int, progress novelStageProgress) (novelStageProgress, string, bool, error) {
	// Compute the anchors that are still missing from the chapter. Earlier
	// beats carry anchors named by their action; the final beat must carry
	// every term still absent.
	missing := novelMissingAnchors(progress.assembled, contract.anchors)
	required := novelStageBeatRequired(beat, missing)
	remainingBeats := len(plan.beats) - beat.index
	low, high := novelStageBeatRange(w, progress.count, remainingBeats, endingWords, beat.final)
	accepted, reason, err := novelStageAcceptBeat(ctx, s, r, role, contract, plan, beat, input, progress.assembled, progress.count, low, high, required)
	if err != nil {
		return progress, "", false, err
	}
	if accepted == "" {
		return progress, reason, false, nil
	}
	assembled, count, err := novelStageCommitBeat(ctx, s, r, progress.assembled, strings.TrimSpace(accepted), contract, beat.final)
	if err != nil {
		return progress, "", false, err
	}
	progress.assembled = assembled
	progress.count = count
	progress.acceptedBeats++
	return progress, "", true, nil
}

func novelStageBeatFailureError(beat novelStageBeat, totalBeats int, reason string, acceptedBeats int) error {
	if reason == "" {
		reason = "no usable prose after 3 attempts"
	}
	return fmt.Errorf("chapter incomplete: beat %d of %d failed after 3 attempts: %s. Accepted prose from %d earlier beat(s) is preserved in acceptedProse for recovery and is not a completed draft. Retry the chapter or revise the brief so this beat can be written", beat.index+1, totalBeats, reason, acceptedBeats)
}

func novelStageBeatRequired(beat novelStageBeat, missing []string) []string {
	if beat.final {
		return missing
	}
	return novelStageAnchorsIn(beat.action, missing)
}

func novelStageBeatRange(w wordRange, count, remainingBeats, endingWords int, final bool) (low, high int) {
	low, high = novelStageBudget(w, count, remainingBeats, endingWords, final)
	if high > 560 {
		high = 560
		if low > high {
			low = high
		}
	}
	return low, high
}

func novelStageAcceptBeat(ctx context.Context, s *Studio, r *Run, role string, contract novelContract, plan novelStagePlan, beat novelStageBeat, input, assembled string, count, low, high int, required []string) (string, string, error) {
	feedback := ""
	lastReason := ""
	for attempt := 0; attempt < 3; attempt++ {
		body, reason, raw, err := novelStageAttemptBeat(ctx, s, r, role, contract, plan, beat, input, assembled, count, low, high, required, feedback)
		if err != nil {
			return "", lastReason, err
		}
		if reason == "" {
			return body, "", nil
		}
		lastReason = reason
		r.recordLengthRepair(LengthRepairEvent{Kind: "stage", Outcome: "rejected", Reason: reason, Words: len(strings.Fields(raw))})
		feedback = reason
	}
	return "", lastReason, nil
}

func novelStageAttemptBeat(ctx context.Context, s *Studio, r *Run, role string, contract novelContract, plan novelStagePlan, beat novelStageBeat, input, assembled string, count, low, high int, required []string, feedback string) (string, string, string, error) {
	rules := novelStageRules(r, writingPrompt{role: role}, contract, plan, beat, len(plan.beats), count, low, high, required, feedback)
	source := novelStageSource(r, contract, plan, beat, assembled)
	out, err := s.inferCapped(ctx, r, "novel beat", role, rules, source, 1, novelStageCapTokens(high))
	if err != nil {
		return "", "", "", err
	}
	raw := out[0]
	body, reason := normalizeNovelBeat(raw, contract, beat.final)
	if reason == "" {
		reason = novelStageBeatIntegrityProblem(body, input+"\n"+r.Request.Message+"\n"+r.Request.Context)
	}
	if reason == "" {
		reason = novelStageBeatProblemForBeat(assembled, body, contract, beat, low, high, required, plan)
	}
	if reason != "" {
		return body, reason, raw, nil
	}
	if beat.final {
		completed := novelCompleteFinalBody(body, contract)
		if !contract.ok(spliceNovelAddition(assembled, completed, "")) {
			return body, "broke the required terms or closing line", raw, nil
		}
		return completed, "", raw, nil
	}
	return strings.TrimSpace(body), "", raw, nil
}

func novelStageCommitBeat(ctx context.Context, s *Studio, r *Run, assembled, accepted string, contract novelContract, final bool) (string, int, error) {
	assembled = spliceNovelAddition(assembled, accepted, "")
	r.AcceptedProse = assembled
	count := r.draftWordCount(assembled)
	words := len(strings.Fields(accepted))
	if final {
		if contract.delimiter != "" && strings.HasSuffix(accepted, contract.delimiter) {
			words -= len(strings.Fields(contract.delimiter))
		}
		if contract.ending != "" {
			words -= len(strings.Fields(contract.ending))
		}
		if words < 0 {
			words = 0
		}
	}
	r.recordLengthRepair(LengthRepairEvent{Kind: "stage", Outcome: "accepted", Words: words})
	if len(r.Steps) > 0 {
		r.Model = r.Steps[len(r.Steps)-1].Model
	}
	if r.ID != "" {
		if err := s.persist(ctx, *r); err != nil {
			return assembled, count, err
		}
	}
	return assembled, count, nil
}

func (s *Studio) novelStageFinish(ctx context.Context, r *Run, role, assembled string, contract novelContract) (string, bool, error) {
	if strings.TrimSpace(assembled) == "" {
		return "", false, nil
	}
	// Enforce the CLI transport delimiter when the prose is complete and the
	// rest of the contract already holds. This is transport metadata, not a
	// replacement for any validator.
	assembled = novelStageEnsureTransport(assembled, contract)
	assembled = s.novelStageRepairClosing(ctx, r, role, assembled, contract)
	assembled = novelStageEnsureTransport(assembled, contract)
	r.Model = r.Steps[len(r.Steps)-1].Model
	return assembled, true, nil
}

func novelStageEnsureTransport(assembled string, contract novelContract) string {
	if contract.delimiter == "" || strings.Contains(assembled, "[[END ") {
		return assembled
	}
	if candidate, ok := novelEnsureTransport(assembled, contract); ok {
		return candidate
	}
	return assembled
}

func (s *Studio) novelStageRepairClosing(ctx context.Context, r *Run, role, assembled string, contract novelContract) string {
	if contract.ok(assembled) || contract.ending == "" {
		return assembled
	}
	if candidate, changed, err := s.repairNovelClosing(ctx, r, writingPrompt{role: role}, assembled, contract); err == nil && changed {
		return candidate
	}
	return assembled
}

// novelCompleteFinalBody places the program-owned closing line (and transport
// delimiter) after a complete lead-in written by the model. Callers must only
// use it after validating that the lead-in ends on a complete, quote-balanced
// sentence.
func novelCompleteFinalBody(body string, contract novelContract) string {
	text := strings.TrimSpace(body)
	if text == "" {
		return ""
	}
	if contract.ending != "" {
		text += "\n\n" + contract.ending
	}
	if contract.delimiter != "" {
		text += "\n" + contract.delimiter
	}
	return text
}

// novelCompleteFinalTail preserves a complete lead-in after retries only when
// it satisfies the same boundary, repetition and contract protections as a
// normal final beat. It never appends the closing line after open prose.
func novelCompleteFinalTail(raw, assembled string, contract novelContract) (string, bool) {
	body, reason := normalizeNovelBeat(raw, contract, true)
	if reason != "" {
		return "", false
	}
	trimmed := strings.TrimSpace(body)
	if len(strings.Fields(trimmed)) < 40 || !novelEndsWithPunctuation(trimmed) || !novelQuotesBalanced(trimmed) {
		return "", false
	}
	if contract.ending != "" && strings.Contains(trimmed, contract.ending) {
		return "", false
	}
	if novelTextRepeats(assembled, trimmed) {
		return "", false
	}
	completed := novelCompleteFinalBody(trimmed, contract)
	if !contract.ok(spliceNovelAddition(assembled, completed, "")) {
		return "", false
	}
	return completed, true
}
