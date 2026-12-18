package harnesscontract

import "testing"

func TestSummarizeAttributesFailuresToLayers(t *testing.T) {
	contract, _ := Load("")
	summary := contract.Summarize([]Observation{
		{Error: "permission denied: /etc/shadow"},
		{Error: "permission denied: /root"},
		{HTTPStatus: 429},
		{Empty: true},
		{Error: "Tool result missing"},
	})
	if summary.Total != 5 {
		t.Fatalf("total = %d", summary.Total)
	}
	if summary.Owners["policy"] != 2 || summary.Owners["provider"] != 1 || summary.Owners["model"] != 1 || summary.Owners["harness"] != 1 {
		t.Fatalf("owners = %+v", summary.Owners)
	}
	if summary.Categories[0].Category != "permission_denied" || summary.Categories[0].Count != 2 {
		t.Fatalf("categories = %+v", summary.Categories)
	}
	if summary.RetryBudget != 4 {
		t.Fatalf("retry budget = %d", summary.RetryBudget)
	}
	if summary.RetryableCount != 2 {
		t.Fatalf("retryable count = %d", summary.RetryableCount)
	}
}

func TestSummarizeKeepsActionableSamplesWithoutNewlines(t *testing.T) {
	contract, _ := Load("")
	summary := contract.Summarize([]Observation{
		{Error: "line one\nline two\ttabbed"},
		{Error: "line one\nline two\ttabbed"},
		{Error: "another message"},
		{Error: "third message"},
		{Error: "fourth message"},
	})
	category := summary.Categories[0]
	if len(category.Samples) != 3 {
		t.Fatalf("samples = %+v, want three unique messages (capped)", category.Samples)
	}
	if category.Samples[0] != "line one line two tabbed" {
		t.Fatalf("sample whitespace was not collapsed: %q", category.Samples[0])
	}
}
