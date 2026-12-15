package gatedecl

import "strings"

// ruleRecords are the falsifiable checks implemented by the corresponding
// gate validators. Gate descriptions are derived from these records so they
// cannot quietly promise checks that the validator does not perform.
var ruleRecords = []struct {
	gateID string
	ruleID string
	text   string
}{
	{"rendered", "rendered.story-population", "Current story measurements show whether each story rendered DOM."},
	{"rendered", "rendered.mount-time-budget", "Current story measurements show whether each rendered story met its mount-time budget."},
	{"rendered", "rendered.console-clean", "Successful story renders emit no console errors, uncaught page errors, or failed network requests."},
	{"documentation", "documentation.exported-symbol-tsdoc", "Every exported TypeScript symbol in an implementation file has an adjacent TSDoc block."},
}

// descriptionsFromRules joins the records in declaration order. The small
// rule list intentionally limits each claim to what its validator measures.
func descriptionsFromRules() map[string]string {
	descriptions := make(map[string][]string)
	for _, rule := range ruleRecords {
		descriptions[rule.gateID] = append(descriptions[rule.gateID], rule.text)
	}
	result := make(map[string]string, len(descriptions))
	for gateID, rules := range descriptions {
		result[gateID] = strings.Join(rules, " ")
	}
	return result
}
