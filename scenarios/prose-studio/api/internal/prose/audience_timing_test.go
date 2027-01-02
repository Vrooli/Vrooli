package prose

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type audienceTimedBeat struct {
	start int
	end   int
}

type audienceBeatMarker struct {
	beat  audienceTimedBeat
	start int
	end   int
}

const audienceSpokenWordsPerSecondTenths = 27 // 2.7 spoken words/second

var (
	audienceTimeRange    = regexp.MustCompile(`(?i)(\d{1,2}):(\d{2})\s*[-–—]\s*(\d{1,2}):(\d{2})`)
	audienceSecondRange  = regexp.MustCompile(`(?i)\b(\d{1,2})\s*[-–—]\s*(\d{1,2})\s*(?:s|secs?|seconds?)\b`)
	audienceTimeMarker   = regexp.MustCompile(`\b(\d{1,2}):(\d{2})\b`)
	audienceSecondMarker = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:s|secs?|seconds?)\b`)
	audienceSpokenPrefix = regexp.MustCompile(`(?i)^(?:host|speaker|narrator|voice(?:[\s-]?over)?|v\.?\s*o\.?|audio|speech|presenter|actor|dialogue|line)(?:\s*\([^)]*\)|[\s-]+(?:v\.?\s*o\.?|vo|voice[\s-]?over))?\s*[:：\-]\s*`)
	audienceLeadingBeat  = regexp.MustCompile(`(?i)^\[?\s*\d{1,2}(?::\d{2})?\s*[-–—]\s*\d{1,2}(?::\d{2})?\s*(?:s|secs?|seconds?)?\s*\]?\s*(?:[:：]\s*)?`)
	audienceHostRequired = regexp.MustCompile(`(?i)\b(?:host|narrator|voice[\s-]?over|v\.?\s*o\.?)\b`)
	audienceInlineCue    = regexp.MustCompile(`(?i)(?:^|\s)(?:captions?|visuals?|on[- ]?screen(?: text)?|screen text|overlay|action|stage direction|direction|sfx|sound effect|music|cue|cta|call to action|post caption|title card|lower third|b-?roll|graphic)\s*[:：]`)
	audienceBracketCue   = regexp.MustCompile(`[\[\(][^\]\)]*[\]\)]`)
)

func audienceTimedReasons(c audienceCase, text string) []string {
	if c.MinTimedBeats == 0 && c.DurationSeconds == 0 {
		return nil
	}
	beats := parseAudienceBeats(text)
	var reasons []string
	if len(beats) < c.MinTimedBeats {
		reasons = append(reasons, fmt.Sprintf("missing timed beats: found %d, minimum %d", len(beats), c.MinTimedBeats))
	}
	if c.DurationSeconds > 0 {
		reasons = append(reasons, audienceBeatReasons(beats, text, c.DurationSeconds)...)
	}
	return reasons
}

func audienceBeatMarkers(text string) []audienceBeatMarker {
	var markers []audienceBeatMarker
	for _, loc := range audienceTimeRange.FindAllStringSubmatchIndex(text, -1) {
		beat := audienceTimedBeat{
			start: audienceClockSeconds(text[loc[2]:loc[3]], text[loc[4]:loc[5]]),
			end:   audienceClockSeconds(text[loc[6]:loc[7]], text[loc[8]:loc[9]]),
		}
		markers = append(markers, audienceBeatMarker{beat: beat, start: loc[0], end: loc[1]})
	}
	for _, loc := range audienceSecondRange.FindAllStringSubmatchIndex(text, -1) {
		start, _ := strconv.Atoi(text[loc[2]:loc[3]])
		end, _ := strconv.Atoi(text[loc[4]:loc[5]])
		beat := audienceTimedBeat{start: start, end: end}
		markers = append(markers, audienceBeatMarker{beat: beat, start: loc[0], end: loc[1]})
	}
	sort.SliceStable(markers, func(i, j int) bool {
		if markers[i].start != markers[j].start {
			return markers[i].start < markers[j].start
		}
		return markers[i].end < markers[j].end
	})
	return markers
}

func parseAudienceBeats(text string) []audienceTimedBeat {
	markers := audienceBeatMarkers(text)
	beats := make([]audienceTimedBeat, 0, len(markers))
	for _, marker := range markers {
		beats = append(beats, marker.beat)
	}
	return beats
}

func audienceClockSeconds(minutes, seconds string) int {
	m, _ := strconv.Atoi(minutes)
	s, _ := strconv.Atoi(seconds)
	return m*60 + s
}

func audienceBeatReasons(beats []audienceTimedBeat, text string, duration int) []string {
	if len(beats) == 0 {
		return nil
	}
	var reasons []string
	if beats[0].start != 0 {
		reasons = append(reasons, fmt.Sprintf("timed beats must start at 0:00, got %d seconds", beats[0].start))
	}
	if problem := audienceBeatBounds(beats, duration); problem != "" {
		reasons = append(reasons, problem)
	}
	if audienceMaxMarkerSeconds(text) < duration {
		reasons = append(reasons, fmt.Sprintf("timed beats do not cover the declared %d-second duration", duration))
	}
	return reasons
}

func audienceBeatBounds(beats []audienceTimedBeat, duration int) string {
	for _, beat := range beats {
		if beat.end < beat.start {
			return fmt.Sprintf("timed beat ends before it starts: %d-%d seconds", beat.start, beat.end)
		}
		if beat.end > duration {
			return fmt.Sprintf("timed beat exceeds %d-second duration: ends at %d seconds", duration, beat.end)
		}
	}
	return ""
}

func audienceMaxMarkerSeconds(text string) int {
	best := 0
	for _, match := range audienceTimeMarker.FindAllStringSubmatch(text, -1) {
		best = max(best, audienceClockSeconds(match[1], match[2]))
	}
	for _, match := range audienceSecondMarker.FindAllStringSubmatch(text, -1) {
		value, _ := strconv.Atoi(match[1])
		best = max(best, value)
	}
	return best
}

func audienceSpokenWordLimit(seconds int) int {
	if seconds <= 0 {
		return 0
	}
	return (seconds*audienceSpokenWordsPerSecondTenths + 9) / 10
}

func audienceRequiresHost(c audienceCase) bool {
	return audienceHostRequired.MatchString(c.Medium) || audienceHostRequired.MatchString(c.Message)
}

func audienceSpokenReasons(c audienceCase, text string) []string {
	requiresHost := audienceRequiresHost(c)
	if c.MaxSpokenWords <= 0 && c.DurationSeconds <= 0 && !requiresHost {
		return nil
	}
	spoken, ok := audienceSpokenText(text)
	if !ok {
		if requiresHost {
			return []string{"missing spoken track: brief requires a host"}
		}
		return nil
	}
	var reasons []string
	words := len(strings.Fields(spoken))
	if limit := audienceSpokenLimit(c); limit > 0 && words > limit {
		reasons = append(reasons, fmt.Sprintf("too long: %d spoken words, maximum %d", words, limit))
	}
	if c.DurationSeconds > 0 {
		reasons = append(reasons, audienceBeatSpeechReasons(text)...)
	}
	return reasons
}

func audienceSpokenLimit(c audienceCase) int {
	limit := 0
	if c.MaxSpokenWords > 0 {
		limit = c.MaxSpokenWords
	}
	if c.DurationSeconds > 0 {
		paced := audienceSpokenWordLimit(c.DurationSeconds)
		if limit == 0 || paced < limit {
			limit = paced
		}
	}
	return limit
}

func audienceBeatSpeechReasons(text string) []string {
	markers := audienceBeatMarkers(text)
	var reasons []string
	for i, marker := range markers {
		duration := marker.beat.end - marker.beat.start
		if duration < 0 {
			continue
		}
		end := len(text)
		if i+1 < len(markers) {
			end = markers[i+1].start
		}
		segment := audienceBeatSegment(text[marker.end:end])
		spoken, ok := audienceSpokenText(segment)
		if !ok {
			continue
		}
		words := len(strings.Fields(spoken))
		limit := audienceSpokenWordLimit(duration)
		if words > limit {
			reasons = append(reasons, fmt.Sprintf("too long: timed beat %d-%ds has %d spoken words, maximum %d", marker.beat.start, marker.beat.end, words, limit))
		}
	}
	return reasons
}

func audienceBeatSegment(segment string) string {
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

func audienceSpokenText(text string) (string, bool) {
	var spoken []string
	for _, line := range strings.Split(text, "\n") {
		if value, ok := audienceSpokenLine(line); ok {
			spoken = append(spoken, value)
		}
	}
	if len(spoken) == 0 {
		return "", false
	}
	return strings.Join(spoken, " "), true
}

func audienceSpokenLine(line string) (string, bool) {
	trimmed := trimAudienceLineWrapper(strings.TrimSpace(line))
	if loc := audienceLeadingBeat.FindStringIndex(trimmed); loc != nil {
		trimmed = strings.TrimSpace(trimmed[loc[1]:])
	}
	loc := audienceSpokenPrefix.FindStringIndex(trimmed)
	if loc == nil {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[loc[1]:])
	rest = trimAudienceSpokenNested(rest)
	if cue := audienceInlineCue.FindStringIndex(rest); cue != nil {
		rest = strings.TrimSpace(rest[:cue[0]])
	}
	rest = audienceBracketCue.ReplaceAllString(rest, " ")
	rest = strings.Join(strings.Fields(rest), " ")
	rest = strings.TrimSpace(strings.Trim(rest, "\"'“”"))
	if rest == "" {
		return "", false
	}
	return rest, true
}

func trimAudienceLineWrapper(line string) string {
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

func trimAudienceSpokenNested(value string) string {
	for i := 0; i < 3; i++ {
		loc := audienceSpokenPrefix.FindStringIndex(value)
		if loc == nil {
			break
		}
		value = strings.TrimSpace(value[loc[1]:])
	}
	return value
}

func TestAudienceAcceptanceTimingAndSpeechRegressions(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	ugc := cases["ai-ugc-web-console-browser-approval"]

	timecoded := "[0:00-0:03] Host: A short opening line.\n[0:03-0:08] Caption: Show Approve one tab or Decline.\n[0:08-0:12] Host: Only that tab is shared.\n[0:12-0:15] Host: Share one tab, not your session."
	require.Empty(t, audienceTimedReasons(ugc, timecoded))
	require.Len(t, parseAudienceBeats(timecoded), 4)

	shortBeats := "Vertical 15-second script. 0-3s caption One. 4-9s caption Two. 10-14s caption Three. 15s closing line Share one tab, not your session."
	require.Empty(t, audienceTimedReasons(ugc, shortBeats))

	noBeats := "Vertical 15-second script. Host: A short opening line. Caption: Share one tab, not your session."
	require.Contains(t, strings.Join(audienceTimedReasons(ugc, noBeats), "; "), "missing timed beats")

	shortCoverage := "[0:00-0:05] Host: A short opening line.\n[0:05-0:10] Caption: Share one tab, not your session."
	require.Contains(t, strings.Join(audienceTimedReasons(ugc, shortCoverage), "; "), "do not cover the declared 15-second duration")

	tooLongBeat := "[0:00-0:03] Host: A short opening line.\n[0:03-0:20] Host: Share one tab, not your session."
	require.Contains(t, strings.Join(audienceTimedReasons(ugc, tooLongBeat), "; "), "exceeds 15-second duration")

	longSpoken := "[0:00-0:15] Host: " + strings.Repeat("spoken ", 61) + "\nCaption: Share one tab, not your session."
	require.Contains(t, strings.Join(audienceSpokenReasons(ugc, longSpoken), "; "), "spoken words")

	longDirections := "[0:00-0:15] Host: " + strings.Repeat("speak ", 40) + "\n(Visual: " + strings.Repeat("stage direction words ", 60) + ")\nCaption: Share one tab, not your session."
	require.Empty(t, audienceSpokenReasons(ugc, longDirections))
}

func TestAudienceAcceptanceVideoLimitsAndSpeechPace(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	for id, want := range map[string]struct{ words, spoken int }{
		"ai-ugc-web-console-browser-approval": {150, 41},
		"ai-ugc-rewrite-decline":              {160, 54},
		"launch-video-web-console-editor":     {160, 54},
		"launch-video-browser-share":          {160, 41},
	} {
		c, ok := cases[id]
		require.True(t, ok, id)
		require.Equal(t, want.words, c.MaxWords, "%s overall word limit", id)
		require.Equal(t, want.spoken, c.MaxSpokenWords, "%s spoken word limit", id)
		require.Contains(t, c.Message, "2.7 words per second", "%s brief states spoken pace", id)
		require.Contains(t, c.Message, fmt.Sprintf("%d total words", want.words), "%s brief states overall limit", id)
	}

	// 2.7 words/second rounds up per beat and overall: 3s allows 9, 2s allows 6.
	require.Equal(t, 9, audienceSpokenWordLimit(3))
	require.Equal(t, 6, audienceSpokenWordLimit(2))
	require.Equal(t, 41, audienceSpokenWordLimit(15))
	require.Equal(t, 54, audienceSpokenWordLimit(20))

	// Fifteen words in a three-second beat must fail.
	tooFastBeat := "[0:00-0:03] Host: " + strings.Repeat("word ", 15) + "[0:03-0:15] Host: Share one tab."
	reasons := strings.Join(audienceSpokenReasons(cases["ai-ugc-web-console-browser-approval"], tooFastBeat), "; ")
	require.Contains(t, reasons, "timed beat 0-3s")
	require.Contains(t, reasons, "15 spoken words, maximum 9")

	// A beat at the rounded-up limit passes.
	atLimitBeat := "[0:00-0:03] Host: " + strings.Repeat("word ", 9) + "[0:03-0:15] Host: Share one tab."
	require.Empty(t, audienceSpokenReasons(cases["ai-ugc-web-console-browser-approval"], atLimitBeat))

	// Overall spoken limit is enforced across beats (15s = 41 spoken words).
	overall := "[0:00-0:15] Host: " + strings.Repeat("word ", 42)
	require.Contains(t, strings.Join(audienceSpokenReasons(cases["ai-ugc-web-console-browser-approval"], overall), "; "), "42 spoken words, maximum 41")
	within := "[0:00-0:15] Host: " + strings.Repeat("word ", 41)
	require.Empty(t, audienceSpokenReasons(cases["ai-ugc-web-console-browser-approval"], within))
}

func TestAudienceAcceptanceSpokenTrackVariantsAndCues(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	ugc := cases["ai-ugc-web-console-browser-approval"]
	launch := cases["launch-video-web-console-editor"]

	for _, label := range []string{"Host", "Host (VO)", "Host VO", "VO", "V.O.", "Voiceover", "Voice-over", "Voice over", "Narrator (VO)", "Speech", "Audio: Narrator"} {
		line := "[0:00-0:03] " + label + ": Share one tab, not your session."
		require.Empty(t, audienceSpokenReasons(ugc, line), label)
	}
	voLong := "[0:00-0:03] VO: " + strings.Repeat("word ", 15)
	require.Contains(t, strings.Join(audienceSpokenReasons(ugc, voLong), "; "), "15 spoken words, maximum 9")

	captionsOnly := "[0:00-0:03]\nVisual: " + strings.Repeat("picture ", 30) + "\n(Caption: " + strings.Repeat("caption ", 30) + ")\nOn-Screen Text: " + strings.Repeat("label ", 30) + "\nCue: " + strings.Repeat("cue ", 30)
	reasons := strings.Join(audienceSpokenReasons(ugc, captionsOnly), "; ")
	require.Contains(t, reasons, "missing spoken track")

	mixed := "[0:00-0:03] Host: Share one tab, not your session. (Visual: " + strings.Repeat("x ", 40) + ") [Caption: " + strings.Repeat("y ", 40) + "]\nPost Caption: " + strings.Repeat("caption ", 40)
	require.Empty(t, audienceSpokenReasons(ugc, mixed))

	// Launch-video visual scripts do not require a host track.
	visualOnly := "[0:00-0:03] Visual: Show the editor.\n[0:03-0:15] On-Screen Text: Open Web Console."
	require.Empty(t, audienceSpokenReasons(launch, visualOnly))
}
