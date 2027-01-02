package inspection

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Unknown months widen an interval: a year-only date cannot establish the
// precise month a role began or ended. Only clear ranges in Experience count.
var employmentRange = regexp.MustCompile(`(?i)\b(?:(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\.?\s+|(\d{1,2})/)?((?:19|20)\d{2})\s*(?:–|—|-|to)\s*(?:(?:(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\.?\s+|(\d{1,2})/)?((?:19|20)\d{2})|(present|current|now))\b`)

type employmentInterval struct {
	start, end, line int
	evidence         string
}

func employmentMonth(name, numeric string, fallback int) int {
	if numeric != "" {
		n, _ := strconv.Atoi(numeric)
		if n < 1 || n > 12 {
			return 0
		}
		return n
	}
	if name == "" {
		return fallback
	}
	months := []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
	for i, month := range months {
		if strings.HasPrefix(strings.ToLower(name), month) {
			return i + 1
		}
	}
	return 0
}

// EmploymentGaps reports possible gaps between recognized experience date
// ranges. It is the exported form of the resume review's gap check so a
// non-inspection caller (job-material acceptance) can reuse the same rule.
func EmploymentGaps(text string) []Finding { return employmentGapFindings(text) }

func employmentGapFindings(text string) []Finding {
	intervals := experienceDates(text)
	sort.SliceStable(intervals, func(i, j int) bool { return intervals[i].start < intervals[j].start })
	var findings []Finding
	if len(intervals) < 2 {
		return findings
	}
	covered := intervals[0]
	for _, next := range intervals[1:] {
		if next.start-covered.end-1 >= 6 {
			findings = append(findings, Finding{ID: fmt.Sprintf("employment-gap-%d-%d", covered.line, next.line), Label: "Possible gap between listed roles", Detail: "These recognized experience dates leave at least six months between listed roles. Check the dates and whether context would help; other work, education, caregiving or time away may explain the interval, and no explanation is required by this check. Dates and sections may be incomplete or misread.", Severity: "suggestion", Line: next.line, Evidence: covered.evidence + " → " + next.evidence})
		}
		if next.end > covered.end {
			covered = next
		}
	}
	return findings
}

var quantifiedClaim = regexp.MustCompile(`(?i)\b\d+(?:[.,]\d+)?\s*(?:%|percent\b|million\b|billion\b)`)
var genericSalutation = regexp.MustCompile(`(?i)^\s*(?:dear\s+)?to whom it may concern\b`)

func employerFindings(text, situation string) []Finding {
	var findings []Finding
	for i, line := range strings.Split(text, "\n") {
		if situation == "cover-letter" && genericSalutation.MatchString(line) {
			findings = append(findings, Finding{ID: fmt.Sprintf("generic-salutation-%d", i+1), Label: "Check the salutation", Detail: "If a recipient or hiring team is known, consider addressing them directly. A general salutation can still be appropriate when the recipient is unknown.", Severity: "suggestion", Line: i + 1, Evidence: strings.TrimSpace(line)})
		}
		if match := quantifiedClaim.FindString(line); match != "" {
			findings = append(findings, Finding{ID: fmt.Sprintf("employment-metric-%d", i+1), Label: "Check the evidence for this figure", Detail: "Confirm that the figure and its context are accurate and appropriate to share with an employer. A number alone does not establish an achievement, and this check cannot verify it.", Severity: "suggestion", Line: i + 1, Evidence: strings.TrimSpace(line)})
		}
		if len(findings) >= 4 {
			break
		}
	}
	return findings
}

func experienceDates(text string) []employmentInterval {
	var intervals []employmentInterval
	inExperience := false
	for i, line := range strings.Split(text, "\n") {
		if section := heading(line); section != "" {
			inExperience = section == "experience"
			continue
		}
		if !inExperience {
			continue
		}
		for _, m := range employmentRange.FindAllStringSubmatch(line, -1) {
			startMonth := employmentMonth(m[1], m[2], 1)
			endMonth := employmentMonth(m[4], m[5], 12)
			startYear, _ := strconv.Atoi(m[3])
			endYear, _ := strconv.Atoi(m[6])
			start, end := startYear*12+startMonth, endYear*12+endMonth
			if m[7] != "" {
				end = 9999 * 12
			}
			if startMonth == 0 || endMonth == 0 || end < start {
				continue
			}
			intervals = append(intervals, employmentInterval{start, end, i + 1, m[0]})
		}
	}
	return intervals
}
