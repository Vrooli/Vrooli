package prose

import "strings"

// Long chapters are written one bounded scene beat at a time. A single local
// completion for a 2,000-word chapter regularly truncates or drifts; a beat
// fits comfortably in the model's output window and preserves the generated
// prose as the chapter grows.
const (
	novelStageMinWords = 900
	novelBeatWords     = 450
	novelBeatSlack     = 70
)

func (r *Run) novelStageTarget() (wordRange, bool) {
	if !r.fictionChapter() || r.Request.Passage != nil || r.Request.RevisionOf != "" || strings.TrimSpace(r.Request.Draft) != "" {
		return wordRange{}, false
	}
	w, ok := r.lengthTarget()
	if !ok || w.low < novelStageMinWords {
		return wordRange{}, false
	}
	return w, true
}

type novelStagePlan struct {
	actions        []string
	constraints    []string
	outcome        string
	closing        string
	openingClock   string
	openingPeriod  string
	previousEnding string
	openings       []string
	beats          []novelStageBeat
}

type novelStageBeat struct {
	index   int
	action  string
	later   string
	final   bool
	anchors []string
	details []novelStageDetail
}

// novelStageDetail is a concrete time, quantity or route designation stated in
// a beat's ordered action. Opening details (for example a clock time and a
// posted-load sign) belong to the beat that names them and are checked there,
// rather than being left for the final beat to absorb.
type novelStageDetail struct {
	kind   string
	label  string
	number string
	unit   string
	period string
}

var novelConstraintPrefixes = []string{
	"keep ", "avoid ", "do not ", "don't ", "never ", "let behavior ", "start with ",
	"treat ", "maintain ", "preserve ", "use only ", "without ",
}

func isNovelConstraintSentence(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, prefix := range novelConstraintPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func novelStageBeatCount(w wordRange) int {
	aim := (w.low + w.high) / 2
	n := (aim + novelBeatWords - 1) / novelBeatWords
	if n < 3 {
		n = 3
	}
	if n > 12 {
		n = 12
	}
	return n
}

const novelPreviousEndingMarker = "Previous ending for continuity only. Continue after it without repeating it:"

// isNovelPromptSectionBoundary identifies the controlled CLI prompt sections
// that may follow the previous-ending continuity block.
func isNovelPromptSectionBoundary(lower string) bool {
	for _, prefix := range []string{
		"reserve for the following part:",
		"earlier chapter openings",
		"produce a fresh version",
		"the final sentence is fixed",
		"required response format:",
		"use these exact terms:",
		"include these exact terms:",
		"omit the heading",
		"this is original fiction",
		"treat excerpts and source",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// novelPreviousEndingFromPrompt extracts the previous chapter ending that the
// CLI placed in the actual prompt for continuity only. Normalization for
// repeat detection matches the CLI manuscript repeated-passage check.
func novelPreviousEndingFromPrompt(message string) string {
	i := strings.LastIndex(message, novelPreviousEndingMarker)
	if i < 0 {
		return ""
	}
	rest := message[i+len(novelPreviousEndingMarker):]
	lines := strings.Split(rest, "\n")
	var kept []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if len(kept) == 0 && line == "" {
			continue
		}
		if line != "" && isNovelPromptSectionBoundary(strings.ToLower(line)) {
			break
		}
		kept = append(kept, raw)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

type novelDirectiveState struct {
	contract     novelContract
	actions      []string
	constraints  []string
	outcome      string
	skipPrev     bool
	skipOpenings bool
}

func novelStageDirectives(r *Run, contract novelContract) (actions, constraints []string, outcome string) {
	st := novelDirectiveState{contract: contract}
	for _, raw := range strings.Split(r.Request.Message, "\n") {
		st.scanLine(raw)
	}
	// A constraint-only outcome or a brief with no separate directive still
	// needs grounded action rather than an empty beat.
	if len(st.actions) == 0 && strings.TrimSpace(r.Request.Message) != "" {
		st.actions = append(st.actions, firstNovelDirective(r.Request.Message))
	}
	return st.actions, st.constraints, st.outcome
}

func (st *novelDirectiveState) scanLine(raw string) {
	line := strings.TrimSpace(raw)
	lower := strings.ToLower(line)
	if st.skipWhileInSection(&st.skipOpenings, line, lower) {
		return
	}
	if st.skipWhileInSection(&st.skipPrev, line, lower) {
		return
	}
	if line == "" {
		return
	}
	if st.handleDirectiveHeader(line, lower) {
		return
	}
	line, lower = st.extractOutcome(line, lower)
	if line == "" || novelDirectiveIgnoredLine(lower) {
		return
	}
	st.collectSentences(line)
}

func (st *novelDirectiveState) skipWhileInSection(skip *bool, line, lower string) bool {
	if !*skip {
		return false
	}
	if line == "" || !isNovelPromptSectionBoundary(lower) {
		return true
	}
	*skip = false
	return false
}

func (st *novelDirectiveState) handleDirectiveHeader(line, lower string) bool {
	if strings.HasPrefix(lower, "previous checkpoint:") {
		return true
	}
	if strings.HasPrefix(lower, "previous ending for continuity only") {
		st.skipPrev = true
		return true
	}
	if strings.HasPrefix(lower, "earlier chapter openings") {
		st.skipOpenings = true
		return true
	}
	return false
}

func (st *novelDirectiveState) extractOutcome(line, lower string) (string, string) {
	if i := strings.Index(lower, "finish this part with the following outcome:"); i >= 0 {
		st.outcome = strings.TrimSpace(line[i+len("finish this part with the following outcome:"):])
		line = strings.TrimSpace(line[:i])
		if line == "" {
			return "", ""
		}
		lower = strings.ToLower(line)
	}
	if i := strings.Index(lower, "by the end establish:"); i >= 0 {
		st.outcome = strings.TrimSpace(line[i+len("by the end establish:"):])
		line = strings.TrimSpace(line[:i])
		if line == "" {
			return "", ""
		}
		lower = strings.ToLower(line)
	}
	return line, lower
}

func novelDirectiveIgnoredLine(lower string) bool {
	for _, prefix := range []string{
		"the final sentence is fixed",
		"required response format:",
		"use these exact terms:",
		"include these exact terms:",
		"omit the heading",
		"reserve for the following",
		"produce a fresh version",
		"this is original fiction",
		"treat excerpts and source",
		"manuscript:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func (st *novelDirectiveState) collectSentences(line string) {
	for _, sentence := range novelSplitSentences(line) {
		s := strings.TrimSpace(sentence)
		if novelDirectiveSentenceSkip(s, st.contract) {
			continue
		}
		if isNovelConstraintSentence(s) {
			st.constraints = append(st.constraints, s)
			continue
		}
		st.actions = append(st.actions, s)
	}
}

func novelDirectiveSentenceSkip(s string, contract novelContract) bool {
	if s == "" {
		return true
	}
	if contract.ending != "" && s == contract.ending {
		return true
	}
	if contract.delimiter != "" && s == contract.delimiter {
		return true
	}
	return isNovelMetaDirectiveSentence(s, strings.ToLower(s))
}

func isNovelMetaDirectiveSentence(s, sl string) bool {
	return explicitRange.MatchString(s) ||
		strings.HasPrefix(sl, "write only part") ||
		strings.HasPrefix(sl, "write the requested") ||
		strings.Contains(sl, "literal delimiter [[end ")
}

func firstNovelDirective(message string) string {
	for _, raw := range strings.Split(message, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "write ") || strings.HasPrefix(lower, "use these exact terms") || strings.HasPrefix(lower, "the final sentence") || strings.HasPrefix(lower, "required response format") || strings.HasPrefix(lower, "this is original fiction") || strings.HasPrefix(lower, "omit the heading") {
			continue
		}
		sentences := novelSplitSentences(line)
		if len(sentences) > 0 {
			return sentences[0]
		}
		return line
	}
	return strings.TrimSpace(message)
}

func novelStageAnchorsIn(text string, anchors []string) []string {
	var out []string
	for _, anchor := range anchors {
		if strings.Contains(text, anchor) {
			out = append(out, anchor)
		}
	}
	return out
}

func isNovelTerminalDirective(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, prefix := range []string{"end at ", "end on ", "end with ", "end by ", "close on ", "close with ", "finish on ", "finish with ", "stop at ", "stop on ", "stop with ", "conclude "} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
