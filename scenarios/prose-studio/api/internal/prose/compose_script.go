package prose

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const defaultScriptPace = 140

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
}

var placementFormat = regexp.MustCompile(`(?i)\b(vertical|horizontal|portrait|landscape|square)\b`)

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
	timing := &ScriptTiming{
		DurationSeconds: seconds,
		Pace:            pace,
		SpokenTarget:    spoken.Target,
		SpokenMin:       spoken.Min,
		SpokenMax:       spoken.Max,
		TotalMax:        max(seconds*8, spoken.Max*2+40),
		RequiresSpeech:  audioOnly || scriptHostRequired.MatchString(message),
		AudioOnly:       audioOnly,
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

func (r *Run) scriptReviewIssues() []string {
	if r.ScriptTiming == nil {
		return nil
	}
	return r.ScriptTiming.reviewIssues(r.Drafts)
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
	fmt.Fprintf(&b, "Budget only the spoken words against %d words per minute: keep the spoken words in %d to %d words overall, with per-beat spoken limits of %s. Label spoken lines with a plain Speech: or Host: prefix at the start of the line, never inside square brackets like [Speech]:. Only labeled speech counts as speech; captions, visual directions, actions, overlays and cues never count. ", t.Pace, t.SpokenMin, t.SpokenMax, strings.Join(budgets, "; "))
	fmt.Fprintf(&b, "Keep the complete script, including directions and on-screen text, to at most %d words total. ", t.TotalMax)
	b.WriteString("Use clock timestamps as minutes:seconds (for example 0:05; 04:00 is four minutes, not four seconds) and copy the supplied boundaries exactly. ")
	b.WriteString("Every required caveat, condition, identity disclosure and consent or privacy boundary from the brief must still appear, in speech or in on-screen text or captions; reserve total budget for these caption-only caveats and do not drop them when shortening. ")
	if t.RequiresSpeech {
		b.WriteString("The brief requires a spoken track: include spoken lines and keep every beat within its spoken limit. ")
	}
	b.WriteString("Follow the brief's requested parts and length over any generic default; omit unrequested sections such as a post caption or CTA when they are not asked for or would exceed the limit. Make the change legible on mute and keep required privacy boundaries and closing lines exact. Keep every claim at the exact strength and scope of the supplied evidence; never widen a limited condition, boundary or observed limitation into an absolute guarantee. End with the requested content only; never append an unrequested footer, label, metadata, slug, source map or underscore-joined artifact.")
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
