package capacity

import (
	"testing"
	"time"
)

const (
	agentScope    = "/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-agents.slice/vrooli-agent-opencode-9ba9a48bff6ec4b651f6f41cfd78e0d9.scope"
	whisperScope  = "/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-services.slice/vrooli-service-resource-whisper-service-5834cb1031e6045d.scope"
	autohealScope = "/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-services.slice/vrooli-service-vrooli-autoheal-start-api-e1a4cd5c469dbdd2a691ac18dc754b39.scope"
	dockerScope   = "/system.slice/docker-0123456789ab.scope"
	mib           = int64(1) << 20
)

// The view is the kernel's accounting joined with the ledger: memory splits
// into what cannot be dropped and cache, CPU is the rate between two readings,
// and a claim sits on the unit its holder runs in.
func TestConsumersJoinsUnitAccountingWithTheLedger(t *testing.T) {
	before := []ScopeUse{
		{Path: agentScope, Tasks: 3000, ChargedBytes: 9 * gib, CacheBytes: 7 * gib, SwapBytes: 2 * gib, CPUMicros: 10_000_000},
		{Path: whisperScope, Tasks: 391, ChargedBytes: 600 * mib, CacheBytes: 16 * mib, CPUMicros: 500_000},
		{Path: autohealScope, Tasks: 28, ChargedBytes: gib, CacheBytes: 0, CPUMicros: 1_000_000},
	}
	after := []ScopeUse{
		{Path: agentScope, Tasks: 3302, ChargedBytes: 10 * gib, CacheBytes: 8 * gib, SwapBytes: 3 * gib, CPUMicros: 15_000_000},
		{Path: whisperScope, Tasks: 391, ChargedBytes: 600 * mib, CacheBytes: 16 * mib, CPUMicros: 500_000},
		{Path: autohealScope, Tasks: 28, ChargedBytes: gib, CacheBytes: 0, CPUMicros: 1_500_000},
		{Path: dockerScope, Tasks: 12, ChargedBytes: -2, CacheBytes: -2, SwapBytes: -2, CPUMicros: -2},
	}
	ledger := []CapacityClaim{
		// A resident claim with no recorded holder sits on its resource's scope.
		{ClaimID: "resident", OwnerKind: OwnerKindResource, OwnerID: "whisper", ResourceKind: ResourceKindVRAM, AmountBytes: 4 * gib},
		// An operation's claim sits on the unit its holder runs in.
		{ClaimID: "build", OwnerKind: OwnerKindScenario, OwnerID: "cli-install", ResourceKind: ResourceKindRAM, AmountBytes: 394 * mib, Holder: CurrentHolder()},
		// A claim whose holder is in no listed unit is placed nowhere.
		{ClaimID: "elsewhere", OwnerKind: OwnerKindScenario, OwnerID: "other", ResourceKind: ResourceKindRAM, AmountBytes: gib},
	}
	scopeOf := func(pid int) (string, bool) { return autohealScope, pid == CurrentHolder().PID }

	got := Consumers(before, after, 2*time.Second, ledger, scopeOf)
	if len(got) != 4 {
		t.Fatalf("consumers = %d, want one per unit in the later reading", len(got))
	}
	byName := map[string]Consumer{}
	for _, consumer := range got {
		byName[consumer.Kind+":"+consumer.Name] = consumer
	}

	agent := byName["agent:opencode"]
	if agent.MemoryBytes != 2*gib || agent.CacheBytes != 8*gib || agent.SwapBytes != 3*gib || agent.Tasks != 3302 {
		t.Fatalf("agent memory split = %+v, want 2 GiB not droppable, 8 GiB cache, 3 GiB swapped, 3302 tasks", agent)
	}
	if agent.CPUMillis != 2500 {
		t.Fatalf("agent CPU = %d, want 2500: five CPU-seconds over a two-second window", agent.CPUMillis)
	}
	if agent.Instance != "9ba9a48bff6ec4b651f6f41cfd78e0d9" || agent.Claims != 0 {
		t.Fatalf("agent identity and claims = %+v", agent)
	}
	if got[0].Scope != agentScope {
		t.Fatalf("first consumer = %s, want the unit holding the most memory that cannot be dropped", got[0].Scope)
	}

	whisper := byName["resource:whisper-service"]
	if whisper.Claims != 1 || whisper.Claimed[ResourceKindVRAM] != 4*gib || whisper.CPUMillis != 0 {
		t.Fatalf("resident claim not placed on its resource's scope: %+v", whisper)
	}
	autoheal := byName["scenario:vrooli-autoheal-start-api"]
	if autoheal.Claims != 1 || autoheal.Claimed[ResourceKindRAM] != 394*mib {
		t.Fatalf("operation claim not placed on its holder's unit: %+v", autoheal)
	}

	// A unit the earlier reading did not see has no rate, and a figure the
	// host did not expose is unread, never zero.
	docker := byName["host:docker"]
	if docker.Instance != "0123456789ab" || docker.CPUMillis != Unread || docker.MemoryBytes != Unread || docker.CacheBytes != Unread || docker.SwapBytes != Unread || docker.Tasks != 12 {
		t.Fatalf("unread figures reported as values: %+v", docker)
	}
}
