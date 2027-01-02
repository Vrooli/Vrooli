package prose

import (
	"strings"
	"unicode"
)

func lastRewriteRune(text string) rune {
	var last rune
	for _, r := range text {
		last = r
	}
	return last
}

func isRewriteTerminalRune(r rune) bool {
	switch r {
	case '.', '!', '?', ':', ';', '"', '\'', ')', ']', '”', '’':
		return true
	}
	return false
}

func isRewriteAllCaps(token string) bool {
	letters := 0
	for _, r := range token {
		if unicode.IsLetter(r) {
			letters++
			if !unicode.IsUpper(r) {
				return false
			}
		}
	}
	return letters > 1
}

func isRewritePlainTitleCase(token string) bool {
	first := true
	for _, r := range token {
		if unicode.IsLetter(r) {
			if first {
				first = false
				if !unicode.IsUpper(r) {
					return false
				}
			} else if unicode.IsUpper(r) {
				return false
			}
		} else if first {
			return false
		}
	}
	return !first
}

func rewriteHasUppercase(token string) bool {
	for _, r := range token {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

func rewriteCasedTerms(tokens []string) []string {
	var out []string
	for i, token := range tokens {
		if !rewriteHasUppercase(token) {
			continue
		}
		if i == 0 && isRewritePlainTitleCase(token) && !isRewriteAllCaps(token) {
			continue
		}
		out = append(out, token)
	}
	return out
}

func rewriteContainsMultiset(haystack, needles []string) bool {
	counts := map[string]int{}
	for _, token := range haystack {
		counts[token]++
	}
	for _, token := range needles {
		if counts[token] == 0 {
			return false
		}
		counts[token]--
	}
	return true
}

func rewriteCasedTermsForText(text string) []string {
	locs := rewriteWord.FindAllStringIndex(text, -1)
	var out []string
	prevEnd := 0
	for i, loc := range locs {
		token := text[loc[0]:loc[1]]
		gap := text[prevEnd:loc[0]]
		prevEnd = loc[1]
		if !rewriteHasUppercase(token) {
			continue
		}
		sentenceStart := i == 0 || strings.ContainsAny(gap, ".!?")
		if sentenceStart && isRewritePlainTitleCase(token) && !isRewriteAllCaps(token) {
			continue
		}
		out = append(out, token)
	}
	return out
}

func rewriteMissingTokens(have, need []string) []string {
	counts := map[string]int{}
	for _, token := range have {
		counts[token]++
	}
	var missing []string
	for _, token := range need {
		if counts[token] == 0 {
			missing = append(missing, token)
		} else {
			counts[token]--
		}
	}
	return missing
}

func checkRewriteCasedTerms(original, edited string) string {
	originalTokens := rewriteWord.FindAllString(original, -1)
	editedTokens := rewriteWord.FindAllString(edited, -1)
	originalCased := rewriteCasedTerms(originalTokens)
	editedCased := rewriteCasedTermsForText(edited)
	missingFromEdit := rewriteMissingTokens(editedTokens, originalCased)
	extraInEdit := rewriteMissingTokens(originalTokens, editedCased)
	if len(missingFromEdit) == 0 && len(extraInEdit) == 0 {
		return ""
	}
	reason := "capitalized label or proper name changed"
	var details []string
	if len(missingFromEdit) > 0 {
		details = append(details, "removed "+strings.Join(missingFromEdit[:min(len(missingFromEdit), 3)], ", "))
	}
	if len(extraInEdit) > 0 {
		details = append(details, "added "+strings.Join(extraInEdit[:min(len(extraInEdit), 3)], ", "))
	}
	if len(details) > 0 {
		reason += " (" + strings.Join(details, "; ") + ")"
	}
	return reason
}

var rewriteLabelVerbs = map[string]bool{
	"accepts": true, "adds": true, "allows": true, "applies": true, "approves": true,
	"assigns": true, "attaches": true, "builds": true, "calculates": true, "cancels": true,
	"changes": true, "checks": true, "chooses": true, "clears": true, "clicks": true,
	"closes": true, "compares": true, "compiles": true, "computes": true, "confirms": true,
	"contains": true, "controls": true, "converts": true, "copies": true, "counts": true,
	"creates": true, "defines": true, "deletes": true, "describes": true, "determines": true,
	"disables": true, "discards": true, "displays": true, "does": true,
	"downloads": true, "edits": true, "enables": true, "enters": true, "excludes": true,
	"explains": true, "exports": true, "filters": true, "finds": true, "flags": true,
	"generates": true, "gets": true, "gives": true, "groups": true, "handles": true,
	"has": true, "helps": true, "hides": true, "imports": true, "includes": true,
	"indicates": true, "infers": true, "installs": true, "is": true, "keeps": true,
	"labels": true, "lets": true, "limits": true, "links": true, "lists": true,
	"loads": true, "logs": true, "makes": true, "manages": true, "marks": true,
	"matches": true, "means": true, "moves": true, "names": true, "needs": true,
	"omits": true, "opens": true, "pairs": true, "parses": true, "pastes": true,
	"pauses": true, "points": true, "preserves": true, "presses": true, "prevents": true,
	"previews": true, "prints": true, "produces": true, "protects": true, "publishes": true,
	"reads": true, "records": true, "reduces": true, "refers": true, "refreshes": true,
	"rejects": true, "reloads": true, "removes": true, "renames": true, "renders": true,
	"replaces": true, "reports": true, "represents": true, "requires": true, "resets": true,
	"resumes": true, "retries": true, "returns": true, "reverts": true, "runs": true,
	"saves": true, "searches": true, "selects": true, "sends": true, "sets": true,
	"shares": true, "shows": true, "skips": true, "sorts": true, "starts": true,
	"stops": true, "stores": true, "supports": true, "syncs": true, "takes": true,
	"tracks": true, "transforms": true, "treats": true, "types": true, "undoes": true,
	"updates": true, "uploads": true, "uses": true, "validates": true, "verifies": true,
	"writes": true,
}

func rewriteLooksLikeInitialLabel(tokens []string) bool {
	if len(tokens) < 2 {
		return false
	}
	first, second := tokens[0], tokens[1]
	if !rewriteHasUppercase(first) || isRewriteAllCaps(first) || !isRewritePlainTitleCase(first) {
		return false
	}
	if rewriteHasUppercase(second) {
		return false
	}
	return rewriteLabelVerbs[strings.ToLower(second)]
}

func rewriteInitialLabelPreserved(original, edited string) bool {
	originalTokens := rewriteWord.FindAllString(original, -1)
	editedTokens := rewriteWord.FindAllString(edited, -1)
	if len(editedTokens) == 0 || !rewriteLooksLikeInitialLabel(originalTokens) {
		return true
	}
	return editedTokens[0] == originalTokens[0]
}

var rewriteCommonSubjectStarters = map[string]bool{
	"a": true, "an": true, "the": true, "this": true, "that": true, "these": true, "those": true,
	"it": true, "its": true, "they": true, "them": true, "we": true, "you": true, "he": true,
	"she": true, "his": true, "her": true, "their": true, "our": true, "your": true, "my": true,
	"when": true, "if": true, "after": true, "before": true, "once": true, "while": true,
	"to": true, "in": true, "on": true, "for": true, "with": true, "without": true, "by": true,
	"each": true, "every": true, "some": true, "any": true, "many": true, "most": true,
	"all": true, "both": true, "one": true, "other": true, "another": true, "such": true,
	"there": true, "here": true, "what": true, "which": true, "who": true, "how": true,
	"why": true, "where": true, "then": true, "so": true, "but": true, "and": true,
}

var rewriteNonGerundIng = map[string]bool{
	"during": true, "according": true, "regarding": true, "pending": true, "including": true,
	"excluding": true, "following": true, "concerning": true, "considering": true,
	"notwithstanding": true, "nothing": true, "something": true, "anything": true,
	"everything": true, "morning": true, "evening": true, "existing": true,
	"interesting": true, "missing": true, "leading": true, "remaining": true,
	"corresponding": true, "underlying": true, "outstanding": true, "incoming": true,
	"outgoing": true, "bring": true, "spring": true, "string": true, "swing": true,
	"thing": true, "king": true, "ring": true, "wing": true, "sing": true,
	"sting": true, "cling": true, "fling": true, "sling": true, "wring": true,
}

func rewriteLooksLikeLabelSubjectPredicate(tokens []string) bool {
	if len(tokens) < 4 || !rewriteLooksLikeInitialLabel(tokens) {
		return false
	}
	first := strings.ToLower(tokens[0])
	if rewriteCommonSubjectStarters[first] {
		return false
	}
	switch strings.ToLower(tokens[2]) {
	case "a", "an", "the", "this", "that", "these", "those", "its", "his", "her", "their", "our", "your", "my", "some", "any", "each", "every", "no", "all", "both", "what", "which":
		return true
	}
	return false
}

func rewriteLooksLikeGerundSubject(tokens []string) bool {
	if len(tokens) < 3 {
		return false
	}
	first := strings.ToLower(tokens[0])
	if len(first) < 5 || !strings.HasSuffix(first, "ing") || rewriteNonGerundIng[first] {
		return false
	}
	return true
}

var rewriteFiniteDeterminers = map[string]bool{
	"a": true, "an": true, "the": true, "this": true, "that": true, "these": true, "those": true,
	"its": true, "his": true, "her": true, "their": true, "our": true, "your": true, "my": true,
	"some": true, "any": true, "each": true, "every": true, "no": true, "all": true, "both": true,
}

var rewriteModalVerbs = map[string]bool{
	"can": true, "could": true, "might": true, "will": true,
	"would": true, "should": true, "must": true, "may": true,
}

func rewriteIsFiniteVerb(lower string) bool {
	return rewriteLabelVerbs[lower] || rewriteModalVerbs[lower]
}

func rewriteVerbSuffixLooksFinite(lower string) bool {
	if len(lower) <= 3 {
		return false
	}
	if strings.HasSuffix(lower, "es") {
		return true
	}
	if strings.HasSuffix(lower, "us") || strings.HasSuffix(lower, "is") {
		return false
	}
	return strings.HasSuffix(lower, "s") && !strings.HasSuffix(lower, "ss")
}

func rewriteFinitePredicate(tokens []string) string {
	for i := 2; i < len(tokens); i++ {
		if lower := strings.ToLower(tokens[i]); rewriteIsFiniteVerb(lower) {
			return lower
		}
	}
	for i := 2; i < len(tokens); i++ {
		lower := strings.ToLower(tokens[i])
		if rewriteFiniteDeterminers[strings.ToLower(tokens[i-1])] {
			continue
		}
		if rewriteVerbSuffixLooksFinite(lower) {
			return lower
		}
	}
	return ""
}

// checkRewriteSubjectAction rejects edits that turn a label-subject statement
// into an imperative or change a gerund subject/action relationship into a
// different action. These are semantic changes even when lexical overlap is high.
func rewriteLabelSubjectActionPreserved(originalTokens, editedTokens []string) bool {
	if len(editedTokens) < 2 {
		return false
	}
	return strings.EqualFold(editedTokens[0], originalTokens[0]) && strings.EqualFold(editedTokens[1], originalTokens[1])
}

func rewriteGerundSubjectChanged(originalTokens, editedTokens []string) bool {
	if rewriteLooksLikeGerundSubject(editedTokens) && !strings.EqualFold(editedTokens[0], originalTokens[0]) {
		return true
	}
	originalPredicate, editedPredicate := rewriteFinitePredicate(originalTokens), rewriteFinitePredicate(editedTokens)
	return originalPredicate != "" && editedPredicate != "" && originalPredicate != editedPredicate
}

func checkRewriteSubjectAction(original, edited string) string {
	originalTokens := rewriteWord.FindAllString(original, -1)
	editedTokens := rewriteWord.FindAllString(edited, -1)
	if len(originalTokens) == 0 || len(editedTokens) == 0 {
		return ""
	}
	if rewriteLooksLikeLabelSubjectPredicate(originalTokens) && !rewriteLabelSubjectActionPreserved(originalTokens, editedTokens) {
		return "grammatical subject or action relationship changed"
	}
	if rewriteLooksLikeGerundSubject(originalTokens) && rewriteGerundSubjectChanged(originalTokens, editedTokens) {
		return "grammatical subject or action relationship changed"
	}
	return ""
}

func checkRewriteInflation(original, edited string, before, after []string) string {
	allowed := len(before) + 1
	if len(splitRewriteSentences(edited)) > len(splitRewriteSentences(original)) {
		if splitBudget := len(before) + max(2, len(before)/5); splitBudget > allowed {
			allowed = splitBudget
		}
	}
	if len(after) > allowed {
		return "edited sentence is longer than the source; tighten rather than expand"
	}
	if len(rewritePassive.FindAllString(edited, -1)) > len(rewritePassive.FindAllString(original, -1)) {
		return "edited sentence introduced passive wording"
	}
	if len(rewriteFormalWord.FindAllString(strings.ToLower(edited), -1)) > len(rewriteFormalWord.FindAllString(strings.ToLower(original), -1)) {
		return "edited sentence used wordy or formal wording instead of plain, concrete wording"
	}
	return ""
}

func retainsRewriteSubject(before, after []string) bool {
	counts := map[string]int{}
	for _, word := range before {
		counts[word]++
	}
	overlap := 0
	for _, word := range after {
		if counts[word] > 0 {
			overlap++
			counts[word]--
		}
	}
	return overlap*2 >= max(len(before), len(after))
}

func rewriteAnchorTokensMatch(original, edited string) bool {
	before := rewriteAnchors.FindAllString(original, -1)
	after := rewriteAnchors.FindAllString(edited, -1)
	if len(before) != len(after) {
		return false
	}
	for i := range before {
		if !strings.EqualFold(before[i], after[i]) {
			return false
		}
	}
	return true
}
