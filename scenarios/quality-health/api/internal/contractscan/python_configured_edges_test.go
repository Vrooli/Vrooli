package contractscan

import (
	"strings"
	"testing"
)

func TestPythonConfiguredWrapperTracesScenarioPortToHTTPRequest(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/research-desk/.vrooli/service.json", `{"dependencies":{"scenarios":{"source-ledger":{"required":false}}}}`)
	writeScanFixture(t, root, "scenarios/source-ledger/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/research-desk/scripts/find.py", `import os, subprocess, urllib.request
def source_ledger_base() -> str | None:
    if os.environ.get("SOURCE_LEDGER_API_BASE"):
        return os.environ["SOURCE_LEDGER_API_BASE"].rstrip("/")
    port = subprocess.run(["vrooli", "scenario", "port", "source-ledger", "API_PORT"], capture_output=True, text=True, timeout=4).stdout.strip()
    return f"http://127.0.0.1:{port}" if port.isdigit() else None

def search_ledger(base: str, query: str) -> dict:
    request = urllib.request.Request(base + "/api/v1/search")
    with urllib.request.urlopen(request, timeout=12) as response:
        return json.loads(response.read())

def main():
    base = source_ledger_base()
    return search_ledger(base, "query")
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 {
		t.Fatalf("configured wrapper edges = %+v, want one source-ledger HTTP call", edges)
	}
	edge := edges[0]
	if edge.Caller != "research-desk" || edge.Target != "source-ledger" || edge.Transport != "http" || edge.AddressingMode != "configured-wrapper" || edge.Dependency != "declared" || edge.DependencyMode != "optional" {
		t.Fatalf("configured wrapper edge = %+v", edge)
	}
	if edge.ID != "scenarios/research-desk/scripts/find.py:10:10" {
		t.Fatalf("edge ID = %q, want urlopen source location", edge.ID)
	}
}

func TestPythonConfiguredMultilineRequestIgnoresStringAndCommentParentheses(t *testing.T) {
	lines := []pythonSourceLine{
		{number: 1, text: "    request = urllib.request.Request("},
		{number: 2, text: `        base + "/path)part", # ) in comment`},
		{number: 3, text: "        data=payload,"},
		{number: 4, text: "    )"},
		{number: 5, text: "    following = call()"},
	}
	chunk, complete := pythonRequestCallChunk(lines, 0, lines[0].text)
	if !complete || strings.Contains(chunk, "following") {
		t.Fatalf("multiline Request chunk = %q, complete=%v", chunk, complete)
	}
	args := pythonCallArguments(chunk)
	if len(args) != 2 || !strings.Contains(args[0], `"/path)part"`) {
		t.Fatalf("multiline Request args = %#v", args)
	}
}

func TestPythonConfiguredRequestChunkKeepsEscapedTripleQuoteInsideLiteral(t *testing.T) {
	lines := []pythonSourceLine{
		{number: 1, text: "    request = urllib.request.Request("},
		{number: 2, text: `        """literal \""" PEER_API_BASE, ) remains text""",`},
		{number: 3, text: "        data=payload)"},
		{number: 4, text: "    following = call()"},
	}
	chunk, complete := pythonRequestCallChunk(lines, 0, lines[0].text)
	if !complete || !strings.Contains(chunk, "data=payload") || strings.Contains(chunk, "following") {
		t.Fatalf("escaped triple-quote Request chunk = %q, complete=%v", chunk, complete)
	}
	if code := pythonCodeOnly(lines[1].text); strings.Contains(code, "PEER_API_BASE") {
		t.Fatalf("escaped triple-quoted contents leaked as code: %q", code)
	}
}

func TestRepositoryPythonConfiguredWrapperFindsSecurityHealthCandidateClient(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range edges {
		if edge.Caller == "git-control-tower" && edge.Target == "security-health" && edge.Transport == "http" && edge.ID == "scenarios/git-control-tower/scripts/rh2-security-candidate-showcase.py:63:14" {
			return
		}
	}
	t.Fatalf("Python source graph omitted git-control-tower's configured Security Health candidate-scan client; edges=%+v", edges)
}

func TestPythonConfiguredWrapperDoesNotInferPeersFromSameScenarioOrExternalEnv(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/scripts/client.py", `import os, urllib.request
def own_api():
    base = os.environ.get("CALLER_API_BASE")
    request = urllib.request.Request(base + "/health")
    return urllib.request.urlopen(request)

def vendor_api():
    base = os.environ.get("VENDOR_API_BASE")
    request = urllib.request.Request(base + "/v1")
    return urllib.request.urlopen(request)
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("same-scenario/external configured endpoints became scenario edges: %+v", edges)
	}
}

func TestPythonConfiguredRequestDoesNotInferPeerFromInlineComment(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/scripts/client.py", `import os, urllib.request
PEER_API_BASE = os.environ.get("PEER_API_BASE")
def call(vendor_url):
    request = urllib.request.Request(
        vendor_url  # PEER_API_BASE is configured for a different request
        , data=payload)
    return urllib.request.urlopen(request)
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("comment-only peer provenance became an edge: %+v", edges)
	}
}

func TestPythonConfiguredRequestDoesNotInferPeerFromStringLiteral(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/scripts/client.py", `import os, urllib.request
PEER_API_BASE = os.environ.get("PEER_API_BASE")
def ordinary(vendor_url):
    request = urllib.request.Request(vendor_url + "# PEER_API_BASE", data=payload)
    return urllib.request.urlopen(request)
def triple_quoted(vendor_url):
    request = urllib.request.Request(vendor_url + """# PEER_API_BASE""", data=payload)
    return urllib.request.urlopen(request)
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("string-only peer provenance became an edge: %+v", edges)
	}
}

func TestPythonConfiguredRequestTracesSimpleFStringInterpolation(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/scripts/client.py", `import os, urllib.request
PEER_API_BASE = os.environ.get("PEER_API_BASE")
def configured():
    request = urllib.request.Request(f"{PEER_API_BASE}/api/v1")
    return urllib.request.urlopen(request)
def escaped_literal():
    request = urllib.request.Request(f"{{PEER_API_BASE}}/api/v1")
    return urllib.request.urlopen(request)
def triple_configured():
    request = urllib.request.Request(f'''{PEER_API_BASE}/api, extra''')
    return urllib.request.urlopen(request)
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 || edges[0].Target != "peer" || edges[0].DependencyMode != "required" || edges[1].Target != "peer" || edges[1].DependencyMode != "required" {
		t.Fatalf("simple f-string targets = %+v, want two peer edges", edges)
	}
}

func TestPythonConfiguredAPIBuildFromScenarioEnvironmentMapsPeer(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.py", `import os, urllib.request
def get_peer():
    base = os.environ.get("PEER_API_BASE")
    request = urllib.request.Request(base + "/api/v1")
    return urllib.request.urlopen(request)
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" || edges[0].DependencyMode != "required" {
		t.Fatalf("scenario-configured Python API edge = %+v", edges)
	}
}

func TestPythonConfiguredModuleAPIBaseMapsPeer(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{"required":false}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.py", `import os, urllib.request
PEER_API_BASE = os.environ.get("PEER_API_BASE")
def get_peer():
    request = urllib.request.Request(PEER_API_BASE + "/api/v1")
    return urllib.request.urlopen(request)
`)
	edges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" || edges[0].DependencyMode != "optional" {
		t.Fatalf("module-level configured Python API edge = %+v", edges)
	}
}

func TestPythonConfiguredSourceChangesGraphProvenance(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/scripts/client.py", "def call():\n    return None\n")
	before, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, "scenarios/caller/scripts/client.py", "def call():\n    return request_peer()\n")
	after, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("Python production source edit did not change graph provenance")
	}
}
