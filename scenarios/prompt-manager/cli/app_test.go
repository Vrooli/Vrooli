package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func TestNewApp_APIPortEnvVars_DoNotIncludeGenericAPIPort(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}

	portEnvVars := app.core.APIBaseOptions().PortEnvVars
	if len(portEnvVars) == 0 {
		t.Fatal("expected APIPortEnvVars to be configured")
	}
	if portEnvVars[0] != "PROMPT_MANAGER_API_PORT" {
		t.Fatalf("first APIPortEnvVar = %q, want %q", portEnvVars[0], "PROMPT_MANAGER_API_PORT")
	}
	for _, key := range portEnvVars {
		if key == "API_PORT" {
			t.Fatalf("unexpected generic API_PORT in APIPortEnvVars: %v", portEnvVars)
		}
	}
}

func TestNewAppUsesInstallerDeclaredFreshnessInputs(t *testing.T) {
	manifestBytes, err := os.ReadFile(filepath.Join("..", ".vrooli", "service.json"))
	if err != nil {
		t.Fatalf("read service manifest: %v", err)
	}
	var manifest struct {
		CLI struct {
			Freshness struct {
				Inputs []string `json:"inputs"`
			} `json:"freshness"`
		} `json:"cli"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode service manifest: %v", err)
	}
	for _, input := range manifest.CLI.Freshness.Inputs {
		if input == "api/**" {
			t.Fatal("CLI installer declaration still fingerprints the whole API module")
		}
	}

	scenarioRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	modulePath, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	installerSpec := cliutil.CanonicalScenarioGoModuleFreshnessSpec(scenarioRoot, modulePath, appName, manifest.CLI.Freshness.Inputs)
	if !strings.Contains(strings.Join(installerSpec.Inputs, ","), "api/") {
		t.Fatalf("installer import closure omitted local API inputs: %v", installerSpec.Inputs)
	}
	if strings.Contains(strings.Join(installerSpec.Inputs, ","), "api/**") {
		t.Fatalf("installer import closure retained broad API input: %v", installerSpec.Inputs)
	}

	previousBakedInputs := cliapp.BakedFreshnessInputs
	cliapp.BakedFreshnessInputs = strings.Join(installerSpec.Inputs, ",")
	t.Cleanup(func() { cliapp.BakedFreshnessInputs = previousBakedInputs })
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}
	want := strings.Join(installerSpec.Inputs, ",")
	got := app.core.StaleChecker.FreshnessInputs
	if strings.Join(got, ",") != want {
		t.Fatalf("runtime freshness inputs = %v, want installer inputs %v", got, installerSpec.Inputs)
	}
}

func TestSkillHelpDoesNotRequireAPI(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error = %v", err)
	}

	output := captureStdout(t, func() {
		if err := app.Run([]string{"skill", "--help"}); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	})
	if !strings.Contains(output, "prompt-manager skill <subcommand> [args]") {
		t.Fatalf("expected skill help output, got %q", output)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}
	os.Stdout = w
	defer func() {
		os.Stdout = old
	}()

	done := make(chan string, 1)
	go func() {
		var builder strings.Builder
		_, _ = io.Copy(&builder, r)
		done <- builder.String()
	}()

	fn()
	_ = w.Close()
	return <-done
}

// A research skill read survives an unreachable API even when the operator
// overrides the API base, the usual way to point at a down or moved server.
func TestResearchReadFallsBackWithAGlobalAPIBaseOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_RESEARCH_HOME", home)
	skill := filepath.Join(home, "topics", "ux", "skills", "decide", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: decide\ndescription: d\n---\nfrom the file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	runErr := app.Run([]string{"--api-base", "http://127.0.0.1:9", "skill", "read", "research/ux/decide"})
	w.Close()
	os.Stdout = stdout
	out, _ := io.ReadAll(r)
	if runErr != nil || string(out) != "from the file\n" {
		t.Fatalf("out=%q err=%v", out, runErr)
	}
	if app.core.APIOverride != "http://127.0.0.1:9" {
		t.Fatalf("the override must still apply: %q", app.core.APIOverride)
	}
}

func TestConversationHelpWorksOffline(t *testing.T) {
	for command, usage := range map[string]string{
		"run-task":            "run-task <run-id>... [--json]",
		"conversations":       "conversations <id> [--team <team-id>] [--json]",
		"verify-conversation": "verify-conversation <id> --run <run-id> --first-request <uuid>",
	} {
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		output := captureStdout(t, func() {
			if err := app.Run([]string{"agent", command, "--help"}); err != nil {
				t.Fatal(err)
			}
		})
		if !strings.Contains(output, usage) {
			t.Fatalf("missing %s arguments in %q", command, output)
		}
	}
}
