package main

import (
	"net/http"
	"strings"

	"github.com/vrooli/api-core/provenance"
)

// agentActor prefixes the name a write is recorded under when an agent sent it.
const agentActor = "agent"

// requestActor names who sent a write. The interface sends nothing that
// identifies an agent, so a request is the operator's only when it offers no
// agent identity token and no harness session. Claiming to be an agent never
// earns anything here: it only stops the write counting as the operator's, so
// an unverified claim is taken at its word.
func requestActor(r *http.Request) string {
	p := provenance.FromContext(r.Context())
	status := strings.TrimSpace(p.VerificationStatus)
	offered := status != "" && status != provenance.VerificationAbsent
	harness := strings.TrimSpace(p.Invocation.HarnessKind)
	if !p.IsAgent() && !offered && harness == "" && strings.TrimSpace(p.Invocation.HarnessSessionID) == "" {
		return localActor
	}
	if name := strings.TrimSpace(p.ProfileKey); p.IsVerifiedAgent() && name != "" {
		return agentActor + ":" + name
	}
	if harness != "" {
		return agentActor + ":" + harness
	}
	return agentActor
}
