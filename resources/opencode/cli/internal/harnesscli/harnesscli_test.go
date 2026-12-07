package harnesscli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"

	_ "modernc.org/sqlite"
)

func testHandlers() (*Handlers, *bytes.Buffer, *bytes.Buffer) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	return &Handlers{Stdout: stdout, Stderr: stderr, GetEnv: func(string) string { return "" }, Now: func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }}, stdout, stderr
}

func TestValidateAndTrace(t *testing.T) {
	h, stdout, _ := testHandlers()
	if err := h.Validate([]string{"--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"valid": true`) {
		t.Fatalf("validate output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Trace([]string{"--machine", "run", "--events", "start,tool_call,tool_result,finish"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "completed") {
		t.Fatalf("trace output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Trace([]string{"--machine", "run", "--events", "start,teleport"}); err == nil {
		t.Fatal("invalid trace should fail")
	}
	stdout.Reset()
	if err := h.Show([]string{"observed_values", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"finish_reason"`) || !strings.Contains(stdout.String(), `"compaction_status"`) {
		t.Fatalf("observed values output = %s", stdout.String())
	}
}

func TestControlAndPlan(t *testing.T) {
	h, stdout, _ := testHandlers()
	if err := h.Control([]string{"--operation", "submit", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"to": "running"`) {
		t.Fatalf("control output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Control([]string{"--operation", "compact", "--state", "running"}); err == nil {
		t.Fatal("compact without tools must be blocked")
	}
	stdout.Reset()
	if err := h.Plan([]string{"--operations", "submit,message,interrupt", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"valid": true`) || !strings.Contains(stdout.String(), `"run": "cancelled"`) {
		t.Fatalf("plan output = %s", stdout.String())
	}
	if err := h.Plan([]string{"--operations", "submit,compact"}); err == nil {
		t.Fatal("plan with a blocked step must fail")
	}
}

func TestClassifyAndQuote(t *testing.T) {
	h, stdout, _ := testHandlers()
	if err := h.Classify([]string{"--error", "permission denied: /etc/shadow", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"category": "permission_denied"`) {
		t.Fatalf("classify output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Classify([]string{"--error-type", "compaction.failed", "--error", "summary reached the output token limit", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"category": "compaction_failed"`) {
		t.Fatalf("structured classify output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Quote([]string{"--context", "20000", "--system", "8000", "--messages", "9000", "--tools", "10", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"needs_compaction": true`) {
		t.Fatalf("quote output = %s", stdout.String())
	}
}

func TestAdmitReadsEvidence(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	contract, _ := harnesscontract.Load("")
	probes := map[string]harnesscontract.ProbeResult{}
	for _, id := range contract.RequiredProbes() {
		probes[id] = harnesscontract.ProbeResult{Pass: true}
	}
	evidence := &harnesscontract.Evidence{SchemaVersion: harnesscontract.SchemaVersion, Models: map[string]harnesscontract.ModelEvidence{}}
	evidence.Record(contract.ProbeSuite.Version, "gemma:12b", harnesscontract.ModelEvidence{Harness: "opencode", ObservedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), Probes: probes})
	data, _ := json.Marshal(evidence)
	if err := os.WriteFile(evidencePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Admit([]string{"--role", "code.local", "--model", "gemma:12b", "--evidence", evidencePath, "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"admitted": true`) {
		t.Fatalf("admit output = %s", stdout.String())
	}
	if err := h.Admit([]string{"--role", "code.local", "--model", "unmeasured:8b", "--evidence", evidencePath}); err == nil {
		t.Fatal("unmeasured model should not be admitted")
	}
}

func TestConformanceRejectsPatchAndUnmeasuredModel(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "opencode.json")
	config := map[string]any{
		"default_agent": "local",
		"model":         "ollama/granite:8b",
		"agent":         map[string]any{"local": map[string]any{"prompt": "be an agent"}},
	}
	data, _ := json.Marshal(config)
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	err := h.Conformance([]string{"--config", configPath, "--evidence", filepath.Join(dir, "missing.json"), "--json"})
	if err == nil {
		t.Fatal("conformance should fail")
	}
	if !strings.Contains(stdout.String(), "patch_agent") {
		t.Fatalf("conformance output = %s", stdout.String())
	}
}

func TestSummarizeJSONL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "observations.jsonl")
	lines := `{"error":"permission denied: /etc/shadow"}
{"http_status":429}
{"empty":true}
{"error":"Tool result missing"}
`
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Summarize([]string{"--input", path, "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"permission_denied"`) {
		t.Fatalf("summarize output = %s", stdout.String())
	}
}

func TestParseWindow(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	got, err := parseWindow("7d", now)
	if err != nil || !got.Equal(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("7d = %s err=%v", got, err)
	}
	if _, err := parseWindow("not-a-date", now); err == nil {
		t.Fatal("invalid window should fail")
	}
	if zero, err := parseWindow("", now); err != nil || !zero.IsZero() {
		t.Fatalf("empty window = %s err=%v", zero, err)
	}
}

func TestMeasureReadsSessionDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, agent text, model text, cost real,
  tokens_input integer, tokens_output integer, tokens_reasoning integer, tokens_cache_read integer,
  tokens_cache_write integer, time_created integer, time_updated integer);
CREATE TABLE session_message (id text PRIMARY KEY, session_id text, type text, seq integer,
  time_created integer, time_updated integer, data text);`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	payload := fmt.Sprintf(`{"time":{"created":%d},"agent":"build","model":{"id":"m","providerID":"p"},"finish":"stop","cost":0.5,"tokens":{"input":100,"output":50,"cache":{"read":900}},"content":[{"type":"text","text":"done"}]}`, now.Add(-time.Hour).UnixMilli())
	if _, err := db.Exec(`INSERT INTO session_message VALUES (?,?,?,?,?,?,?)`, "msg", "ses", "assistant", 1, now.UnixMilli(), now.UnixMilli(), payload); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	h, stdout, _ := testHandlers()
	if err := h.Measure([]string{"--db", path, "--since", "1d", "--json"}); err != nil {
		t.Fatal(err)
	}
	output := stdout.String()
	for _, want := range []string{`"turns": 1`, `"model": "p/m"`, `"cache_read_share": 0.9`} {
		if !strings.Contains(output, want) {
			t.Fatalf("measure output %s does not contain %s", output, want)
		}
	}
}
