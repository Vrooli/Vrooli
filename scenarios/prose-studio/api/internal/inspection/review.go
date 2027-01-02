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

// Restrict this to common replacement markers so Markdown links and ordinary
// bracketed text do not become publication warnings.
var placeholder = regexp.MustCompile(`(?i)\[(?:(?:insert|add|your|their|client|company|product)\s+)?(?:name|link|url|website|date|price|amount|number|title|company|product|email|contact|result|metric|statistic|source|citation|quote|testimonial|call to action|cta)(?:\s+(?:here|name|link|url|details?))?\]`)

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
		findings = append(findings, lineFindings(line, i+1, counts)...)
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

// UnfinishedDetails reports placeholder and template markers that must be
// resolved before a document is shared. It is the exported form of the review
// board's placeholder rules so a non-inspection caller can reuse them.
func UnfinishedDetails(text string) []Finding {
	var out []Finding
	for _, f := range reviewLines(text) {
		if strings.HasPrefix(f.ID, "placeholder-") || strings.HasPrefix(f.ID, "template-") {
			out = append(out, f)
		}
	}
	return out
}

func lineFindings(line string, number int, counts map[string]int) []Finding {
	var findings []Finding
	hasTemplate := false
	for _, rule := range rules {
		if counts[rule.ID] >= 4 {
			continue
		}
		if m := rule.match.FindStringSubmatch(line); len(m) > 1 {
			if rule.ID == "template" {
				hasTemplate = true
			}
			counts[rule.ID]++
			findings = append(findings, Finding{ID: fmt.Sprintf("%s-%d", rule.ID, number), Label: rule.Label, Detail: rule.Detail, Severity: "suggestion", Line: number, Evidence: m[1]})
		}
	}
	if !hasTemplate && counts["placeholder"] < 4 {
		for _, loc := range placeholder.FindAllStringIndex(line, -1) {
			match := line[loc[0]:loc[1]]
			// A Markdown link has a destination and is not a bare marker.
			if !strings.HasPrefix(line[loc[1]:], "(") {
				counts["placeholder"]++
				findings = append(findings, Finding{ID: fmt.Sprintf("placeholder-%d", number), Label: "Possible unfinished detail", Detail: "Replace or remove this marker before sharing; verify the detail against your source.", Severity: "suggestion", Line: number, Evidence: match})
				break
			}
		}
	}
	return findings
}
