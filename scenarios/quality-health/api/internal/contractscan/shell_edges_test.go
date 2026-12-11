package contractscan

import "testing"

func TestExtractShellScenarioRunnerEdgesKeepsDynamicTargets(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18200}}}`)
	writeScanFixture(t, root, "scenarios/caller/scripts/dispatch.sh", `#!/bin/sh
vrooli scenario start peer
vrooli scenario invoke "$TARGET_SCENARIO"
vrooli scenario start caller
# vrooli scenario start docs-only
`)
	edges, err := ExtractShellBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("edges = %+v", edges)
	}
	if edges[0].Target != "peer" || edges[0].TargetKind != "scenario" || edges[0].Dependency != "declared" || edges[0].Transport != "subprocess" {
		t.Fatalf("literal invocation = %+v", edges[0])
	}
	if edges[1].Target != "unknown" || edges[1].TargetKind != "dynamic" || edges[1].Dependency != "unknown" {
		t.Fatalf("dynamic invocation disappeared: %+v", edges[1])
	}
}
