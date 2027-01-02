package inspection

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"prose-studio/internal/harper"
)

// grammarFindings sends reader text only to the locally installed Harper CLI.
func grammarFindings(ctx context.Context, text string) []Finding {
	unavailable := []Finding{{ID: "grammar-unavailable", Label: "Grammar check unavailable", Detail: "The local English grammar checker could not complete. Grammar has not been checked.", Severity: "info"}}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, harper.Binary(), "lint", "--format", "json", "--quiet")
	cmd.Stdin = strings.NewReader(text)
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return unavailable
	}
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 1 {
			return unavailable
		}
	}
	return parseGrammar(output, unavailable)
}

type grammarReport struct {
	File      string `json:"file"`
	LintCount *int   `json:"lint_count"`
	Lints     []struct {
		Kind        string   `json:"kind"`
		Line        int      `json:"line"`
		Message     string   `json:"message"`
		MatchedText string   `json:"matched_text"`
		Suggestions []string `json:"suggestions"`
	} `json:"lints"`
}

func parseGrammar(output []byte, unavailable []Finding) []Finding {
	var result []grammarReport
	if json.Unmarshal(output, &result) != nil || len(result) != 1 || !result[0].valid() {
		return unavailable
	}
	sort.SliceStable(result[0].Lints, func(i, j int) bool { return result[0].Lints[i].Line < result[0].Lints[j].Line })
	findings := []Finding{{ID: "grammar-scope", Label: "Local English grammar check", Detail: "Harper checks English locally. Suggestions can be mistaken and do not catch every issue; review them in context.", Severity: "info"}}
	count := 0
	for _, lint := range result[0].Lints {
		if strings.EqualFold(lint.Kind, "Spelling") {
			continue
		}
		if lint.Line < 1 || lint.Message == "" {
			return unavailable
		}
		if count == 20 {
			findings = append(findings, Finding{ID: "grammar-limit", Label: "Grammar results limited", Detail: "Only the first 20 suggestions are shown.", Severity: "info"})
			break
		}
		count++
		detail := lint.Message
		if len(lint.Suggestions) > 0 {
			detail += " " + strings.Join(lint.Suggestions, "; ")
		}
		findings = append(findings, Finding{ID: fmt.Sprintf("grammar-%d", count), Label: "Review grammar or style", Detail: detail, Severity: "suggestion", Line: lint.Line, Evidence: lint.MatchedText})
	}
	return findings
}

func (r grammarReport) valid() bool {
	return r.File == "<stdin>" && r.LintCount != nil && *r.LintCount == len(r.Lints)
}
