package inspection

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

//go:embed review.json
var reviewRules []byte

type reviewRule struct {
	ID, Label, Detail string
	Phrases           []string
	match             *regexp.Regexp
}

var rules = func() []reviewRule {
	var items []reviewRule
	if err := json.Unmarshal(reviewRules, &items); err != nil {
		panic(err)
	}
	for i, rule := range items {
		var phrases []string
		for _, phrase := range rule.Phrases {
			phrases = append(phrases, strings.ReplaceAll(regexp.QuoteMeta(phrase), "'", "['’]"))
		}
		items[i].match = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(` + strings.Join(phrases, "|") + `)(?:$|[^\pL\pN_])`)
	}
	return items
}()

// Show the original wording and line number. Bound each category so long
// documents with recurring boilerplate cannot crowd out the other checks.
func reviewLines(text string) []Finding {
	var findings []Finding
	counts := map[string]int{}
	seen := map[string]int{}
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		for _, rule := range rules {
			if counts[rule.ID] >= 4 {
				continue
			}
			if m := rule.match.FindStringSubmatch(line); len(m) > 1 {
				counts[rule.ID]++
				findings = append(findings, Finding{ID: fmt.Sprintf("%s-%d", rule.ID, i+1), Label: rule.Label, Detail: rule.Detail, Severity: "suggestion", Line: i + 1, Evidence: m[1]})
			}
		}
		if counts["repeat"] >= 4 {
			continue
		}
		words := wordsRE.FindAllString(line, -1)
		if len(words) < 6 {
			continue
		}
		key := strings.ToLower(strings.Join(words, " "))
		if first := seen[key]; first > 0 {
			counts["repeat"]++
			findings = append(findings, Finding{ID: fmt.Sprintf("repeat-%d", i+1), Label: "Repeated line", Detail: fmt.Sprintf("This wording also appears on line %d. Check whether the repetition is intentional.", first), Severity: "suggestion", Line: i + 1, Evidence: strings.Join(words[:6], " ")})
		} else {
			seen[key] = i + 1
		}
	}
	return findings
}
