package authn

import (
	"io"
	"net/http"
)

// OwnerStepUpHeader marks a refusal of an owner-gated operation that the person
// at a local terminal may satisfy by proving who they are. It is set only on the
// 401 a caller gets when no verified operator could be resolved from the request
// (no bearer, no session, no tunnel identity). A CLI that sees it may ask the
// operator for their password once, verify it with the installation's sign-in,
// and retry the same operation — even when the request carried a credential the
// server refused, because the marker is the server's own statement that it could
// not verify an operator. A caller that already holds a proven owner credential
// is not prompted again.
//
// The header is a machine-readable seam, not an authorization: it says the
// server could not decide who the caller is, so a local human may still prove it.
// It never marks a refusal of a caller the server *did* identify (an agent, a
// service, or a human lacking the capability) — those are decided, not unknown.
const OwnerStepUpHeader = "X-Vrooli-Owner-Step-Up"

// OwnerStepUpRequired is the only value OwnerStepUpHeader carries.
const OwnerStepUpRequired = "required"

// WriteOwnerStepUpRequired answers an owner-gated operation with the stable
// "we could not verify an operator" refusal. The message stays human-readable;
// OwnerStepUpHeader is the seam a local CLI uses to offer a password step-up.
// Callers keep the decision of what is owner-gated; this only names the refusal.
func WriteOwnerStepUpRequired(w http.ResponseWriter, message string) {
	if w == nil {
		return
	}
	w.Header().Set(OwnerStepUpHeader, OwnerStepUpRequired)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, message+"\n")
}
