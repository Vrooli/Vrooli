package prose

import (
	"context"
	"strings"
)

func (s *Studio) stageNovelChapter(ctx context.Context, r *Run, role, instructions, input string, w wordRange) (string, bool, error) {
	contract := r.novelContract()
	plan := buildNovelStagePlan(r, w, contract)
	if len(plan.beats) == 0 {
		return "", false, nil
	}
	endingWords := len(strings.Fields(contract.ending))
	assembled := ""
	count := 0
	r.LengthRepairStage(len(plan.beats))
	for _, beat := range plan.beats {
		if err := ctx.Err(); err != nil {
			return "", true, err
		}
		// Compute the anchors that are still missing from the chapter. Earlier
		// beats carry anchors named by their action; the final beat must carry
		// every term still absent.
		missing := novelMissingAnchors(assembled, contract.anchors)
		required := novelStageBeatRequired(beat, missing)
		remainingBeats := len(plan.beats) - beat.index
		low, high := novelStageBeatRange(w, count, remainingBeats, endingWords, beat.final)
		accepted, err := novelStageAcceptBeat(ctx, s, r, role, contract, plan, beat, input, assembled, count, low, high, required)
		if err != nil {
			return "", true, err
		}
		if accepted == "" {
			// A failed opening beat has nothing to preserve; let the original
			// complete-draft path try once as a fallback. Later failures keep
			// the already accepted prose so it is never discarded.
			if strings.TrimSpace(assembled) == "" {
				return "", false, nil
			}
			continue
		}
		assembled, count, err = novelStageCommitBeat(ctx, s, r, assembled, strings.TrimSpace(accepted), contract, beat.final)
		if err != nil {
			return "", true, err
		}
	}
	return s.novelStageFinish(ctx, r, role, assembled, contract)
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

func novelStageAcceptBeat(ctx context.Context, s *Studio, r *Run, role string, contract novelContract, plan novelStagePlan, beat novelStageBeat, input, assembled string, count, low, high int, required []string) (string, error) {
	feedback := ""
	for attempt := 0; attempt < 3; attempt++ {
		body, reason, raw, err := novelStageAttemptBeat(ctx, s, r, role, contract, plan, beat, input, assembled, count, low, high, required, feedback)
		if err != nil {
			return "", err
		}
		if reason == "" {
			return body, nil
		}
		r.recordLengthRepair(LengthRepairEvent{Kind: "stage", Outcome: "rejected", Reason: reason, Words: len(strings.Fields(raw))})
		feedback = reason
	}
	return "", nil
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
