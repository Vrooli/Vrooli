package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog/catalog_v1connect"
	inference "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	inv "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory/inventory_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"

	_ "modernc.org/sqlite"
	"prose-studio/internal/prose"
	"prose-studio/internal/server"
)

const proofForgeScript = `#!/usr/bin/env python3
import hashlib, json, os, sys

argv = sys.argv[1:]
log = os.environ.get("PROSE_FAKE_FORGE_CALLS")
if log:
    with open(log, "a") as f:
        f.write(" ".join(argv) + "\n")

def flag(name):
    if name in argv:
        i = argv.index(name)
        if i + 1 < len(argv):
            return argv[i + 1]
    return ""

def state():
    with open(os.environ["PROSE_FAKE_FORGE_STATE"]) as f:
        return json.load(f)

def save(s):
    with open(os.environ["PROSE_FAKE_FORGE_STATE"], "w") as f:
        json.dump(s, f)

def out(value):
    print(json.dumps(value))
    sys.exit(0)

if len(argv) < 2:
    sys.exit(2)
group, action = argv[0], argv[1]
if group == "datasets":
    if action == "scan":
        out({"findings": []})
    if action == "build":
        spec_path = flag("--spec")
        with open(spec_path) as f:
            spec = json.load(f)
        output = spec["output_dir"]
        os.makedirs(output, exist_ok=True)
        files = {}
        for source in spec["sources"]:
            rows_path = os.path.join(source["path"], "rows.jsonl")
            with open(rows_path) as rows:
                for line in rows:
                    if not line.strip():
                        continue
                    row = json.loads(line)
                    files.setdefault(row["partition"], []).append(line.rstrip("\n"))
        for partition, rows in files.items():
            with open(os.path.join(output, partition + ".jsonl"), "w") as f:
                for line in rows:
                    f.write(line + "\n")
        with open(os.path.join(output, "dataset.json"), "w") as f:
            json.dump({}, f)
        out({})
    out({})
if group == "evaluation":
    s = state()
    if action == "suite":
        out({"case_manifest_sha256": s["case_manifest_sha"]})
    if action == "gate":
        out({"pass": bool(s.get("gate_pass", True))})
    out({})
if group == "jobs":
    s = state()
    if action == "get":
        job = argv[-1]
        out({
            "job_id": job,
            "state": s.get("job_state", "evaluated"),
            "plan_sha256": s["plan_sha"],
            "updated_at": "2026-12-29T00:00:00Z",
            "result": {
                "evaluation": s["evaluation"],
                "artifact": {"files": [{"path": s["artifact_path"], "sha256": s["artifact_sha"]}]}
            }
        })
    if action == "cancel":
        s["job_state"] = "cancelled"
        save(s)
        out({})
    out({})
if group == "adapters":
    s = state()
    if action == "check":
        out({
            "adapter": {
                "id": flag("--id"), "job_id": flag("--id"), "variant_id": flag("--id"),
                "base_model_id": "proof-base:latest", "base_digest": s["base_digest"],
                "format": "safetensors", "ready": bool(s.get("adapter_ready", True)),
                "artifact": {"files": [{"path": s["artifact_path"], "sha256": s["artifact_sha"]}]}
            },
            "support": {"target": "ollama", "mode": "derived_model"}
        })
    if action == "materialize":
        outdir = flag("--out")
        model = flag("--model-id")
        base = flag("--base-model")
        os.makedirs(outdir, exist_ok=True)
        modelfile = os.path.join(outdir, "Modelfile")
        body = "FROM " + base + "\nADAPTER " + s["artifact_path"] + "\n"
        with open(modelfile, "w") as f:
            f.write(body)
        recipe = {
            "schema": "model-variant-adapter-recipe/v1",
            "adapter_id": flag("--id"), "variant_id": flag("--id"), "job_id": flag("--id"),
            "target": "ollama", "mode": "derived_model",
            "base_model": base, "base_digest": s["base_digest"],
            "adapter_path": s["artifact_path"], "adapter_sha256": s["artifact_sha"], "adapter_format": "safetensors",
            "files": [{"kind": "ollama-modelfile", "path": modelfile, "sha256": hashlib.sha256(body.encode()).hexdigest(), "bytes": len(body.encode())}],
            "command": ["ollama", "create", model, "-f", modelfile]
        }
        recipe_path = os.path.join(outdir, "adapter-recipe.json")
        with open(recipe_path, "w") as f:
            json.dump(recipe, f)
        out({"recipe": recipe, "path": recipe_path})
    out({})
if group == "variants":
    s = state()
    if action == "promote":
        s["current_variant"] = flag("--job")
        save(s)
        out({"variant": {"id": flag("--job"), "job_id": flag("--job"), "role": flag("--role"), "plan_sha256": s["plan_sha"]}})
    if action == "rollback":
        s["current_variant"] = s.get("prior_variant", "prior-voice")
        save(s)
        out({"current": {"id": s["current_variant"], "role": flag("--role")}})
    out({})
sys.exit(2)
`

const proofVrooliScript = `#!/usr/bin/env python3
import datetime, json, os, sys

argv = sys.argv[1:]
log = os.environ.get("PROSE_FAKE_VROOLI_CALLS")
if log:
    with open(log, "a") as f:
        f.write(" ".join(argv) + "\n")

def flag(name):
    if name in argv:
        i = argv.index(name)
        if i + 1 < len(argv):
            return argv[i + 1]
    return ""

def out(value):
    print(json.dumps(value))
    sys.exit(0)

if argv[:1] == ["browser"]:
    action = argv[1] if len(argv) > 1 else ""
    if action == "capabilities":
        out({"modes": [{"backend": "user_attached", "open_request_allowed": True}]})
    if action == "open":
        out({"session_id": "proof-session", "shared_tab": flag("--shared-tab"), "mode": "user_attached"})
    if action == "observe":
        now = datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")
        out({
            "url": flag("--article-url"), "session_id": "proof-session", "observed_at": now,
            "title": "Proof article",
            "article": {
                "author": "writer", "published_at": "2025-05-10",
                "body": "Collected paragraph one.\n\nSecond paragraph.", "omitted": 1
            }
        })
    if action == "close":
        sys.exit(0)
if argv[:1] == ["capacity"]:
    if len(argv) > 1 and argv[1] == "queue":
        out({"waiting": [], "running": [], "finished": []})
    out({})
sys.exit(2)
`

type proofGateway struct {
	jobID      string
	model      string
	mu         sync.Mutex
	provenance []string
	calls      int
	catalog_v1connect.UnimplementedCatalogServiceHandler
	inventory_v1connect.UnimplementedInventoryServiceHandler
	inference_v1connect.UnimplementedInferenceServiceHandler
}

func proofValidProvenance(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if (c == '_' || c == '-' || c == '.' || c == ':' || c == '/') && i > 0 {
			continue
		}
		return false
	}
	return true
}

func (g *proofGateway) role() string { return "prose.private." + g.jobID }

func (g *proofGateway) GetCapabilityCatalog(context.Context, *connect.Request[catalog.GetCapabilityCatalogRequest]) (*connect.Response[common.AIGatewayCapabilityCatalog], error) {
	return connect.NewResponse(&common.AIGatewayCapabilityCatalog{
		Providers: []*common.AIGatewayProvider{{Id: "ollama", Locality: "local"}},
		Roles:     []*common.AIGatewayRole{{Id: g.role(), Candidates: []*common.AIGatewayRoleCandidate{{Provider: "ollama", ResourceRole: g.role()}}}},
	}), nil
}

func (g *proofGateway) ListProviderRoles(context.Context, *connect.Request[inv.ListProviderRolesRequest]) (*connect.Response[inv.ListProviderRolesResponse], error) {
	return connect.NewResponse(&inv.ListProviderRolesResponse{
		Roles: []*inv.ProviderRole{{Provider: "ollama", Locality: "local", Role: g.role(), Model: g.model, Status: "available"}},
	}), nil
}

func (g *proofGateway) Run(_ context.Context, q *connect.Request[inference.RunRequest]) (*connect.Response[inference.RunResponse], error) {
	if q.Msg.Role != g.role() || q.Msg.Profile != shared.Profile_PROFILE_LOCAL_ONLY || q.Msg.PrivacyClass != shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL || !proofValidProvenance(q.Msg.GetPrivacyProvenance()) {
		return nil, errors.New("private runtime route mismatch")
	}
	g.mu.Lock()
	g.calls++
	g.provenance = append(g.provenance, q.Msg.GetPrivacyProvenance())
	g.mu.Unlock()
	value := "Please " + q.Msg.Source
	return connect.NewResponse(&inference.RunResponse{Validated: true, ValueJson: proofJSONText(value), Provider: "ollama", Model: g.model}), nil
}

func proofJSONText(text string) string {
	raw, _ := json.Marshal(map[string]string{"text": text})
	return string(raw)
}

func proofDo(t *testing.T, handler http.Handler, method, path, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:43210"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for key, value := range headers {
		if value == "" {
			req.Header.Del(key)
			continue
		}
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func proofObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(body, &out), string(body))
	return out
}

func proofWriteFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestPrivateTrainingIntegrationV5(t *testing.T) {
	t.Run("private training permission provenance freeze validation promotion and recovery [REQ:PS-P0-042]", func(t *testing.T) {
		root := t.TempDir()
		dataRoot := filepath.Join(root, "datasets")
		require.NoError(t, os.MkdirAll(dataRoot, 0700))
		binDir := filepath.Join(root, "bin")
		require.NoError(t, os.MkdirAll(binDir, 0700))
		forgeCalls := filepath.Join(root, "forge-calls.log")
		vrooliCalls := filepath.Join(root, "vrooli-calls.log")
		statePath := filepath.Join(root, "forge-state.json")
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "resource-model-forge"), []byte(proofForgeScript), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "vrooli"), []byte(proofVrooliScript), 0o700))
		t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
		t.Setenv("PROSE_FAKE_FORGE_CALLS", forgeCalls)
		t.Setenv("PROSE_FAKE_FORGE_STATE", statePath)
		t.Setenv("PROSE_FAKE_VROOLI_CALLS", vrooliCalls)
		t.Setenv("MODEL_FORGE_ROOT", root)
		t.Setenv("MODEL_FORGE_DATA_ROOT", dataRoot)
		t.Setenv("PROSE_STUDIO_SERVING", "on")
		t.Setenv("PROSE_STUDIO_TRAINING", "")
		t.Setenv("PROSE_STUDIO_COLLECTION", "")
		require.NoError(t, os.Unsetenv("AI_GATEWAY_URL"))

		jobID := "voice-proof-1"
		role := "prose.private." + jobID
		model := "proof-private:latest"
		gateway := &proofGateway{jobID: jobID, model: model}
		gatewayMux := http.NewServeMux()
		gatewayMux.Handle(catalog_v1connect.NewCatalogServiceHandler(gateway))
		gatewayMux.Handle(inventory_v1connect.NewInventoryServiceHandler(gateway))
		gatewayMux.Handle(inference_v1connect.NewInferenceServiceHandler(gateway))
		gatewayServer := httptest.NewServer(gatewayMux)
		t.Cleanup(gatewayServer.Close)
		t.Setenv("AI_GATEWAY_URL", gatewayServer.URL)

		dbPath := filepath.Join(root, "proof.db")
		db, err := sql.Open("sqlite", dbPath)
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		require.NoError(t, prose.EnsureSchema(db))
		newHandler := func(db *sql.DB) http.Handler {
			service := prose.New(db)
			studio := prose.NewStudio(service)
			srv := server.New(server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)}, Module(studio))
			return srv.Handler()
		}
		handler := newHandler(db)
		readFile := func(path string) string {
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			return string(raw)
		}

		// Installation-owner permission boundary: local owner reaches the
		// training routes, while agents, cross-site and forged auth do not.
		for _, tc := range []struct {
			name    string
			headers map[string]string
		}{
			{"cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}},
			{"agent", map[string]string{"X-Agent-Identity-Token": "agent-token"}},
			{"agent-operation", map[string]string{"X-Agent-Operation-Token": "operation-token"}},
			{"forged authorization", map[string]string{"Authorization": "Bearer forged"}},
		} {
			code, body := proofDo(t, handler, http.MethodPost, "/api/v1/models/corpora", `{"name":"Denied"}`, tc.headers)
			require.Equal(t, http.StatusForbidden, code, tc.name+": "+string(body))
		}

		code, body := proofDo(t, handler, http.MethodPost, "/api/v1/models/corpora", `{"name":"Private set"}`, map[string]string{"If-Match": "0", "Idempotency-Key": "create-set"})
		require.Equal(t, http.StatusOK, code, string(body))
		set := proofObject(t, body)
		setID := set["id"].(string)
		setPath := "/api/v1/models/corpora/" + setID
		revision := 1
		write := func(method, path, payload, key string, want int) []byte {
			t.Helper()
			headers := map[string]string{"If-Match": fmt.Sprint(revision), "Idempotency-Key": key}
			code, body := proofDo(t, handler, method, path, payload, headers)
			require.Equal(t, want, code, method+" "+path+": "+string(body))
			if code == http.StatusOK {
				revision++
			}
			return body
		}

		// Every included sample needs source, author, permitted use and
		// permission evidence. Excluded samples default to unknown rights.
		base := map[string]any{"title": "Train", "text": "The garden gate opens at first light.", "use": "train",
			"authorId": "writer", "rights": "own", "evidence": "My own draft.", "localInference": true, "sourceId": "garden-source-2"}
		for _, field := range []string{"authorId", "evidence", "rights", "localInference"} {
			missing := map[string]any{}
			for k, v := range base {
				missing[k] = v
			}
			delete(missing, field)
			raw, _ := json.Marshal(missing)
			write(http.MethodPost, setPath+"/samples", string(raw), "missing-"+field, http.StatusUnprocessableEntity)
		}
		write(http.MethodPost, setPath+"/samples", `{"title":"Unused","text":"Kept out.","authorId":"writer"}`, "unused", http.StatusOK)
		unusedList := proofObject(t, writeOrGet(t, handler, http.MethodGet, setPath+"/samples?q=Unused"))
		unused := unusedList["items"].([]any)[0].(map[string]any)
		require.Equal(t, "exclude", unused["use"])
		require.Equal(t, "unknown", unused["rights"])

		base["sourceId"] = "garden-source-1"
		rawBase, _ := json.Marshal(base)
		write(http.MethodPost, setPath+"/samples", string(rawBase), "train-1", http.StatusOK)
		trainList := proofObject(t, writeOrGet(t, handler, http.MethodGet, setPath+"/samples?q=garden"))
		trainID := trainList["items"].([]any)[0].(map[string]any)["id"].(string)
		trainSample := proofObject(t, writeOrGet(t, handler, http.MethodGet, setPath+"/samples/"+trainID))
		require.Equal(t, "manual", trainSample["sourceKind"])
		require.NotEmpty(t, trainSample["sourceId"])
		require.Equal(t, "writer", trainSample["authorId"])
		require.Equal(t, "train", trainSample["use"])
		require.Equal(t, "own", trainSample["rights"])
		require.Equal(t, "My own draft.", trainSample["evidence"])
		require.Equal(t, true, trainSample["localInference"])

		write(http.MethodPatch, setPath+"/samples/"+trainID, `{"text":"Changed words."}`, "edit-revokes", http.StatusOK)
		revoked := proofObject(t, writeOrGet(t, handler, http.MethodGet, setPath+"/samples/"+trainID))
		require.Equal(t, "unknown", revoked["rights"])
		require.Equal(t, "exclude", revoked["use"])
		require.Equal(t, false, revoked["localInference"])
		require.Equal(t, "", revoked["evidence"])

		base["sourceId"] = "garden-source-2"
		rawBase, _ = json.Marshal(base)
		write(http.MethodPost, setPath+"/samples", string(rawBase), "train-2", http.StatusOK)
		trainList = proofObject(t, writeOrGet(t, handler, http.MethodGet, setPath+"/samples?q=garden&use=train"))
		var retainedTrainID string
		for _, item := range trainList["items"].([]any) {
			sample := item.(map[string]any)
			if sample["sourceId"] == "garden-source-2" {
				retainedTrainID = sample["id"].(string)
			}
		}
		require.NotEmpty(t, retainedTrainID)
		write(http.MethodPost, setPath+"/samples", `{"title":"Holdout","text":"The stone bridge crosses the river.","use":"holdout","authorId":"writer","rights":"permission","evidence":"Written permission.","localInference":true,"sourceId":"bridge-source"}`, "holdout", http.StatusOK)
		check := proofObject(t, writeOrGet(t, handler, http.MethodPost, setPath+"/check"))
		require.Equal(t, true, check["ready"])

		// Collection requires an exact scoped grant before any browser work.
		beforeCollectionCalls := readFileIfExists(vrooliCalls)
		validCollection := map[string]any{
			"mode": "sharedTab", "sourceKind": "substack", "authorId": "writer", "publication": "letters",
			"origin": "https://letters.substack.com", "from": "2024-01-01", "through": "2026-01-01",
			"deadline": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "limit": 2, "pageLimit": 3,
			"articleUrl": "https://letters.substack.com/p/one", "sharedTab": "12345678-1234-4123-8123-123456789012",
		}
		for key, value := range map[string]any{
			"authorId": "Bad Handle", "origin": "https://letters.substack.com.other.com",
			"sharedTab": "invalid", "sourceKind": "x_post", "deadline": time.Now().Add(-time.Hour).Format(time.RFC3339), "limit": 0,
		} {
			invalid := map[string]any{}
			for k, v := range validCollection {
				invalid[k] = v
			}
			invalid[key] = value
			raw, _ := json.Marshal(invalid)
			write(http.MethodPost, setPath+"/collections", string(raw), "scope-"+key, http.StatusUnprocessableEntity)
		}
		require.Equal(t, beforeCollectionCalls, readFileIfExists(vrooliCalls), "invalid scope must not open a browser")
		rawCollection, _ := json.Marshal(validCollection)
		collectionCode, collectionBody := proofDo(t, handler, http.MethodPost, setPath+"/collections", string(rawCollection), map[string]string{"If-Match": fmt.Sprint(revision), "Idempotency-Key": "collect-1"})
		require.Equal(t, http.StatusOK, collectionCode, string(collectionBody))
		collection := proofObject(t, collectionBody)
		require.NotContains(t, string(collectionBody), validCollection["sharedTab"])
		collectionID := collection["id"].(string)
		var page map[string]any
		require.Eventually(t, func() bool {
			_, body := proofDo(t, handler, http.MethodGet, "/api/v1/models/collections/"+collectionID, "", nil)
			page = proofObject(t, body)
			return page["status"] != "reading"
		}, 3*time.Second, 20*time.Millisecond)
		require.Equal(t, "partial", page["status"])
		require.Equal(t, "writer", page["authorId"])
		require.Equal(t, "letters", page["publication"])
		require.Equal(t, "https://letters.substack.com", page["origin"])
		require.Equal(t, float64(1), page["accepted"])
		require.NotContains(t, string(mustReadJSON(t, page)), validCollection["sharedTab"])
		vrooliLog := readFile(vrooliCalls)
		require.Contains(t, vrooliLog, "browser open")
		require.Contains(t, vrooliLog, "browser observe")
		require.Contains(t, vrooliLog, "browser close")

		// Freezing binds reviewed membership to a verified permission receipt.
		buildBody := write(http.MethodPost, setPath+"/build", "", "build-1", http.StatusOK)
		built := proofObject(t, buildBody)
		manifest := built["manifest"].(string)
		require.NotEmpty(t, manifest)
		datasetDir := filepath.Dir(manifest)
		trainRows := readFile(filepath.Join(datasetDir, "train.jsonl"))
		holdoutRows := readFile(filepath.Join(datasetDir, "heldout.jsonl"))
		require.Contains(t, trainRows, "garden gate opens")
		require.NotContains(t, trainRows, "stone bridge")
		require.Contains(t, holdoutRows, "stone bridge")
		require.NotContains(t, holdoutRows, "garden gate opens")
		permissionPath := filepath.Join(filepath.Dir(datasetDir), "permission.json")
		permission := readFile(permissionPath)
		require.Contains(t, permission, `"confirmed":true`)
		require.Contains(t, permission, `"split":"train"`)
		require.Contains(t, permission, `"split":"holdout"`)
		require.NotContains(t, permission, "My own draft.")
		require.NotContains(t, permission, "Written permission.")
		beforeHash := proofHash(trainRows)
		write(http.MethodPatch, setPath+"/samples/"+retainedTrainID, `{"text":"Changed source."}`, "edit-after-freeze", http.StatusOK)
		require.NotContains(t, string(writeOrGet(t, handler, http.MethodGet, setPath)), "manifest")
		require.Equal(t, beforeHash, proofHash(readFile(filepath.Join(datasetDir, "train.jsonl"))))
		require.FileExists(t, permissionPath)

		// Build an isolated evaluated-job fixture in the same durable store.
		// No trainer is launched; the fake Forge ledger returns a retained
		// adapter and the isolated gateway supplies deterministic canaries.
		planSHA := proofHash("plan-" + jobID)
		casesSHA := proofHash("cases-" + jobID)
		baseSHA := proofHash("base-" + jobID)
		artifactPath := filepath.Join(root, "work", "prose-studio", jobID, "adapter_model.safetensors")
		proofWriteFile(t, artifactPath, "fixture-adapter")
		artifactSHA := proofHash("fixture-adapter")
		cases := []map[string]any{
			{"case_id": "garden", "base_output": "use the front gate.", "candidate_output": "Please use the front gate."},
			{"case_id": "door", "base_output": "close the back door.", "candidate_output": "Please close the back door."},
		}
		metrics := map[string]float64{"pass_rate": 1, "refusal_rate": 0, "p95_latency_ms": 200}
		evaluation := map[string]any{
			"job_id": jobID, "candidate_digest": artifactSHA, "base_digest": baseSHA,
			"case_manifest_sha256": casesSHA, "base_metrics": metrics, "candidate_metrics": metrics,
			"Cases": cases,
		}
		planDir := filepath.Join(root, "work", "prose-studio", jobID)
		planPath := filepath.Join(planDir, "pinned.json")
		planJSON, _ := json.Marshal(map[string]any{
			"job_id": jobID, "plan_sha256": planSHA,
			"evaluation": map[string]string{"case_manifest_sha256": casesSHA},
		})
		proofWriteFile(t, planPath, string(planJSON))
		suiteJSON, _ := json.Marshal(map[string]any{"cases": []map[string]any{
			{"id": "garden", "input": "use the front gate.", "grader": map[string]string{"kind": "rewrite_v1"}},
			{"id": "door", "input": "close the back door.", "grader": map[string]string{"kind": "rewrite_v1"}},
		}})
		proofWriteFile(t, filepath.Join(planDir, "suite.json"), string(suiteJSON))
		stateJSON, _ := json.Marshal(map[string]any{
			"plan_sha": planSHA, "case_manifest_sha": casesSHA, "base_digest": baseSHA,
			"artifact_path": artifactPath, "artifact_sha": artifactSHA, "evaluation": evaluation,
			"gate_pass": true, "job_state": "evaluated", "current_variant": "prior-voice", "prior_variant": "prior-voice",
		})
		proofWriteFile(t, statePath, string(stateJSON))
		_, err = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,?,?)", jobID, manifest, planPath)
		require.NoError(t, err)

		comparison := proofObject(t, writeOrGet(t, handler, http.MethodGet, "/api/v1/models/jobs/"+jobID+"/comparison"))
		require.Equal(t, false, comparison["eligible"])
		comparisonCases := comparison["cases"].([]any)
		require.Len(t, comparisonCases, 2)
		require.NotContains(t, string(mustReadJSON(t, comparison)), `"vote"`)
		candidateByOriginal := map[string]string{
			"use the front gate.":  "Please use the front gate.",
			"close the back door.": "Please close the back door.",
		}
		noPromotion := func() {
			t.Helper()
			code, body := proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/promote", `{"confirmation":"I reviewed this voice and authorize private use"}`, nil)
			require.Equal(t, http.StatusConflict, code, string(body))
		}
		noPromotion()
		require.NotContains(t, readFileIfExists(forgeCalls), "variants promote")
		var voices int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM training_voices").Scan(&voices))
		require.Zero(t, voices)
		code, body = proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/votes", `{"caseId":"unknown","vote":"a","facts":true}`, nil)
		require.Equal(t, http.StatusUnprocessableEntity, code, string(body))

		for i, item := range comparisonCases {
			view := item.(map[string]any)
			original := view["original"].(string)
			vote := "a"
			if strings.TrimSpace(view["a"].(string)) != strings.TrimSpace(candidateByOriginal[original]) {
				vote = "b"
			}
			rawVote, _ := json.Marshal(map[string]any{"caseId": view["id"], "vote": vote, "facts": true})
			code, body := proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/votes", string(rawVote), nil)
			require.Equal(t, http.StatusOK, code, string(body))
			result := proofObject(t, body)
			require.Equal(t, i == len(comparisonCases)-1, result["eligible"], string(body))
		}
		require.Equal(t, true, proofObject(t, writeOrGet(t, handler, http.MethodGet, "/api/v1/models/jobs/"+jobID+"/comparison"))["eligible"])
		for _, confirmation := range []string{`{}`, `{"confirmation":"authorize private use"}`, `{"confirmation":" I reviewed this voice and authorize private use "}`} {
			code, body := proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/promote", confirmation, nil)
			require.Equal(t, http.StatusConflict, code, string(body))
		}

		// Recovery after a post-commit receipt failure: the catalog pointer
		// must be rolled back and no usable voice receipt may remain.
		_, err = db.Exec("CREATE TRIGGER deny_voice BEFORE INSERT ON training_voices BEGIN SELECT RAISE(ABORT,'deny'); END")
		require.NoError(t, err)
		code, body = proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/promote", `{"confirmation":"I reviewed this voice and authorize private use"}`, nil)
		require.Equal(t, http.StatusConflict, code, string(body))
		calls := readFile(forgeCalls)
		require.Contains(t, calls, "variants promote")
		require.Contains(t, calls, "variants rollback")
		require.Equal(t, "prior-voice", proofObject(t, []byte(readFile(statePath)))["current_variant"])
		require.NoError(t, db.QueryRow("SELECT count(*) FROM training_voices").Scan(&voices))
		require.Zero(t, voices)
		_, err = db.Exec("DROP TRIGGER deny_voice")
		require.NoError(t, err)

		code, body = proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/promote", `{"confirmation":"I reviewed this voice and authorize private use"}`, nil)
		require.Equal(t, http.StatusOK, code, string(body))
		voice := proofObject(t, body)
		receipt := voice["receipt"].(string)
		require.Equal(t, jobID, voice["jobId"])
		require.Equal(t, role, voice["role"])
		require.Equal(t, "ollama", voice["provider"])
		require.Equal(t, model, voice["model"])
		require.Equal(t, planSHA, voice["planSha256"])
		require.Equal(t, casesSHA, voice["manifestSha256"])
		require.Equal(t, artifactSHA, voice["adapterSha256"])
		require.Equal(t, float64(2), voice["canaryCases"])
		require.NotEmpty(t, receipt)
		require.Equal(t, jobID, proofObject(t, []byte(readFile(statePath)))["current_variant"])
		gateway.mu.Lock()
		require.GreaterOrEqual(t, gateway.calls, 2)
		for _, provenance := range gateway.provenance {
			require.True(t, proofValidProvenance(provenance))
		}
		gateway.mu.Unlock()

		// Serving recovery: bind on a real draft, survive a server/database
		// restart, detach, rollback, then withdraw permission and verify
		// serving is denied and the binding cleared without touching text.
		code, body = proofDo(t, handler, http.MethodPost, "/api/v1/studio/projects", `{"title":"Proof","pieces":[{"title":"One","text":"Unedited draft."}]}`, map[string]string{"Idempotency-Key": "project-1"})
		require.Equal(t, http.StatusOK, code, string(body))
		project := proofObject(t, body)
		pieceID := project["pieces"].([]any)[0].(map[string]any)["id"].(string)
		piecePath := "/api/v1/models/drafts/" + pieceID + "/voice"
		attach, _ := json.Marshal(map[string]string{"jobId": jobID, "receipt": receipt})
		code, body = proofDo(t, handler, http.MethodPut, piecePath, string(attach), map[string]string{"Idempotency-Key": "attach-1"})
		require.Equal(t, http.StatusOK, code, string(body))
		require.Equal(t, jobID, proofObject(t, body)["jobId"])
		require.Equal(t, "Unedited draft.", proofDraftText(t, db, pieceID))

		require.NoError(t, db.Close())
		restarted, err := sql.Open("sqlite", dbPath)
		require.NoError(t, err)
		restarted.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = restarted.Close() })
		handler = newHandler(restarted)

		code, body = proofDo(t, handler, http.MethodGet, piecePath, "", nil)
		require.Equal(t, http.StatusOK, code, string(body))
		require.Equal(t, jobID, proofObject(t, body)["jobId"])
		require.Equal(t, receipt, proofObject(t, body)["receipt"])
		code, body = proofDo(t, handler, http.MethodDelete, piecePath, "", map[string]string{"Idempotency-Key": "detach-1"})
		require.Equal(t, http.StatusOK, code, string(body))
		require.Equal(t, "Unedited draft.", proofDraftText(t, restarted, pieceID))
		code, body = proofDo(t, handler, http.MethodGet, piecePath, "", nil)
		require.Equal(t, http.StatusOK, code, string(body))
		require.Nil(t, proofObject(t, body)["jobId"])
		code, body = proofDo(t, handler, http.MethodPost, piecePath+"/rollback", "", map[string]string{"Idempotency-Key": "rollback-1"})
		require.Equal(t, http.StatusOK, code, string(body))
		require.Equal(t, jobID, proofObject(t, body)["jobId"])
		require.Equal(t, "Unedited draft.", proofDraftText(t, restarted, pieceID))

		// Withdrawal revokes the frozen permission, quarantines its receipt,
		// detaches the active voice and denies further promotion.
		withdrawBody := write(http.MethodPost, setPath+"/samples/"+retainedTrainID+"/withdraw", "", "withdraw-1", http.StatusOK)
		require.NotEmpty(t, withdrawBody)
		require.FileExists(t, permissionPath+".withdrawn")
		require.NoFileExists(t, permissionPath)
		var revokedSnapshot int
		require.NoError(t, restarted.QueryRow("SELECT revoked FROM training_snapshots WHERE manifest=?", manifest).Scan(&revokedSnapshot))
		require.Equal(t, 1, revokedSnapshot)
		code, body = proofDo(t, handler, http.MethodGet, piecePath, "", nil)
		require.Equal(t, http.StatusOK, code, string(body))
		require.Nil(t, proofObject(t, body)["jobId"])
		require.Equal(t, "Unedited draft.", proofDraftText(t, restarted, pieceID))
		code, body = proofDo(t, handler, http.MethodPost, "/api/v1/models/jobs/"+jobID+"/promote", `{"confirmation":"I reviewed this voice and authorize private use"}`, nil)
		require.Equal(t, http.StatusConflict, code, string(body))
		require.Contains(t, string(body), "withdrawn")
		code, body = proofDo(t, handler, http.MethodPost, piecePath+"/rollback", "", map[string]string{"Idempotency-Key": "rollback-after-withdraw"})
		require.Equal(t, http.StatusConflict, code, string(body))
		require.Equal(t, "Unedited draft.", proofDraftText(t, restarted, pieceID))
	})
}

func proofHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%x", sum)
}

func mustReadJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

func readFileIfExists(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func writeOrGet(t *testing.T, handler http.Handler, method, path string) []byte {
	t.Helper()
	code, body := proofDo(t, handler, method, path, "", nil)
	require.Equal(t, http.StatusOK, code, method+" "+path+": "+string(body))
	return body
}

func proofDraftText(t *testing.T, db *sql.DB, pieceID string) string {
	t.Helper()
	var text string
	require.NoError(t, db.QueryRow("SELECT text FROM desk_pieces WHERE owner='local' AND id=?", pieceID).Scan(&text))
	return text
}
