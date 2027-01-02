package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// [REQ:MS-CONTROL-001]
func TestActionArgs(t *testing.T) {
	forge := &Forge{Root: "/data/root"}
	tests := []struct {
		name string
		body map[string]any
		want []string
	}{
		{
			name: "experiments/compare", body: map[string]any{"id": "exp-1"},
			want: []string{"experiments", "compare", "--id", "exp-1", "--json", "--root", "/data/root"},
		},
		{
			name: "experiments/promote", body: map[string]any{"id": "exp-1", "job": "job-2", "role": "code.local", "variant": "v2"},
			want: []string{"experiments", "promote", "--id", "exp-1", "--json", "--job", "job-2", "--role", "code.local", "--variant", "v2", "--root", "/data/root"},
		},
		{
			name: "variants/promote", body: map[string]any{"job": "job-1", "role": "code.local", "id": "v1"},
			want: []string{"variants", "promote", "--job", "job-1", "--json", "--role", "code.local", "--id", "v1", "--root", "/data/root"},
		},
		{
			name: "variants/rollback", body: map[string]any{"role": "code.local", "reason": "regression"},
			want: []string{"variants", "rollback", "--role", "code.local", "--reason", "regression", "--json", "--root", "/data/root"},
		},
		{
			name: "adapters/check", body: map[string]any{"id": "adapter-1", "target": "ollama"},
			want: []string{"adapters", "check", "--id", "adapter-1", "--target", "ollama", "--json", "--root", "/data/root"},
		},
		{
			name: "adapters/materialize", body: map[string]any{"id": "adapter-1", "target": "ollama", "base_model": "qwen3:1.7b", "model_id": "model-forge/a", "out": "/tmp/out"},
			want: []string{"adapters", "materialize", "--id", "adapter-1", "--target", "ollama", "--base-model", "qwen3:1.7b", "--json", "--model-id", "model-forge/a", "--out", "/tmp/out", "--root", "/data/root"},
		},
		{
			name: "engines/qualify", body: map[string]any{"recipe": "lora-sft", "gpu": true, "allow_unqualified": true},
			want: []string{"engines", "qualify", "--recipe", "lora-sft", "--json", "--gpu", "--allow-unqualified"},
		},
		{
			name: "datasets/verify", body: map[string]any{"file": "/tmp/dataset.json", "fast": true},
			want: []string{"datasets", "verify", "--file", "/tmp/dataset.json", "--json", "--fast"},
		},
		{
			name: "serving/verify", body: map[string]any{"plan": "/tmp/serving-plan.json"},
			want: []string{"variants", "serve-verify", "--plan", "/tmp/serving-plan.json", "--json"},
		},
		{
			name: "plans/pin-tools", body: map[string]any{"file": "/tmp/plan.json", "out": "/tmp/pinned.json", "receipt": "/tmp/tools.json", "gpu": true},
			want: []string{"plans", "pin-tools", "--file", "/tmp/plan.json", "--out", "/tmp/pinned.json", "--json", "--receipt", "/tmp/tools.json", "--gpu"},
		},
		{
			name: "workers/register", body: map[string]any{"id": "worker-a", "hostname": "host-a", "gpu_count": json.Number("2"), "labels": []any{"gpu", "fast"}},
			want: []string{"workers", "register", "--id", "worker-a", "--json", "--hostname", "host-a", "--gpu-count", "2", "--label", "gpu", "--label", "fast", "--root", "/data/root"},
		},
		{
			name: "workers/dispatch", body: map[string]any{"job": "job-1", "worker": "worker-a", "ttl": "90s", "force": true},
			want: []string{"workers", "dispatch", "--job", "job-1", "--worker", "worker-a", "--json", "--ttl", "90s", "--force", "--root", "/data/root"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := actionArgs(test.name, test.body, forge)
			if err != nil {
				t.Fatalf("actionArgs: %v", err)
			}
			if strings.Join(got, "\x00") != strings.Join(test.want, "\x00") {
				t.Fatalf("args = %v, want %v", got, test.want)
			}
		})
	}
}

func TestActionArgsRejectsMissingAndUnknown(t *testing.T) {
	if _, err := actionArgs("experiments/compare", map[string]any{}, &Forge{}); err == nil || !strings.Contains(err.Error(), "id is required") {
		t.Fatalf("missing error = %v", err)
	}
	if _, err := actionArgs("not/real", map[string]any{}, &Forge{}); err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("unknown error = %v", err)
	}
	if _, err := actionArgs("engines/qualify", map[string]any{"recipe": "lora-sft", "gpu": true, "no_gpu": true}, &Forge{}); err == nil {
		t.Fatal("gpu and no_gpu should be rejected by the CLI, not silently composed")
	}
}

// [REQ:MS-READ-001]
func TestReportAndActionsThroughFakeForge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	report := `{"schema":"model-variant-studio-report/v1","root":"/tmp/data","jobs":{"total":1},"experiments":{"items":[]},"adapters":{"items":[]},"variants":{"current":{"code.local":"v1"}},"serving":{"items":[]},"attention":[]}`
	bin := writeFakeForge(t, `#!/bin/sh
case "$1 $2" in
  "studio report") printf '%s\n' '`+report+`' ;;
  *) printf '%s\n' '{"ok":true}' ;;
esac
`)
	server := NewServer(&Forge{Bin: bin, Root: "/tmp/data", Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()

	response, err := http.Get(httpServer.URL + "/api/report")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"root":"/tmp/data"`) {
		t.Fatalf("report status=%d body=%s", response.StatusCode, body)
	}

	actionBody := strings.NewReader(`{"id":"exp-1"}`)
	response, err = http.Post(httpServer.URL+"/api/actions/experiments/compare", "application/json", actionBody)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ = io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("action status=%d body=%s", response.StatusCode, body)
	}

	response, err = http.Post(httpServer.URL+"/api/actions/not/real", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown action status = %d", response.StatusCode)
	}

	response, err = http.Get(httpServer.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ = io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "test dashboard") {
		t.Fatalf("index status=%d body=%s", response.StatusCode, body)
	}

	response, err = http.Get(httpServer.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var health healthResponse
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if !health.ForgeAvailable || health.Status != "ok" {
		t.Fatalf("health = %+v", health)
	}
}

func TestActionFailureReturnsDiagnostics(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	bin := writeFakeForge(t, `#!/bin/sh
printf '%s\n' '{"ok":false}' 
printf '%s\n' 'the gate no longer passes' >&2
exit 1
`)
	server := NewServer(&Forge{Bin: bin, Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Post(httpServer.URL+"/api/actions/experiments/compare", "application/json", strings.NewReader(`{"id":"exp-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "gate no longer passes") || !strings.Contains(string(body), "experiments compare") {
		t.Fatalf("body = %s", body)
	}
}

func TestReportRejectsNonJSON(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	bin := writeFakeForge(t, "#!/bin/sh\nprintf '%s\\n' 'not json'\n")
	server := NewServer(&Forge{Bin: bin, Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Get(httpServer.URL + "/api/report")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), "non-JSON") {
		t.Fatalf("status = %d body=%s", response.StatusCode, body)
	}
}

// [REQ:MS-HEALTH-001]
func TestHealthDegradedWhenForgeMissing(t *testing.T) {
	server := NewServer(&Forge{Bin: "/does/not/exist"}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Get(httpServer.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var health healthResponse
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health.ForgeAvailable || health.Status != "degraded" {
		t.Fatalf("health = %+v", health)
	}
}

func writeFakeForge(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "resource-model-forge")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func testStatic() fstest.MapFS {
	return fstest.MapFS{
		"static/index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>test dashboard</title>")},
	}
}

// [REQ:MS-SEC-001]
func TestActionsCatalogAndBadRequests(t *testing.T) {
	server := NewServer(&Forge{Bin: "/does/not/exist"}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()

	response, err := http.Get(httpServer.URL + "/api/actions")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "experiments/compare") {
		t.Fatalf("catalog status=%d body=%s", response.StatusCode, body)
	}

	response, err = http.Post(httpServer.URL+"/api/actions/experiments/compare", "application/json", strings.NewReader("not json"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad JSON status = %d", response.StatusCode)
	}

	response, err = http.Get(httpServer.URL + "/not-a-route")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown route status = %d", response.StatusCode)
	}
}

func TestActionQualifyUsesClosedArgv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	bin := writeFakeForge(t, `#!/bin/sh
printf '%s\n' '{"engine":"peft-sft","recipe_id":"lora-sft","ready":false,"issues":[]}'
`)
	server := NewServer(&Forge{Bin: bin, Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Post(httpServer.URL+"/api/actions/engines/qualify", "application/json", strings.NewReader(`{"recipe":"lora-sft","gpu":true,"allow_unqualified":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("status=%d body=%s", response.StatusCode, body)
	}
}

// [REQ:MS-WATCH-001]
func TestJobEventsStreamsProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	bin := writeFakeForge(t, `#!/bin/sh
printf '%s\n' '{"schema":"model-forge.job-watch/v1","type":"snapshot","job_id":"job-1","state":"running"}'
printf '%s\n' '{"schema":"model-forge.job-watch/v1","type":"progress","job_id":"job-1","progress":{"kind":"step","message":"training","percent":40}}'
`)
	server := NewServer(&Forge{Bin: bin, Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Get(httpServer.URL + "/api/jobs/job-1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "data: ") || !strings.Contains(string(body), `"type":"snapshot"`) || !strings.Contains(string(body), `"message":"training"`) {
		t.Fatalf("stream body = %s", body)
	}
	response, err = http.Get(httpServer.URL + "/api/jobs/not-a-valid-ID/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid id status = %d", response.StatusCode)
	}
}

// [REQ:MS-DRILLDOWN-001]
func TestDrilldownProxy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	bin := writeFakeForge(t, `#!/bin/sh
if [ "$1 $2" = "studio drilldown" ]; then
  printf '%s\n' '{"schema":"model-variant-experiment-drilldown/v1","experiment_id":"exp-1","primary_metric":"pass_rate","cases":[]}'
  exit 0
fi
printf '%s\n' '{}'
`)
	server := NewServer(&Forge{Bin: bin, Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Get(httpServer.URL + "/api/experiments/exp-1/drilldown")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "model-variant-experiment-drilldown/v1") {
		t.Fatalf("status=%d body=%s", response.StatusCode, body)
	}
	response, err = http.Get(httpServer.URL + "/api/experiments/EXP!/drilldown")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid experiment id status = %d", response.StatusCode)
	}
}

// [REQ:MS-LINEAGE-001]
func TestReportIncludesLineageProjection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	report := `{"schema":"model-variant-studio-report/v1","root":"/tmp/data","jobs":{"total":0},"experiments":{"items":[]},"adapters":{"items":[]},"variants":{"current":{}},"serving":{"items":[]},"lineage":{"nodes":[{"id":"base:qwen@abc","kind":"base","label":"qwen"},{"id":"job:job-1","kind":"job","label":"job-1","state":"qualified"}],"edges":[{"from":"base:qwen@abc","to":"job:job-1","label":"provides"}]},"attention":[]}`
	bin := writeFakeForge(t, `#!/bin/sh
printf '%s\n' '`+report+`'
`)
	server := NewServer(&Forge{Bin: bin, Timeout: 5 * time.Second}, testStatic())
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := http.Get(httpServer.URL + "/api/report")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"lineage"`) || !strings.Contains(string(body), `"job:job-1"`) {
		t.Fatalf("lineage report status=%d body=%s", response.StatusCode, body)
	}
}
