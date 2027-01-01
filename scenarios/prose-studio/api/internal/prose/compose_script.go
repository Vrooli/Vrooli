package prose

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	defaultScriptPace             = 140
	scriptMaxWordsPerSecondTenths = 27 // public acceptance ceiling: 2.7 spoken words/second
)

// ScriptTiming bounds a timed video or creator script. The spoken words are
// bounded by the requested runtime at a speaking pace; stage directions and
// on-screen text get a separate total budget so they cannot crowd out the
// spoken timeline or turn a short script into a long treatment.
type ScriptTiming struct {
	DurationSeconds int  `json:"durationSeconds"`
	Pace            int  `json:"wordsPerMinute"`
	SpokenTarget    int  `json:"spokenTargetWords"`
	SpokenMin       int  `json:"spokenMinWords"`
	SpokenMax       int  `json:"spokenMaxWords"`
	TotalMax        int  `json:"totalMaxWords"`
	RequiresSpeech  bool `json:"requiresSpeech,omitempty"`
	AudioOnly       bool `json:"audioOnly,omitempty"`
	acceptanceMax   int
}

var (
	placementFormat      = regexp.MustCompile(`(?i)\b(vertical|horizontal|portrait|landscape|square)\b`)
	scriptClosingRequest = regexp.MustCompile(`(?i)\bclosing\s+(?:cta|call[- ]to[- ]action|action|ask)\b`)
	scriptClosingLine    = regexp.MustCompile(`(?i)^\s*(?:closing\s+(?:cta|call[- ]to[- ]action|action|ask)|cta|call[- ]to[- ]action)\s*:\s*\S`)
	scriptLineLabel      = regexp.MustCompile(`^([ \t]*)([A-Za-z][A-Za-z /-]{0,24}:)([ \t]*)(.*)$`)
	scriptClosingCaption = regexp.MustCompile(`(?i)\b(?:on[- ]?screen|screen text|caption|text|overlay|cta|call[- ]to[- ]action|closing)\b`)
)

func scriptTiming(message string, pace int) *ScriptTiming {
	if pace <= 0 {
		pace = defaultScriptPace
	}
	match := durationUnits.FindStringSubmatch(message)
	if match == nil {
		return nil
	}
	seconds := durationSeconds(match)
	if seconds <= 0 {
		return nil
	}
	spoken := narrationTiming(message, pace)
	if spoken == nil {
		return nil
	}
	audioOnly := scriptAudioOnlyPrompt.MatchString(message)
	acceptanceMax := scriptPacedSpokenLimit(seconds)
	if cap := explicitWordCap(message, explicitSpokenCap); cap > 0 {
		acceptanceMax = min(acceptanceMax, cap)
	}
	spokenMax := min(spoken.Max, acceptanceMax)
	timing := &ScriptTiming{
		DurationSeconds: seconds,
		Pace:            pace,
		SpokenTarget:    min(spoken.Target, spokenMax),
		SpokenMin:       min(spoken.Min, spokenMax),
		SpokenMax:       spokenMax,
		TotalMax:        max(seconds*8, spokenMax*2+40),
		RequiresSpeech:  audioOnly || scriptHostRequired.MatchString(message),
		AudioOnly:       audioOnly,
		acceptanceMax:   acceptanceMax,
	}
	timing.applyExplicitBudgets(message)
	return timing
}

func (t *ScriptTiming) applyExplicitBudgets(message string) {
	if cap := explicitWordCap(message, explicitSpokenCap); cap > 0 && cap < t.SpokenMax {
		t.SpokenMax = cap
		t.SpokenTarget = min(t.SpokenTarget, cap)
		t.SpokenMin = min(t.SpokenMin, t.SpokenMax)
	}
	if cap := explicitWordCap(message, explicitTotalCap); cap > 0 {
		t.TotalMax = cap
	}
}

func explicitWordCap(message string, pattern *regexp.Regexp) int {
	best := 0
	for _, match := range pattern.FindAllStringSubmatch(message, -1) {
		n, err := strconv.Atoi(match[1])
		if err == nil && n > 0 && (best == 0 || n < best) {
			best = n
		}
	}
	return best
}

func durationSeconds(match []string) int {
	amount, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0
	}
	if strings.HasPrefix(strings.ToLower(match[2]), "min") {
		amount *= 60
	}
	return int(math.Round(amount))
}

func (t *ScriptTiming) outside(drafts []string) bool {
	if t == nil {
		return false
	}
	for _, draft := range drafts {
		if len(strings.Fields(draft)) > t.TotalMax || len(t.draftIssues(draft)) > 0 {
			return true
		}
	}
	return false
}

func scriptPacedSpokenLimit(seconds int) int {
	if seconds <= 0 {
		return 0
	}
	return (seconds*scriptMaxWordsPerSecondTenths + 9) / 10
}

func (r *Run) scriptReviewIssues() []string {
	if r.ScriptTiming == nil {
		return nil
	}
	return r.ScriptTiming.reviewIssues(r.Drafts)
}

// enforceScriptTiming runs after the bounded revision passes. It canonicalizes
// script artifacts and redundant speech labels, isolates a requested closing
// action, and refuses to emit a script whose beats, speech or total length
// still exceed the timing contract.
func (r *Run) enforceScriptTiming() error {
	if r.ScriptTiming == nil {
		return nil
	}
	for i, draft := range r.Drafts {
		r.Drafts[i] = r.scriptCanonicalDraft(draft)
	}
	return r.ScriptTiming.check(r.Drafts)
}

func (r *Run) scriptCanonicalDraft(draft string) string {
	draft = scriptCanonicalLabels(draft)
	draft = r.stripLeadingSituationID(draft)
	if scriptClosingRequest.MatchString(r.Request.Message) {
		draft = scriptIsolateClosingAction(draft)
	}
	return draft
}

func (t *ScriptTiming) check(drafts []string) error {
	if t == nil {
		return nil
	}
	var issues []string
	for _, draft := range drafts {
		issues = append(issues, t.acceptanceIssues(draft)...)
		if t.TotalMax > 0 {
			if n := len(strings.Fields(draft)); n > t.TotalMax {
				issues = append(issues, fmt.Sprintf("script has %d total words, maximum %d", n, t.TotalMax))
			}
		}
	}
	issues = dedupeIssues(issues)
	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("draft saved for revision: timed script is outside its timing limits: %s", strings.Join(issues, "; "))
}

// acceptanceIssues applies the public 2.7 words/second contract at the final
// output boundary, so a report can never fail those limits even when a writer
// followed the stricter internal pacing target.
func (t *ScriptTiming) acceptanceIssues(draft string) []string {
	markers, malformed := scriptBeatMarkers(draft)
	issues := append([]string{}, malformed...)
	beats := scriptMarkerBeats(markers)
	if len(beats) > 0 {
		issues = append(issues, scriptBeatCoverageIssues(beats, t.DurationSeconds)...)
		issues = append(issues, t.beatSpeechIssuesWithLimit(draft, markers, scriptPacedSpokenLimit)...)
	}
	spoken, hasSpeech, bracketLabel := scriptSpokenSummary(draft)
	if t.RequiresSpeech && !hasSpeech {
		issues = append(issues, "missing spoken track: the brief requires spoken lines")
	}
	if hasSpeech {
		if bracketLabel {
			issues = append(issues, "Write spoken lines with a plain Speech: or Host: label, not bracketed [Speech]: or [VO]:.")
		}
		limit := t.acceptanceMax
		if limit <= 0 {
			limit = t.SpokenMax
		}
		if words := len(strings.Fields(spoken)); limit > 0 && words > limit {
			issues = append(issues, fmt.Sprintf("too long: %d spoken words, maximum %d", words, limit))
		}
	}
	return issues
}

func (t *ScriptTiming) reviewIssues(drafts []string) []string {
	if t == nil {
		return nil
	}
	var issues []string
	for _, draft := range drafts {
		issues = append(issues, t.draftIssues(draft)...)
	}
	return issues
}

// stripLeadingSituationID removes an internal situation identifier only when it
// occupies its own leading line and more script content follows. Mentioning the
// identifier inside the script is never touched.
func (r *Run) stripLeadingSituationID(draft string) string {
	if r.Situation == nil || strings.TrimSpace(r.Situation.ID) == "" {
		return draft
	}
	lines := strings.Split(draft, "\n")
	first := 0
	for first < len(lines) && strings.TrimSpace(lines[first]) == "" {
		first++
	}
	if first >= len(lines) || strings.TrimSpace(lines[first]) != strings.TrimSpace(r.Situation.ID) {
		return draft
	}
	rest := lines[first+1:]
	next := 0
	for next < len(rest) && strings.TrimSpace(rest[next]) == "" {
		next++
	}
	if next >= len(rest) {
		return draft
	}
	return strings.Join(rest[next:], "\n")
}

// scriptIsolateClosingAction moves the final caption clause or action phrase
// onto its own closing line only when the brief explicitly asks for a closing
// action. It never adds an action when none is requested.
func scriptIsolateClosingAction(draft string) string {
	lines := strings.Split(draft, "\n")
	idx := len(lines) - 1
	for idx >= 0 && strings.TrimSpace(lines[idx]) == "" {
		idx--
	}
	if idx < 0 || scriptClosingLine.MatchString(lines[idx]) {
		return draft
	}
	indent, label, body, hasLabel := scriptSplitLineLabel(lines[idx])
	if hasLabel && !scriptClosingCaption.MatchString(label) {
		return draft
	}
	remaining, closing := scriptSplitClosingClause(body)
	if closing == "" {
		return draft
	}
	out := append([]string{}, lines[:idx]...)
	if remaining != "" {
		if hasLabel {
			out = append(out, indent+label+" "+remaining)
		} else {
			out = append(out, indent+remaining)
		}
	}
	out = append(out, indent+"Closing action: "+closing)
	return strings.Join(out, "\n")
}

func scriptSplitLineLabel(line string) (indent, label, body string, ok bool) {
	match := scriptLineLabel.FindStringSubmatch(line)
	if match == nil {
		leading := len(line) - len(strings.TrimLeft(line, " \t"))
		return line[:leading], "", strings.TrimSpace(line), false
	}
	return match[1], match[2], strings.TrimSpace(match[4]), true
}

func scriptSplitClosingClause(body string) (string, string) {
	for _, separator := range []string{"|", "•"} {
		if at := strings.LastIndex(body, separator); at > 0 {
			left := strings.TrimSpace(strings.TrimRight(body[:at], " |;"))
			right := strings.TrimSpace(body[at+len(separator):])
			if left != "" && right != "" {
				return left, right
			}
		}
	}
	start := scriptLastSentenceStart(strings.TrimSpace(body))
	if start <= 0 {
		return "", ""
	}
	trimmed := strings.TrimSpace(body)
	left := strings.TrimSpace(trimmed[:start])
	right := strings.TrimSpace(trimmed[start:])
	if left == "" || right == "" {
		return "", ""
	}
	return left, right
}

func scriptLastSentenceStart(text string) int {
	trimmed := strings.TrimRight(text, " \t")
	start := 0
	for i := 0; i+1 < len(trimmed); i++ {
		if !strings.ContainsRune(".!?", rune(trimmed[i])) {
			continue
		}
		j := i + 1
		for j < len(trimmed) && (trimmed[j] == ' ' || trimmed[j] == '\t') {
			j++
		}
		if j < len(trimmed) && j > i+1 {
			start = j
			i = j - 1
		}
	}
	return start
}

func (r *Run) scriptInstructions() string {
	t := r.ScriptTiming
	if t == nil {
		return ""
	}
	beats := scriptBeatsFor(t.DurationSeconds)
	var b strings.Builder
	name := scriptHeaderName(r.Request.Message)
	if t.AudioOnly {
		fmt.Fprintf(&b, "\nWrite a timed audio script, not narration-only prose. Start with a short header naming the requested format and runtime (%s). ", name)
	} else {
		fmt.Fprintf(&b, "\nWrite a timed script, not narration-only prose. Start with a short header naming the requested format and runtime (%s). ", name)
	}
	ranges, budgets := scriptBeatPromptLists(t, beats)
	fmt.Fprintf(&b, "Use exactly these contiguous beat boundaries in this order and copy them verbatim: %s. ", strings.Join(ranges, ", "))
	if t.AudioOnly {
		b.WriteString("For each beat, put its range first and write only the exact spoken lines the brief requests; do not add visual directions or on-screen captions unless asked. ")
	} else {
		b.WriteString("For each beat, start a line with its range, then give separate picture/action or visual notes, exact spoken lines when speech or a host is requested, and short on-screen text or captions. ")
	}
	fmt.Fprintf(&b, "Budget only the spoken words against %d words per minute: keep the spoken words in %d to %d words overall, with per-beat spoken limits of %s. Label each spoken line with exactly one plain Speech: or Host: prefix at the start of the line, never both or nested like Speech: Host:, and never inside square brackets like [Speech]:. Only the words after that single label count as speech; labels, beat ranges, captions, visual directions, actions, overlays and cues never count. ", t.Pace, t.SpokenMin, t.SpokenMax, strings.Join(budgets, "; "))
	fmt.Fprintf(&b, "Keep the complete script, including directions and on-screen text, to at most %d words total. ", t.TotalMax)
	b.WriteString("Use clock timestamps as minutes:seconds (for example 0:05; 04:00 is four minutes, not four seconds) and copy the supplied boundaries exactly. ")
	b.WriteString("Compose each spoken line to fit its beat limit on the first pass: count the words after the single label before moving to the next beat. Keep every required fact; if a detail, caveat or condition will not fit in speech, move it to on-screen text or captions when the format has them, or tighten the spoken wording without dropping any fact, condition, identity disclosure or privacy boundary. ")
	b.WriteString("Every required caveat, condition, identity disclosure and consent or privacy boundary from the brief must still appear, in speech or in on-screen text or captions; reserve total budget for these caption-only caveats and do not drop them when shortening. ")
	if t.RequiresSpeech {
		b.WriteString("The brief requires a spoken track: include spoken lines and keep every beat within its spoken limit. ")
	}
	b.WriteString("Follow the brief's requested parts and length over any generic default; omit unrequested sections such as a post caption or CTA when they are not asked for or would exceed the limit. Make the change legible on mute and keep required privacy boundaries and closing lines exact. When the brief gives an explicit list of items, controls, exclusions or conditions, distribute every item across the beats' visual directions and on-screen text, preserving each item's exact wording and scope; never collapse, merge or drop list items even when the spoken track is tight. If the brief explicitly asks for one closing CTA or closing action, put that single requested action alone on the final text line as `Closing action: ...`, using only an action supported by the brief; never combine the closing action with another instruction or caption. Keep every claim at the exact strength and scope of the supplied evidence; never widen a limited condition, boundary or observed limitation into an absolute guarantee. End with the requested content only; never start with or append the internal situation ID, unrequested footer, label, metadata, slug, source map or underscore-joined artifact.")
	return b.String()
}

func scriptBeatPromptLists(t *ScriptTiming, beats []scriptBeat) ([]string, []string) {
	ranges := make([]string, 0, len(beats))
	budgets := make([]string, 0, len(beats))
	for _, beat := range beats {
		label := fmt.Sprintf("[%s-%s]", scriptClock(beat.Start), scriptClock(beat.End))
		ranges = append(ranges, label)
		budgets = append(budgets, fmt.Sprintf("%s at most %d spoken words", label, t.beatSpokenLimit(beat.End-beat.Start)))
	}
	return ranges, budgets
}

func scriptClock(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func scriptHeaderName(message string) string {
	var parts []string
	if format := placementFormat.FindString(message); format != "" {
		parts = append(parts, strings.ToLower(format))
	}
	if duration := durationUnits.FindString(message); duration != "" {
		parts = append(parts, duration)
	}
	if len(parts) == 0 {
		return "requested format and runtime"
	}
	return strings.Join(parts, " ")
}
