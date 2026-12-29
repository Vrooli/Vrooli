package prose

import (
	"regexp"
	"strings"
)

var (
	novelClockDetail    = regexp.MustCompile(`(?i)\b([01]?\d|2[0-3]):([0-5]\d)(?:\s*(a\.?m\.?|p\.?m\.?))?`)
	novelQuantityDetail = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?)\s*[-\s]\s*(tons?|inch(?:es)?|feet|foot|miles?|percent|%)\b`)
	novelRouteDetail    = regexp.MustCompile(`(?i)\b(Route|Highway|County Road|Interstate)\s+(\d+[A-Za-z]?)\b`)
)

func novelStageDetailsIn(text string) []novelStageDetail {
	all := novelClockStageDetails(text)
	all = append(all, novelQuantityStageDetails(text)...)
	all = append(all, novelRouteStageDetails(text)...)
	seen := map[string]bool{}
	out := make([]novelStageDetail, 0, len(all))
	for _, d := range all {
		key := novelStageDetailKey(d)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}
	return out
}

func novelStageDetailKey(d novelStageDetail) string {
	return strings.ToLower(d.kind + ":" + d.number + ":" + d.unit + ":" + d.period)
}

func novelClockStageDetails(text string) []novelStageDetail {
	var out []novelStageDetail
	for _, m := range novelClockDetail.FindAllStringSubmatch(text, -1) {
		hour := strings.TrimLeft(m[1], "0")
		if hour == "" {
			hour = "0"
		}
		period := strings.ToLower(strings.ReplaceAll(m[3], ".", ""))
		out = append(out, novelStageDetail{kind: "time", label: strings.TrimSpace(m[0]), number: hour + ":" + m[2], period: period})
	}
	return out
}

func novelQuantityStageDetails(text string) []novelStageDetail {
	var out []novelStageDetail
	for _, m := range novelQuantityDetail.FindAllStringSubmatch(text, -1) {
		out = append(out, novelStageDetail{kind: "quantity", label: strings.TrimSpace(m[0]), number: m[1], unit: novelQuantityUnit(m[2])})
	}
	return out
}

func novelQuantityUnit(raw string) string {
	unit := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(unit, "ton"):
		return "ton"
	case strings.HasPrefix(unit, "inch"):
		return "inch"
	case unit == "feet" || unit == "foot":
		return "foot"
	case strings.HasPrefix(unit, "mile"):
		return "mile"
	case unit == "percent" || unit == "%":
		return "%"
	}
	return unit
}

func novelRouteStageDetails(text string) []novelStageDetail {
	var out []novelStageDetail
	for _, m := range novelRouteDetail.FindAllStringSubmatch(text, -1) {
		out = append(out, novelStageDetail{kind: "route", label: strings.TrimSpace(m[0]), unit: strings.ToLower(m[1]) + " " + strings.ToLower(m[2])})
	}
	return out
}

func (d novelStageDetail) present(text string) bool {
	switch d.kind {
	case "time":
		return d.presentTime(text)
	case "quantity":
		return d.presentQuantity(text)
	case "route":
		return d.presentRoute(text)
	}
	return false
}

func (d novelStageDetail) presentTime(text string) bool {
	parts := strings.SplitN(d.number, ":", 2)
	if len(parts) != 2 {
		return false
	}
	pattern := `(?i)\b0?` + parts[0] + `:` + parts[1] + `\b`
	return regexp.MustCompile(pattern).MatchString(text)
}

func (d novelStageDetail) presentQuantity(text string) bool {
	pattern := `(?i)\b` + regexp.QuoteMeta(d.number) + `\s*(?:-\s*)?(?:` + novelDetailUnitPattern(d.unit) + `)\b`
	return regexp.MustCompile(pattern).MatchString(text)
}

func novelDetailUnitPattern(unit string) string {
	switch unit {
	case "ton":
		return `tons?`
	case "inch":
		return `inch(?:es)?`
	case "foot":
		return `f(?:oo)?t|feet`
	case "mile":
		return `miles?`
	case "%":
		return `%|percent`
	}
	return regexp.QuoteMeta(unit)
}

func (d novelStageDetail) presentRoute(text string) bool {
	parts := strings.SplitN(d.unit, " ", 2)
	if len(parts) != 2 {
		return false
	}
	pattern := `(?i)\b` + regexp.QuoteMeta(parts[0]) + `\s+` + regexp.QuoteMeta(parts[1]) + `\b`
	return regexp.MustCompile(pattern).MatchString(text)
}

func novelStageDetailLabels(details []novelStageDetail) []string {
	labels := make([]string, 0, len(details))
	for _, d := range details {
		labels = append(labels, d.label)
	}
	return labels
}

func novelOpeningClock(action string) (string, string) {
	for _, d := range novelStageDetailsIn(action) {
		if d.kind == "time" {
			period := d.period
			if period == "" {
				period = strings.ToLower(d.label)
			}
			return d.label, period
		}
	}
	return "", ""
}

func novelPlanMentionsLaterTime(plan novelStagePlan) bool {
	for _, action := range plan.actions {
		lower := strings.ToLower(action)
		for _, marker := range []string{"dusk", "evening", "afternoon", "sunset", "night", "midday"} {
			if strings.Contains(lower, marker) {
				return true
			}
		}
	}
	return false
}
