package prose

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	scriptTargetBeatSeconds = 5
	scriptMaxBeats          = 12
)

type scriptBeat struct {
	Start int
	End   int
}

type scriptBeatMarker struct {
	Beat  scriptBeat
	Start int
	End   int
}

var (
	explicitSpokenCap     = regexp.MustCompile(`(?i)\b(\d{1,4})\s+spoken\s+words\b`)
	explicitTotalCap      = regexp.MustCompile(`(?i)\b(\d{1,4})\s+total\s+words\b`)
	scriptHostRequired    = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:host|narrator|voice[\s-]?over|presenter|v\.?\s*o\.?)(?:[^a-z]|$)|must speak`)
	scriptAudioOnlyPrompt = regexp.MustCompile(`(?i)\b(?:audio[-\s]?only|audio ad|radio (?:ad|spot|script)|podcast|voice[-\s]?over only|sound only|no visuals?)\b`)
	scriptClockRange      = regexp.MustCompile(`(?i)\b(\d{1,2}):(\d{1,2})\s*[-–—]\s*(\d{1,2}):(\d{1,2})\b`)
	scriptSecondRange     = regexp.MustCompile(`(?i)\b(\d{1,2})\s*[-–—]\s*(\d{1,2})\s*(?:s|secs?|seconds?)\b`)
	scriptClockToken      = regexp.MustCompile(`\b(\d{1,2}):(\d{1,2})\b`)
	scriptLeadingBeat     = regexp.MustCompile(`(?i)^\[?\s*\d{1,2}(?::\d{1,2})?\s*[-–—]\s*\d{1,2}(?::\d{1,2})?\s*(?:s|secs?|seconds?)?\s*\]?\s*(?:[:：]\s*)?`)
	scriptSpeechPrefix    = regexp.MustCompile(`(?i)^(?:\[\s*)?(?:host|speaker|narrator|voice(?:[\s-]?over)?|v\.?\s*o\.?|audio|speech|presenter|actor|dialogue|line)(?:\s*\([^)]*\)|[\s-]+(?:v\.?\s*o\.?|vo|voice[\s-]?over))?\s*(?:\])?\s*[:：\-]\s*`)
	scriptBracketLabel    = regexp.MustCompile(`(?i)^\[\s*(?:host|speaker|narrator|voice(?:[\s-]?over)?|v\.?\s*o\.?|audio|speech|presenter|actor|dialogue|line)(?:\s*\([^)]*\)|[\s-]+(?:v\.?\s*o\.?|vo|voice[\s-]?over))?\s*\]\s*[:：\-]`)
	scriptInlineCue       = regexp.MustCompile(`(?i)(?:^|\s)(?:captions?|visuals?|on[- ]?screen(?: text)?|screen text|overlay|action|stage direction|direction|sfx|sound effect|music|cue|cta|call to action|post caption|title card|lower third|b-?roll|graphic)\s*[:：]`)
	scriptBracketCue      = regexp.MustCompile(`[\[\(][^\]\)]*[\]\)]`)
)

func scriptBeatsFor(duration int) []scriptBeat {
	if duration <= 0 {
		return nil
	}
	count := (duration + scriptTargetBeatSeconds - 1) / scriptTargetBeatSeconds
	if count < 2 {
		count = min(2, duration)
	}
	count = min(count, scriptMaxBeats)
	beats := make([]scriptBeat, 0, count)
	for i := 0; i < count; i++ {
		beats = append(beats, scriptBeat{
			Start: duration * i / count,
			End:   duration * (i + 1) / count,
		})
	}
	return beats
}

func (t *ScriptTiming) beatSpokenLimit(seconds int) int {
	if t == nil || seconds <= 0 {
		return 0
	}
	maxWords := t.SpokenMax
	if maxWords <= 0 {
		maxWords = t.SpokenTarget
	}
	if maxWords <= 0 {
		return 0
	}
	if t.DurationSeconds <= 0 {
		return min(maxWords, scriptPacedSpokenLimit(seconds))
	}
	limit := (seconds*maxWords + t.DurationSeconds - 1) / t.DurationSeconds
	return min(limit, scriptPacedSpokenLimit(seconds))
}

func (t *ScriptTiming) draftIssues(draft string) []string {
	markers, malformed := scriptBeatMarkers(draft)
	issues := append([]string{}, malformed...)
	beats := scriptMarkerBeats(markers)
	if len(beats) > 0 {
		issues = append(issues, scriptBeatCoverageIssues(beats, t.DurationSeconds)...)
		issues = append(issues, t.beatSpeechIssues(draft, markers)...)
	}
	spoken, hasSpeech, bracketLabel := scriptSpokenSummary(draft)
	if t.RequiresSpeech && !hasSpeech {
		issues = append(issues, "missing spoken track: the brief requires spoken lines")
	}
	if hasSpeech {
		if bracketLabel {
			issues = append(issues, "Write spoken lines with a plain Speech: or Host: label, not bracketed [Speech]: or [VO]:.")
		}
		if words := len(strings.Fields(spoken)); t.SpokenMax > 0 && words > t.SpokenMax {
			issues = append(issues, fmt.Sprintf("too long: %d spoken words, maximum %d", words, t.SpokenMax))
		}
	}
	return issues
}

func scriptBeatMarkers(text string) ([]scriptBeatMarker, []string) {
	var markers []scriptBeatMarker
	var malformed []string
	seen := map[string]bool{}
	var spans [][2]int
	var addMalformed func(string)
	addMalformed = func(message string) {
		if !seen[message] {
			seen[message] = true
			malformed = append(malformed, message)
		}
	}
	for _, loc := range scriptClockRange.FindAllStringSubmatchIndex(text, -1) {
		spans = append(spans, [2]int{loc[0], loc[1]})
		part := func(i int) string { return text[loc[2*i]:loc[2*i+1]] }
		startMin, startSec, endMin, endSec := part(1), part(2), part(3), part(4)
		if problem := scriptClockProblem(text[loc[0]:loc[1]], startSec, endSec); problem != "" {
			addMalformed(problem)
			continue
		}
		markers = append(markers, scriptBeatMarker{
			Beat:  scriptBeat{Start: scriptClockSeconds(startMin, startSec), End: scriptClockSeconds(endMin, endSec)},
			Start: loc[0],
			End:   loc[1],
		})
	}
	for _, loc := range scriptSecondRange.FindAllStringSubmatchIndex(text, -1) {
		start, _ := strconv.Atoi(text[loc[2]:loc[3]])
		end, _ := strconv.Atoi(text[loc[4]:loc[5]])
		markers = append(markers, scriptBeatMarker{
			Beat:  scriptBeat{Start: start, End: end},
			Start: loc[0],
			End:   loc[1],
		})
	}
	for _, loc := range scriptClockToken.FindAllStringSubmatchIndex(text, -1) {
		if scriptInsideSpan(loc[0], spans) {
			continue
		}
		seconds := text[loc[4]:loc[5]]
		value, _ := strconv.Atoi(seconds)
		if len(seconds) != 2 || value >= 60 {
			addMalformed(fmt.Sprintf("malformed timestamp %q: use M:SS with two-digit seconds below 60", text[loc[0]:loc[1]]))
		}
	}
	sort.SliceStable(markers, func(i, j int) bool {
		if markers[i].Start != markers[j].Start {
			return markers[i].Start < markers[j].Start
		}
		return markers[i].End < markers[j].End
	})
	return markers, malformed
}

func scriptInsideSpan(pos int, spans [][2]int) bool {
	for _, span := range spans {
		if pos >= span[0] && pos < span[1] {
			return true
		}
	}
	return false
}

func scriptClockProblem(raw, startSec, endSec string) string {
	if !scriptClockPartValid(startSec) || !scriptClockPartValid(endSec) {
		return fmt.Sprintf("malformed timestamp %q: use M:SS with two-digit seconds below 60", raw)
	}
	return ""
}

func scriptClockPartValid(part string) bool {
	if len(part) != 2 {
		return false
	}
	value, err := strconv.Atoi(part)
	return err == nil && value >= 0 && value < 60
}

func scriptClockSeconds(minutes, seconds string) int {
	m, _ := strconv.Atoi(minutes)
	s, _ := strconv.Atoi(seconds)
	return m*60 + s
}

func scriptMarkerBeats(markers []scriptBeatMarker) []scriptBeat {
	beats := make([]scriptBeat, 0, len(markers))
	for _, marker := range markers {
		beats = append(beats, marker.Beat)
	}
	return beats
}

func scriptBeatCoverageIssues(beats []scriptBeat, duration int) []string {
	if len(beats) == 0 || duration <= 0 {
		return nil
	}
	var issues []string
	if beats[0].Start != 0 {
		issues = append(issues, fmt.Sprintf("timed beats must start at 0:00, got %d seconds", beats[0].Start))
	}
	maxEnd := 0
	prevEnd := -1
	for i, beat := range beats {
		if beat.End < beat.Start {
			issues = append(issues, fmt.Sprintf("timed beat ends before it starts: %d-%d seconds", beat.Start, beat.End))
			continue
		}
		if beat.End > duration {
			issues = append(issues, fmt.Sprintf("timed beat exceeds %d-second duration: ends at %d seconds", duration, beat.End))
		}
		if i > 0 && beat.Start != prevEnd {
			issues = append(issues, fmt.Sprintf("timed beats must be contiguous: beat starts at %d seconds after previous ends at %d", beat.Start, prevEnd))
		}
		maxEnd = max(maxEnd, beat.End)
		prevEnd = beat.End
	}
	if maxEnd < duration {
		issues = append(issues, fmt.Sprintf("timed beats do not cover the declared %d-second duration", duration))
	}
	return issues
}

func (t *ScriptTiming) beatSpeechIssues(text string, markers []scriptBeatMarker) []string {
	return t.beatSpeechIssuesWithLimit(text, markers, t.beatSpokenLimit)
}

func (t *ScriptTiming) beatSpeechIssuesWithLimit(text string, markers []scriptBeatMarker, limitFor func(int) int) []string {
	var issues []string
	for i, marker := range markers {
		seconds := marker.Beat.End - marker.Beat.Start
		if seconds <= 0 {
			continue
		}
		end := len(text)
		if i+1 < len(markers) {
			end = markers[i+1].Start
		}
		segment := scriptBeatSegment(text[marker.End:end])
		spoken, ok, _ := scriptSpokenSummary(segment)
		if !ok {
			continue
		}
		words := len(strings.Fields(spoken))
		limit := limitFor(seconds)
		if limit > 0 && words > limit {
			issues = append(issues, fmt.Sprintf("too long: timed beat %d-%ds has %d spoken words, maximum %d", marker.Beat.Start, marker.Beat.End, words, limit))
		}
	}
	return issues
}

func scriptBeatSegment(segment string) string {
	segment = strings.TrimLeft(segment, " \t")
	segment = strings.TrimPrefix(segment, "]")
	segment = strings.TrimPrefix(segment, "）")
	segment = strings.TrimPrefix(segment, ")")
	segment = strings.TrimRight(segment, " \t\n")
	segment = strings.TrimSuffix(segment, "[")
	segment = strings.TrimSuffix(segment, "（")
	segment = strings.TrimSuffix(segment, "(")
	segment = strings.TrimLeft(segment, " \t")
	segment = strings.TrimPrefix(segment, ":")
	segment = strings.TrimPrefix(segment, "：")
	return strings.TrimLeft(segment, " \t")
}

func scriptSpokenSummary(text string) (string, bool, bool) {
	var spoken []string
	bracketLabel := false
	for _, line := range strings.Split(text, "\n") {
		value, ok, bracketed := scriptSpokenLine(line)
		if !ok {
			continue
		}
		spoken = append(spoken, value)
		if bracketed {
			bracketLabel = true
		}
	}
	if len(spoken) == 0 {
		return "", false, bracketLabel
	}
	return strings.Join(spoken, " "), true, bracketLabel
}

func scriptSpokenLine(line string) (string, bool, bool) {
	trimmed := scriptTrimLineWrapper(strings.TrimSpace(line))
	if loc := scriptLeadingBeat.FindStringIndex(trimmed); loc != nil {
		trimmed = strings.TrimSpace(trimmed[loc[1]:])
	}
	bracketed := scriptBracketLabel.MatchString(trimmed)
	loc := scriptSpeechPrefix.FindStringIndex(trimmed)
	if loc == nil {
		return "", false, false
	}
	rest := strings.TrimSpace(trimmed[loc[1]:])
	rest = scriptTrimSpokenNested(rest)
	if cue := scriptInlineCue.FindStringIndex(rest); cue != nil {
		rest = strings.TrimSpace(rest[:cue[0]])
	}
	rest = scriptBracketCue.ReplaceAllString(rest, " ")
	rest = strings.Join(strings.Fields(rest), " ")
	rest = strings.TrimSpace(strings.Trim(rest, "\"'“”"))
	if rest == "" {
		return "", false, bracketed
	}
	return rest, true, bracketed
}

// scriptCanonicalLabels cleans redundant speech labels produced by models
// (for example "Speech: Host:" or "[Speech]:") without changing the spoken
// words. The first label and any beat prefix keep their position.
func scriptCanonicalLabels(draft string) string {
	lines := strings.Split(draft, "\n")
	for i, line := range lines {
		lines[i] = scriptCanonicalLineLabels(line)
	}
	return strings.Join(lines, "\n")
}

func scriptCanonicalLineLabels(line string) string {
	leading := len(line) - len(strings.TrimLeft(line, " \t"))
	body := line[leading:]
	var beat string
	if loc := scriptLeadingBeat.FindStringIndex(body); loc != nil {
		beat, body = body[:loc[1]], body[loc[1]:]
	}
	first := scriptSpeechPrefix.FindStringIndex(body)
	if first == nil || first[0] != 0 {
		return line
	}
	label := body[:first[1]]
	rest, nested := scriptStripNestedLabels(body[first[1]:])
	bracketed := scriptBracketLabel.MatchString(label)
	if !nested && !bracketed {
		return line
	}
	if bracketed {
		label = scriptPlainBracketLabel(label)
	}
	return line[:leading] + beat + label + strings.TrimLeft(rest, " \t")
}

func scriptStripNestedLabels(rest string) (string, bool) {
	nested := false
	for {
		trimmed := strings.TrimLeft(rest, " \t")
		loc := scriptSpeechPrefix.FindStringIndex(trimmed)
		if loc == nil || loc[0] != 0 {
			return rest, nested
		}
		nested = true
		rest = trimmed[loc[1]:]
	}
}

func scriptPlainBracketLabel(label string) string {
	plain := strings.TrimSpace(label)
	colon := strings.IndexAny(plain, ":：-")
	if colon < 0 {
		return label
	}
	return strings.TrimSpace(strings.Trim(plain[:colon], "[] ")) + ": "
}

func scriptTrimLineWrapper(line string) string {
	for _, pair := range [][2]string{{"[", "]"}, {"(", ")"}} {
		if strings.HasPrefix(line, pair[0]) && strings.HasSuffix(line, pair[1]) && len(line) >= 2 {
			inner := line[1 : len(line)-1]
			if strings.Contains(inner, pair[1]) {
				continue
			}
			line = strings.TrimSpace(inner)
		}
	}
	return line
}

func scriptTrimSpokenNested(value string) string {
	for i := 0; i < 3; i++ {
		loc := scriptSpeechPrefix.FindStringIndex(value)
		if loc == nil {
			break
		}
		value = strings.TrimSpace(value[loc[1]:])
	}
	return value
}
