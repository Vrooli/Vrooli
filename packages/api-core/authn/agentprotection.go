package authn

import (
	"strings"
	"sync"
)

// protectedTargets is the one opt-in exception registry for the local-agent
// default expressed by LocalAgentBaseline. It is empty by default: no resource
// is withheld from a verified local agent until an owner names it here, which is
// the operator's rule that an agent is a trusted operator of the local tools
// by default and protection is an exception on a specific resource.
//
// This is deliberately a process-local registry rather than a store: the
// exception is a deployment decision, not a durable grant. Every scenario must
// consult this registry (through TargetProtected) instead of keeping a private
// exception list, so there is exactly one place that can withhold a resource.
var protectedTargets sync.Map // normalized request path -> struct{}

// ProtectTargets names specific request targets that stay refused to a verified
// local agent. It is the only way to withhold a resource from an agent; calling
// it with no targets leaves the whole interface open to agents. The local human
// operator is never affected. Matching is by exact path or path prefix on a
// segment boundary, so "/api/v1/devices/fixture" also protects
// "/api/v1/devices/fixture/actuate".
//
// Protection is expected to be declared as data (a scenario's operation
// catalog) and seeded here at startup; the returned function removes the named
// targets again. See docs/internal/auth-consolidation/TRUST-FIRST-TOPOLOGY.md.
func ProtectTargets(targets ...string) func() {
	added := make([]string, 0, len(targets))
	for _, target := range targets {
		if normalized := normalizeProtectedTarget(target); normalized != "" {
			protectedTargets.Store(normalized, struct{}{})
			added = append(added, normalized)
		}
	}
	return func() {
		for _, target := range added {
			protectedTargets.Delete(target)
		}
	}
}

// TargetProtected reports whether the request targets a resource an owner opted
// to protect from a verified local agent. The local human operator ignores this
// predicate and keeps full access.
func TargetProtected(target string) bool {
	path := strings.TrimSpace(target)
	if path == "" {
		return false
	}
	protected := false
	protectedTargets.Range(func(key, _ any) bool {
		prefix, ok := key.(string)
		if ok && (path == prefix || strings.HasPrefix(path, prefix+"/")) {
			protected = true
			return false
		}
		return true
	})
	return protected
}

func normalizeProtectedTarget(target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	if !strings.HasPrefix(target, "/") {
		target = "/" + target
	}
	return strings.TrimRight(target, "/")
}
