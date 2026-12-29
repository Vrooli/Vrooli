package models

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRolesAreGovernedGatewayRoles(t *testing.T) {
	t.Setenv("AI_GATEWAY_URL", "")
	mux := http.NewServeMux()
	Register(mux)
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/api/v1/models/roles", nil))
	if r.Code != http.StatusOK {
		t.Fatalf("status %d: %s", r.Code, r.Body)
	}
	var got struct {
		Roles []writingRole `json:"roles"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"write.default", "write.human", "write.diverse", "write.cadence"}
	if len(got.Roles) != len(want) {
		t.Fatalf("unexpected roles %v", got.Roles)
	}
	for i, role := range got.Roles {
		if role.ID != want[i] {
			t.Fatalf("role[%d]=%q", i, role.ID)
		}
	}
}

func TestDatasetActionsUseForgeOwnerAndClosedArguments(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "dataset.json")
	if err := os.WriteFile(manifest, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_DATA_ROOT", root)
	var got []string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		got = append([]string(nil), args...)
		return []byte(`{"status":"pass"}`), nil
	}
	h := datasetAction(run, "verify")
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"file":"`+manifest+`"}`)))
	if r.Code != http.StatusOK {
		t.Fatalf("status %d: %s", r.Code, r.Body)
	}
	want := []string{"datasets", "verify", "--file", manifest, "--json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args %#v, want %#v", got, want)
	}
}

func TestDatasetRejectsRelativePath(t *testing.T) {
	t.Setenv("MODEL_FORGE_DATA_ROOT", t.TempDir())
	called := false
	h := datasetAction(func(context.Context, ...string) ([]byte, error) { called = true; return nil, nil }, "inspect")
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"file":"../../dataset.json"}`)))
	if r.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%t", r.Code, called)
	}
}

func TestDatasetRejectsExistingFileOutsideForgeDatasetRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "dataset.json")
	if err := os.WriteFile(outside, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := safeManifestPath(outside, root); ok {
		t.Fatal("accepted manifest outside configured Forge dataset root")
	}
}

func TestTrainingRequiresReviewedExplicitConfirmation(t *testing.T) {
	var got []string
	digest := strings.Repeat("a", 64)
	h := runTraining(func(_ context.Context, args ...string) ([]byte, error) {
		got = append([]string(nil), args...)
		return []byte(`{"job_id":"job-1","plan_sha256":"` + digest + `"}`), nil
	})
	bad := httptest.NewRecorder()
	h.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"jobId":"job-1","dryRun":false}`)))
	if bad.Code != http.StatusBadRequest || len(got) != 0 {
		t.Fatalf("status=%d args=%v", bad.Code, got)
	}
	preview := httptest.NewRecorder()
	h.ServeHTTP(preview, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"jobId":"job-1","dryRun":true}`)))
	if preview.Code != http.StatusOK || !reflect.DeepEqual(got, []string{"jobs", "run", "--id", "job-1", "--json", "--dry-run"}) {
		t.Fatalf("preview status=%d args=%v", preview.Code, got)
	}
	for _, check := range []struct {
		sha  string
		want int
	}{{"", 400}, {strings.Repeat("b", 64), 409}} {
		got = nil
		refused := httptest.NewRecorder()
		h.ServeHTTP(refused, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"jobId":"job-1","planSha256":"`+check.sha+`","confirmation":"I reviewed the plan and authorize training"}`)))
		if refused.Code != check.want || strings.Contains(strings.Join(got, " "), "--defer") {
			t.Fatalf("stale approval: status=%d args=%v", refused.Code, got)
		}
	}
	confirmed := httptest.NewRecorder()
	h.ServeHTTP(confirmed, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"jobId":"job-1","planSha256":"`+digest+`","runEstimate":"23m","allowReclaim":true,"confirmation":"I reviewed the plan and authorize training"}`)))
	if confirmed.Code != http.StatusOK || !reflect.DeepEqual(got, []string{"jobs", "run", "--id", "job-1", "--json", "--defer", "--run-estimate", "23m", "--verify-digests"}) {
		t.Fatalf("submit status=%d args=%v", confirmed.Code, got)
	}
}

func TestBuildCorpusWithForge(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_FORGE_TEST") != "1" {
		t.Skip("opt-in Forge integration")
	}
	root := t.TempDir()
	if parent := os.Getenv("PROSE_STUDIO_PILOT_DIR"); parent != "" {
		if !filepath.IsAbs(parent) {
			t.Fatal("use an absolute pilot directory")
		}
		var err error
		root, err = os.MkdirTemp(parent, "studio-pilot-")
		if err != nil {
			t.Fatal(err)
		}
		t.Log("retaining isolated Forge pilot", root)
	}
	t.Setenv("MODEL_FORGE_DATA_ROOT", filepath.Join(root, "datasets"))
	samples := []string{}
	for i := 0; i < 50; i++ {
		samples = append(samples, fmt.Sprintf("The garden contains %d distinct varieties of herbs. We planted them beside the kitchen.", i))
	}
	var long strings.Builder
	for i := 0; i < 125; i++ {
		fmt.Fprintf(&long, "Garden bed %d has room for a different combination of herbs. ", i)
	}
	samples = append(samples, "Planting begins. "+long.String()+"Harvest is complete.")
	body, _ := json.Marshal(corpusRequest{ID: "synthetic-garden", Samples: samples, Reviewed: true})
	w := httptest.NewRecorder()
	buildCorpus(newForgeRunner()).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
	if w.Code != 201 || len(datasets()) != 1 {
		t.Fatalf("%d %.500s", w.Code, w.Body.String())
	}

	var built struct{ File string }
	if err := json.Unmarshal(w.Body.Bytes(), &built); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, split := range []string{"train", "heldout"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(built.File), split+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		first, last := strings.Contains(string(data), "Planting begins"), strings.Contains(string(data), "Harvest is complete")
		if first != last {
			t.Fatalf("incomplete long document in %s", split)
		}
		if first {
			found++
		}
	}
	if found != 1 {
		t.Fatal("long sample must occur in exactly one split")
	}
	if os.Getenv("PROSE_STUDIO_PLAN_TEST") != "1" {
		return
	}
	t.Setenv("MODEL_FORGE_DATA_ROOT", "")
	baseRoot := forgeRoot()
	for _, name := range []string{"models", "toolchain"} {
		if err := os.Symlink(filepath.Join(baseRoot, name), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MODEL_FORGE_ROOT", root)
	t.Setenv("MODEL_FORGE_DATA_ROOT", filepath.Dir(filepath.Dir(filepath.Dir(built.File))))
	bases := writingBases()
	if len(bases) == 0 {
		t.Fatal("missing reviewed host base")
	}
	body, _ = json.Marshal(trainingInput{File: built.File, Base: bases[0].ID, Recipe: os.Getenv("PROSE_STUDIO_FORGE_RECIPE")})
	w = httptest.NewRecorder()
	prepareTraining(newForgeRunner()).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
	if w.Code != 201 {
		t.Fatalf("plan: %d %.500s", w.Code, w.Body.String())
	}
	var job struct {
		JobID, Recipe, Base string
		Capacity            peaks
		Tokenization        json.RawMessage
	}
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	forge := newForgeRunner()
	preview, e := forge(t.Context(), "jobs", "run", "--id", job.JobID, "--dry-run", "--json")
	if e != nil {
		t.Fatal(e)
	}
	var plan struct {
		Digest      string `json:"plan_sha256"`
		Invocations []struct{ Args []string }
	}
	if json.Unmarshal(preview, &plan) != nil || !planDigest.MatchString(plan.Digest) {
		t.Fatal("missing plan digest")
	}
	pin, err := loadEvaluationPlan(job.JobID, filepath.Join(root, "work", "prose-studio", job.JobID, "pinned.json"))
	if err != nil || pin.SHA != plan.Digest || pin.Recipe.ID != job.Recipe {
		t.Fatalf("evaluation plan mismatch: %v", err)
	}
	t.Log("evaluation memory bytes", pin.Capacity.RAM, pin.Capacity.VRAM)
	t.Log("job", job.JobID, "dry run plan sha256", plan.Digest)
	t.Logf("recipe %s, base %s, capacity %+v, tokenization %s", job.Recipe, job.Base, job.Capacity, job.Tokenization)
	if os.Getenv("PROSE_STUDIO_FORGE_RECIPE") == "qlora-sft" {
		quantized := false
		for _, step := range plan.Invocations {
			kind := slices.Index(step.Args, "--recipe")
			bits := slices.Index(step.Args, "--quantization-bits")
			if kind >= 0 && kind+1 < len(step.Args) && step.Args[kind+1] == "qlora_sft" && bits >= 0 && bits+1 < len(step.Args) && step.Args[bits+1] == "4" {
				quantized = true
			}
		}
		if job.Recipe != "qlora-sft" || !quantized {
			t.Fatal("missing quantized training invocation")
		}
	}
	// Exercise the embedded evaluator's real Forge ledger lookup without
	// loading any weights. It must reject an untrained job.
	data, err := exec.CommandContext(t.Context(), filepath.Join(root, "toolchain", "venv", "bin", "python"), "-E", "-P", "-c", evaluator, root, job.JobID).CombinedOutput()
	if err == nil || !strings.Contains(string(data), "ValueError: unverified export") {
		t.Fatalf("expected unverified export: %v %.500s", err, data)
	}
	if os.Getenv("PROSE_STUDIO_ADMISSION_TEST") != "1" {
		return
	}
	data, e = forge(t.Context(), "jobs", "admit-check", "--id", job.JobID, "--run-estimate", "5m", "--json")
	if e != nil {
		t.Fatal(e)
	}
	var admission struct {
		VRAM     int64 `json:"vram_bytes"`
		Decision struct {
			Run    bool
			Hold   string
			Reason string
		}
	}
	if e = json.Unmarshal(data, &admission); e != nil {
		t.Fatal(e)
	}
	t.Logf("requested VRAM %d, admission %+v", admission.VRAM, admission.Decision)
	if os.Getenv("PROSE_STUDIO_SYNTHETIC_TRAIN") != "1" {
		return
	}
	if !admission.Decision.Run {
		t.Skip("capacity admission held, no reclaim permitted")
	}
	if _, e = forge(t.Context(), "jobs", "run", "--id", job.JobID, "--admit", "--verify-digests", "--timeout", "90s", "--json"); e != nil {
		t.Fatal(e)
	}
	record, err := (trainingStore{forge: forge}).status(t.Context(), job.JobID)
	if err != nil || record.SHA != plan.Digest || record.State != "exported" {
		t.Fatalf("expected export matching the admitted plan, found %q (%v)", record.State, err)
	}
	for _, file := range record.Result.Artifact.Files {
		if filepath.Base(file.Path) == "adapter_model.safetensors" && (storedVoice{PrivateVoice{Adapter: file.SHA256}, file.Path}).matchesArtifact() {
			t.Log("synthetic adapter trained under admission, verified sha256", file.SHA256)
			return
		}
	}
	t.Fatal("missing or invalid adapter export")

}

func TestTrainingRequiresStudioCorpusAndPermission(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_DATA_ROOT", root)
	dir := filepath.Join(root, "prose-example-1", "dataset")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "dataset.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	runner := func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		if args[0] != "datasets" || args[1] != "verify" {
			t.Fatalf("unexpected operation: %v", args)
		}
		return []byte("{}"), nil
	}
	for _, in := range []trainingInput{{File: "/outside/dataset.json", Base: "test"}, {File: file, Base: "../other"}} {
		body, _ := json.Marshal(in)
		w := httptest.NewRecorder()
		prepareTraining(runner).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
		if w.Code != 400 || calls != 0 {
			t.Fatalf("unsafe plan accepted: %d %d", w.Code, calls)
		}
	}
	if _, err := createTrainingJob(t.Context(), runner, file, writingBase{}, ""); err == nil || !strings.Contains(err.Error(), "permission") || calls != 1 {
		t.Fatalf("missing permission: %v calls=%d", err, calls)
	}
}

func TestPassagesPreserveLongDocumentsAndGroups(t *testing.T) {
	text := strings.Repeat("自然な声で書く。", 155) + "最後"
	parts := passages(text)
	if len(parts) < 2 || strings.Join(parts, "") != text {
		t.Fatal("lost text")
	}
	for _, part := range parts {
		if len(part) > passageBytes || !utf8.ValidString(part) {
			t.Fatal("invalid passage")
		}
	}
	root := t.TempDir()
	_, err := stageSamples(root, corpusRequest{ID: "example", Samples: []string{text, text, "Different document."}, Reviewed: true})
	if err != nil {
		t.Fatal(err)
	}
	groups, err := os.ReadDir(filepath.Join(root, "samples"))
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups=%d err=%v", len(groups), err)
	}
	for _, group := range groups {
		files, err := os.ReadDir(filepath.Join(root, "samples", group.Name()))
		if err != nil || (len(files) != 1 && len(files) != 2*len(parts)) {
			t.Fatalf("split one document across groups: %v", err)
		}
	}
}

func TestSensitiveSpanAcrossBoundaryRejectedBeforeBuild(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_DATA_ROOT", root)
	sample := strings.Repeat("x ", passageBytes/2-2) + "name@example.org"
	body, _ := json.Marshal(corpusRequest{ID: "synthetic", Samples: []string{sample, "second"}, Reviewed: true})
	w := httptest.NewRecorder()
	buildCorpus(func(_ context.Context, args ...string) ([]byte, error) {
		if args[1] != "scan" {
			t.Fatal("sensitive data reached dataset build")
		}
		data, err := os.ReadFile(args[len(args)-1])
		if err != nil || !strings.Contains(string(data), "name@example.org") {
			t.Fatal("did not scan intact document")
		}
		return []byte(`{"findings":[{"kind":"email"}]}`), nil
	}).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
	entries, err := os.ReadDir(root)
	if w.Code != 422 || len(entries) != 0 || err != nil || strings.Contains(w.Body.String(), "example.org") {
		t.Fatalf("status=%d residue=%d err=%v", w.Code, len(entries), err)
	}
}

func TestRejectRepeatedCorpusDocumentsBeforeForge(t *testing.T) {
	body, _ := json.Marshal(corpusRequest{ID: "test", Reviewed: true, Samples: []string{"First\nSecond", " First\r\nSecond\n"}})
	w := httptest.NewRecorder()
	buildCorpus(nil).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "duplicate") {
		t.Fatalf("unexpected response %d %s", w.Code, w.Body.String())
	}
}
