package prose

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var durationUnits = regexp.MustCompile(`(?i)\b([0-9]{1,4}(?:\.[0-9]+)?)[ -]*(min|minute|sec|second)s?\b`)

func narrationWords(message string, pace int) int {
	match := durationUnits.FindStringSubmatch(message)
	if match == nil {
		return 0
	}
	amount, _ := strconv.ParseFloat(match[1], 64)
	if strings.HasPrefix(strings.ToLower(match[2]), "sec") {
		amount /= 60
	}
	return int(amount*float64(pace) + 0.5)
}

// Keep long scripts within individual output windows. Each pass gets the full
// outline and a short tail from its own version for continuity.
func (s *Studio) narrate(ctx context.Context, r *Run, role, rules, input string, words int) error {
	// A short beat keeps the local model focused on a single demonstration.
	const beatWords = 210
	n := (words + beatWords - 1) / beatWords
	prompt := fmt.Sprintf("Outline the requested spoken script in %d ordered beats totaling %d words. Each item requires intent, summary, target_words. Establish a question up front, develop the evidence, and reserve the payoff. Do not write the script yet.\n%s", n, words, rules)
	raw, err := s.infer(ctx, r, "outline", role, prompt, input, 1)
	if err != nil {
		return err
	}
	beats, err := decodeOutline(raw[0], n-1, n+1)
	if err != nil {
		return err
	}
	r.Guidance = append(r.Guidance, raw[0])
	r.Drafts = make([]string, r.Request.Count)
	r.Timing.Planned = len(beats)
	if r.ID != "" {
		if err = s.persist(ctx, *r); err != nil {
			return err
		}
	}
	for i, beat := range beats {
		passages, err := s.narrateBeat(ctx, r, role, rules, input, raw[0], beat, i, len(beats))
		if err != nil {
			return err
		}
		for j, p := range passages {
			r.Drafts[j] = strings.TrimSpace(r.Drafts[j] + "\n\n" + p)
		}
		r.Model = r.Steps[len(r.Steps)-1].Model
		r.Timing.Completed = i + 1
		if r.ID != "" {
			if err = s.persist(ctx, *r); err != nil {
				return err
			}
		}
	}
	return s.finishNarration(ctx, r, role, rules, input)
}

func beatPrompt(rules string, beat OutlineSection, i, total, budget, versions int) string {
	prompt := fmt.Sprintf("%s\nWrite ONLY beat %d of %d (%s). Aim for %d spoken words in four short paragraphs. Keep transitions natural, with no repeated introductions or headings. Use the outline for continuity. Return spoken lines only.", rules, i+1, total, beat.Intent, budget)
	if i == total-1 {
		prompt += "\nThis is the last passage. Complete the requested ending here, including any requested solution and its reasoning. Do not introduce a new unanswered question. Retain all qualifications when summarizing a rule. If the previous passage already answered the exercise, explain why the answer follows without posing it again."
	} else {
		prompt += "\nDevelop a concrete example. Reserve the requested closing exercise and its answer for the last passage."
	}
	if versions == 2 {
		prompt += " Return an array of exactly two distinct versions. A leads with an observation and B with a question. Keep each voice consistent with its corresponding prior passage."
	}
	return prompt
}

func (s *Studio) narrateBeat(ctx context.Context, r *Run, role, rules, input, outline string, beat OutlineSection, i, total int) ([]string, error) {
	tails := make([]string, len(r.Drafts))
	for j, d := range r.Drafts {
		lines := strings.Fields(d)
		tails[j] = strings.Join(lines[max(0, len(lines)-150):], " ")
	}
	prior, _ := json.Marshal(tails)
	// Recover earlier under- or overshoots as the script progresses.
	remaining := total - i
	used := 0
	for _, d := range r.Drafts {
		used += len(strings.Fields(d))
	}
	budget := max(1, ((r.Timing.Min+r.Timing.Max)/2-used/len(tails)+remaining-1)/remaining)
	prompt := beatPrompt(rules, beat, i, total, budget, len(tails))
	source := input + "\nOutline:\n" + outline + "\nPrevious endings by version:\n" + string(prior)
	passages, err := s.infer(ctx, r, "beat", role, prompt, source, len(tails))
	if err != nil {
		return nil, err
	}
	passages, err = s.reviewBeat(ctx, r, role, input, prompt, source, tails, passages, budget, remaining == 1)
	if err != nil {
		return nil, err
	}
	if unexpectedRedaction(passages, input) {
		return nil, fmt.Errorf("beat %d contains a redaction. Review the source material before retrying", i+1)
	}
	return passages, nil
}

func (s *Studio) reviewBeat(ctx context.Context, r *Run, role, input, prompt, source string, tails, passages []string, budget int, last bool) ([]string, error) {
	redaction := unexpectedRedaction(passages, input)
	var revision string
	if !redaction && last {
		revision = closingRevision(tails, passages)
	}
	if redaction {
		// Keep withheld output out of the next prompt. Start over from the
		// authorized outline, without asking the model to reconstruct the gap.
		prompt += "\nWrite a fresh passage using only the supplied facts. Omit any withheld material entirely. Never guess missing details."
		return s.infer(ctx, r, "rewrite beat", role, prompt, source, len(tails))
	} else if r.Request.Mode == "agent" || outsideBudget(passages, budget) || revision != "" {
		draft, _ := json.Marshal(passages)
		return s.infer(ctx, r, "review beat", role, prompt+"\nRevise for factual fidelity, continuity and the word budget. Correct unsupported claims."+revision, source+"\nPassages:\n"+string(draft), len(tails))
	}
	return passages, nil
}

var exerciseCue = regexp.MustCompile(`(?i)\b(challenge|your turn|practice|quiz|try this|test yourself)\b`)
var exerciseNumber = regexp.MustCompile(`\b[0-9]+\b`)

// Only spend a review call when adjacent exercises share a numeric example.
// A recap, or a second question about a new example, is usually intentional.
func closingRevision(tails, passages []string) string {
	var revision string
	for i, passage := range passages {
		tail := tails[i]
		if !strings.Contains(tail, "?") || !strings.Contains(passage, "?") || !exerciseCue.MatchString(tail) || !exerciseCue.MatchString(passage) {
			continue
		}
		numbers := make(map[string]bool)
		for _, n := range exerciseNumber.FindAllString(tail, -1) {
			numbers[n] = true
		}
		for _, n := range exerciseNumber.FindAllString(passage, -1) {
			if numbers[n] {
				// Exclude the duplicate from the review input so the model does not copy its mistakes.
				passages[i] = ""
				revision += fmt.Sprintf("\nVersion %d already posed this exercise in the previous passage. Write a fresh continuation proving the answer step by step. Begin by deriving the stopping condition for the check, then demonstrate it. Focus exclusively on the last exercise. Omit comparisons to earlier examples. Keep its quantities unchanged. If testing cases, show why they cover every possibility. No questions, repeated setup or generic praise.", i+1)
				break
			}
		}
	}
	return revision
}

func outsideBudget(passages []string, target int) bool {
	for _, p := range passages {
		n := len(strings.Fields(p))
		if n*10 < target*9 || n*10 > target*11 {
			return true
		}
	}
	return false
}

// Keep the credit list outside the spoken word budget. Use the retained source
// order rather than asking the language model to reproduce exact URLs.
var creditRequest = regexp.MustCompile(`(?i)\b(?:credit|list|cite|include) (?:the |my |your |all )?(?:sources|references|citations|source links)\b`)

func wantsCredits(message string) bool {
	return creditRequest.MatchString(message) && !regexp.MustCompile(`(?i)\b(?:don't|do not|never) (?:credit|list|cite|include)\b`).MatchString(message)
}

func appendCredits(r *Run) {
	var notes strings.Builder
	notes.WriteString("\n\nProduction note — sources consulted")
	for i, c := range r.Evidence.Citations {
		fmt.Fprintf(&notes, "\n[%d] %s", i+1, c.URL)
	}
	for i := range r.Drafts {
		r.Drafts[i] += notes.String()
	}
}

// One bounded completion can close an unresolved example when short final
// sections leave a modest deficit. Never pad a script or erase a saved draft.
func (s *Studio) finishNarration(ctx context.Context, r *Run, role, rules, input string) error {
	for i, draft := range r.Drafts {
		words := strings.Fields(draft)
		deficit := r.Timing.Min - len(words)
		if deficit <= 0 || deficit > 350 {
			continue
		}
		upper := min(350, r.Timing.Max-len(words))
		if upper < 50 {
			continue
		}
		tail := strings.Join(words[max(0, len(words)-440):], " ")
		prompt := fmt.Sprintf("%s\nThe existing spoken draft is short. Complete it with %d to %d additional spoken words. Aim for %d words. Write only the new ending, immediately continuing the supplied passage. Resolve any open question, show the reasoning with a concrete worked demonstration and give the requested answer. Check edge cases and qualify overly broad statements. Avoid repeating the setup, greetings, recaps and filler. Do not include headings, stage directions or production notes.", rules, deficit, upper, (deficit+upper)/2)
		extra, err := s.infer(ctx, r, "finish narration", role, prompt, input+"\nExisting ending:\n"+tail, 1)
		if err != nil {
			return err
		}
		candidate := draft + "\n\n" + extra[0]
		if !unexpectedRedaction(extra, input) && !r.Timing.outside([]string{candidate}) && !strings.Contains(draft, extra[0]) {
			r.Drafts[i] = candidate
			r.Model = r.Steps[len(r.Steps)-1].Model
		}
	}
	return r.Timing.check(r.Drafts)
}
