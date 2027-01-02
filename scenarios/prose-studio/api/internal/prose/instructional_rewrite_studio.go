package prose

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"prose-studio/internal/models"
)

func (s *Studio) reviewInstructionalEdits(ctx context.Context, r *Run, changes []rewriteSentenceChange) (map[string]bool, []rewriteEditRejection, string, error) {
	if len(changes) == 0 {
		return map[string]bool{}, nil, "", nil
	}
	query := formatInstructionalEditorialQuery(changes)
	value, err := s.instructionalGatewayCall(ctx, r, "editorial check", "editorial check", instructionalEditorialInstruction, query, instructionalEditorialSchema)
	if err != nil {
		return nil, nil, "", err
	}
	accepted, rejections, err := decodeInstructionalEditorial(value, changes)
	if err != nil {
		return nil, nil, err.Error(), nil
	}
	return accepted, rejections, "", nil
}

func instructionalHasLikelyObstacle(candidates []rewriteSentence) bool {
	for _, candidate := range candidates {
		if strings.Contains(candidate.Text, ";") {
			return true
		}
		if len(rewriteWord.FindAllString(candidate.Text, -1)) >= 16 {
			return true
		}
	}
	return false
}

func instructionalNoChangeError(reason string) error {
	message := "no change was proposed because the passage already reads clearly"
	if reason != "" {
		message += " (" + reason + ")"
	}
	return errors.New(message + "; the original draft is unchanged. Name a specific paragraph or sentence for a focused edit, or use the general rewrite route for a different style")
}

func (s *Studio) constrainedRewrite(ctx context.Context, r *Run) error {
	source := r.Request.Draft
	if strings.TrimSpace(source) == "" {
		return errors.New("enter draft text before requesting an instructional rewrite")
	}
	count := max(1, r.Request.Count)
	drafts := make([]string, 0, count)
	for version := 0; version < count; version++ {
		draft, failure, err := s.rewriteInstructionalCandidate(ctx, r, source, version, drafts)
		if err != nil {
			return err
		}
		if failure != "" {
			return fmt.Errorf("the instructional rewrite could not be accepted without a material change: %s. No proposal was saved; the original draft is unchanged", failure)
		}
		drafts = append(drafts, draft)
	}
	if len(drafts) == 2 && drafts[0] == drafts[1] {
		return errors.New("the instructional rewrite returned the same proposal twice")
	}
	r.Drafts = drafts
	r.Model = r.Steps[len(r.Steps)-1].Model
	return nil
}

func rewriteContainsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

func instructionalFailureGuidance(lastFailure, previousText string) string {
	guidance := "\nYour previous attempt was rejected by the deterministic check or independent semantic editorial check: " + lastFailure +
		". Correct the rejected sentence(s) by preserving every label, placeholder, number, qualifier, hedge and grammatical subject-action relationship exactly, using shorter plain concrete wording, active voice and no added purpose, spin or padding; omit an edit rather than forcing a change. Name the concrete reader obstacle first and make the edit resolve it; splitting a long sentence into shorter sentences on the same line is allowed when it adds no facts or filler. Previous attempt:\n" + previousText
	lowerFailure := strings.ToLower(lastFailure)
	if rewriteContainsAny(lowerFailure, "no sentence edits", "unchanged", "named reader obstacles", "no change") {
		guidance += "\nYou returned no usable edit. Do not repeat an unchanged sentence. Either rewrite a rejected sentence with changed wording and structure or choose another sentence with a clear concrete obstacle, especially a long sentence with several clauses, and propose a substantive edit that fixes it. When a long sentence joins two requirements with and, split it by ending the first sentence after the first requirement and starting the second with the original verb and a short pronoun subject; keep every descriptive adjective and content word exact. Do not return an empty edits array or an unchanged sentence unless every supplied sentence is genuinely already clear."
	}
	if rewriteContainsAny(lowerFailure, "qualification", "qualifier", "modal") {
		guidance += "\nKeep every qualifier, modal and quantifier from the source exactly; do not delete or swap words such as can, may, must, could, should, would, also, still, only, any, all, every or none. If the source uses can, the edit must still use can."
	}
	if rewriteContainsAny(lowerFailure, "placeholder", "protected items") {
		guidance += "\nKeep every @@P placeholder in the same position and order as it appears in the supplied sentence; do not move or reorder placeholders."
	}
	return guidance
}

func instructionalRewriteInstructionText(lastFailure, previousText string, version int, previousDrafts []string) string {
	instruction := instructionalRewriteInstruction
	if lastFailure != "" {
		instruction += instructionalFailureGuidance(lastFailure, previousText)
	}
	if version > 0 {
		instruction += "\nWrite a different natural phrasing from any earlier accepted proposal while keeping every protected item and fact exact."
		if len(previousDrafts) > 0 {
			instruction += "\nEarlier accepted proposal(s):\n" + strings.Join(previousDrafts, "\n---\n")
		}
	}
	return instruction
}

func instructionalNoChangeRetry(attempt int, candidates []rewriteSentence) (bool, string) {
	if attempt < instructionalRewriteAttempts && instructionalHasLikelyObstacle(candidates) {
		return true, "no change was proposed for a passage containing long or multi-clause sentences"
	}
	return false, ""
}

func instructionalBlockingRejections(rejections []rewriteEditRejection) []rewriteEditRejection {
	var blocking []rewriteEditRejection
	for _, rejection := range rejections {
		if rejection.Reason != "edited sentence was unchanged" {
			blocking = append(blocking, rejection)
		}
	}
	return blocking
}

func acceptedInstructionalChanges(changes []rewriteSentenceChange, accepted map[string]bool) []rewriteSentenceChange {
	kept := make([]rewriteSentenceChange, 0, len(changes))
	for _, ch := range changes {
		if accepted[ch.candidate.ID] {
			kept = append(kept, ch)
		}
	}
	return kept
}

func instructionalEmptyKeptReason(rejections []rewriteEditRejection) string {
	if reason := formatRewriteRejections(rejections); reason != "" {
		return reason
	}
	return "semantic editorial check rejected every proposed edit"
}

func (s *Studio) evaluateInstructionalAttempt(ctx context.Context, r *Run, source string, candidates []rewriteSentence, edits []rewriteEdit, canRetry bool) (string, string, bool, error) {
	_, changes, rejections, failure := applyInstructionalEditsChecked(source, candidates, edits)
	if failure != "" {
		return "", failure, true, nil
	}
	if blocking := instructionalBlockingRejections(rejections); len(blocking) > 0 && canRetry {
		return "", formatRewriteRejections(blocking), true, nil
	}
	accepted, reviewRejections, reviewFailure, err := s.reviewInstructionalEdits(ctx, r, changes)
	if err != nil {
		return "", "", false, err
	}
	if reviewFailure != "" {
		return "", reviewFailure, canRetry, nil
	}
	allRejections := append(append([]rewriteEditRejection{}, rejections...), reviewRejections...)
	kept := acceptedInstructionalChanges(changes, accepted)
	if len(kept) == 0 {
		return "", instructionalEmptyKeptReason(allRejections), canRetry, nil
	}
	finalOutput, assembleFailure := assembleInstructionalEdits(source, kept, allRejections)
	if assembleFailure != "" {
		return "", assembleFailure, canRetry, nil
	}
	if len(allRejections) > 0 && canRetry {
		return "", formatRewriteRejections(allRejections), true, nil
	}
	return finalOutput, "", false, nil
}

func (s *Studio) rewriteInstructionalCandidate(ctx context.Context, r *Run, source string, version int, previousDrafts []string) (string, string, error) {
	candidates := instructionalEditCandidates(source)
	if len(candidates) == 0 {
		return "", "no sentence could be safely edited without changing protected labels, numbers, dates, code or privacy statements", nil
	}
	query := formatInstructionalEditsQuery(candidates)
	var previousText, lastFailure string
	for attempt := 1; attempt <= instructionalRewriteAttempts; attempt++ {
		instruction := instructionalRewriteInstructionText(lastFailure, previousText, version, previousDrafts)
		value, err := s.inferInstructionalRewrite(ctx, r, instruction, query, attempt)
		if err != nil {
			return "", "", err
		}
		previousText = value
		edits, noChangeReason, err := decodeInstructionalEditsDetailed(value)
		if errors.Is(err, errInstructionalNoChange) {
			if retry, reason := instructionalNoChangeRetry(attempt, candidates); retry {
				lastFailure = reason
				continue
			}
			return "", "", instructionalNoChangeError(noChangeReason)
		}
		if err != nil {
			lastFailure = err.Error()
			continue
		}
		output, failure, retry, err := s.evaluateInstructionalAttempt(ctx, r, source, candidates, edits, attempt < instructionalRewriteAttempts)
		if err != nil {
			return "", "", err
		}
		if retry {
			lastFailure = failure
			continue
		}
		return output, failure, nil
	}
	return "", lastFailure, nil
}

func (s *Studio) inferInstructionalRewrite(ctx context.Context, r *Run, instruction, source string, attempt int) (string, error) {
	name := "rewrite"
	if attempt > 1 {
		name = "rewrite correction"
	}
	return s.instructionalGatewayCall(ctx, r, name, "rewrite", instruction, source, instructionalRewriteSchema)
}

func instructionalGatewayRequest(r *Run, role, instruction, source, schema string) GatewayRequest {
	req := GatewayRequest{
		Query: source, Instruction: instruction, SchemaJSON: schema,
		K: 1, Strategy: samplerDirect, Role: role, Locality: "local_first",
		PrivacyClass: prosePrivacyClass, PrivacySource: prosePrivacySource,
	}
	if r.Request.LocalOnly || r.RecoveredFrom != "" || r.Request.Model == "write.cadence" {
		req.Locality = "local_only"
	}
	return req
}

func (s *Studio) resolveInstructionalPrivateVoice(ctx context.Context, r *Run, req *GatewayRequest, role *string) (models.PrivateVoice, error) {
	if r.PrivateVoice == nil {
		return models.PrivateVoice{}, nil
	}
	voice, err := models.VerifyBinding(ctx, s.service.db, *r.PrivateVoice)
	if err != nil {
		return models.PrivateVoice{}, err
	}
	req.Locality, req.Role, *role = "local_only", voice.Role, voice.Role
	return voice, nil
}

// instructionalGatewayCall shares the exact locality, privacy contract and
// private-writer binding between generation and independent editorial review.
func (s *Studio) instructionalGatewayCall(ctx context.Context, r *Run, stepName, label, instruction, source, schema string) (string, error) {
	role := r.Request.Model
	if role == "" {
		role = "write.default"
	}
	req := instructionalGatewayRequest(r, role, instruction, source, schema)
	verified, err := s.resolveInstructionalPrivateVoice(ctx, r, &req, &role)
	if err != nil {
		return "", err
	}
	candidates, err := s.service.gateway.Generate(ctx, req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", label, err)
	}
	if len(candidates) != 1 {
		return "", fmt.Errorf("%s returned %d of 1 requested results", label, len(candidates))
	}
	if verified.Job != "" {
		if err := s.checkPrivateWriter(ctx, r, verified, candidates); err != nil {
			return "", err
		}
	}
	c := candidates[0]
	r.Steps = append(r.Steps, WritingStep{Name: stepName, Role: role, Provider: c.Provider, Model: c.Model, PromptHash: generationPromptSHA256(req), InputTokens: c.InputTokens, OutputTokens: c.OutputTokens, CostMicros: c.CostMicros})
	return c.Text, nil
}
