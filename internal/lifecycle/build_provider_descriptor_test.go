package lifecycle

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/vrooli/internal/scenario"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

const descriptorManifest = `{"dependencies":{"scenarios":{}},"components":{"contract":{"role":"asset","build":{"kind":"protoc_descriptor","dir":"messages"}}}}`

func TestDescriptorManifestValidation(t *testing.T) {
	compiler := jsonschema.NewCompiler()
	compiler.LoadURL = func(raw string) (io.ReadCloser, error) {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		return os.Open(filepath.Join("..", "..", ".vrooli", "schemas", filepath.Base(u.Path)))
	}
	schema, err := compiler.Compile("https://vrooli.com/schemas/service.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "service.json")
	for _, row := range []struct {
		body string
		ok   bool
	}{
		{descriptorManifest, true},
		{strings.Replace(descriptorManifest, `"asset"`, `"worker"`, 1), false},
		{strings.Replace(descriptorManifest, `"messages"`, `"messages","output":"../victim"`, 1), false},
		{strings.Replace(descriptorManifest, `"messages"`, `"messages","entry":"--plugin"`, 1), false},
	} {
		var payload any
		if err := json.Unmarshal([]byte(row.body), &payload); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(payload); (err == nil) != row.ok {
			t.Errorf("schema %s error %v", row.body, err)
		}
		if err := os.WriteFile(path, []byte(row.body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := scenario.ReadService(path); (err == nil) != row.ok {
			t.Errorf("manifest %s error %v", row.body, err)
		}
	}
}

func TestDescriptorManifestSetup(t *testing.T) {
	if _, err := exec.LookPath("protoc"); err != nil {
		t.Skipf("protoc unavailable: %v", err)
	}
	root := filepath.Join(t.TempDir(), "work space")
	app := filepath.Join(root, "scenarios", "contract-fixture")
	write := func(rel, body string) {
		path := filepath.Join(app, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(".vrooli/service.json", descriptorManifest)
	runner := testBuildRunner(t, root, filepath.Join(t.TempDir(), "capacity.db"))
	item, err := runner.loadScenario("contract-fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	build := func() (int, error) {
		var log strings.Builder
		result, err := runner.ExecutePhaseDetailed(item, "setup", nil, &log, &log)
		if err != nil {
			t.Log(log.String())
		}
		return result.ExecutedSteps, err
	}
	output := filepath.Join(app, "messages", "schema.pb")
	read := func(path string) []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, name := range []string{"First", "Other"} {
		write("messages/schema.proto", `syntax="proto3"; message `+name+` {}`)
		report, err := runner.FreshnessReportByName(item.Slug, "")
		if err != nil || !report.Stale {
			t.Fatalf("expected stale before %s: %+v %v", name, report, err)
		}
		for _, want := range []int{1, 0} {
			built, err := build()
			if err != nil || built != want {
				t.Fatalf("built %d want %d: %v", built, want, err)
			}
			var set descriptorpb.FileDescriptorSet
			if err := proto.Unmarshal(read(output), &set); err != nil || len(set.File) != 1 || len(set.File[0].MessageType) != 1 || set.File[0].MessageType[0].GetName() != name {
				t.Fatalf("wrong descriptor for %q: %v %v", name, &set, err)
			}
		}
	}
	previous, receipt := read(output), read(output+".freshness.json")
	for _, source := range []string{"invalid schema", `syntax="proto3"; import "google/protobuf/empty.proto"; message Imported { google.protobuf.Empty data = 1; }`} {
		write("messages/schema.proto", source)
		if _, err := build(); err == nil {
			t.Fatal("unsupported schema published")
		}
		if !bytes.Equal(previous, read(output)) || !bytes.Equal(receipt, read(output+".freshness.json")) {
			t.Fatal("failed build replaced serving artifact or receipt")
		}
	}
	write("messages/schema.proto", `syntax="proto3"; message Other {}`)
	t.Setenv("PATH", t.TempDir())
	if _, err := runner.FreshnessReportByName(item.Slug, ""); err == nil || !strings.Contains(err.Error(), "required compiler") {
		t.Fatalf("missing compiler did not fail closed: %v", err)
	}
}

func TestDescriptorRejectsSourceEscape(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	if err := os.Symlink(external, filepath.Join(root, "messages")); err != nil {
		t.Skipf("cannot make test symlink: %v", err)
	}
	if err := os.WriteFile(filepath.Join(external, "schema.proto"), []byte("syntax = \"proto3\";"), 0600); err != nil {
		t.Fatal(err)
	}
	component := scenario.Component{Role: "asset", Build: scenario.ComponentBuild{Kind: "protoc_descriptor", Dir: "messages"}}
	if _, err := componentFreshnessArtifacts(root, root, component, defaultHostProbeDeps()); err == nil || !strings.Contains(err.Error(), "inside the scenario") {
		t.Fatalf("escaped source was accepted: %v", err)
	}
}
