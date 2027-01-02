package prose

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Cross-chapter opening memory is bounded in both count and size. It carries
// actual earlier chapter beginnings so the writer can vary the opening
// construction without a word ban or a prescribed house voice.
const (
	novelOpeningMemoryMarker     = "Earlier chapter openings"
	novelOpeningMemoryMaxEntries = 8
	novelOpeningMemoryMaxRunes   = 240
)

type novelOpeningProfile struct {
	openings   []string
	phrases    map[string]int
	stems      map[string]int
	starters   map[string]int
	wordCounts map[string]int
}

// novelOpeningCommonWords are ordinary function words. They never make an
// opening phrase distinctive on their own, and they are never blocked.
var novelOpeningCommonWords = map[string]bool{
	"the": true, "a": true, "an": true, "and": true, "or": true, "but": true,
	"of": true, "to": true, "in": true, "on": true, "at": true, "for": true,
	"with": true, "from": true, "by": true, "as": true, "into": true,
	"over": true, "under": true, "that": true, "this": true, "these": true,
	"those": true, "he": true, "she": true, "it": true, "they": true,
	"we": true, "i": true, "you": true, "his": true, "her": true,
	"their": true, "its": true, "our": true, "my": true, "your": true,
	"was": true, "were": true, "had": true, "has": true, "have": true,
	"is": true, "are": true, "be": true, "been": true, "did": true,
	"when": true, "after": true, "before": true, "if": true, "then": true,
	"there": true, "here": true, "no": true, "yes": true, "so": true,
	"yet": true, "once": true,
}

// novelOpeningMemoryFromPrompt reads the bounded CLI style-memory block. An
// absent block yields nil so earlier prompts behave exactly as before.
func novelOpeningMemoryFromPrompt(text string) []string {
	i := strings.Index(text, novelOpeningMemoryMarker)
	if i < 0 {
		return nil
	}
	lines := strings.Split(text[i:], "\n")
	var out []string
	seen := map[string]bool{}
	for index, raw := range lines {
		if index == 0 {
			continue
		}
		entry, stop := novelOpeningMemoryLine(raw, len(out) > 0)
		if stop {
			break
		}
		if entry == "" || seen[entry] {
			continue
		}
		seen[entry] = true
		out = append(out, entry)
		if len(out) == novelOpeningMemoryMaxEntries {
			break
		}
	}
	return out
}

func novelOpeningMemoryLine(raw string, haveEntries bool) (string, bool) {
	line := strings.TrimSpace(raw)
	if line == "" {
		return "", haveEntries
	}
	if isNovelPromptSectionBoundary(strings.ToLower(line)) {
		return "", true
	}
	if !strings.HasPrefix(line, "- ") && !strings.HasPrefix(line, "\u2022 ") {
		return "", haveEntries
	}
	entry := strings.TrimPrefix(strings.TrimPrefix(line, "- "), "\u2022 ")
	return novelOpeningNormalize(strings.TrimSpace(entry)), false
}

func novelOpeningNormalize(text string) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\r\n", " ")), " ")
	return novelOpeningTruncate(text, novelOpeningMemoryMaxRunes)
}

func novelOpeningTruncate(text string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	cut := runes[:limit]
	if i := strings.LastIndexFunc(string(cut), func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }); i > 0 {
		return strings.TrimSpace(string(cut)[:i])
	}
	return strings.TrimSpace(string(cut))
}

func novelOpeningFirstSentence(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	for _, sentence := range novelSplitSentences(trimmed) {
		if s := strings.TrimSpace(sentence); s != "" {
			return s
		}
	}
	return trimmed
}

func novelOpeningTokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	})
}

func novelOpeningStem(tokens []string) string {
	if len(tokens) < 2 {
		return ""
	}
	// A distinctive stem needs two non-common words. A name, article, past
	// verb, or shared grammatical shape alone is never distinctive.
	if novelOpeningCommonWords[tokens[0]] || novelOpeningCommonWords[tokens[1]] {
		return ""
	}
	return tokens[0] + " " + tokens[1]
}

func novelOpeningPhrase(tokens []string) string {
	if len(tokens) < 3 {
		return ""
	}
	phrase := tokens[:3]
	content := 0
	for _, token := range phrase {
		if !novelOpeningCommonWords[token] {
			content++
		}
	}
	if content < 2 {
		return ""
	}
	return strings.Join(phrase, " ")
}

func buildNovelOpeningProfile(openings []string) novelOpeningProfile {
	profile := novelOpeningProfile{
		openings:   append([]string{}, openings...),
		phrases:    map[string]int{},
		stems:      map[string]int{},
		starters:   map[string]int{},
		wordCounts: map[string]int{},
	}
	for _, opening := range openings {
		sentence := novelOpeningFirstSentence(opening)
		tokens := novelOpeningTokens(sentence)
		if len(tokens) == 0 {
			continue
		}
		if phrase := novelOpeningPhrase(tokens); phrase != "" {
			profile.phrases[phrase]++
		}
		if stem := novelOpeningStem(tokens); stem != "" {
			profile.stems[stem]++
		}
		profile.starters[tokens[0]]++
		for i := 0; i < len(tokens) && i < 5; i++ {
			if i == 0 || novelOpeningCommonWords[tokens[i]] {
				continue
			}
			profile.wordCounts[tokens[i]]++
		}
	}
	return profile
}

func novelOpeningCounted(prefix string, counts map[string]int, minimum int, limit int, quoted bool) []string {
	var keys []string
	for key, count := range counts {
		if count >= minimum {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if quoted {
			out = append(out, fmt.Sprintf(`%s%s" (%d)`, prefix, key, counts[key]))
		} else {
			out = append(out, fmt.Sprintf("%s%s (%d)", prefix, key, counts[key]))
		}
	}
	return out
}

func novelOpeningGuidance(openings []string) string {
	if len(openings) == 0 {
		return ""
	}
	profile := buildNovelOpeningProfile(openings)
	var b strings.Builder
	b.WriteString("Cross-chapter opening memory (bounded actual beginnings from earlier chapters; reference only — never copy or continue this prose):\n")
	for _, opening := range openings {
		if opening = novelOpeningNormalize(opening); opening != "" {
			fmt.Fprintf(&b, "- %s\n", opening)
		}
	}
	var patternParts []string
	if phrases := novelOpeningCounted(`repeated opening phrase "`, profile.phrases, 2, 3, true); len(phrases) > 0 {
		patternParts = append(patternParts, strings.Join(phrases, ", "))
	}
	if stems := novelOpeningCounted(`repeated opening stem "`, profile.stems, 2, 3, true); len(stems) > 0 {
		patternParts = append(patternParts, strings.Join(stems, ", "))
	}
	if starters := novelOpeningCounted("", profile.starters, 2, 3, false); len(starters) > 0 {
		patternParts = append(patternParts, "repeated first word: "+strings.Join(starters, ", "))
	}
	if words := novelOpeningCounted("", profile.wordCounts, 2, 5, false); len(words) > 0 {
		patternParts = append(patternParts, "words repeated near opening (not banned): "+strings.Join(words, ", "))
	}
	if len(patternParts) > 0 {
		b.WriteString("Detected recurring opening constructions: " + strings.Join(patternParts, "; ") + ".\n")
	}
	b.WriteString("For this chapter's opening sentence, vary the entry point when an earlier beginning repeats. This is light guidance: words remain available everywhere, only exact repeated multiword openings or a distinctive two-word opening repeated at least three times are rejected. It does not ban words elsewhere or require changing the established voice.\n")
	return b.String()
}

// novelOpeningStockProblem is the revision signal for a staged chapter's
// opening beat. It blocks only concrete repeated language: an exact recurring
// multiword opening phrase, or a distinctive two-word opening stem that has
// already appeared twice in the window (making this the third occurrence).
func novelOpeningStockProblem(text string, plan novelStagePlan) string {
	if len(plan.openings) == 0 || strings.TrimSpace(text) == "" {
		return ""
	}
	sentence := novelOpeningFirstSentence(text)
	tokens := novelOpeningTokens(sentence)
	if len(tokens) < 2 {
		return ""
	}
	profile := buildNovelOpeningProfile(plan.openings)
	if phrase := novelOpeningPhrase(tokens); phrase != "" && profile.phrases[phrase] > 0 {
		return fmt.Sprintf("reopened with the repeated opening phrase %q from earlier chapters; choose a different opening construction", phrase)
	}
	if stem := novelOpeningStem(tokens); stem != "" && profile.stems[stem] >= 2 {
		return fmt.Sprintf("reopened with the repeated two-word opening stem %q (already used %d times in earlier chapter openings); choose a different opening construction", stem, profile.stems[stem])
	}
	return ""
}

func novelStageRulesOpeningMemory(b *strings.Builder, plan novelStagePlan, beat novelStageBeat) {
	if beat.index != 0 || len(plan.openings) == 0 {
		return
	}
	b.WriteString(novelOpeningGuidance(plan.openings))
}
