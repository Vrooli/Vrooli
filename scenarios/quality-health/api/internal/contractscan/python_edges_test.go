package contractscan

import "testing"

func TestExtractPythonBoundaryEdgesFindsKnownScenarioRequestsAndRunnerCalls(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.py", `import requests, subprocess
def call():
    requests.get("http://localhost:18234/api/v1")
    subprocess.run(["curl", "http://127.0.0.1:18234/health"])
    requests.post("https://vendor.example/v1", json={"url": "http://127.0.0.1:18234"})
    subprocess.run(["echo", "local-only"])
`)
	writeScanFixture(t, root, "scenarios/caller/docs/example.py", `requests.get("http://localhost:18234/api")`)
	edges, err := ExtractPythonBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("edges = %+v, want only direct scenario request and runner call", edges)
	}
	if edges[0].Target != "peer" || edges[0].Transport != "http" || edges[0].Dependency != "declared" {
		t.Fatalf("request edge = %+v", edges[0])
	}
	if edges[1].Target != "peer" || edges[1].Transport != "subprocess" || edges[1].Dependency != "declared" {
		t.Fatalf("runner edge = %+v", edges[1])
	}
}

func TestExtractPythonBoundaryEdgesPreservesDynamicResolverUnknown(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/api/client.py", `from discovery import resolve_scenario_url
def call(target):
    url = resolve_scenario_url(target)
`)
	edges, err := ExtractPythonBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "unknown" || edges[0].TargetKind != "dynamic" || edges[0].Dependency != "unknown" {
		t.Fatalf("edges = %+v", edges)
	}
}

func TestExtractPythonScenarioRunnerEdgesFindsLiteralAndDynamicArgv(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/scripts/run_peer.py", `import subprocess
def start(target):
    subprocess.run(["vrooli", "scenario", "start", "peer"])
    subprocess.run(["vrooli.exe", "scenario", "invoke", target])
    subprocess.run(["vrooli", "scenario", "start", "caller"])
    subprocess.run(["echo", "local-only"])
`)
	edges, err := ExtractPythonBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("edges = %+v", edges)
	}
	if edges[0].Target != "peer" || edges[0].TargetKind != "scenario" || edges[0].Transport != "subprocess" || edges[0].Dependency != "declared" {
		t.Fatalf("literal Python scenario CLI = %+v", edges[0])
	}
	if edges[1].Target != "unknown" || edges[1].TargetKind != "dynamic" || edges[1].Dependency != "unknown" {
		t.Fatalf("dynamic Python scenario CLI = %+v", edges[1])
	}
}

func TestPythonResolverDoesNotTreatLaterPathStringAsScenario(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/api/client.py", `def call(target):
    url = resolve_scenario_url(target, path="/v1/jobs")`)
	edges, err := ExtractPythonBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "unknown" || edges[0].TargetKind != "dynamic" {
		t.Fatalf("edges = %+v", edges)
	}
}
