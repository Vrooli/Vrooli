// Package testutil contains API-only fixtures shared by onboarding tests.
// Production packages must not import this package.
package testutil

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/projectstate"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

// WriteFile creates a private fixture file and its parent directories.
func WriteFile(root, relativePath, contents string) error {
	path := filepath.Join(root, relativePath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(contents), 0o600)
}

// Write makes one file of a test, with the folders that it is in.
func Write(t *testing.T, path, contents string) {
	t.Helper()
	if err := WriteFile(filepath.Dir(path), filepath.Base(path), contents); err != nil {
		t.Fatal(err)
	}
}

// Root is an empty Vrooli for one test, with settings of its own.
func Root(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	SettingsFile(t, root)
	return root
}

// SettingsFile is where the settings of the Vrooli in a root are. The test's
// computer keeps them there from now on.
func SettingsFile(t *testing.T, root string) string {
	t.Helper()
	return SettingsFileIn(t, filepath.Join(root, "test-storage"))
}

// SettingsFileIn is the same for a storage root by itself.
func SettingsFileIn(t *testing.T, storageRoot string) string {
	t.Helper()
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		t.Fatalf("create test storage resolver: %v", err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		t.Fatalf("resolve test settings: %v", err)
	}
	path := filepath.Join(paths.StateDir, operatorstate.StateFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create test settings folder: %v", err)
	}
	return path
}

var checkout string

// Checkout is the repository that these tests are in, for a package that uses
// RunApart.
func Checkout() string { return checkout }

// RunApart runs the tests of a package with a home and a state folder of their
// own, on the files of this checkout.
func RunApart(m *testing.M, repoRoot string) int {
	for name, pattern := range map[string]string{"HOME": "vrooli-onboarding-test-home-", "VROOLI_STATE_ROOT": "vrooli-onboarding-test-state-"} {
		dir, err := os.MkdirTemp("", pattern)
		if err != nil {
			panic(err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		if err := os.Setenv(name, dir); err != nil {
			panic(err)
		}
	}
	// Pin the repository to this checkout rather than inheriting the caller's
	// VROOLI_ROOT (set in lifecycle-managed and agent shells, absent in a bare
	// one), and drop a global storage root, which would override the state
	// root above. Tests that need another root still set it with t.Setenv.
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		panic(err)
	}
	checkout = root
	_ = os.Setenv("VROOLI_ROOT", root)
	_ = os.Unsetenv("VROOLI_STORAGE_ROOT")
	// The CLIs these tests build act as the operator. An agent session running
	// the tests would hand them its agent identity, which the operator
	// boundary correctly refuses, and route their requests through its live
	// credential broker.
	_ = os.Unsetenv("VROOLI_AGENT_IDENTITY_TOKEN")
	return m.Run()
}

// AppFile makes the file of an app, with what it needs.
func AppFile(t *testing.T, root, name, dependencies string) {
	t.Helper()
	Write(t, filepath.Join(root, "scenarios", name, ".vrooli", "service.json"), `{"service":{"name":"`+name+`"},"dependencies":{`+dependencies+`}}`)
}

// ProjectScope builds a repository whose root manifest declares a
// host-owned credential and a host-owned safeguard, which is the case no
// scenario directory can own.
func ProjectScope(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	storageRoot := t.TempDir()
	Write(t, filepath.Join(root, ".vrooli", "service.json"), `{
  "service": {"name": "vrooli", "description": "Project scope"},
  "credentials": {"descriptors": [
    {"logical_id": "vrooli/remote-desktop", "field": "username", "label": "Remote desktop username", "description": "Username consumed by the host remote-desktop provider.", "obtain_url": "https://example.test/remote-desktop", "required": false},
    {"logical_id": "vrooli/remote-desktop", "field": "password", "label": "Remote desktop password", "description": "Password consumed by the host remote-desktop provider.", "obtain_url": "https://example.test/remote-desktop", "required": false}
  ]},
  "hostTools": [{"name": "jq", "required": true, "reason": "JSON parsing"}],
  "hostSafeguards": [{"name": "workspace_sandbox_userns", "required": true, "reason": "Workspace sandbox restart"}]
}`)
	Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{
  "service": {"name": "alpha", "description": "Alpha", "system_required": true},
  "hostTools": [{"name": "tmux", "required": true, "reason": "session support"}]
}`)
	Write(t, filepath.Join(root, "internal", "tools", "jq", "tool.json"), `{"name":"jq","description":"JSON parser","commands":["jq"]}`)
	Write(t, filepath.Join(root, "internal", "tools", "tmux", "tool.json"), `{"name":"tmux","description":"terminal multiplexer","commands":["tmux"]}`)
	Write(t, filepath.Join(root, "internal", "safeguards", "workspace_sandbox_userns", "safeguard.json"), `{"name":"workspace_sandbox_userns","description":"Workspace sandbox user namespaces","privilege":"elevated","verificationCheck":{"files":["/etc/apparmor.d/vrooli-workspace-sandbox"]}}`)
	Write(t, SettingsFileIn(t, storageRoot), `{"version":"1.0.0","updated_at":"2026-08-25T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	if err := os.MkdirAll(filepath.Join(root, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)
	return root, storageRoot
}

func Bundle(t *testing.T, includeTools bool) (string, string) {
	t.Helper()
	bundle := t.TempDir()
	storageRoot := t.TempDir()
	catalog := filepath.Join(bundle, "catalog")
	for _, dir := range []string{
		filepath.Join(catalog, "scenarios", "alpha", ".vrooli"),
		filepath.Join(catalog, "resources", "demo"),
		filepath.Join(catalog, "internal", "safeguards"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	service := `{"service":{"name":"alpha","description":"Alpha","system_required":true},"dependencies":{"resources":{"demo":{}}},"hostTools":[{"name":"tmux","required":true,"reason":"session support"}]}`
	resource := `{"name":"demo","display_name":"Demo","description":"Demo resource","category":"general"}`
	Write(t, filepath.Join(catalog, "scenarios", "alpha", ".vrooli", "service.json"), service)
	Write(t, filepath.Join(catalog, "resources", "demo", "resource.json"), resource)
	if includeTools {
		toolDir := filepath.Join(catalog, "internal", "tools", "tmux")
		if err := os.MkdirAll(toolDir, 0o755); err != nil {
			t.Fatal(err)
		}
		Write(t, filepath.Join(toolDir, "tool.json"), `{"name":"tmux","description":"terminal multiplexer","commands":["tmux"]}`)
	}
	stateDir := filepath.Join(storageRoot, ".vrooli")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	Write(t, filepath.Join(storageRoot, "operator-state.json"), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	return bundle, storageRoot
}

// KeyStore holds keys in memory only.
type KeyStore map[string]string

func (s KeyStore) Put(service, key, value string) error {
	s[service+"\x00"+key] = value
	return nil
}

func (s KeyStore) Get(service, key string) (string, error) {
	value, ok := s[service+"\x00"+key]
	if !ok {
		return "", credentialauthority.ErrNotFound
	}
	return value, nil
}

func (s KeyStore) Delete(service, key string) error {
	delete(s, service+"\x00"+key)
	return nil
}

func stateOf(t *testing.T, root string) projectstate.Locator {
	t.Helper()
	home, err := config.HomeDir()
	if err != nil {
		t.Fatal(err)
	}
	locator, err := projectstate.NewLocator(home, root)
	if err != nil {
		t.Fatal(err)
	}
	return locator
}

// Installed says that `vrooli setup` finished on this computer.
func Installed(t *testing.T, root string) {
	t.Helper()
	locator := stateOf(t, root)
	Write(t, locator.BootstrapCompletePath(), `{"setup_version":"2.0.0","phase":"bootstrap_complete"}`)
}

// IsSetUp reports whether this computer is marked as set up.
func IsSetUp(t *testing.T, root string) bool {
	t.Helper()
	return stateOf(t, root).HasConfigurationComplete()
}

// Swap puts another value in place for the length of one test.
func Swap[T any](t *testing.T, place *T, value T) {
	t.Helper()
	previous := *place
	*place = value
	t.Cleanup(func() { *place = previous })
}

// HealthyKeys is the answer of a key store with nothing wrong.
func HealthyKeys(context.Context) ([]byte, error) {
	return []byte(`{"recovery":{"receipt_exists":true,"exported_at":"2026-08-25T00:00:00Z","entry_count":1,"uncovered":[],"required_absent":[]}}`), nil
}

// SignedReleases is the answer of a computer that trusts the releases it gets.
func SignedReleases(context.Context, string) ([]byte, error) {
	return []byte(`{"configured":true,"trust_anchor_match":true,"provider":"test"}`), nil
}

// CredentialAddresses reads the credentials of an answer by their address, as the
// service writes it or as the wire does.
func CredentialAddresses(t *testing.T, body []byte) map[string]readinessdomain.Credential {
	t.Helper()
	var payload struct {
		Credentials []struct {
			Resource    string `json:"resource"`
			LogicalID   string `json:"logical_id"`
			LogicalId   string `json:"logicalId"`
			Field       string `json:"field"`
			Label       string `json:"label"`
			Description string `json:"description"`
			ObtainURL   string `json:"obtain_url"`
			ObtainUrl   string `json:"obtainUrl"`
			Required    bool   `json:"required"`
			Status      string `json:"status"`
		} `json:"credentials"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	byAddress := make(map[string]readinessdomain.Credential, len(payload.Credentials))
	for _, item := range payload.Credentials {
		logicalID := item.LogicalID
		if logicalID == "" {
			logicalID = item.LogicalId
		}
		obtainURL := item.ObtainURL
		if obtainURL == "" {
			obtainURL = item.ObtainUrl
		}
		byAddress[logicalID+":"+item.Field] = readinessdomain.Credential{Resource: item.Resource, LogicalID: logicalID, Field: item.Field, Label: item.Label, Description: item.Description, ObtainURL: obtainURL, Required: item.Required, Status: item.Status}
	}
	return byAddress
}

// AsPerson serves with a person asking who may change this computer.
func AsPerson(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "person", Verified: true, Source: identity.SourcePersonalLocal,
			Scopes: []string{"vrooli-onboarding:read", "vrooli-onboarding:write"},
		})))
	})
}
