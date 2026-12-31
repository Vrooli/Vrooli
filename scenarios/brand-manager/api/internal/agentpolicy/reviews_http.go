package agentpolicy

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"brand-manager/internal/httpx"
	"github.com/vrooli/api-core/provenance"
)

func (i *inbox) handle(w http.ResponseWriter, r *http.Request, route string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if route == requests && r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(i.pending())
		return
	}
	id, decision, ok := decisionRoute(r, route)
	if !ok {
		httpx.WriteError(w, 400, "invalid_request", "Send an allow or deny decision as a JSON POST.")
		return
	}
	if !validDecisionBody(w, r) {
		return
	}
	if !requestCaller(r).valid(r, i.now()) {
		denied(w, "The operator identity expired. Refresh before deciding.")
		return
	}
	if !i.decide(id, decision) {
		httpx.WriteError(w, 404, "review_not_found", "This request was already reviewed or expired. Refresh the pending requests.")
		return
	}
	_ = json.NewEncoder(w).Encode(document{"decision": decision})
}

func decisionRoute(r *http.Request, route string) (string, string, bool) {
	id, decision, ok := strings.Cut(strings.TrimPrefix(route, requests+"/"), "/")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return id, decision, ok && id != "" && r.Method == http.MethodPost && (decision == "allow" || decision == "deny") && err == nil && media == "application/json"
}

func validDecisionBody(w http.ResponseWriter, r *http.Request) bool {
	// The decision lives in the URL. Older clients send an empty body and
	// current clients send {}. Never apply a malformed or interrupted request.
	body, err := readBody(w, r, 1024)
	if err != nil {
		bodyFailure(w, r, err, "1 KiB")
		return false
	}
	var data document
	if len(body) > 0 && (json.Unmarshal(body, &data) != nil || data == nil || len(data) != 0) {
		httpx.WriteError(w, 400, "invalid_request", "Send an empty JSON object with the decision.")
		return false
	}
	return true
}

func (i *inbox) review(w http.ResponseWriter, r *http.Request, p provenance.Provenance, op operation, body []byte) bool {
	if !p.IsVerifiedAgent() {
		reject(w, r, 428, "verified_run_required", "Operator review requires a verified Agent Manager run. Use the operator workspace.")
		return false
	}
	item, ok := i.claim(reviewKey(r, p, op, body), p.RunID, op)
	if !ok {
		reject(w, r, 429, "review_queue_full", "The review queue is full. Resolve pending requests or wait for decisions to expire, then retry.")
		return false
	}
	switch item.state {
	case "allow":
		return true
	case "deny":
		denied(w, "The operator declined this request.")
	default:
		w.Header().Set("X-Brand-Review-ID", item.ID)
		w.Header().Set("X-Brand-Review-Deadline", item.Deadline.UTC().Format(time.RFC3339Nano))
		reject(w, r, 428, "agent_review_required", "Review "+item.ID+" in Settings → Agents and connections, then retry the same operation.")
	}
	return false
}

// Bind decisions to the verified run and all inputs affecting the operation.
// Credentials and the request body never enter the operator-facing inbox.
func reviewKey(r *http.Request, p provenance.Provenance, op operation, body []byte) string {
	digest := sha256.New()
	fmt.Fprintf(digest, "%q %q %q %q %q %q %q %t\n", p.RunID, p.Subject, p.WorkspaceID, r.Method, r.URL.RequestURI(), op.keys, op.subject, op.locked)
	for _, header := range []string{"Content-Type", "Content-Encoding", "If-Match", "If-None-Match", "X-Brand-Preview-Revision", "X-Brand-Allow-Letters", "X-Vrooli-Test-Mode"} {
		fmt.Fprintf(digest, "%q %q\n", header, r.Header.Values(header))
	}
	digest.Write(body)
	return fmt.Sprintf("%x", digest.Sum(nil))
}
