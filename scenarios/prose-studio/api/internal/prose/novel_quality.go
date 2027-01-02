package prose

import (
	"regexp"
	"strings"
)

var (
	novelHeadingLine  = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s+`)
	novelLaterClock   = regexp.MustCompile(`(?i)\b(dusk|evening|sunset|nightfall|afternoon|midday|sun (?:began|started) to (?:dip|sink|set))\b`)
	novelWrapUpMarker = regexp.MustCompile(`(?i)\b(packed up|packing up|packed (?:his|her|their|the) (?:gear|bag|kit|case|tools)|began packing|finished packing|day's work|days work|end of the day|called it a day|wrapped up|headed back|headed home|drove home|left the bridge|finished for the day)\b`)
	novelMarkdownStar = regexp.MustCompile(`\*+`)
)

func novelHasMarkdownHeading(text string) bool {
	return novelHeadingLine.MatchString(text)
}

// novelCleanMarkdown removes stray model markdown emphasis markers while
// leaving ordinary prose punctuation intact. Internal underscores in a token
// are preserved; emphasis markers adjacent to spaces or punctuation are not.
func novelCleanMarkdown(text string) string {
	text = strings.ReplaceAll(text, "**", "")
	text = strings.ReplaceAll(text, "__", "")
	text = strings.ReplaceAll(text, "`", "")
	text = novelMarkdownStar.ReplaceAllString(text, "")
	return novelPreservedUnderscores(text)
}

func novelPreservedUnderscores(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '_' {
			b.WriteByte(text[i])
			continue
		}
		if novelUnderscoreInsideToken(text, i) {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func novelUnderscoreInsideToken(text string, i int) bool {
	if i <= 0 || i+1 >= len(text) {
		return false
	}
	return novelMarkdownAlnum(text[i-1]) && novelMarkdownAlnum(text[i+1])
}

func novelMarkdownAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func novelLaterTimeMarker(text string) string {
	if m := novelLaterClock.FindString(text); m != "" {
		return m
	}
	return ""
}

func novelFinalWrapUpMarker(text string) string {
	if m := novelWrapUpMarker.FindString(text); m != "" {
		return m
	}
	return ""
}

// novelStageBeatIntegrityProblem applies the same output-hygiene floor that
// gates a finished delivery to one staged beat. A beat with an unexpected
// redaction, placeholder or control token is rejected and retried while the
// chapter is still being assembled instead of failing the whole chapter.
func novelStageBeatIntegrityProblem(text, source string) string {
	if unexpectedRedaction([]string{text}, source) {
		return "contained an unexpected redaction marker"
	}
	if problem := outputIntegrityProblem(text, []string{source}); problem != "" {
		return "failed output integrity: " + problem
	}
	return ""
}

func novelStageBeatProblemForBeat(assembled, text string, contract novelContract, beat novelStageBeat, low, high int, required []string, plan novelStagePlan) string {
	if plan.previousEnding != "" && novelRepeatedSpanAgainst(spliceNovelAddition(assembled, text, ""), plan.previousEnding) {
		return "repeated a 24-word passage from the previous chapter ending"
	}
	if beat.index == 0 {
		if reason := novelOpeningStockProblem(text, plan); reason != "" {
			return reason
		}
	}
	if reason := novelStageBeatProblem(assembled, text, contract, beat.final, low, high, required); reason != "" {
		return reason
	}
	if reason := novelStageForbiddenProblem(text, plan.constraints); reason != "" {
		return reason
	}
	if reason := novelStageDetailsProblem(text, beat.details); reason != "" {
		return reason
	}
	if reason := novelStageClockProblem(text, plan); reason != "" {
		return reason
	}
	if reason := novelStageWrapUpProblem(text, contract, beat.final); reason != "" {
		return reason
	}
	return ""
}

func novelStageForbiddenProblem(text string, constraints []string) string {
	lower := strings.ToLower(text)
	for _, forbidden := range novelStageForbiddenTerms(constraints) {
		if strings.Contains(lower, forbidden) {
			return "revealed a boundary detail that must stay hidden: " + forbidden
		}
	}
	return ""
}

func novelStageDetailsProblem(text string, details []novelStageDetail) string {
	for _, detail := range details {
		if !detail.present(text) {
			return "missed concrete brief detail: " + detail.label
		}
	}
	return ""
}

func novelStageClockProblem(text string, plan novelStagePlan) string {
	if plan.openingClock == "" || !strings.Contains(strings.ToLower(plan.openingPeriod), "a") || novelPlanMentionsLaterTime(plan) {
		return ""
	}
	if marker := novelLaterTimeMarker(text); marker != "" {
		return "jumped ahead in time (" + marker + ") beyond the scene's continuous morning"
	}
	return ""
}

func novelStageWrapUpProblem(text string, contract novelContract, final bool) string {
	if !final || contract.ending == "" {
		return ""
	}
	if marker := novelFinalWrapUpMarker(text); marker != "" {
		return "closed out the workday or moved past the closing action (" + marker + ") instead of stopping at the threshold of the fixed closing line"
	}
	return ""
}
