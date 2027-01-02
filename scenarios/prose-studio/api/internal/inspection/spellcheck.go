package inspection

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// spellingFindings uses the local English dictionary, never a remote service.
// Unknown names and technical terms are suggestions, not asserted errors.
func spellingFindings(ctx context.Context, text string) []Finding {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "aspell", "--lang=en_US", "list")
	cmd.Stdin = strings.NewReader(text)
	output, err := cmd.Output()
	if err != nil {
		return []Finding{{ID: "spelling-unavailable", Label: "Spelling check unavailable", Detail: "The local English dictionary could not run. The separate grammar check reports its own status.", Severity: "info"}}
	}
	unknown := map[string]bool{}
	for _, word := range strings.Fields(string(output)) {
		unknown[strings.ToLower(word)] = true
	}
	findings := []Finding{{ID: "spelling-scope", Label: "Local English spelling check", Detail: "Dictionary suggestions can include names, technical terms, and other valid words. Spelling and grammar are checked separately; see the grammar check status.", Severity: "info"}}
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		for _, word := range wordsRE.FindAllString(line, -1) {
			key := strings.ToLower(word)
			if !unknown[key] || seen[key] {
				continue
			}
			seen[key] = true
			findings = append(findings, Finding{ID: fmt.Sprintf("spelling-%d-%d", i+1, len(seen)), Label: "Check spelling", Detail: "Not found in the local English dictionary; check whether this is a typo, name, or specialized term.", Severity: "suggestion", Line: i + 1, Evidence: word})
			if len(seen) == 20 {
				findings = append(findings, Finding{ID: "spelling-limit", Label: "Spelling results limited", Detail: "Only the first 20 distinct unrecognized words are shown.", Severity: "info"})
				return findings
			}
		}
	}
	return findings
}
