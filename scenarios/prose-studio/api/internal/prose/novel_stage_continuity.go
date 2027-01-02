package prose

import (
	"regexp"
	"strings"
)

const novelContinuityMaxChars = 3600

var (
	novelContinuityMonths    = `January|February|March|April|May|June|July|August|September|October|November|December`
	novelContinuityCalendar  = regexp.MustCompile(`(?i)\b(?:` + novelContinuityMonths + `)\s+\d{1,2}(?:st|nd|rd|th)?(?:,?\s+\d{4})?\b|\b(?:` + novelContinuityMonths + `)\s+\d{4}\b`)
	novelContinuityRelative  = regexp.MustCompile(`(?i)\b(?:later|eventually|afterward|afterwards|subsequently|next\s+(?:day|week|month|year|morning|evening)|the\s+following\s+(?:day|week|month|year))\b`)
	novelContinuityFutureAux = regexp.MustCompile(`(?i)\b(?:will|won't|shall)\b`)
	novelContinuityEventWord = regexp.MustCompile(`(?i)\b(?:sells?|sold|withdraws?|withdrawn|withheld|withholds?|discloses?|disclosed|corrects?|corrected|testifies?|testified|schedules?|scheduled|proposes?|proposed|approves?|approved|votes?|voted|occurs?|occurred|starts?|started|begins?|began|destroys?|destroyed|resigns?|resigned|arrives?|arrived|discovers?|discovered|reveals?|revealed|confirms?|confirmed|finds?|found|stages?|staged|installs?|installed|dies|died)\b`)
	novelContinuityCraftMark = []string{
		"viewpoint", "point of view", "tense", "flashback", "dream sequence",
		"physical action", "behavior carry", "dialogue", "recap", "explain symbols",
		"real brand", "real agenc", "real place", "does not collapse", "no one dies",
		"original fiction", "established viewpoint", "avoid explaining",
	}
	novelContinuityDesignation = regexp.MustCompile(`\b[A-Z]{1,4}-\d+[A-Za-z]?\b`)
	novelContinuityMoney       = regexp.MustCompile(`(?i)\$\s*\d+(?:\.\d+)?(?:,\d{3})?(?:\s*(?:million|billion|thousand))?`)
	novelContinuityMeasure     = regexp.MustCompile(`(?i)\b(?:\d+(?:\.\d+)?(?:,\d{3})?(?:\s+and\s+\d+/\d+|/\d+)?(?:\s+of\s+(?:an?\s+)?)?[-\s]?\s*(?:tons?|inch(?:es)?|feet|foot|miles?|weeks?|months?|years?|percent|%|jobs?|children|trucks?|passengers?|bridges?))\b`)
	novelContinuityScore       = regexp.MustCompile(`\b\d{1,2}\s*[-–]\s*\d{1,2}\b`)
	novelContinuityTime        = regexp.MustCompile(`(?i)\b\d{1,2}(?::\d{2})?\s*(?:a\.?m\.?|p\.?m\.?)\b|\b(?:[01]?\d|2[0-3]):[0-5]\d\b`)
	novelContinuityFuturePlan  = regexp.MustCompile(`(?i)\b(?:pursues?|plans?|planned|intends?|expects?|awaits?|usable|loaned|upcoming|eventual|eventually)\b`)
	novelContinuityTerm        = regexp.MustCompile(`[a-z][a-z0-9]{3,}`)
	novelContinuityPartOf      = regexp.MustCompile(`(?i)^part\s+\d+\s+of\s+\d+:`)
)

// novelContinuityCollector accumulates bounded continuity sections for one
// chapter while deduplicating normalized sentences.
type novelContinuityCollector struct {
	craft      []string
	stable     []string
	relevant   []string
	seen       map[string]bool
	sceneFPs   map[string]bool
	sceneDates map[string]bool
	sceneTerms map[string]bool
	storyYear  int
	charMode   bool
}

// novelStageContinuity returns the bounded continuity view for one chapter.
func novelStageContinuity(r *Run, contract novelContract, plan novelStagePlan) string {
	source := novelContinuitySource(r.Request.Context, contract, plan)
	if strings.TrimSpace(source) == "" {
		return ""
	}
	scene := novelContinuitySceneText(r, contract, plan)
	c := &novelContinuityCollector{
		seen:       map[string]bool{},
		sceneFPs:   novelContinuityFingerprints(scene),
		sceneDates: novelContinuityStringSet(novelContinuityDateKeys(scene)),
		sceneTerms: novelContinuityStringSet(novelContinuityTerms(scene)),
		storyYear:  novelContinuityStoryYear(source),
	}
	for _, raw := range strings.Split(source, "\n") {
		c.processSourceLine(raw)
	}
	return novelContinuityFormat(c.craft, c.relevant, c.stable)
}

func (c *novelContinuityCollector) add(dst *[]string, text string) {
	text = novelContinuityEnsureStop(text)
	key := strings.ToLower(text)
	if text == "" || c.seen[key] {
		return
	}
	c.seen[key] = true
	*dst = append(*dst, text)
}

func (c *novelContinuityCollector) processSourceLine(raw string) {
	line := strings.TrimSpace(raw)
	if line == "" {
		return
	}
	for _, sentence := range novelSplitSentences(novelContinuityProtectAbbrev(line)) {
		s := strings.TrimSpace(strings.ReplaceAll(sentence, "\u0001", "."))
		c.processSentence(s)
	}
}

func (c *novelContinuityCollector) processSentence(s string) {
	if s == "" {
		return
	}
	if novelContinuityCharacterHeader(s) {
		c.charMode = true
		s = strings.TrimSpace(s[len("characters and voices:"):])
		if s == "" {
			return
		}
	}
	s = novelContinuityCleanLabel(s)
	if s == "" {
		return
	}
	if novelContinuityIsCraft(strings.ToLower(s)) {
		c.add(&c.craft, novelContinuityCraftText(s))
		return
	}
	if !novelContinuityTemporalSentence(s) {
		c.add(&c.stable, s)
		return
	}
	c.processTemporalSentence(s)
}

func novelContinuityCharacterHeader(s string) bool {
	return strings.HasPrefix(strings.ToLower(s), "characters and voices:")
}

func (c *novelContinuityCollector) processTemporalSentence(s string) {
	historical := novelContinuityHistorical(s, c.storyYear)
	sentenceDates := novelContinuityDateKeys(s)
	var lastDates []string
	for _, rawClause := range novelContinuitySplitTemporal(s) {
		clause := strings.TrimSpace(rawClause)
		if clause == "" {
			continue
		}
		ownDates := novelContinuityDateKeys(clause)
		if len(ownDates) > 0 {
			lastDates = ownDates
		}
		c.processClause(clause, ownDates, lastDates, sentenceDates, historical)
	}
}

func (c *novelContinuityCollector) processClause(clause string, ownDates, lastDates, sentenceDates []string, historical bool) {
	if novelContinuityIsCraft(strings.ToLower(clause)) {
		c.add(&c.craft, novelContinuityCraftText(clause))
		return
	}
	hasEvent := novelContinuityEventWord.MatchString(clause)
	if historical && (len(ownDates) > 0 || !hasEvent) {
		c.add(&c.stable, clause)
		return
	}
	if novelContinuityGenericStable(clause, ownDates, lastDates, hasEvent) {
		c.add(&c.stable, clause)
		return
	}
	futurePlan := novelContinuityFuturePlan.MatchString(clause)
	if novelContinuityCharacterStable(c.charMode, ownDates, hasEvent, clause) {
		c.add(&c.stable, clause)
		return
	}
	dated := novelContinuityClauseDated(ownDates, sentenceDates, futurePlan)
	if novelContinuityDatedMismatch(dated, hasEvent, futurePlan, clause, c.sceneFPs, c.sceneDates, c.sceneTerms) {
		return
	}
	dates := ownDates
	if len(dates) == 0 {
		dates = lastDates
	}
	if novelContinuityClauseRelevant(clause, dates, c.sceneFPs, c.sceneDates, c.sceneTerms) {
		c.add(&c.relevant, clause)
	}
}

func novelContinuityGenericStable(clause string, ownDates, lastDates []string, hasEvent bool) bool {
	futurePlan := novelContinuityFuturePlan.MatchString(clause)
	noTiming := !novelContinuityRelative.MatchString(clause) && !novelContinuityFutureAux.MatchString(clause)
	return len(ownDates) == 0 && len(lastDates) == 0 && !hasEvent && !futurePlan && noTiming
}

func novelContinuityCharacterStable(charMode bool, ownDates []string, hasEvent bool, clause string) bool {
	return charMode && len(ownDates) == 0 && !hasEvent &&
		!novelContinuityRelative.MatchString(clause) && !novelContinuityFutureAux.MatchString(clause)
}

func novelContinuityClauseDated(ownDates, sentenceDates []string, futurePlan bool) []string {
	if len(ownDates) == 0 && futurePlan {
		return sentenceDates
	}
	return ownDates
}

func novelContinuityDatedMismatch(dates []string, hasEvent, futurePlan bool, clause string, sceneFPs, sceneDates, sceneTerms map[string]bool) bool {
	if len(dates) == 0 || (!hasEvent && !futurePlan) {
		return false
	}
	if novelContinuityAnyDateMatch(dates, sceneDates) {
		return false
	}
	return !novelContinuityStrongFingerprintMatch(clause, sceneFPs) &&
		!(novelContinuityFingerprintMatchCount(clause, sceneFPs) >= 2 && novelContinuityTermOverlap(clause, sceneTerms) >= 2)
}

// novelCraftContinuity remains the compatibility entry point for callers that
// have continuity text but no request plan. It keeps craft guidance without
// pretending to know scene relevance.
func novelCraftContinuity(text string) string {
	var craft []string
	for _, line := range strings.Split(text, "\n") {
		for _, sentence := range novelSplitSentences(strings.TrimSpace(line)) {
			s := novelContinuityCleanLabel(strings.TrimSpace(sentence))
			if s != "" && novelContinuityIsCraft(strings.ToLower(s)) {
				craft = append(craft, novelContinuityCraftText(s))
			}
		}
	}
	return strings.TrimSpace(strings.Join(craft, " "))
}

type novelContinuitySourceFilter struct {
	skipPrev     bool
	skipOpenings bool
	skipBrief    bool
	lines        []string
}

func novelContinuitySource(text string, contract novelContract, plan novelStagePlan) string {
	if i := strings.Index(text, novelPreviousEndingMarker); i >= 0 {
		text = text[:i]
	}
	text = novelStripLeakageTokens(text, contract, plan, false)
	f := &novelContinuitySourceFilter{}
	for _, raw := range strings.Split(text, "\n") {
		f.process(raw)
	}
	return strings.TrimSpace(strings.Join(f.lines, "\n"))
}

func (f *novelContinuitySourceFilter) process(raw string) {
	line := strings.TrimSpace(raw)
	if line == "" {
		return
	}
	if f.consumeSkipped(line) {
		return
	}
	line = novelContinuityCleanSourceLine(line)
	if line == "" {
		return
	}
	if novelContinuityPartOf.MatchString(line) {
		f.skipBrief = true
		return
	}
	if strings.HasPrefix(strings.ToLower(line), "write only part") {
		return
	}
	f.lines = append(f.lines, line)
}

func (f *novelContinuitySourceFilter) consumeSkipped(line string) bool {
	lower := strings.ToLower(line)
	if f.skipOpenings {
		if isNovelPromptSectionBoundary(lower) {
			f.skipOpenings = false
		} else {
			return true
		}
	}
	if strings.HasPrefix(lower, "earlier chapter openings") {
		f.skipOpenings = true
		return true
	}
	if f.skipPrev {
		if isNovelPromptSectionBoundary(lower) {
			f.skipPrev = false
		} else {
			return true
		}
	}
	if f.skipBrief {
		if strings.HasPrefix(lower, "by the end establish:") {
			f.skipBrief = false
		}
		return true
	}
	if strings.HasPrefix(lower, "previous ending for continuity only") {
		f.skipPrev = true
		return true
	}
	return strings.HasPrefix(lower, "previous checkpoint:")
}

func novelContinuityCleanSourceLine(line string) string {
	lower := strings.ToLower(line)
	for _, prefix := range []string{
		"reserve for the following", "produce a fresh version",
		"the final sentence is fixed", "required response format:",
		"use these exact terms:", "include these exact terms:",
		"omit the heading", "treat excerpts and source", "manuscript:",
		"reader:", "purpose:", "length:", "by the end establish:",
		"exact closing line:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return ""
		}
	}
	if strings.HasPrefix(lower, "continuity:") {
		return strings.TrimSpace(line[len("continuity:"):])
	}
	return line
}

func novelContinuitySceneText(r *Run, contract novelContract, plan novelStagePlan) string {
	parts := append([]string{}, plan.actions...)
	parts = append(parts, plan.outcome)
	parts = append(parts, contract.anchors...)
	// Chapter title from the CLI message carries identifying nouns.
	if i := strings.Index(r.Request.Message, "Write only part "); i >= 0 {
		if end := strings.Index(r.Request.Message[i:], "."); end > 0 {
			parts = append(parts, r.Request.Message[i:i+end])
		}
	}
	return strings.Join(parts, " ")
}

func novelContinuityClauseRelevant(clause string, dates []string, sceneFPs, sceneDates, sceneTerms map[string]bool) bool {
	if novelContinuityStrongFingerprintMatch(clause, sceneFPs) {
		return true
	}
	overlap := novelContinuityTermOverlap(clause, sceneTerms)
	if novelContinuityFingerprintMatchCount(clause, sceneFPs) >= 1 && overlap >= 1 {
		return true
	}
	ownDates := novelContinuityDateKeys(clause)
	if len(ownDates) == 0 {
		ownDates = dates
	}
	if novelContinuityAnyDateMatch(ownDates, sceneDates) && overlap >= 2 {
		return true
	}
	temporal := novelContinuityRelative.MatchString(clause) || novelContinuityFutureAux.MatchString(clause)
	return temporal && !novelContinuityCalendar.MatchString(clause) && overlap >= 2
}

func novelContinuityFormat(craft, relevant, stable []string) string {
	var b strings.Builder
	novelContinuityAppendSection(&b, "Craft and boundaries (author-supplied):", craft)
	novelContinuityAppendSection(&b, "Author-supplied facts for this scene (never contradict, replace or invent alternatives):", relevant)
	novelContinuityAppendSection(&b, "Author-supplied world, character and continuity facts (stable across the novel):", stable)
	return strings.TrimSpace(b.String())
}

func novelContinuityAppendSection(b *strings.Builder, label string, items []string) {
	if len(items) == 0 {
		return
	}
	text := strings.TrimSpace(strings.Join(items, " "))
	if b.Len() > 0 && b.Len()+len(text)+len(label)+4 > novelContinuityMaxChars {
		text = novelContinuityFitSentences(text, novelContinuityMaxChars-b.Len()-len(label)-4)
	}
	if text == "" {
		return
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(label)
	b.WriteString(" ")
	b.WriteString(text)
}

func novelContinuityFitSentences(text string, budget int) string {
	var kept strings.Builder
	for _, sentence := range novelSplitSentences(text) {
		piece := strings.TrimSpace(sentence)
		if piece == "" {
			continue
		}
		if kept.Len()+len(piece) > budget && kept.Len() > 0 {
			break
		}
		if kept.Len() > 0 {
			kept.WriteByte(' ')
		}
		kept.WriteString(piece)
	}
	return strings.TrimSpace(kept.String())
}

func novelContinuityPlan(r *Run, contract novelContract) novelStagePlan {
	if w, ok := r.novelStageTarget(); ok {
		return buildNovelStagePlan(r, w, contract)
	}
	actions, constraints, outcome := novelStageDirectives(r, contract)
	return novelStagePlan{actions: actions, constraints: constraints, outcome: outcome}
}
