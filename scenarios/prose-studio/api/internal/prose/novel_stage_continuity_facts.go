package prose

import (
	"regexp"
	"strconv"
	"strings"
)

var novelContinuityNumberWords = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11,
	"twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15,
	"sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19,
	"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50,
	"sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90,
}

var novelContinuityDenominators = map[string]int{
	"half": 2, "halves": 2, "third": 3, "thirds": 3, "quarter": 4,
	"quarters": 4, "fifth": 5, "fifths": 5, "sixth": 6, "sixths": 6,
	"seventh": 7, "sevenths": 7, "eighth": 8, "eighths": 8,
	"ninth": 9, "ninths": 9, "tenth": 10, "tenths": 10,
	"sixteenth": 16, "sixteenths": 16,
}

var novelContinuityStopTerms = map[string]bool{
	"that": true, "this": true, "with": true, "from": true, "have": true,
	"been": true, "were": true, "their": true, "they": true, "when": true,
	"then": true, "than": true, "into": true, "over": true, "only": true,
	"also": true, "after": true, "before": true, "under": true, "about": true,
	"around": true, "because": true, "between": true, "through": true,
	"would": true, "could": true, "should": true, "there": true, "where": true,
	"which": true, "what": true, "while": true, "will": true, "your": true,
	"more": true, "most": true, "some": true, "such": true, "very": true,
	"just": true, "like": true, "each": true, "both": true, "other": true,
	"same": true, "must": true, "does": true, "done": true, "make": true,
	"made": true, "used": true, "using": true, "need": true, "part": true,
	"onto": true, "upon": true, "said": true, "says": true, "keep": true,
	"keeps": true, "takes": true, "take": true, "gives": true, "give": true,
	"comes": true, "come": true, "goes": true, "went": true, "looks": true,
	"look": true, "january": true, "february": true, "march": true,
	"april": true, "may": true, "june": true, "july": true, "august": true,
	"september": true, "october": true, "november": true, "december": true,
	"monday": true, "tuesday": true, "wednesday": true, "thursday": true,
	"friday": true, "saturday": true, "sunday": true,
	"route": true, "grain": true, "bridge": true, "county": true,
	"road": true, "state": true, "school": true, "board": true,
	"truck": true, "trucks": true, "river": true, "town": true,
	"office": true,
}

func novelContinuityStringSet(items []string) map[string]bool {
	out := map[string]bool{}
	for _, item := range items {
		out[item] = true
	}
	return out
}

func novelContinuityTermOverlap(text string, sceneTerms map[string]bool) int {
	seen := map[string]bool{}
	count := 0
	for _, term := range novelContinuityTerms(text) {
		if seen[term] {
			continue
		}
		seen[term] = true
		if sceneTerms[term] {
			count++
		}
	}
	return count
}

func novelContinuityTerms(text string) []string {
	var out []string
	for _, m := range novelContinuityTerm.FindAllString(strings.ToLower(text), -1) {
		if novelContinuityStopTerms[m] {
			continue
		}
		out = append(out, m)
	}
	return out
}

func novelContinuityDateKeys(text string) []string {
	var keys []string
	for _, match := range novelContinuityCalendar.FindAllString(text, -1) {
		fields := strings.FieldsFunc(strings.ToLower(match), func(r rune) bool {
			return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
		})
		if len(fields) < 2 {
			continue
		}
		month := fields[0]
		keys = append(keys, month+" "+fields[1])
		if len(fields) >= 3 && len(fields[2]) == 4 {
			keys = append(keys, month+" "+fields[2])
		}
	}
	return keys
}

func novelContinuityFingerprints(text string) map[string]bool {
	out := map[string]bool{}
	normalized := novelContinuityNormalizeNumbers(text)
	for _, m := range novelContinuityDesignation.FindAllString(text, -1) {
		out["id:"+strings.ToLower(m)] = true
	}
	for _, m := range novelContinuityMoney.FindAllString(normalized, -1) {
		out["money:"+novelContinuityCanonical(m)] = true
	}
	for _, m := range novelContinuityMeasure.FindAllString(normalized, -1) {
		out["measure:"+novelContinuityCanonical(m)] = true
	}
	for _, m := range novelContinuityScore.FindAllString(normalized, -1) {
		out["score:"+strings.ReplaceAll(strings.ReplaceAll(m, "–", "-"), " ", "")] = true
	}
	for _, m := range novelContinuityTime.FindAllString(normalized, -1) {
		out["time:"+novelContinuityCanonical(m)] = true
	}
	return out
}

func novelContinuityCanonical(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "of an ", "")
	s = strings.ReplaceAll(s, "of a ", "")
	s = strings.ReplaceAll(s, "-", " ")
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.Trim(s, ",.;:")
	for _, pair := range [][2]string{
		{"inches", "inch"}, {"feet", "foot"}, {"miles", "mile"},
		{"tons", "ton"}, {"weeks", "week"}, {"months", "month"},
		{"years", "year"}, {"jobs", "job"}, {"trucks", "truck"},
		{"passengers", "passenger"}, {"bridges", "bridge"},
	} {
		s = strings.ReplaceAll(s, pair[0], pair[1])
	}
	return s
}

func novelContinuityNormalizeNumbers(text string) string {
	tens := []string{"twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
	units := []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	compound := regexp.MustCompile(`(?i)\b(` + strings.Join(tens, "|") + `)-(` + strings.Join(units, "|") + `)\b`)
	text = compound.ReplaceAllStringFunc(text, func(s string) string {
		parts := strings.Split(strings.ToLower(s), "-")
		return strconv.Itoa(novelContinuityNumberWords[parts[0]] + novelContinuityNumberWords[parts[1]])
	})
	fraction := regexp.MustCompile(`(?i)\b(one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen)-(half|halves|third|thirds|quarter|quarters|fifth|fifths|sixth|sixths|seventh|sevenths|eighth|eighths|ninth|ninths|tenth|tenths|sixteenth|sixteenths)\b`)
	text = fraction.ReplaceAllStringFunc(text, func(s string) string {
		parts := strings.Split(strings.ToLower(s), "-")
		return strconv.Itoa(novelContinuityNumberWords[parts[0]]) + "/" + strconv.Itoa(novelContinuityDenominators[parts[1]])
	})
	words := regexp.MustCompile(`(?i)\b(` + strings.Join([]string{
		"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten",
		"eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen",
		"eighteen", "nineteen", "twenty", "thirty", "forty", "fifty", "sixty",
		"seventy", "eighty", "ninety",
	}, "|") + `)\b`)
	return words.ReplaceAllStringFunc(text, func(s string) string {
		return strconv.Itoa(novelContinuityNumberWords[strings.ToLower(s)])
	})
}

func novelContinuityEnsureStop(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	text = novelContinuityCapFirst(text)
	last := text[len(text)-1]
	if strings.ContainsRune(".!?;", rune(last)) {
		return text
	}
	if last == '"' || last == '\'' {
		if novelContinuityTrimmedEndsSentence(text[:len(text)-1]) {
			return text
		}
		return text + "."
	}
	return strings.TrimRight(text, ",:; ") + "."
}

func novelContinuityCapFirst(text string) string {
	if text[0] >= 'a' && text[0] <= 'z' {
		return strings.ToUpper(text[:1]) + text[1:]
	}
	return text
}

func novelContinuityTrimmedEndsSentence(text string) bool {
	trimmed := strings.TrimRight(text, " \t")
	return trimmed != "" && strings.ContainsRune(".!?", rune(trimmed[len(trimmed)-1]))
}

func novelContinuityAnyDateMatch(dates []string, sceneDates map[string]bool) bool {
	for _, key := range dates {
		if sceneDates[key] {
			return true
		}
	}
	return false
}

func novelContinuityFingerprintMatchCount(clause string, sceneFPs map[string]bool) int {
	count := 0
	for k := range novelContinuityFingerprints(clause) {
		if sceneFPs[k] {
			count++
		}
	}
	return count
}

func novelContinuityStrongFingerprintMatch(clause string, sceneFPs map[string]bool) bool {
	for k := range novelContinuityFingerprints(clause) {
		if sceneFPs[k] && (strings.HasPrefix(k, "id:") || strings.HasPrefix(k, "time:") || strings.HasPrefix(k, "score:")) {
			return true
		}
	}
	return false
}
