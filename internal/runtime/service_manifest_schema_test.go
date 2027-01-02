package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Every scenario service.json must validate against the service schema. The
// existing schema coverage stops at the first manifest that happens to
// validate, so a later scenario could carry an invalid platform_capabilities
// declaration unnoticed.
func TestEveryScenarioServiceManifestValidates(t *testing.T) {
	validateEveryManifest(t, "service.schema.json", filepath.Join(repoRoot(t), "scenarios", "*", ".vrooli", "service.json"))
}

// Every resource manifest must validate against the resource schema. The Go
// loader decodes into typed structs and ignores enum vocabulary, so without
// this sweep a manifest could carry a value the schema forbids (for example an
// undeclared requirements.source) and nothing would notice.
func TestEveryResourceManifestValidates(t *testing.T) {
	validateEveryManifest(t, "resource.schema.json", filepath.Join(repoRoot(t), "resources", "*", "resource.json"))
}

func validateEveryManifest(t *testing.T, schemaName, pattern string) {
	t.Helper()
	schema := compileRepoSchema(t, schemaName)
	matches, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(matches) == 0 {
		t.Fatalf("no manifests match %s", pattern)
	}
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var doc any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		if err := schema.Validate(doc); err != nil {
			t.Errorf("%s: %#v", path, err)
		}
	}
}

// mechanism is what separates "deliberately absent" from "a real mechanism
// nobody wired": the capability resolver reads a named mechanism on an
// unsupported platform as unwired and an absent one as ineligible. The schema
// enforces the distinction so a placeholder mechanism cannot park a genuine
// no-equivalent case in the wire-me-up queue.
func TestPlatformCapabilityRequiresMechanismExceptWhenUnsupported(t *testing.T) {
	schema := compileRepoSchema(t, "service.schema.json#/definitions/platformCapability")

	cases := []struct {
		name     string
		document string
		valid    bool
	}{
		{"supported names its mechanism", `{"status":"supported","mechanism":"procfs","evidence":"linux contract tests"}`, true},
		{"supported without a mechanism", `{"status":"supported","evidence":"linux contract tests"}`, false},
		{"build-verified without a mechanism", `{"status":"build-verified","evidence":"cross-build only"}`, false},
		{"unsupported omits its mechanism", `{"status":"unsupported","evidence":"no equivalent interface exists on this platform"}`, true},
		{"unsupported may still name an unwired mechanism", `{"status":"unsupported","mechanism":"powermetrics","evidence":"exists but nobody wired it"}`, true},
		{"evidence is always required", `{"status":"unsupported"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc any
			if err := json.Unmarshal([]byte(tc.document), &doc); err != nil {
				t.Fatalf("decode: %v", err)
			}
			err := schema.Validate(doc)
			if tc.valid && err != nil {
				t.Errorf("expected accepted, got %v", err)
			}
			if !tc.valid && err == nil {
				t.Error("expected rejected, got none")
			}
		})
	}
}

func TestBuildIdentityExclusionsAreExactRepositoryPaths(t *testing.T) {
	schema := compileRepoSchema(t, "service.schema.json#/properties/build_identity")
	cases := []struct {
		name     string
		document string
		valid    bool
	}{
		{"explicit operational document", `{"exclude_paths":["docs/internal/REFRACTOR_PROGRESS.md"]}`, true},
		{"wildcard is not an exact path", `{"exclude_paths":["docs/**"]}`, false},
		{"absolute path", `{"exclude_paths":["/outside"]}`, false},
		{"duplicate path", `{"exclude_paths":["docs/a.md","docs/a.md"]}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var document any
			if err := json.Unmarshal([]byte(tc.document), &document); err != nil {
				t.Fatalf("decode: %v", err)
			}
			err := schema.Validate(document)
			if tc.valid && err != nil {
				t.Errorf("expected accepted, got %v", err)
			}
			if !tc.valid && err == nil {
				t.Error("expected rejected, got none")
			}
		})
	}
}

func TestBuildIdentityRuntimeDocsAreDeclaredDocumentationPaths(t *testing.T) {
	schema := compileRepoSchema(t, "service.schema.json#/properties/build_identity")
	cases := []struct {
		name     string
		document string
		valid    bool
	}{
		{"runtime-served document", `{"runtime_docs":["docs/guides/setup.md"]}`, true},
		{"docs root is not a selected path", `{"runtime_docs":["docs"]}`, false},
		{"path traversal", `{"runtime_docs":["docs/../README.md"]}`, false},
		{"outside docs tree", `{"runtime_docs":["README.md"]}`, false},
		{"duplicate path", `{"runtime_docs":["docs/guide.md","docs/guide.md"]}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var document any
			if err := json.Unmarshal([]byte(tc.document), &document); err != nil {
				t.Fatalf("decode: %v", err)
			}
			err := schema.Validate(document)
			if tc.valid && err != nil {
				t.Errorf("expected accepted, got %v", err)
			}
			if !tc.valid && err == nil {
				t.Error("expected rejected, got none")
			}
		})
	}
}

// The managed-service environment file is read beneath RESOURCE_DATA_DIR, so
// the schema refuses the same escapes the Go loader refuses.
func TestManagedServiceEnvironmentFileStaysUnderTheDataDirectory(t *testing.T) {
	schema := compileRepoSchema(t, "resource.schema.json#/definitions/managedService/properties/environment_file")
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{`"active.env"`, true},
		{`"state/active.env"`, true},
		{`"..hidden.env"`, true},
		{`""`, false},
		{`"/etc/active.env"`, false},
		{`"../active.env"`, false},
		{`"state/../../active.env"`, false},
	} {
		var doc any
		if err := json.Unmarshal([]byte(tc.value), &doc); err != nil {
			t.Fatalf("decode %s: %v", tc.value, err)
		}
		if err := schema.Validate(doc); (err == nil) != tc.valid {
			t.Errorf("environment_file %s: valid=%t, err=%v", tc.value, tc.valid, err)
		}
	}
}

// An asset component is build-only (for example a Vite bundle a Go UI server
// serves): it must not declare run, and every other role must.
func TestAssetComponentsAreBuildOnly(t *testing.T) {
	schema := compileRepoSchema(t, "service.schema.json#/definitions/component")
	cases := []struct {
		name  string
		doc   string
		valid bool
	}{
		{"asset without run", `{"role":"asset","build":{"kind":"pnpm_vite","dir":"ui"}}`, true},
		{"asset with run", `{"role":"asset","build":{"kind":"pnpm_vite","dir":"ui"},"run":{"argv":["node","x.js"]}}`, false},
		{"ui without run", `{"role":"ui","build":{"kind":"pnpm_vite","dir":"ui"}}`, false},
		{"ui with run", `{"role":"ui","build":{"kind":"pnpm_vite","dir":"ui"},"run":{"argv":["node","x.js"]}}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc any
			if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(doc); (err == nil) != tc.valid {
				t.Fatalf("valid=%t, want %t: %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestServiceManifestSchemasMatchTypedOwnerContracts(t *testing.T) {
	t.Run("build identity fields are go-only", func(t *testing.T) {
		schema := compileRepoSchema(t, "service.schema.json#/definitions/componentBuild")
		for _, tc := range []struct {
			name string
			doc  string
			want bool
		}{
			{"go identity and tags", `{"kind":"go_module","source_identity_symbol":"main.SourceIdentity","tags":["linux","amd64"]}`, true},
			{"identity on non-go build", `{"kind":"cargo","source_identity_symbol":"main.SourceIdentity"}`, false},
			{"malformed Go tag", `{"kind":"go_module","tags":["linux/amd64"]}`, false},
			{"unknown build property", `{"kind":"go_module","unexpected":true}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var doc any
				if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(doc)
				if (err == nil) != tc.want {
					t.Fatalf("valid=%t, want %t: %v", err == nil, tc.want, err)
				}
			})
		}
	})

	t.Run("profile set requires default", func(t *testing.T) {
		schema := compileRepoSchema(t, "service.schema.json")
		for _, tc := range []struct {
			name string
			doc  string
			want bool
		}{
			{"default profile", `{"dependencies":{"scenarios":{}},"profiles":{"default":{"components":["api"]}}}`, true},
			{"missing default", `{"dependencies":{"scenarios":{}},"profiles":{"minimal":{"components":["api"]}}}`, false},
			{"unknown profile property", `{"dependencies":{"scenarios":{}},"profiles":{"default":{"components":["api"],"unexpected":true}}}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var doc any
				if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(doc)
				if (err == nil) != tc.want {
					t.Fatalf("valid=%t, want %t: %v", err == nil, tc.want, err)
				}
			})
		}
	})

	t.Run("sqlite maintenance is typed and strict", func(t *testing.T) {
		schema := compileRepoSchema(t, "common.schema.json#/definitions/storageEntry/properties/sqlite_maintenance")
		for _, tc := range []struct {
			name string
			doc  string
			want bool
		}{
			{"incremental with owner", `{"mode":"incremental","rationale":"Repository-owned maintenance.","owner":"scenarios/storage-manager/api/main.go"}`, true},
			{"incremental without owner", `{"mode":"incremental","rationale":"Repository-owned maintenance."}`, false},
			{"unknown mode", `{"mode":"disabled","rationale":"Unsupported policy."}`, false},
			{"unknown property", `{"mode":"external","rationale":"Upstream-owned.","extra":true}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var doc any
				if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(doc)
				if (err == nil) != tc.want {
					t.Fatalf("valid=%t, want %t: %v", err == nil, tc.want, err)
				}
			})
		}
	})

	t.Run("sqlite maintenance is scoped to eligible files and reuse has a budget", func(t *testing.T) {
		schema := compileRepoSchema(t, "common.schema.json#/definitions/storageEntry")
		for _, tc := range []struct {
			name string
			doc  string
			want bool
		}{
			{"incremental SQLite file", `{"rung":"owned","kind":"file","format":"sqlite","class":"data","regenerable":false,"sqlite_maintenance":{"mode":"incremental","rationale":"The owner performs incremental maintenance.","owner":"scenarios/example/api/maintenance.go"}}`, true},
			{"policy on directory", `{"rung":"owned","kind":"dir","format":"sqlite","class":"data","regenerable":false,"sqlite_maintenance":{"mode":"external","rationale":"Upstream-owned."}}`, false},
			{"reuse without byte budget", `{"rung":"owned","kind":"file","format":"sqlite","class":"data","regenerable":false,"sqlite_maintenance":{"mode":"reuse","rationale":"Retain within an explicit size ceiling."}}`, false},
			{"reuse zero byte budget", `{"rung":"owned","kind":"file","format":"sqlite","class":"data","regenerable":false,"budget":{"max_bytes":"0GiB"},"sqlite_maintenance":{"mode":"reuse","rationale":"Retain within an explicit size ceiling."}}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var doc any
				if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(doc)
				if (err == nil) != tc.want {
					t.Fatalf("valid=%t, want %t: %v", err == nil, tc.want, err)
				}
			})
		}
	})
}

func TestResourceManifestSchemasMatchTypedOwnerContracts(t *testing.T) {
	t.Run("unsupported platform health probe flag is boolean", func(t *testing.T) {
		schema := compileRepoSchema(t, "resource.schema.json#/definitions/managedService/properties/attach_health_check_on_unsupported_platform")
		for _, tc := range []struct {
			value string
			want  bool
		}{{"true", true}, {"false", true}, {"\"true\"", false}, {"1", false}} {
			var doc any
			if err := json.Unmarshal([]byte(tc.value), &doc); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(doc); (err == nil) != tc.want {
				t.Errorf("value %s: valid=%t, want %t: %v", tc.value, err == nil, tc.want, err)
			}
		}
	})

	t.Run("ram capacity does not require a degrade action", func(t *testing.T) {
		schema := compileRepoSchema(t, "resource.schema.json#/definitions/capacityClaim")
		for _, tc := range []struct {
			name string
			doc  string
			want bool
		}{
			{"ram claim", `{"resource_kind":"ram","default_preferred_bytes":1024,"confidence":"estimated","profile":{"steps":[{"label":"default","default_amount_bytes":1024}]}}`, true},
			{"vram requires apply", `{"resource_kind":"vram","default_preferred_bytes":1024,"confidence":"estimated","yield_when_idle":true,"profile":{"steps":[{"label":"default","default_amount_bytes":1024}]}}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var doc any
				if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(doc)
				if (err == nil) != tc.want {
					t.Fatalf("valid=%t, want %t: %v", err == nil, tc.want, err)
				}
			})
		}
	})

	t.Run("harness declares supported model source vocabulary", func(t *testing.T) {
		protocol := compileRepoSchema(t, "resource.schema.json#/properties/harness/properties/model_source_protocol")
		for _, tc := range []struct {
			value string
			want  bool
		}{{`"openai-chat-completions"`, true}, {`""`, false}, {`42`, false}} {
			var doc any
			if err := json.Unmarshal([]byte(tc.value), &doc); err != nil {
				t.Fatal(err)
			}
			if err := protocol.Validate(doc); (err == nil) != tc.want {
				t.Errorf("protocol %s: valid=%t, want %t: %v", tc.value, err == nil, tc.want, err)
			}
		}

		contextSource := compileRepoSchema(t, "resource.schema.json#/properties/harness/properties/features/properties/context_window_source")
		for _, tc := range []struct {
			value string
			want  bool
		}{{`"claude-statusline/v1"`, true}, {`"codex-models-cache/v1"`, true}, {`"opencode-models-cache/v1"`, true}, {`"claude-statusline"`, false}} {
			var doc any
			if err := json.Unmarshal([]byte(tc.value), &doc); err != nil {
				t.Fatal(err)
			}
			if err := contextSource.Validate(doc); (err == nil) != tc.want {
				t.Errorf("context source %s: valid=%t, want %t: %v", tc.value, err == nil, tc.want, err)
			}
		}
	})

	t.Run("compose wheels are digest and size bounded", func(t *testing.T) {
		schema := compileRepoSchema(t, "acquisition.schema.json#/properties/targets/items/properties/compose/items/properties/wheels/items")
		good := `{"url":"https://files.pythonhosted.org/packages/demo.whl","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","download_bytes":10,"max_expanded_bytes":20,"max_entries":1}`
		bad := `{"url":"http://example.com/demo.whl","sha256":"short","download_bytes":0,"max_expanded_bytes":20,"max_entries":1}`
		for _, tc := range []struct {
			name string
			doc  string
			want bool
		}{{"bounded artifact", good, true}, {"unverified or unbounded artifact", bad, false}} {
			t.Run(tc.name, func(t *testing.T) {
				var doc any
				if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(doc)
				if (err == nil) != tc.want {
					t.Fatalf("valid=%t, want %t: %v", err == nil, tc.want, err)
				}
			})
		}
	})
}
