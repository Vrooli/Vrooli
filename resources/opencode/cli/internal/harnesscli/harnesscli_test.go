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
	return &Handlers{Stdout: stdout, Stderr: stderr, GetEnv: func(key string) string {
		if key == harnesscontract.MeasurementConfigEnv {
			return filepath.Join(os.TempDir(), "vrooli-test-missing-measurements.json")
		}
		return ""
	}, Now: func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }}, stdout, stderr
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

func TestAuditReportsOneVerdictAndSkipsMissingStore(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(configPath, []byte(`{"default_agent":"build","model":"opencode-go/deepseek-v4.1-flash"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Audit([]string{
		"--config", configPath, "--skip-projection",
		"--db", filepath.Join(dir, "missing.db"),
		"--json",
	}); err != nil {
		t.Fatal(err)
	}
	var report AuditReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Pass {
		t.Fatalf("audit = %+v", report)
	}
	if report.ControlCoverage != report.ControlTotal {
		t.Fatalf("control coverage = %d/%d", report.ControlCoverage, report.ControlTotal)
	}
	if report.TransportCoverage != report.TransportTotal-1 {
		t.Fatalf("transport coverage = %d/%d", report.TransportCoverage, report.TransportTotal)
	}
	if !strings.Contains(strings.Join(report.Unsupported, ","), "set_sampling") {
		t.Fatalf("unsupported = %v", report.Unsupported)
	}
	for _, section := range report.Sections {
		if section.Name == "measurement" && !section.Skipped {
			t.Fatalf("missing store should be skipped: %+v", section)
		}
	}
}

func TestAuditIncludesReconciliationWhenPricesProvided(t *testing.T) {
	dbPath := writeSessionFixture(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(configPath, []byte(`{"default_agent":"build","model":"opencode-go/deepseek-v4.1-flash"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pricesPath := filepath.Join(dir, "prices.json")
	if err := os.WriteFile(pricesPath, []byte(`{"schema_version":"1","currency":"USD","models":{"p/m":{"input_per_million":0,"output_per_million":10000}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Audit([]string{
		"--config", configPath, "--db", dbPath, "--prices", pricesPath, "--skip-projection",
		"--since", "1d", "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var report AuditReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Pass {
		t.Fatalf("audit = %+v", report)
	}
	for _, section := range report.Sections {
		if section.Name == "reconciliation" && (section.Skipped || !section.Pass) {
			t.Fatalf("reconciliation = %+v", section)
		}
	}
}

func TestAuditFailsOnPatchTopology(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "opencode.json")
	content := `{"default_agent":"local","agent":{"local":{"prompt":"be an agent"}}}`
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Audit([]string{
		"--config", configPath, "--skip-projection",
		"--db", filepath.Join(dir, "missing.db"),
		"--json",
	}); err == nil {
		t.Fatal("audit must fail on a patch agent")
	}
	if !strings.Contains(stdout.String(), `"pass": false`) {
		t.Fatalf("audit output = %s", stdout.String())
	}
}

func TestEvaluateCombinesAdmissionAndLiveSample(t *testing.T) {
	path := writeSessionFixture(t)
	h, stdout, _ := testHandlers()
	if err := h.Evaluate([]string{
		"--role", "chat.local", "--capabilities", "chat", "--model", "p/m",
		"--db", path, "--since", "1d", "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var evaluation harnesscontract.ModelEvaluation
	if err := json.Unmarshal(stdout.Bytes(), &evaluation); err != nil {
		t.Fatal(err)
	}
	if !evaluation.Admitted || !evaluation.Measured || evaluation.Turns != 1 || !evaluation.Pass {
		t.Fatalf("evaluation = %+v", evaluation)
	}
}

func TestMeasureWritesEvidenceAndEvaluateReadsItOffline(t *testing.T) {
	dbPath := writeSessionFixture(t)
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "measurements.json")
	h, stdout, _ := testHandlers()
	if err := h.Measure([]string{
		"--db", dbPath, "--since", "1d", "--write", "--measurements", evidencePath,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "wrote measurement evidence") {
		t.Fatalf("measure output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Evaluate([]string{
		"--role", "chat.local", "--capabilities", "chat", "--model", "p/m",
		"--measurements", evidencePath, "--offline", "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var evaluation harnesscontract.ModelEvaluation
	if err := json.Unmarshal(stdout.Bytes(), &evaluation); err != nil {
		t.Fatal(err)
	}
	if !evaluation.Admitted || !evaluation.Measured || evaluation.Turns != 1 || !evaluation.Pass {
		t.Fatalf("evaluation = %+v", evaluation)
	}
}

func TestConformanceReadsMeasurementRegression(t *testing.T) {
	dir := t.TempDir()
	measurementsPath := filepath.Join(dir, "measurements.json")
	evidence := harnesscontract.MeasurementEvidence{
		SchemaVersion: harnesscontract.SchemaVersion,
		Harness:       "opencode",
		GeneratedAt:   time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
		Models: map[string]harnesscontract.ModelMeasurement{
			"ollama/m": {Model: "ollama/m", Turns: 100, Judged: true, Pass: false, EmptyCompletionRate: 0.3},
		},
	}
	if err := harnesscontract.WriteMeasurementEvidence(measurementsPath, evidence); err != nil {
		t.Fatal(err)
	}
	contract, err := harnesscontract.Load("")
	if err != nil {
		t.Fatal(err)
	}
	probes := map[string]harnesscontract.ProbeResult{}
	for _, id := range contract.RequiredProbes() {
		probes[id] = harnesscontract.ProbeResult{Pass: true}
	}
	probeEvidence := harnesscontract.Evidence{SchemaVersion: harnesscontract.SchemaVersion, Models: map[string]harnesscontract.ModelEvidence{
		"m": {
			Harness: "opencode", SuiteVersion: contract.ProbeSuite.Version,
			Digest: "sha256:m", ObservedAt: time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC), Probes: probes,
		},
	}}
	evidencePath := filepath.Join(dir, "evidence.json")
	encodedEvidence, _ := json.Marshal(probeEvidence)
	if err := os.WriteFile(evidencePath, encodedEvidence, 0o600); err != nil {
		t.Fatal(err)
	}
	identityPath := filepath.Join(dir, "identity.json")
	if err := os.WriteFile(identityPath, []byte(`{"models":{"m":{"runtime_identity":{"digest":"sha256:m"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "opencode.json")
	profile, ok := contract.AgentProfile("local-compact")
	if !ok {
		t.Fatal("local-compact profile missing")
	}
	tools := map[string]any{}
	for name, enabled := range profile.Tools {
		tools[name] = enabled
	}
	config := map[string]any{
		"model":         "ollama/m",
		"default_agent": "local",
		"agent": map[string]any{"local": map[string]any{
			"description": profile.Description,
			"mode":        profile.Mode,
			"prompt":      profile.Prompt,
			"steps":       float64(profile.Steps),
			"tools":       tools,
		}},
		"provider": map[string]any{"ollama": map[string]any{"models": map[string]any{"m": map[string]any{}}}},
	}
	encodedConfig, _ := json.Marshal(config)
	if err := os.WriteFile(configPath, encodedConfig, 0o600); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Conformance([]string{"--config", configPath, "--evidence", evidencePath, "--identity-policy", identityPath, "--measurements", measurementsPath, "--json"}); err != nil {
		t.Fatal(err)
	}
	var verdict harnesscontract.ConformanceVerdict
	if err := json.Unmarshal(stdout.Bytes(), &verdict); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, finding := range verdict.Findings {
		if finding.Code == "measured_regression" {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings = %+v", verdict.Findings)
	}
}

func TestEvaluateTreatsHostedModelsAsProviderGated(t *testing.T) {
	h, stdout, _ := testHandlers()
	if err := h.Evaluate([]string{
		"--role", "code.default", "--model", "opencode-go/deepseek-v4.1-flash",
		"--db", filepath.Join(t.TempDir(), "missing.db"), "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var evaluation harnesscontract.ModelEvaluation
	if err := json.Unmarshal(stdout.Bytes(), &evaluation); err != nil {
		t.Fatal(err)
	}
	if !evaluation.Admitted || evaluation.Measured {
		t.Fatalf("hosted evaluation = %+v", evaluation)
	}
}

func TestEvaluateCheckFailsWithoutEvidence(t *testing.T) {
	h, _, _ := testHandlers()
	err := h.Evaluate([]string{
		"--role", "code.local", "--model", "unmeasured:8b",
		"--db", filepath.Join(t.TempDir(), "missing.db"), "--check",
	})
	if err == nil {
		t.Fatal("an unmeasured tool model must fail --check")
	}
}

func TestCoverageComparesContractWithOpenAPI(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "opencode")
	body := `#!/bin/sh
printf '%s\n' '{"paths":{"/api/session/{sessionID}/prompt":{"post":{}},"/api/session/{sessionID}/mystery":{"post":{}},"/api/session/{sessionID}/form":{"post":{}},"/api/session":{"get":{}}}}'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Coverage([]string{"--opencode", script, "--json"}); err != nil {
		t.Fatal(err)
	}
	var coverage harnesscontract.TransportCoverage
	if err := json.Unmarshal(stdout.Bytes(), &coverage); err != nil {
		t.Fatal(err)
	}
	if coverage.Modeled == 0 || len(coverage.Missing) == 0 {
		t.Fatalf("coverage = %+v", coverage)
	}
	found := false
	for _, operation := range coverage.Unmodeled {
		if operation.Path == "/api/session/{sessionID}/mystery" {
			found = true
		}
	}
	if !found || coverage.UnmodeledReadOnly == 0 {
		t.Fatalf("unmodeled = %+v read_only=%d", coverage.Unmodeled, coverage.UnmodeledReadOnly)
	}
	if len(coverage.Excluded) != 1 || coverage.Excluded[0].Path != "/api/session/{sessionID}/form" {
		t.Fatalf("excluded = %+v", coverage.Excluded)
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

func TestApplyDryRunAndExecute(t *testing.T) {
	h, stdout, _ := testHandlers()
	if err := h.Apply([]string{
		"--operation", "message", "--state", "running", "--session", "ses_1",
		"--text", "hello", "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var dry ApplyResult
	if err := json.Unmarshal(stdout.Bytes(), &dry); err != nil {
		t.Fatal(err)
	}
	if dry.Executed || !strings.Contains(strings.Join(dry.Plan.Command, " "), "/prompt") {
		t.Fatalf("dry run = %+v", dry)
	}

	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	script := filepath.Join(dir, "opencode")
	scriptBody := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ARGS_FILE\"\nprintf '{\"ok\":true}\\n'\n"
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGS_FILE", argsPath)
	stdout.Reset()
	if err := h.Apply([]string{
		"--operation", "interrupt", "--state", "running", "--session", "ses_1",
		"--execute", "--opencode", script, "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var executed ApplyResult
	if err := json.Unmarshal(stdout.Bytes(), &executed); err != nil {
		t.Fatal(err)
	}
	if !executed.Executed || !strings.Contains(executed.Output, "ok") {
		t.Fatalf("executed = %+v", executed)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "/api/session/ses_1/interrupt") {
		t.Fatalf("transport args = %s", args)
	}
}

func TestApplySubmitCreatesSessionAndPrompts(t *testing.T) {
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	script := filepath.Join(dir, "opencode")
	body := `#!/bin/sh
printf '%s\n' "$@" >> "$ARGS_FILE"
case "$3" in
  */prompt) printf '%s\n' '{"ok":true}' ;;
  *) printf '%s\n' '{"data":{"id":"ses_new"}}' ;;
esac
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGS_FILE", argsPath)

	h, stdout, _ := testHandlers()
	if err := h.Apply([]string{
		"--operation", "submit", "--text", "go", "--execute",
		"--opencode", script, "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var result ApplyResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Create == nil || result.SessionID != "ses_new" || !result.Executed {
		t.Fatalf("submit result = %+v", result)
	}
	if result.Plan.Path != "/api/session/ses_new/prompt" {
		t.Fatalf("prompt path = %q", result.Plan.Path)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "/api/session\n") || !strings.Contains(string(args), "/api/session/ses_new/prompt") {
		t.Fatalf("transport args = %s", args)
	}
}

func TestApplySubmitDryRunShowsCreateThenPrompt(t *testing.T) {
	h, stdout, _ := testHandlers()
	if err := h.Apply([]string{"--operation", "submit", "--text", "go"}); err != nil {
		t.Fatal(err)
	}
	output := stdout.String()
	if !strings.Contains(output, "create:") || !strings.Contains(output, "then:") || !strings.Contains(output, "ses_pending") {
		t.Fatalf("dry-run output = %s", output)
	}
}

func TestApplyCreatesAndStartsChildSession(t *testing.T) {
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	script := filepath.Join(dir, "opencode")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$ARGS_FILE\"\nprintf '%s\\n' '{\"data\":{\"id\":\"ses_child\"}}'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGS_FILE", argsPath)
	h, stdout, _ := testHandlers()
	if err := h.Apply([]string{
		"--operation", "spawn_subagent", "--state", "running", "--session", "ses_parent",
		"--capabilities", "tools", "--text", "do the task",
		"--execute", "--opencode", script, "--json",
	}); err != nil {
		t.Fatal(err)
	}
	var result ApplyResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.SessionID != "ses_child" {
		t.Fatalf("session id = %q", result.SessionID)
	}
	if result.FollowUp == nil || result.FollowUp.Plan.Path != "/api/session/ses_child/prompt" {
		t.Fatalf("follow-up = %+v", result.FollowUp)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(args), "POST") != 2 || !strings.Contains(string(args), "/api/session/ses_child/prompt") {
		t.Fatalf("transport args = %s", args)
	}
}

func TestWaitSessionsAndMessages(t *testing.T) {
	dir := t.TempDir()
	waitScript := filepath.Join(dir, "wait-opencode")
	waitBody := `#!/bin/sh
printf '%s\n' '{"data":{"time":{"busy":0,"idle":1}}}'
`
	if err := os.WriteFile(waitScript, []byte(waitBody), 0o755); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Wait([]string{"--session", "ses_1", "--opencode", waitScript}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "is idle") {
		t.Fatalf("wait output = %s", stdout.String())
	}

	sessionsScript := filepath.Join(dir, "sessions-opencode")
	sessionsBody := `#!/bin/sh
printf '%s\n' '{"data":[{"id":"ses_1","agent":"build","model":{"id":"m","providerID":"p"},"outcome":"succeeded","cost":0.5,"title":"Work"}]}'
`
	if err := os.WriteFile(sessionsScript, []byte(sessionsBody), 0o755); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := h.Sessions([]string{"--opencode", sessionsScript, "--limit", "1"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "ses_1") || !strings.Contains(stdout.String(), "p/m") {
		t.Fatalf("sessions output = %s", stdout.String())
	}

	messagesScript := filepath.Join(dir, "messages-opencode")
	messagesBody := `#!/bin/sh
printf '%s\n' '{"data":[{"type":"user","text":"hello","time":{"created":1}},{"type":"assistant","agent":"build","model":{"id":"m","providerID":"p"},"finish":"tool-calls","cost":0.1,"content":[{"type":"text","text":"working"},{"type":"tool","name":"read","state":{"status":"completed"}}]},{"type":"idle","outcome":"succeeded","time":{"created":2}}]}'
`
	if err := os.WriteFile(messagesScript, []byte(messagesBody), 0o755); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := h.Messages([]string{"--session", "ses_1", "--opencode", messagesScript}); err != nil {
		t.Fatal(err)
	}
	output := stdout.String()
	for _, want := range []string{"user: hello", "assistant", "tool read completed", "idle outcome=succeeded"} {
		if !strings.Contains(output, want) {
			t.Fatalf("messages output %q does not contain %q", output, want)
		}
	}
}

func TestPermissionsListsPendingRequests(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "opencode")
	body := "#!/bin/sh\nprintf '%s\\n' '{\"data\":[{\"id\":\"per_1\",\"action\":\"shell\",\"resources\":[\"ls\"],\"message\":\"allow?\"}]}'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Permissions([]string{"--session", "ses_1", "--opencode", script}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "per_1") || !strings.Contains(stdout.String(), "shell") {
		t.Fatalf("permissions output = %s", stdout.String())
	}
	stdout.Reset()
	if err := h.Permissions([]string{"--session", "ses_1", "--opencode", script, "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"id":"per_1"`) {
		t.Fatalf("json output = %s", stdout.String())
	}
}

func TestApplyRefusesUnsupportedAndBlockedControls(t *testing.T) {
	h, _, _ := testHandlers()
	if err := h.Apply([]string{"--operation", "message", "--session", "ses_1", "--text", "hi"}); err == nil {
		t.Fatal("message from the initial queued state must be blocked")
	}
	if err := h.Apply([]string{"--operation", "set_sampling", "--state", "running"}); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("set_sampling error = %v", err)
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
	stdout.Reset()
	if err := h.Admit([]string{"--role", "code.default", "--model", "opencode-go/deepseek-v4.1-flash", "--evidence", filepath.Join(dir, "missing.json"), "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"admitted": true`) || !strings.Contains(stdout.String(), "provider contract") {
		t.Fatalf("hosted model should be provider-gated: %s", stdout.String())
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
	path := writeSessionFixture(t)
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

func TestReconcileComparesMeasuredCostToCatalog(t *testing.T) {
	path := writeSessionFixture(t)
	dir := t.TempDir()
	pricesPath := filepath.Join(dir, "prices.json")
	prices := `{"schema_version":"1","currency":"USD","models":{"p/m":{"input_per_million":0,"output_per_million":10000}}}`
	if err := os.WriteFile(pricesPath, []byte(prices), 0o600); err != nil {
		t.Fatal(err)
	}
	h, stdout, _ := testHandlers()
	if err := h.Reconcile([]string{"--prices", pricesPath, "--db", path, "--since", "1d", "--check", "--json"}); err != nil {
		t.Fatal(err)
	}
	var report harnesscontract.Reconciliation
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Pass || report.Priced != 1 {
		t.Fatalf("reconciliation = %+v", report)
	}
	if report.QuotedCost < 0.499 || report.QuotedCost > 0.501 {
		t.Fatalf("quoted cost = %f", report.QuotedCost)
	}
}

func writeSessionFixture(t *testing.T) string {
	t.Helper()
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
	return path
}
