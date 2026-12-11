package harnesscontract

import "testing"

func TestClassifyUsesHTTPStatusBeforeText(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{HTTPStatus: 401, Error: "timeout while refreshing token"})
	if got.Category != "provider_auth" {
		t.Fatalf("category = %q, want provider_auth", got.Category)
	}
	if got.RetryAttempts != 0 {
		t.Fatalf("retry attempts = %d, want 0", got.RetryAttempts)
	}
}

func TestClassifyRateLimitIsRetryable(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{HTTPStatus: 429})
	if got.Category != "rate_limited" || !got.Retryable || got.RetryAttempts != 3 {
		t.Fatalf("unexpected rate-limit classification: %+v", got)
	}
}

func TestClassifyEmptyCompletionBeatsGenericText(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{Empty: true, Error: "request failed", FinishReason: "stop"})
	if got.Category != "empty_completion" {
		t.Fatalf("category = %q", got.Category)
	}
	if got.Owner != "model" {
		t.Fatalf("owner = %q", got.Owner)
	}
}

func TestClassifyPermissionDenialIsNotRetryable(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{Error: "shell: permission denied: /etc/shadow", Tool: "shell"})
	if got.Category != "permission_denied" || got.Retryable || got.RetryAttempts != 0 {
		t.Fatalf("unexpected denial classification: %+v", got)
	}
}

func TestClassifyHarnessDefectIsNotModelFailure(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{Error: "Tool result missing for call abc"})
	if got.Category != "harness_defect" || got.Owner != "harness" {
		t.Fatalf("unexpected harness classification: %+v", got)
	}
}

func TestClassifyUnknownFallsBack(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{Error: "something nobody has seen"})
	if got.Category != contract.ErrorTaxonomy.Default {
		t.Fatalf("category = %q", got.Category)
	}
}

func TestStructuredTypesAreContractData(t *testing.T) {
	contract, _ := Load("")
	if contract.ErrorTaxonomy.StructuredTypes["tool.interrupted"] != "cancelled" {
		t.Fatalf("structured types = %+v", contract.ErrorTaxonomy.StructuredTypes)
	}
}

func TestClassifyStructuredTypesOutrankFreeText(t *testing.T) {
	contract, _ := Load("")
	cases := map[string]string{
		"permission.rejected": "permission_denied",
		"tool.interrupted":    "cancelled",
		"aborted":             "cancelled",
		"provider.transport":  "transport",
		"compaction.failed":   "compaction_failed",
	}
	for errorType, want := range cases {
		got := contract.Classify(Observation{ErrorType: errorType, Error: "timeout"})
		if got.Category != want {
			t.Fatalf("error_type %q classified as %q, want %q", errorType, got.Category, want)
		}
	}
}

func TestCompactionFailureIsHarnessOwnedAndNotRetryable(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{ErrorType: "compaction.failed", Error: "summary reached output token limit"})
	if got.Category != "compaction_failed" || got.Owner != "harness" || got.Retryable {
		t.Fatalf("unexpected compaction classification: %+v", got)
	}
}

func TestClassifyIndeterminateResponseAndInvalidURL(t *testing.T) {
	contract, _ := Load("")
	indeterminate := contract.Classify(Observation{Error: "The provider response ended with an unknown finish reason."})
	if indeterminate.Category != "indeterminate_response" || indeterminate.Owner != "harness" || !indeterminate.Retryable {
		t.Fatalf("indeterminate = %+v", indeterminate)
	}
	invalidURL := contract.Classify(Observation{Tool: "webfetch", Error: "Invalid URL"})
	if invalidURL.Category != "tool_argument_invalid" || invalidURL.Owner != "model" {
		t.Fatalf("invalid url = %+v", invalidURL)
	}
}

func TestClassifyIgnoresArgumentTextOnLaterLines(t *testing.T) {
	contract, _ := Load("")
	got := contract.Classify(Observation{
		Tool:  "subagent",
		Error: "Invalid arguments for tool \"subagent\":\n- agent: Missing key\nArguments provided:\n{\"description\":\"Add probe timeout handling\"}",
	})
	if got.Category != "tool_argument_invalid" {
		t.Fatalf("category = %q; later-line argument text must not outrank the summary line", got.Category)
	}
}

func TestClassifyHonorsObservedProviderStructuredTypes(t *testing.T) {
	contract, _ := Load("")
	for _, tc := range []struct {
		errorType string
		want      string
	}{
		{"provider.invalid-request", "request_invalid"},
		{"provider.invalid-output", "indeterminate_response"},
	} {
		got := contract.Classify(Observation{ErrorType: tc.errorType, Error: "text that must not decide the category"})
		if got.Category != tc.want {
			t.Fatalf("%s classified as %q, want %q", tc.errorType, got.Category, tc.want)
		}
	}
}
