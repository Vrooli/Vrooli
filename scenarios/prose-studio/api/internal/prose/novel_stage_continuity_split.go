package prose

import (
	"regexp"
	"strconv"
	"strings"
)

var novelContinuityAbbrev = regexp.MustCompile(`(?i)\b(?:[a-z]\.){1,3}|\b(?:Dr|Mr|Mrs|Ms|St|Jr|Sr|vs|etc)\.`)

func novelContinuityProtectAbbrev(text string) string {
	return novelContinuityAbbrev.ReplaceAllStringFunc(text, func(s string) string {
		return strings.ReplaceAll(s, ".", "\u0001")
	})
}

func novelContinuityCleanLabel(s string) string {
	s = strings.TrimSpace(s)
	for _, prefix := range []string{"Consistency ledger.", "Continuity ledger."} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
		}
	}
	if strings.EqualFold(s, "Consistency ledger") || strings.EqualFold(s, "Continuity ledger") {
		return ""
	}
	return s
}

func novelContinuityIsCraft(lower string) bool {
	for _, marker := range novelContinuityCraftMark {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return strings.Contains(lower, "consistent with this ledger")
}

func novelContinuityCraftText(s string) string {
	if strings.Contains(strings.ToLower(s), "consistent with this ledger") {
		return "Keep all dates, numbers, names and knowledge sources consistent with the author-supplied facts."
	}
	return strings.TrimSpace(s)
}

func novelContinuityTemporalSentence(s string) bool {
	return novelContinuityCalendar.MatchString(s) ||
		novelContinuityRelative.MatchString(s) ||
		novelContinuityFutureAux.MatchString(s)
}

func novelContinuityHistorical(s string, storyYear int) bool {
	if storyYear <= 0 {
		return false
	}
	for _, key := range novelContinuityDateKeys(s) {
		parts := strings.Fields(key)
		if len(parts) == 2 && len(parts[1]) == 4 {
			if year, err := strconv.Atoi(parts[1]); err == nil && year < storyYear {
				return true
			}
		}
	}
	return false
}

func novelContinuityStoryYear(source string) int {
	re := regexp.MustCompile(`(?i)\bfrom\b[^.\n]{0,140}\b((?:19|20)\d{2})\b`)
	if m := re.FindStringSubmatch(source); len(m) > 1 {
		if year, err := strconv.Atoi(m[1]); err == nil {
			return year
		}
	}
	return 0
}

func novelContinuitySplitTemporal(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		for _, piece := range novelContinuitySplitBetweenDates(part) {
			out = append(out, novelContinuitySplitCommaTemporal(piece)...)
		}
	}
	return out
}

func novelContinuitySplitBetweenDates(s string) []string {
	locs := novelContinuityCalendar.FindAllStringIndex(s, -1)
	if len(locs) < 2 {
		return []string{s}
	}
	var out []string
	start := 0
	for i := 1; i < len(locs); i++ {
		cut, markerLen, ok := novelContinuityBetweenCut(s, locs[i-1][1], locs[i][0], start)
		if !ok {
			continue
		}
		if piece := strings.TrimSpace(s[start:cut]); piece != "" {
			out = append(out, piece)
		}
		start = novelContinuitySkipSeparators(s, cut+markerLen)
	}
	if piece := strings.TrimSpace(s[start:]); piece != "" {
		out = append(out, piece)
	}
	if len(out) == 0 {
		return []string{s}
	}
	return out
}

func novelContinuityBetweenCut(s string, gapStart, gapEnd, start int) (int, int, bool) {
	if gapStart < start || gapEnd <= gapStart {
		return 0, 0, false
	}
	gap := s[gapStart:gapEnd]
	for _, marker := range []string{" and ", ", then ", " then "} {
		if j := strings.Index(gap, marker); j >= 0 {
			return gapStart + j, len(marker), true
		}
	}
	return 0, 0, false
}

func novelContinuitySkipSeparators(s string, start int) int {
	for start < len(s) && (s[start] == ' ' || s[start] == ',') {
		start++
	}
	return start
}

var novelContinuityCommaTemporal = regexp.MustCompile(`(?i),\s+(with|while|when|after|before|on|in|by|until|from)\b`)

func novelContinuitySplitCommaTemporal(s string) []string {
	locs := novelContinuityCommaTemporal.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return []string{s}
	}
	var out []string
	start := 0
	for _, loc := range locs {
		rest := s[loc[2]:]
		if !novelContinuityTemporalSentence(rest) && !novelContinuityEventWord.MatchString(rest) {
			continue
		}
		if piece := strings.TrimSpace(s[start:loc[0]]); piece != "" {
			out = append(out, piece)
		}
		start = loc[3]
		for start < len(s) && s[start] == ' ' {
			start++
		}
	}
	if piece := strings.TrimSpace(s[start:]); piece != "" {
		out = append(out, piece)
	}
	if len(out) == 0 {
		return []string{s}
	}
	return out
}
