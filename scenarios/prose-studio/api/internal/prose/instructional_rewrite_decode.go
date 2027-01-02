package prose

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

var errInstructionalNoChange = errors.New("no change proposed")

func rewriteReviewObstacles(review []rewriteReviewItem) (map[string]string, []string) {
	obstacles := map[string]string{}
	var obstacleIDs []string
	for _, item := range review {
		id := strings.TrimSpace(item.ID)
		obstacle := strings.Join(strings.Fields(item.Obstacle), " ")
		obstacles[id] = obstacle
		if obstacle != "" {
			obstacleIDs = append(obstacleIDs, id)
		}
	}
	return obstacles, obstacleIDs
}

func rewriteObstacleReviewError(obstacleIDs []string) string {
	if runes := []rune(strings.Join(obstacleIDs, ", ")); len(runes) > 120 {
		obstacleIDs = []string{string(runes[:120])}
	}
	return fmt.Sprintf("the review named reader obstacles for %s but proposed no edits", strings.Join(obstacleIDs, ", "))
}

func decodeInstructionalShapedResponse(trimmed string) ([]rewriteEdit, string, bool, error) {
	var shaped rewriteEditsResponse
	if err := json.Unmarshal([]byte(trimmed), &shaped); err != nil {
		return nil, "", false, err
	}
	edits := shaped.Edits
	noChangeReason := strings.Join(strings.Fields(shaped.NoChangeReason), " ")
	if shaped.Review == nil {
		return edits, noChangeReason, true, nil
	}
	reviewedObstacles, obstacleIDs := rewriteReviewObstacles(shaped.Review)
	for i := range edits {
		if strings.TrimSpace(edits[i].Obstacle) == "" {
			edits[i].Obstacle = reviewedObstacles[strings.TrimSpace(edits[i].ID)]
		}
	}
	if len(edits) == 0 && len(obstacleIDs) > 0 {
		return nil, "", true, errors.New(rewriteObstacleReviewError(obstacleIDs))
	}
	if len(edits) == 0 && noChangeReason == "" {
		noChangeReason = "the review found no concrete reader obstacle"
	}
	return edits, noChangeReason, true, nil
}

func decodeInstructionalEditsList(trimmed string) ([]rewriteEdit, error) {
	var list []rewriteEdit
	if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
		return list, nil
	}
	var keyed struct {
		Edits map[string]string `json:"edits"`
	}
	if err := json.Unmarshal([]byte(trimmed), &keyed); err != nil {
		return nil, errors.New("response did not contain an edits object")
	}
	var edits []rewriteEdit
	for id, text := range keyed.Edits {
		edits = append(edits, rewriteEdit{ID: id, Text: text})
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].ID < edits[j].ID })
	return edits, nil
}

func decodeInstructionalEditsDetailed(value string) ([]rewriteEdit, string, error) {
	trimmed := rewriteStripJSONFence(value)
	edits, noChangeReason, shaped, err := decodeInstructionalShapedResponse(trimmed)
	if err != nil && shaped {
		return nil, "", err
	}
	if !shaped {
		edits, err = decodeInstructionalEditsList(trimmed)
		if err != nil {
			return nil, "", err
		}
	}
	if len(edits) == 0 {
		if noChangeReason != "" {
			if runes := []rune(noChangeReason); len(runes) > 240 {
				noChangeReason = string(runes[:240])
			}
			return nil, noChangeReason, errInstructionalNoChange
		}
		return nil, "", errors.New("response contained no sentence edits")
	}
	if len(edits) > instructionalMaxEdits {
		return nil, "", fmt.Errorf("response edited too many sentences (maximum %d)", instructionalMaxEdits)
	}
	return edits, "", nil
}
func decodeInstructionalEdits(value string) ([]rewriteEdit, error) {
	edits, _, err := decodeInstructionalEditsDetailed(value)
	if errors.Is(err, errInstructionalNoChange) {
		return nil, errors.New("response contained no sentence edits")
	}
	return edits, err
}

type rewriteEditorialVerdict struct {
	ID      string `json:"id"`
	Accept  bool   `json:"accept"`
	Benefit string `json:"benefit"`
	Reason  string `json:"reason"`
}

type rewriteEditorialResponse struct {
	Edits []rewriteEditorialVerdict `json:"edits"`
}

var rewriteGenericBenefitWords = map[string]bool{
	"a": true, "an": true, "the": true, "this": true, "that": true, "these": true, "those": true,
	"it": true, "its": true, "and": true, "or": true, "for": true, "of": true, "is": true,
	"are": true, "was": true, "were": true, "be": true, "being": true, "been": true, "by": true,
	"with": true, "in": true, "on": true, "from": true, "as": true, "to": true, "can": true,
	"will": true, "more": true, "less": true, "most": true, "better": true, "good": true,
	"great": true, "clear": true, "clearer": true, "clearly": true, "clarity": true,
	"natural": true, "naturally": true, "improve": true, "improves": true, "improved": true,
	"improving": true, "improvement": true, "flow": true, "flows": true, "flowing": true,
	"concise": true, "concisely": true, "tight": true, "tighter": true, "tighten": true,
	"tightens": true, "tightening": true, "direct": true, "directly": true, "simple": true,
	"simpler": true, "simply": true, "simplify": true, "simplifies": true, "smooth": true,
	"smoother": true, "smoothly": true, "clean": true, "cleaner": true, "cleanly": true,
	"polish": true, "polished": true, "professional": true, "professionally": true,
	"effective": true, "effectively": true, "engaging": true, "engagingly": true, "quality": true,
	"style": true, "stylistic": true, "strong": true, "stronger": true, "nice": true,
	"elegant": true, "elegantly": true, "readable": true, "readability": true, "wordy": true,
	"wordiness": true, "word": true, "words": true, "wording": true, "phrase": true,
	"phrases": true, "phrasing": true, "sentence": true, "sentences": true, "instruction": true,
	"instructions": true, "text": true, "prose": true, "writing": true, "reader": true,
	"readers": true, "reads": true, "read": true, "reading": true, "sounds": true,
	"sound": true, "looks": true, "look": true, "feels": true, "feel": true, "makes": true,
	"make": true, "made": true, "uses": true, "use": true, "using": true, "keeps": true,
	"keep": true, "keeping": true, "gives": true, "give": true, "giving": true, "removes": true,
	"remove": true, "removing": true, "cuts": true, "cut": true, "cutting": true, "reduces": true,
	"reduce": true, "reducing": true, "avoids": true, "avoid": true, "avoiding": true,
	"shortens": true, "shorten": true, "shortening": true, "shorter": true, "short": true,
	"adds": true, "add": true, "adding": true, "still": true, "very": true, "just": true,
	"overall": true, "much": true, "than": true, "which": true, "while": true, "without": true,
	"into": true, "through": true, "also": true, "ease": true, "easier": true, "easily": true,
	"needs": true, "need": true, "needed": true, "preserves": true, "preserve": true,
	"preserving": true, "maintains": true, "maintain": true, "retains": true, "retain": true,
	"meaning": true, "original": true, "same": true, "part": true, "parts": true,
}

func rewriteStripJSONFence(value string) string {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	return strings.TrimSpace(trimmed)
}

func rewriteEditorialReason(value, fallback string, sources ...string) string {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" || strings.Contains(value, "@@P") {
		return fallback
	}
	lower := strings.ToLower(value)
	for _, source := range sources {
		source = strings.ToLower(strings.Join(strings.Fields(source), " "))
		if len(source) > 12 && strings.Contains(lower, source) {
			return fallback
		}
	}
	runes := []rune(value)
	if len(runes) > 240 {
		return string(runes[:240])
	}
	return value
}

func rewriteEditorialBenefitSpecific(benefit string) bool {
	words := rewriteWord.FindAllString(strings.ToLower(benefit), -1)
	if len(words) < 2 {
		return false
	}
	for _, word := range words {
		if !rewriteGenericBenefitWords[word] {
			return true
		}
	}
	return false
}

func formatInstructionalEditorialQuery(changes []rewriteSentenceChange) string {
	var b strings.Builder
	b.WriteString("Sentences for independent editorial review:\n")
	for _, ch := range changes {
		fmt.Fprintf(&b, "[%s]\n", ch.candidate.ID)
		if ch.obstacle != "" {
			fmt.Fprintf(&b, "Obstacle: %s\n", ch.obstacle)
		}
		fmt.Fprintf(&b, "Original: %s\nEdited: %s\n", ch.candidate.Masked, ch.maskedEdit)
	}
	return strings.TrimRight(b.String(), "\n")
}

func decodeInstructionalEditorialVerdicts(trimmed string) ([]rewriteEditorialVerdict, error) {
	var shaped rewriteEditorialResponse
	if err := json.Unmarshal([]byte(trimmed), &shaped); err == nil {
		return shaped.Edits, nil
	}
	var list []rewriteEditorialVerdict
	if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
		return nil, errors.New("editorial check response did not contain an edits object")
	}
	return list, nil
}

func applyInstructionalEditorialAccept(verdict rewriteEditorialVerdict, id string, accepted map[string]bool, rejections []rewriteEditRejection) (map[string]bool, []rewriteEditRejection) {
	if !rewriteEditorialBenefitSpecific(verdict.Benefit) {
		return accepted, append(rejections, rewriteEditRejection{ID: id, Reason: "semantic editorial check found no specific benefit to the reader"})
	}
	accepted[id] = true
	return accepted, rejections
}

func instructionalEditorialRejectionReason(verdict rewriteEditorialVerdict, ch rewriteSentenceChange) string {
	reason := rewriteEditorialReason(verdict.Reason, "semantic editorial check found a meaning or clarity problem; when in doubt, reject", ch.candidate.Masked, ch.maskedEdit, ch.candidate.Text, ch.text)
	if !strings.HasPrefix(strings.ToLower(reason), "semantic editorial check") {
		reason = "semantic editorial check: " + reason
	}
	return reason
}

func applyInstructionalEditorialVerdicts(verdicts []rewriteEditorialVerdict, changes []rewriteSentenceChange) (map[string]bool, []rewriteEditRejection, error) {
	expected := make(map[string]bool, len(changes))
	byID := make(map[string]rewriteSentenceChange, len(changes))
	for _, ch := range changes {
		expected[ch.candidate.ID] = true
		byID[ch.candidate.ID] = ch
	}
	seen := make(map[string]bool, len(changes))
	accepted := make(map[string]bool, len(changes))
	var rejections []rewriteEditRejection
	for _, verdict := range verdicts {
		id := strings.TrimSpace(verdict.ID)
		if !expected[id] {
			return nil, nil, errors.New("editorial check returned an unknown sentence id")
		}
		if seen[id] {
			return nil, nil, errors.New("editorial check returned the same sentence id more than once")
		}
		seen[id] = true
		if verdict.Accept {
			accepted, rejections = applyInstructionalEditorialAccept(verdict, id, accepted, rejections)
			continue
		}
		ch := byID[id]
		rejections = append(rejections, rewriteEditRejection{ID: id, Reason: instructionalEditorialRejectionReason(verdict, ch)})
	}
	return accepted, rejections, nil
}

func decodeInstructionalEditorial(value string, changes []rewriteSentenceChange) (map[string]bool, []rewriteEditRejection, error) {
	verdicts, err := decodeInstructionalEditorialVerdicts(rewriteStripJSONFence(value))
	if err != nil {
		return nil, nil, err
	}
	if len(verdicts) != len(changes) {
		return nil, nil, errors.New("editorial check did not return one verdict per edited sentence")
	}
	return applyInstructionalEditorialVerdicts(verdicts, changes)
}
