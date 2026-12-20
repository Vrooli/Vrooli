package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
	conf "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/conformance"
	reh "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/rehearsal"
)

func TestClientRejectsMissingOrEscapingExecutable(t *testing.T) {
	root := fixtureRoot(t, true)
	h := newHandler(root, nil, nil)
	path := filepath.Join(root, "scenarios/fixture/.vrooli/service.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	p := m["plugin"].(map[string]any)
	p["mcp"] = map[string]any{"name": "fixture", "command": "./cli/bin/missing", "authentication": "user_config"}
	p["standalone"].(map[string]any)["runtime_binaries"] = []string{"cli/bin/missing"}
	if err := os.WriteFile(path, mustJSON(m), 0o600); err != nil {
		t.Fatal(err)
	}
	_, r, _, err := h.readiness("fixture")
	if err != nil || r.Eligible || r.BlockingPrerequisite != "PLG-DECL-CLIENT" {
		t.Fatalf("unexpected readiness: %v %v", r, err)
	}
	if localAsset(root, "../missing") || localAsset(root, "scenarios/../scenarios/fixture/cli/install.sh") {
		t.Fatal("unsafe package path accepted")
	}
}

// Run with a built scenario client. No requests to a publication, deployment
// or signing service. Retain the archive outside the repository if requested.
func TestServiceClientPackage(t *testing.T) {
	scenario := os.Getenv("VROOLI_PLUGIN_CLIENT_SCENARIO")
	if scenario == "" {
		t.Skip("select a built standalone service client")
	}
	t.Setenv("DEPLOYMENT_MANAGER_API_BASE", "")
	tmp := t.TempDir()
	h := newHandler(scenarioRepoRoot(t), nil, func(context.Context) (string, error) { return tmp, nil })
	target := filepath.Join(h.scenarioRoot(scenario), "cli/manifest.json")
	pkg, err := h.Compose(t.Context(), connect.NewRequest(&comp.ComposeRequest{Scenario: scenario, TargetCliManifest: target}))
	if err != nil {
		t.Fatal(err)
	}
	p := pkg.Msg.Package
	check, err := h.Check(t.Context(), connect.NewRequest(&conf.CheckRequest{PackageId: p.Id}))
	if err != nil || !check.Msg.Passed {
		t.Fatalf("conformance: %v %v", check, err)
	}
	req := connect.NewRequest(&reh.RunRequest{PackageId: p.Id, Sandbox: "workspace-sandbox"})
	result, err := h.Run(t.Context(), req)
	if err != nil || !result.Msg.Passed || len(result.Msg.Commands) != 2 {
		t.Fatalf("rehearsal: %v %v", result, err)
	}
	t.Logf("%s %s, %s", p.Digest, result.Msg.Commands[0].RedactedOutput, result.Msg.Commands[1].RedactedOutput)
	if out := os.Getenv("VROOLI_PLUGIN_CLIENT_ARCHIVE"); out != "" {
		data, err := os.ReadFile(filepath.Join(p.ArtifactRoot, ".agent-plugin.tar.gz"))
		if err != nil {
			t.Fatal(err)
		}
		sum := strings.TrimPrefix(p.Digest, "sha256:") + "  " + filepath.Base(out) + "\n"
		for _, item := range []struct {
			name string
			data []byte
		}{{out, data}, {out + ".sha256", []byte(sum)}} {
			f, err := os.OpenFile(item.name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.Write(item.data)
			if closeErr := f.Close(); err != nil || closeErr != nil {
				t.Fatalf("archive: %v %v", err, closeErr)
			}
		}
	}
	for _, asset := range []string{".agent-plugin.tar.gz", "mcp.json"} {
		path := filepath.Join(p.ArtifactRoot, asset)
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad, err := h.Run(t.Context(), req)
		if err != nil || bad.Msg.Passed {
			t.Fatalf("accepted package with changed %s", asset)
		}
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
