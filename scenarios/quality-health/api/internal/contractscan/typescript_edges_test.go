package contractscan

import (
	"strings"
	"testing"
)

func TestMapTypeScriptBoundaryFactsKeepsProvenanceAndUnknownTargets(t *testing.T) {
	inputs := map[string][32]byte{
		"scenarios/prompt-manager/ui/src/TeamDashboardTab.tsx": {},
	}
	facts := []typeScriptFact{
		typeScriptFactForTest(1, "scenarios/prompt-manager/ui/src/TeamDashboardTab.tsx", 186, 22, "embedded_http_request", "scenario", "swarm-manager", "embedded_path", "fetch_literal_url", `'/embedded/swarm-manager/api/v1/backlog'`),
	}

	edges, err := mapTypeScriptBoundaryFacts(t.TempDir(), inputs, facts)
	if err != nil {
		t.Fatalf("map TypeScript boundary facts: %v", err)
	}
	if len(edges) != 1 {
		t.Fatalf("mapped %d edges; want exact positive count 1", len(edges))
	}
	if edges[0].Caller != "prompt-manager" || edges[0].Target != "swarm-manager" || edges[0].TargetKind != "scenario" || edges[0].Transport != "rest" || edges[0].Dependency != "missing" {
		t.Fatalf("literal embedded fact mapped incorrectly: %#v", edges[0])
	}
	if !strings.Contains(edges[0].Provenance, "fetch_literal_url") || !strings.Contains(edges[0].Provenance, "/embedded/swarm-manager/") {
		t.Fatalf("source provenance was not retained: %q", edges[0].Provenance)
	}
}

func TestMapTypeScriptBoundaryFactsRejectsUnsupportedOrBorrowedEvidence(t *testing.T) {
	inputs := map[string][32]byte{"scenarios/prompt-manager/ui/src/peer.ts": {}}
	tests := []struct {
		name string
		fact typeScriptFact
		want string
	}{
		{name: "unsupported version", fact: typeScriptFactForTest(2, "scenarios/prompt-manager/ui/src/peer.ts", 1, 1, "embedded_http_request", "scenario", "swarm-manager", "embedded_path", "fetch_literal_url", `'/embedded/swarm-manager/api'`), want: "version"},
		{name: "source not selected", fact: typeScriptFactForTest(1, "scenarios/prompt-manager/ui/src/unselected.ts", 1, 1, "embedded_http_request", "scenario", "swarm-manager", "embedded_path", "fetch_literal_url", `'/embedded/swarm-manager/api'`), want: "not in the selected"},
		{name: "same scenario", fact: typeScriptFactForTest(1, "scenarios/prompt-manager/ui/src/peer.ts", 1, 1, "embedded_http_request", "scenario", "prompt-manager", "embedded_path", "fetch_literal_url", `'/embedded/prompt-manager/api'`), want: "same-scenario"},
		{name: "unknown remains explicit", fact: typeScriptFactForTest(1, "scenarios/prompt-manager/ui/src/peer.ts", 1, 1, "embedded_http_request", "unknown", "", "dynamic_embedded_path", "fetch_dynamic_embedded_url", "`/embedded/${peer}/api`"), want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			edges, err := mapTypeScriptBoundaryFacts(t.TempDir(), inputs, []typeScriptFact{tc.fact})
			if tc.want == "" {
				if err != nil || len(edges) != 1 || edges[0].Target != "unknown" || edges[0].TargetKind != "dynamic" {
					t.Fatalf("unknown target was not preserved: edges=%#v err=%v", edges, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v; want substring %q", err, tc.want)
			}
		})
	}
}

func TestTypeScriptParserFreshnessUsesLifecycleReport(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{name: "fresh", json: `{"checks":[{"target":"sidecar/dist/index.js","stale":false}]}`},
		{name: "stale", json: `{"checks":[{"target":"sidecar/dist/index.js","stale":true,"cause":"size changed","file":"sidecar/src/boundary-facts.ts"}]}`, want: "run `vrooli scenario setup typescript-code-graph`"},
		{name: "missing target", json: `{"checks":[{"target":"ui/dist/index.html","stale":false}]}`, want: "omitted TypeScript parser target"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateTypeScriptParserFreshness([]byte(tc.json))
			if tc.want == "" && err != nil {
				t.Fatalf("freshness report rejected: %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("freshness error=%v; want substring %q", err, tc.want)
			}
		})
	}
}

func typeScriptFactForTest(version int, source string, line, column int, boundaryKind, targetKind, targetName, addressing, syntax, evidence string) typeScriptFact {
	fact := typeScriptFact{
		Version:      version,
		Source:       typeScriptSourcePos{Path: source, Line: line, Column: column},
		BoundaryKind: boundaryKind,
		Transport:    "rest",
		Addressing:   addressing,
	}
	fact.Target.Kind, fact.Target.Name = targetKind, targetName
	fact.Evidence.Syntax, fact.Evidence.Text = syntax, evidence
	return fact
}
