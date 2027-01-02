package ingest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestIngestGitCommitMessages(t *testing.T) {
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	runGitTest(t, dir, "config", "user.name", "Test Author")
	runGitTest(t, dir, "config", "user.email", "test@example.invalid")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", "main.go")
	runGitTest(t, dir, "commit", "-q", "-m", "Add main entrypoint", "-m", "Boots the service.")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", "README.md")
	runGitTest(t, dir, "commit", "-q", "-m", "Document the project")

	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{Kind: "git", Path: dir, Mode: "commit_message"})
	report, err := Run(context.Background(), spec, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Rows != 2 {
		t.Fatalf("rows = %d, want 2: %+v", report.Rows, report)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("read rows = %d", len(rows))
	}
	foundBody := false
	for _, row := range rows {
		if row["source"] != "git" || row["task_family"] != "git_commit" {
			t.Fatalf("unexpected row identity: %+v", row)
		}
		response, _ := row["response"].(string)
		if strings.Contains(response, "Boots the service.") {
			foundBody = true
		}
		if group, _ := row["group"].(string); !strings.HasPrefix(group, "git-repo:") {
			t.Fatalf("git group = %q", group)
		}
	}
	if !foundBody {
		t.Fatal("commit body was not preserved in the response")
	}
}

func TestIngestAgentManagerTranscript(t *testing.T) {
	dataDir := t.TempDir()
	runDir := filepath.Join(dataDir, "runs", "run-1")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{"run_id":"run-1","runner_type":"claude-code","started_at":"2026-12-04T00:00:00Z","working_dir":"/workspace","session_id":"session-1"}`
	if err := os.WriteFile(filepath.Join(runDir, "meta.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	transcript := strings.Join([]string{
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"Fix the failing test."}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"ignore"},{"type":"text","text":"I will inspect the failure."}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"command ok"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"The test now passes."}]}}`,
		`{"type":"result","subtype":"success","result":"The test now passes."}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(runDir, "transcript.ndjson"), []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{Kind: "agent_manager", Path: dataDir})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Rows != 1 {
		t.Fatalf("rows = %d, want 1", report.Rows)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	messages, ok := rows[0]["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %#v", rows[0]["messages"])
	}
	first, _ := messages[0].(map[string]any)
	second, _ := messages[1].(map[string]any)
	if first["role"] != "user" || !strings.Contains(first["content"].(string), "Fix the failing test") {
		t.Fatalf("first message = %#v", first)
	}
	if second["role"] != "assistant" || !strings.Contains(second["content"].(string), "now passes") {
		t.Fatalf("second message = %#v", second)
	}
	if group, _ := rows[0]["group"].(string); group != "agent-run:run-1" {
		t.Fatalf("group = %q", group)
	}
}

func TestIngestTextGroupsByDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "one.md"), []byte("# One\n\nAlpha."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b", "two.md"), []byte("# Two\n\nBeta."), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{Kind: "text", Path: root})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Rows != 2 {
		t.Fatalf("rows = %d, want 2", report.Rows)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]bool{}
	for _, row := range rows {
		groups[row["group"].(string)] = true
		if text, _ := row["text"].(string); text == "" {
			t.Fatalf("empty text row: %+v", row)
		}
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %v, want two distinct directory groups", groups)
	}
}

func TestIngestCommandAdapter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	output := filepath.Join(t.TempDir(), "out")
	work := t.TempDir()
	spec := testIngestSpec(t, output, Source{
		Kind: "command", Path: work,
		Command: []string{"/bin/sh", "-c", `printf '%s\n' '{"id":"c1","text":"hello from a command"}'`},
	})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["id"] != "c1" || rows[0]["text"] != "hello from a command" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestIngestAgentManagerEventsAdapter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	dataDir := t.TempDir()
	runDir := filepath.Join(dataDir, "runs", "run-events-1")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "meta.json"), []byte(`{"run_id":"run-events-1","runner_type":"claude-code","started_at":"2026-12-04T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	exporter := filepath.Join(dataDir, "fake-events")
	script := `#!/bin/sh
cat <<'JSON'
{"events":[
  {"sequence":"1","eventType":"message","message":{"role":"user","content":"Fix the failing test.","source":"operator"}},
  {"sequence":"2","eventType":"message","message":{"role":"assistant","content":"I fixed the fixture."}},
  {"sequence":"3","eventType":"message","message":{"role":"user","content":"tool output","source":"tool_output"}},
  {"sequence":"4","eventType":"message","message":{"role":"assistant","content":"duplicate evidence","evidenceOnly":true}}
]}
JSON
`
	if err := os.WriteFile(exporter, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{
		Kind: "agent_manager_events", Path: dataDir, Command: []string{exporter, "{run_id}"},
	})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	messages := rows[0]["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("messages = %#v", messages)
	}
	first := messages[0].(map[string]any)
	second := messages[1].(map[string]any)
	if first["role"] != "user" || !strings.Contains(first["content"].(string), "Fix the failing") {
		t.Fatalf("first = %#v", first)
	}
	if second["role"] != "assistant" || !strings.Contains(second["content"].(string), "fixed the fixture") {
		t.Fatalf("second = %#v", second)
	}
}

func TestParseEventMessages(t *testing.T) {
	body := []byte(`{"events":[{"sequence":"1","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"user","content":"Fix the failing test.","source":"operator"}},{"sequence":"2","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"assistant","content":"I fixed the fixture."}},{"sequence":"3","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"user","content":"<codex_internal_context source=\"goal\">continue</codex_internal_context>"}}]}`)
	messages, _ := parseEventMessages(body)
	if len(messages) != 2 || messages[0].Role != "user" || messages[1].Role != "assistant" {
		t.Fatalf("messages = %+v", messages)
	}
}

func TestIngestAgentManagerEventsExplicitRunIDs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	dir := t.TempDir()
	exporter := filepath.Join(dir, "fake-events")
	script := `#!/bin/sh
cat <<'JSON'
{"events":[
  {"event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"user","content":"Explain the failure."}},
  {"event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"assistant","content":"The probe timed out."}}
]}
JSON
`
	if err := os.WriteFile(exporter, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{
		Kind: "agent_manager_events", Path: dir, RunIDs: []string{"run-without-state"},
		Command: []string{exporter},
	})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["group"] != "agent-run:run-without-state" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestIngestAgentManagerEventsPaginatesAndResumes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	dataDir := t.TempDir()
	runDir := filepath.Join(dataDir, "runs", "run-pages")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "meta.json"), []byte(`{"run_id":"run-pages","runner_type":"claude-code","started_at":"2026-12-04T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	exporter := filepath.Join(dataDir, "fake-pages")
	script := `#!/bin/sh
after=0
while [ $# -gt 0 ]; do
  case "$1" in
    --after-sequence) after="$2"; shift 2 ;;
    *) shift ;;
  esac
done
if [ "$after" -lt 2 ]; then
  cat <<'JSON'
{"events":[
 {"sequence":"1","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"user","content":"question one"}},
 {"sequence":"2","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"assistant","content":"answer one"}}
]}
JSON
elif [ "$after" -lt 4 ]; then
  cat <<'JSON'
{"events":[
 {"sequence":"3","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"user","content":"question two"}},
 {"sequence":"4","event_type":"RUN_EVENT_TYPE_MESSAGE","message":{"role":"assistant","content":"answer two"}}
]}
JSON
else
  echo '{"events":[]}'
fi
`
	if err := os.WriteFile(exporter, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{
		Kind: "agent_manager_events", Path: dataDir, RunIDs: []string{"run-pages"},
		Command: []string{exporter, "--json", "--limit", "2"},
	})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Rows != 2 {
		t.Fatalf("rows = %d, want 2", report.Rows)
	}
	source := report.Sources[0]
	if source.Pages != 3 || source.Events != 4 || source.LastSequence != 4 {
		t.Fatalf("source stats = %+v", source)
	}
	cursorBody, err := os.ReadFile(filepath.Join(output, "events-cursor.json"))
	if err != nil {
		t.Fatalf("cursor file: %v", err)
	}
	if !strings.Contains(string(cursorBody), `"run-pages": 4`) {
		t.Fatalf("cursor = %s", cursorBody)
	}

	resumedOut := filepath.Join(t.TempDir(), "resumed")
	if err := os.MkdirAll(resumedOut, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resumedOut, "events-cursor.json"), []byte(`{"schema":"model-variant-events-cursor/v1","runs":{"run-pages":2}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	resumed := testIngestSpec(t, resumedOut, Source{
		Kind: "agent_manager_events", Path: dataDir, RunIDs: []string{"run-pages"},
		Command: []string{exporter, "--json", "--limit", "2"}, Resume: true,
	})
	resumedReport, err := Run(context.Background(), resumed, time.Now().UTC())
	if err != nil {
		t.Fatalf("resumed Run: %v", err)
	}
	if resumedReport.Rows != 1 {
		t.Fatalf("resumed rows = %d, want 1", resumedReport.Rows)
	}
	if resumedReport.Sources[0].LastSequence != 4 {
		t.Fatalf("resumed stats = %+v", resumedReport.Sources[0])
	}
}

func TestMergeRowsKeepsExistingCanonicalSet(t *testing.T) {
	existing := []Row{{"id": "a", "text": "same"}}
	incoming := []Row{
		{"id": "a", "text": "same"},
		{"id": "a", "text": "different content"},
		{"id": "b", "text": "new"},
	}
	merged, added, duplicates, err := mergeRows(existing, incoming)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 3 || added != 2 || duplicates != 1 {
		t.Fatalf("merged=%d added=%d duplicates=%d", len(merged), added, duplicates)
	}
	ids := map[string]bool{}
	for _, row := range merged {
		id := rowID(row)
		if ids[id] {
			t.Fatalf("duplicate canonical id %q", id)
		}
		ids[id] = true
	}
	if !strings.HasPrefix(rowID(merged[2]), "a-") && !strings.HasPrefix(rowID(merged[1]), "a-") {
		t.Fatalf("colliding id was not suffixed: %+v", merged)
	}
}

func TestIngestRerunIsByteStable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	work := t.TempDir()
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{
		Kind: "command", Path: work,
		Command: []string{"/bin/sh", "-c", `printf '%s\n' '{"id":"same","prompt":"q","response":"a","metadata":{"n":1}}'`},
	})
	spec.AllowEmpty = true
	first, err := Run(context.Background(), spec, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	firstBytes, err := os.ReadFile(first.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Run(context.Background(), spec, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	secondBytes, err := os.ReadFile(second.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstBytes) != string(secondBytes) {
		t.Fatalf("rows changed across an identical rerun:\nfirst:  %s\nsecond: %s", firstBytes, secondBytes)
	}
	if second.RowsAdded != 0 || second.RowsRetained != 1 {
		t.Fatalf("second report = %+v", second)
	}
}

func TestApplyGroupDottedField(t *testing.T) {
	row := Row{"id": "x", "metadata": map[string]any{"repo": "r1"}}
	applyGroup(row, Source{GroupFields: []string{"metadata.repo"}})
	if row["group"] != "metadata.repo=r1" {
		t.Fatalf("group = %v", row["group"])
	}
}

func TestIngestPromptManagerSkills(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file fixture is Unix-only")
	}
	root := t.TempDir()
	skillDir := filepath.Join(root, "skills", "one")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# One\n\nOperator-authored skill."), 0o600); err != nil {
		t.Fatal(err)
	}
	listPath := filepath.Join(root, "skills.json")
	list := fmt.Sprintf(`[
  {"id":"one","name":"One","description":"file skill","folder":"core","tags":["style"],"contentPath":%q},
  {"id":"two","name":"Two","description":"inline skill","folder":"local","tags":["writing"],"content":"inline skill content"},
  {"id":"draft","name":"Draft","draft":true,"content":"draft content"},
  {"id":"outside","name":"Outside","contentPath":"/etc/passwd"}
]`, filepath.Join(skillDir, "SKILL.md"))
	if err := os.WriteFile(listPath, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "out")
	spec := testIngestSpec(t, output, Source{
		Kind: "prompt_manager", Path: root, Command: []string{"/bin/cat", listPath},
	})
	report, err := Run(context.Background(), spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Rows != 2 {
		t.Fatalf("rows = %d, want 2", report.Rows)
	}
	rows, err := ReadRows(report.RowsPath)
	if err != nil {
		t.Fatal(err)
	}
	textByID := map[string]string{}
	for _, row := range rows {
		textByID[row["id"].(string)] = row["text"].(string)
	}
	if !strings.Contains(textByID["prompt-manager:one"], "Operator-authored skill") {
		t.Fatalf("file skill text = %q", textByID["prompt-manager:one"])
	}
	if textByID["prompt-manager:two"] != "inline skill content" {
		t.Fatalf("inline skill text = %q", textByID["prompt-manager:two"])
	}

	output2 := filepath.Join(t.TempDir(), "out")
	drafts := testIngestSpec(t, output2, Source{
		Kind: "prompt_manager", Path: root, Command: []string{"/bin/cat", listPath}, IncludeDrafts: true,
	})
	draftReport, err := Run(context.Background(), drafts, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if draftReport.Rows != 3 {
		t.Fatalf("draft rows = %d, want 3", draftReport.Rows)
	}

	output3 := filepath.Join(t.TempDir(), "out")
	filtered := testIngestSpec(t, output3, Source{
		Kind: "prompt_manager", Path: root, Command: []string{"/bin/cat", listPath},
		Folders: []string{"local"}, GroupFields: []string{"metadata.folder"},
	})
	filteredReport, err := Run(context.Background(), filtered, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if filteredReport.Rows != 1 {
		t.Fatalf("filtered rows = %d, want 1", filteredReport.Rows)
	}
	filteredRows, _ := ReadRows(filteredReport.RowsPath)
	if filteredRows[0]["group"] != "metadata.folder=local" {
		t.Fatalf("group = %v", filteredRows[0]["group"])
	}
}

func TestIngestRejectsUnknownKind(t *testing.T) {
	spec := testIngestSpec(t, filepath.Join(t.TempDir(), "out"), Source{Kind: "database", Path: t.TempDir()})
	if err := validateSpec(spec); err == nil {
		t.Fatal("unknown source kind was accepted")
	}
}

func testIngestSpec(t *testing.T, output string, sources ...Source) Spec {
	t.Helper()
	return Spec{
		Schema: SpecSchema, ID: "demo-ingest", Revision: strings.Repeat("a", 40),
		Source: "operator-owned traces", License: "Apache-2.0",
		Rights: modelvariant.RightsPin{
			Ref: "/tmp/ingest-rights.json", SHA256: strings.Repeat("b", 64), License: "Apache-2.0",
			Classification: "unrestricted", Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
		},
		OutputDir: output, Sources: sources,
		Provenance: modelvariant.Provenance{
			SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04",
		},
	}
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test Author",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test Author",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}
