package research

import (
	"net/http"
	"net/url"

	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"
	internal "web-search/internal/research"
)

func recoverySteps(failures []internal.FetchFailure, reason string) []*researchv1.SourceRecovery {
	var steps []*researchv1.SourceRecovery
	for _, f := range failures {
		if next := sourceRecovery(f.URL, f.Code, f.HTTPStatus, f.ReceiptID); next != nil {
			steps = append(steps, next)
		}
	}
	// Discovery may fail before there is a page URL or a fetch receipt.
	// Never manufacture one, or turn contradictory evidence into a retry.
	if len(failures) == 0 {
		switch reason {
		case string(internal.ReasonSearchBudget):
			return []*researchv1.SourceRecovery{{Reason: reason, Action: "wait", Instruction: "The live search budget is exhausted. Wait for it to reset before retrying."}}
		case string(internal.ReasonNoCandidates), "live_research_unavailable":
			return []*researchv1.SourceRecovery{{Reason: reason, Action: "source_discovery", Skill: "browser-agent-access", Instruction: "No page was identified. Keep the original source policy and date limits. Use an authorized browser in this harness to locate permitted primary sources for the public question. In Vrooli, check vrooli browser capabilities. Respect denials and retry windows. Return the final URLs, visible passages, retrieval times and unresolved gaps. Browser observations are unverified."}}
		}
	}
	return steps
}

// Only return a route. The consuming harness discovers actual capabilities,
// verifies URL scope and consent, and records any new observation separately.
func sourceRecovery(rawURL, reason string, status int, receipt string) *researchv1.SourceRecovery {
	step := &researchv1.SourceRecovery{Reason: reason, ReceiptId: receipt}
	if status >= 100 && status <= 599 {
		step.HttpStatus = int32(status)
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	step.Url = rawURL
	switch {
	case reason == "readable" || reason == "cancelled" || reason == "evidence_limit":
		return nil
	case reason == "destination_blocked" || status == http.StatusUnavailableForLegalReasons:
		step.Url = ""
		step.Action = "alternate_source"
		step.Instruction = "This destination is blocked. Continue with another permitted primary source and report any remaining gap."
	case status == http.StatusTooManyRequests:
		step.Action = "wait"
		step.Instruction = "Respect the publisher's retry window. Use an independent permitted source in the meantime."
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden || reason == "access_restricted":
		step.Action = "user_review"
		step.Skill = "browser-agent-access"
		step.Instruction = "Check whether the publisher permits this use. If so, ask the user to share a permitted excerpt or explicitly share an authorized tab for read-only review. Leave sign-in and challenges to the user. If access is denied, use another source."
	case reason == "pdf_only":
		step.Action = "document_reader"
		step.Instruction = "Use an authorized PDF reader. Verify the page, edition and relevant passage before citing."
	case reason == "locator_unavailable":
		step.Action = "check_locator"
		step.Instruction = "Confirm the version and section in an authorized browser. Retry pin-source with the correct page fragment."
		step.Skill = "browser-agent-access"
	case reason == "empty_content" || reason == "unreachable" || reason == "fetch_failed":
		if status == http.StatusNotFound || status == http.StatusGone {
			step.Action = "alternate_source"
			step.Instruction = "Find the current publication URL or an authorized archived edition."
		} else {
			step.Action = "browser_review"
			step.Skill = "browser-agent-access"
			step.Instruction = "Use the current harness's approved browser to inspect the public page. For Vrooli, check vrooli browser capabilities first. Record the visible passage, final URL and retrieval time. Stop at access controls."
		}
	default:
		step.Action = "alternate_source"
		step.Instruction = "Use a supported document reader or another permitted primary source."
	}
	return step
}
