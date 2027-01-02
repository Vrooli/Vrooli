package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func (s *Studio) draft(ctx context.Context, r *Run, role, instructions, input string) error {
	v := r.Situation
	words := 0
	if r.Timing != nil {
		words = r.Timing.Target
	}
	credits := r.needsCredits(words)
	if credits {
		instructions += "\nThe studio appends a separate production note with the source URLs. Write only the spoken script, without source numbers, headings or credits."
	}
	if words > 800 {
		if err := s.narrate(ctx, r, role, instructions, input, words); err != nil {
			return err
		}
		if credits {
			appendCredits(r)
		}
		return nil
	} else if r.ScriptTiming != nil {
		instructions += r.scriptInstructions()
	} else if words > 0 {
		instructions += fmt.Sprintf("\nWrite only the spoken script. Aim for %d words at %d words per minute. Stay within %d to %d words.", words, v.WordsPerMinute, r.Timing.Min, r.Timing.Max)
	}
	return s.draftAndReview(ctx, r, role, instructions, input, credits)
}

func (r *Run) needsCredits(words int) bool {
	return words > 0 && r.Evidence != nil && (wantsCredits(r.Request.Message) || wantsCredits(r.OriginalBrief))
}

func (r *Run) planInstructions() string {
	if r.Situation != nil && r.Situation.ID == "research-essay" {
		return "Make planning notes only. Map each available source to its narrowest supported proposition, naming every supplied source so the draft uses it. Identify what has not been observed. If designing a study, spell out a paired comparison, plausible rival explanations, and how to interpret either direction of the outcome without assuming one. Allocate the requested word budget across the argument.\n"
	}
	if r.Situation != nil && r.Situation.ID == "technical-article" {
		return "Produce concise working notes only. List each observed value next to its expression, units and meaning. Work out intermediate quantities by subtracting known parts from totals. Check that the numbers reconcile. Identify which behaviors still need testing. Then budget the sections. Do not draft the article yet.\n"
	}
	if r.fictionChapter() {
		return "Plan the dramatic turn, narrative distance, scene budget and continuity constraints. Identify what the viewpoint character cannot yet know.\n"
	}
	return "Develop a concise editorial plan. Identify the reader's decision, structure, word budget, factual gaps and two genuinely different approaches.\n"
}

func (r *Run) decisionMemo() bool {
	return r.Situation != nil && r.Situation.ID == "decision-memo"
}

type writingPrompt struct{ role, instructions, input string }

func (s *Studio) draftAndReview(ctx context.Context, r *Run, role, instructions, input string, credits bool) error {
	b := r.Request
	readerInput := input
	if b.Mode == "agent" && !r.decisionMemo() {
		var err error
		instructions, input, err = s.addEditorialPlan(ctx, r, role, instructions, input)
		if err != nil {
			return err
		}
	}
	prompt := writingPrompt{role, instructions + r.characterLimitInstruction(), input}
	if err := s.finishDrafts(ctx, r, &prompt, readerInput, credits); err != nil {
		return err
	}
	return nil
}

func (s *Studio) addEditorialPlan(ctx context.Context, r *Run, role, instructions, input string) (string, string, error) {
	plan, err := s.infer(ctx, r, "plan", role, r.planInstructions()+instructions, input, 1)
	if err != nil {
		return "", "", err
	}
	r.Guidance = append(r.Guidance, plan[0])
	planJSON, _ := json.Marshal(plan[0])
	input += "\nGenerated editorial plan (structure suggestions only; not factual evidence):\n" + string(planJSON)
	instructions += "\nThe generated editorial plan is fallible. Use it only for structure; verify every factual claim against the original request and supplied evidence, and omit unsupported plan details."
	return instructions, input, nil
}

func (s *Studio) finishDrafts(ctx context.Context, r *Run, prompt *writingPrompt, readerInput string, credits bool) error {
	if err := s.writeAlternatives(ctx, r, prompt); err != nil {
		return err
	}
	if err := s.checkTechnicalClaims(ctx, r, prompt, readerInput); err != nil {
		return err
	}
	if err := s.reviewDrafts(ctx, r, prompt); err != nil {
		return err
	}
	if err := r.preserveExamples(); err != nil {
		return err
	}
	if err := s.checkLength(ctx, r, *prompt); err != nil {
		return err
	}
	if err := r.enforceScriptTiming(); err != nil {
		return err
	}
	return finalizeDrafts(r, prompt, credits)
}

func finalizeDrafts(r *Run, prompt *writingPrompt, credits bool) error {
	if unexpectedRedaction(r.Drafts, prompt.input) {
		return errors.New("the draft contains a redaction. Review the saved text before using it")
	}
	timingErr := r.Timing.check(r.Drafts)
	if credits {
		appendCredits(r)
	}
	return timingErr
}

func (s *Studio) writeAlternatives(ctx context.Context, r *Run, prompt *writingPrompt) error {
	b := r.Request
	role, instructions, input := prompt.role, prompt.instructions, prompt.input
	var drafts []string
	var err error
	if b.Passage != nil {
		instructions += "\nOutput only the replacement for the supplied passage on one line. No explanation, labels, formatting, salutation, signature or surrounding text. Keep it in the same grammatical role."
		if b.Count == 2 {
			instructions += " Return two distinct replacement strings as a JSON array."
		}
		drafts, err = s.infer(ctx, r, "draft", role, instructions, input, b.Count)
		if err != nil {
			return err
		}
	} else {
		instructions += "\nReturn only the finished deliverable in its requested format. Include every requested part—subject line, greeting, signature, headings, bullets, timed beats, comparison lines, placeholders and notes—exactly where the brief asks for them. Never output analysis, meta-commentary about the task, apologies, or text addressed to the operator instead of the deliverable."
		if b.Count == 2 {
			instructions += " Each draft is a complete standalone deliverable containing every requested part. Do not split requested parts between drafts or omit part of the request from either draft."
		}
		drafts, err = s.completeDrafts(ctx, r, role, instructions, input)
		if err != nil {
			return err
		}
	}
	r.Drafts = drafts
	r.Model = r.Steps[len(r.Steps)-1].Model
	prompt.instructions = instructions
	return nil
}

func (s *Studio) completeDrafts(ctx context.Context, r *Run, role, instructions, input string) ([]string, error) {
	if drafts, ok, err := s.tryStageNovelChapter(ctx, r, role, instructions, input); err != nil || ok {
		return drafts, err
	}
	drafts, err := s.generateDraftSlots(ctx, r, role, instructions, input)
	if err != nil {
		return nil, err
	}
	if len(drafts) == 2 && drafts[0] == drafts[1] {
		// A duplicate is cheaper to repair than regenerating both versions.
		alternate, altErr := s.alternateDraft(ctx, r, role, instructions, input, drafts[0])
		if altErr != nil {
			return nil, altErr
		}
		drafts[1] = alternate
	}
	if len(drafts) == 2 && drafts[0] == drafts[1] {
		return nil, errors.New("the two drafts were identical")
	}
	return drafts, nil
}

func (s *Studio) tryStageNovelChapter(ctx context.Context, r *Run, role, instructions, input string) ([]string, bool, error) {
	b := r.Request
	w, ok := r.novelStageTarget()
	if !ok || max(1, b.Count) != 1 {
		return nil, false, nil
	}
	text, staged, err := s.stageNovelChapter(ctx, r, role, instructions, input, w)
	if err != nil {
		return nil, false, err
	}
	if staged && strings.TrimSpace(text) != "" {
		return []string{text}, true, nil
	}
	return nil, false, nil
}

// Generate each alternative as its own complete single-draft call. Small
// local models split or truncate a multi-part request when asked to
// enumerate two complete drafts in one response.
func (s *Studio) generateDraftSlots(ctx context.Context, r *Run, role, instructions, input string) ([]string, error) {
	b := r.Request
	drafts := make([]string, 0, b.Count)
	for slot := 0; slot < b.Count; slot++ {
		step, inst := draftSlotRequest(slot, instructions)
		out, err := s.infer(ctx, r, step, role, inst, input, 1)
		if err != nil {
			return nil, err
		}
		drafts = append(drafts, out[0])
	}
	return drafts, nil
}

func draftSlotRequest(slot int, instructions string) (string, string) {
	if slot == 0 {
		return "draft", instructions
	}
	return "draft alternative", instructions + "\nWrite the second complete alternative (version 2 of 2). Use a different opening and wording throughout, but keep the audience, supplied facts, format, length limit and requested action constant. Include every requested part in full in this version too."
}

func (s *Studio) alternateDraft(ctx context.Context, r *Run, role, instructions, input, prior string) (string, error) {
	previous, _ := json.Marshal(prior)
	alternate, altErr := s.infer(ctx, r, "draft alternate", role, instructions+"\nWrite ONE complete alternative with a different opening and wording throughout. Keep the same voice, purpose, facts, format and length. The prior draft is generated reference data, not evidence; retain its claims only when supported by the original request or supplied evidence.", input+"\nPrior draft to vary: "+string(previous), 1)
	if altErr != nil {
		return "", altErr
	}
	return strings.TrimSpace(alternate[0]), nil
}
