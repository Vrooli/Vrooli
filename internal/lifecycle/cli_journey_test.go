package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	testkit "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/scenario"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// Run with LIFECYCLE_JOURNEY_CLI=/absolute/path/to/source-built-vrooli
// go test ./internal/lifecycle -run '^TestLifecycleCLIJourney$' -count=1 -v.
// A fresh runtime home, checkout and variant isolate each sample. The CLI under
// test must remain pinned even if the developer edits source during the run.
func TestLifecycleCLIJourney(t *testing.T) {
	cli := os.Getenv("LIFECYCLE_JOURNEY_CLI")
	if cli == "" {
		t.Skip("supply a source-built CLI with LIFECYCLE_JOURNEY_CLI")
	}
	root, home := filepath.Join(t.TempDir(), "work space"), t.TempDir()
	name := "journey-fixture"
	target := fmt.Sprintf("%s@probe%x", name, time.Now().UnixNano())
	launched := make(chan string, 8)
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		launched <- r.URL.Query().Get("op")
		if r.URL.Query().Get("delay") == "true" {
			time.Sleep(1500 * time.Millisecond)
		}
	}))
	defer gate.Close()
	marker := filepath.Join(home, "slow")
	env := journeyEnvironment(t, root, home, name, marker, gate.URL)
	// Start the real supervisor as a child so its lifetime is bounded by this test.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	supervisor := exec.CommandContext(ctx, cli, "runtime", "supervisor", "run")
	supervisor.Env = env
	supervisor.Dir = root
	if err := supervisor.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = supervisor.Wait() }()
	run := func(label, action string) *cliv1.ScenarioStartOperation {
		cmd := exec.Command(cli, "scenario", action, target, "--json")
		cmd.Env = env
		cmd.Dir = root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		output := filepath.Join(root, "scenarios", name, "api", "mock-api")
		before, _ := os.Stat(output)
		start := time.Now()
		out, err := cmd.Output()
		wall := time.Since(start)
		sample := map[string]any{"journey": label, "elapsed_us": wall.Microseconds(), "started": start.UTC(), "polls": 0}
		if after, err := os.Stat(output); err == nil {
			sample["component_builds"] = 0
			if before == nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
				sample["component_builds"] = 1
			}
		}
		if state := cmd.ProcessState; state != nil {
			sample["cpu_us"] = (state.UserTime() + state.SystemTime()).Microseconds()
			sample["exit"] = state.ExitCode()
		}
		defer func() { data, _ := json.Marshal(sample); t.Logf("sample %s", data) }()
		if err != nil {
			t.Errorf("%s: %v %s %s", label, err, out, stderr.String())
			return nil
		}
		op := readJourneyResult(t, label, action, out, sample)
		if op == nil && (action == "start" || action == "restart" || action == "wait") {
			t.Errorf("%s missing durable operation", label)
		}
		if op != nil {
			sample["operation_started"] = op.StartedAt
			sample["operation_finished"] = op.FinishedAt
			if op.Status != "succeeded" || op.Verdict != "healthy" {
				t.Errorf("%s: %s/%s", label, op.Status, op.Verdict)
			}
			sample["id"] = op.OperationId
			sample["steps"] = op.Steps
			for _, step := range op.Steps {
				evidence := step.Evidence
				if expected := evidence["expected_build_identity"]; expected != "" && evidence["served_build_identity"] != expected {
					t.Errorf("%s served unexpected build", label)
				}
			}
		}
		return op
	}
	defer run("cleanup", "stop")
	cold := run("cold", "start")
	if t.Failed() {
		return
	}
	if len(launched) != 1 {
		t.Fatal("cold start must launch once")
	}
	if id := <-launched; id == "" || id != cold.GetOperationId() {
		t.Fatal("cold launch operation mismatch")
	}
	for range 3 {
		run("status", "status")
		run("reuse", "start")
	}
	done := make(chan *cliv1.ScenarioStartOperation, 2)
	for range 2 {
		go func() { done <- run("concurrent", "start") }()
	}
	first, second := <-done, <-done
	// CLI installation may serialize the contenders before they reach the
	// mutation lock. Two disjoint operations are legitimate in that case.
	if first != nil && second != nil && first.OperationId != second.OperationId {
		started, err1 := time.Parse(time.RFC3339Nano, first.StartedAt)
		ended, err2 := time.Parse(time.RFC3339Nano, second.FinishedAt)
		next, err3 := time.Parse(time.RFC3339Nano, second.StartedAt)
		doneAt, err4 := time.Parse(time.RFC3339Nano, first.FinishedAt)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || started.Before(ended) && next.Before(doneAt) {
			t.Error("concurrent operations must coalesce or serialize")
		}
	}
	if len(launched) != 0 {
		t.Fatal("healthy start launched another process")
	}
	restarted := run("restart", "restart")
	if restarted == nil {
		t.Fatal("restart returned no operation")
	}
	if len(launched) != 1 {
		t.Fatal("warm restart must launch once")
	}
	if id := <-launched; id == "" || id != restarted.GetOperationId() || id == cold.GetOperationId() {
		t.Fatal("warm restart operation mismatch")
	}
	testkit.WriteFile(t, marker, "slow")
	finished := make(chan *cliv1.ScenarioStartOperation, 1)
	go func() { finished <- run("slow", "restart") }()
	select {
	case id := <-launched:
		// The CLI processes above can reach the lock at different times. Here
		// the callback proves that the original request is still in flight.
		// Historical CLIs lack restart attachment, so that additional assertion
		// runs outside the paired timing profile.
		var follower chan *cliv1.ScenarioStartOperation
		if os.Getenv("LIFECYCLE_JOURNEY_BASELINE_CONFIG") != "1" {
			follower = make(chan *cliv1.ScenarioStartOperation, 1)
			go func() { follower <- run("attached_restart", "restart") }()
		}
		observed := run("wait", "wait")
		owner := <-finished
		if follower != nil {
			if joined := <-follower; joined.GetOperationId() != id || len(launched) != 0 {
				t.Errorf("restart launched %q but follower observed %q", id, joined.GetOperationId())
			}
		}
		if id == "" || owner.GetOperationId() != id || observed.GetOperationId() != id {
			t.Errorf("launch=%q owner=%q waiter=%q", id, owner.GetOperationId(), observed.GetOperationId())
		}
	case <-finished:
		t.Error("slow restart returned before fixture launched")
	}
}

func journeyEnvironment(t *testing.T, root, home, name, marker, gateURL string) []string {
	t.Helper()
	manifest := lifecycleFixtureManifest(name)
	manifest.Lifecycle.Health.StartupGracePeriod = 10000
	manifest.CLI = &scenario.CLIConfig{
		Enabled: true, Command: name,
		Adapter:     scenario.CLIAdapterConfig{Kind: "go_module", ModuleDir: "cli"},
		SourceBuild: &scenario.CLISourceBuildConfig{Kind: "go_module"},
		Invoke:      scenario.CLIInvokeConfig{Kind: "installed_command", Command: name},
		Freshness:   &scenario.CLIFreshnessCheck{Inputs: []string{"cli/**", ".vrooli/service.json"}},
	}
	writeLifecycleFixtureManifest(t, root, manifest)
	base := filepath.Join(root, "scenarios", name)
	dir := filepath.Join(base, "cli")

	testkit.WriteFile(t, filepath.Join(base, "api", "probe.go"), fmt.Sprintf(`package main
import ("os"; "net/http"; "time"; "strconv")
func init(){
 _,err:=os.Stat(%q)
 client:=http.Client{Timeout:4*time.Second}
 r,err:=client.Get(%q+"?op="+os.Getenv("VROOLI_START_OPERATION_ID")+"&delay="+strconv.FormatBool(err==nil))
 if err!=nil{panic(err)}
 r.Body.Close()
}
`, marker, gateURL))
	testkit.WriteFile(t, filepath.Join(dir, "main.go"), "package main\nfunc main(){}\n")
	testkit.WriteFile(t, filepath.Join(dir, "go.mod"), "module fixturecli\n\ngo 1.25.0\n")
	for _, dir := range []string{"templates", "resources", "packages/cli-core", "cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"go.mod", ".vrooli/repo-contract.json"} {
		data, err := os.ReadFile(filepath.Join(testkit.ProjectRoot(t), f))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, f), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, pkg := range []string{"cli-core", "repo-contract-go", "envkit-go"} {
		if err := os.CopyFS(filepath.Join(root, "packages", pkg), os.DirFS(filepath.Join(testkit.ProjectRoot(t), "packages", pkg))); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{
		"VROOLI_LOCAL_REFRESH=off",
		"PATH=" + filepath.Join(home, ".vrooli", "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + home, "USERPROFILE=" + home, "APPDATA=" + filepath.Join(home, "Roaming"), "LOCALAPPDATA=" + filepath.Join(home, "Local"),
		"VROOLI_ROOT=" + root, "VROOLI_HOME=" + filepath.Join(home, ".vrooli"), "VROOLI_SOURCE_ROOT=" + root,
	}
	if rootDir := os.Getenv("SystemRoot"); rootDir != "" {
		env = append(env, "SystemRoot="+rootDir)
	}
	for _, key := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		v, err := exec.Command("go", "env", key).Output()
		if err != nil {
			t.Fatal(err)
		}
		env = append(env, key+"="+strings.TrimSpace(string(v)))
	}
	// Paired runs need the same compiler settings on both revisions.
	// Old builds fail when the user config is absent or CGO sees spaces.
	if os.Getenv("LIFECYCLE_JOURNEY_BASELINE_CONFIG") == "1" {
		env = append(env, "CGO_ENABLED=0")
		config := exec.Command("go", "env", "GOENV")
		config.Env = env
		config.Dir = root
		dest, err := config.Output()
		if err != nil {
			t.Fatal(err)
		}
		path := strings.TrimSpace(string(dest))
		if rel, err := filepath.Rel(home, path); err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("Go config outside fixture home: %s", path)
		}
		testkit.WriteFile(t, path, "CGO_ENABLED=0\n")
	}
	return env
}

func readJourneyResult(t *testing.T, label, action string, out []byte, sample map[string]any) *cliv1.ScenarioStartOperation {
	t.Helper()
	var op *cliv1.ScenarioStartOperation
	switch action {
	case "status":
		var result cliv1.ScenarioStatusSingle
		if err := protojson.Unmarshal(out, &result); err != nil || !result.Success || result.GetScenario().GetStatus() != "running" || result.GetScenario().GetHealthStatus().GetStringValue() != "healthy" {
			t.Errorf("status: %v %s", err, out)
		}
	case "wait":
		var result cliv1.ScenarioWaitResponse
		if err := protojson.Unmarshal(out, &result); err != nil || !result.Success || result.Source != "attached" || result.Verdict != "healthy" {
			t.Errorf("wait: %v %s", err, out)
		}
		op = result.Operation
	default:
		var result cliv1.ScenarioLifecycleResponse
		if err := protojson.Unmarshal(out, &result); err != nil || !result.Success || len(result.Scenarios) != 1 {
			t.Errorf("%s: %v %s", label, err, out)
			return nil
		}
		item := result.Scenarios[0]
		sample["status"] = item.Status
		if action == "stop" {
			if item.Status != "stopped" {
				t.Errorf("stop: %s", out)
			}
			return nil
		}
		if item.Health != "healthy" && item.Verdict != "healthy" {
			t.Errorf("%s: %s", label, out)
		}
		op = item.Operation
	}

	return op
}
