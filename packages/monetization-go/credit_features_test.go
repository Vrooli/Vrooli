package monetization

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreditFeatureRegistryBindsCanonicalOwnerAndUniqueGatewayRole(t *testing.T) {
	root := t.TempDir()
	writeCreditManifest(t, root, "web-console", `{"app_key":"web-console","credit_features":[{"id":"web-console.commands","gateway_roles":["author.generator"]}]}`)
	writeCreditManifest(t, root, "browser-automation-studio", `{"app_key":"browser-automation-studio","credit_features":[{"id":"browser-automation-studio.ai","gateway_roles":["write.default"]}]}`)
	registry, err := BuildCreditFeatureRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	owner, ok := registry.OwnerForRole("author.generator")
	if !ok || owner.AppKey != "web-console" || owner.Feature.ID != "web-console.commands" {
		t.Fatalf("wrong owner for role: %+v %v", owner, ok)
	}
	if _, ok := registry.OwnerForRole("unowned.role"); ok {
		t.Fatal("unowned Gateway role acquired a billing owner")
	}
}

func TestCreditFeatureRegistryRejectsRoleCollisionAndWrongAppOwner(t *testing.T) {
	for name, manifests := range map[string]map[string]string{
		"role collision": {
			"web-console":               `{"app_key":"web-console","credit_features":[{"id":"web-console.commands","gateway_roles":["shared.role"]}]}`,
			"browser-automation-studio": `{"app_key":"browser-automation-studio","credit_features":[{"id":"browser.ai","gateway_roles":["shared.role"]}]}`,
		},
		"wrong app": {"web-console": `{"app_key":"audio-tools","credit_features":[{"id":"web-console.commands","gateway_roles":["author.generator"]}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for scenario, content := range manifests {
				writeCreditManifest(t, root, scenario, content)
			}
			if _, err := BuildCreditFeatureRegistry(root); err == nil {
				t.Fatal("invalid ownership declaration was accepted")
			}
		})
	}
}

func TestCommittedCreditFeatureRegistryMatchesScenarioOwners(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	artifact := filepath.Join(root, "packages", "monetization-go", "credit-features.generated.json")
	if err := CheckCreditFeatureRegistry(root, artifact); err != nil {
		t.Fatal(err)
	}
}

func writeCreditManifest(t *testing.T, root, scenario, body string) {
	t.Helper()
	path := filepath.Join(root, "scenarios", scenario, creditFeatureManifestPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParseCreditFeatureRegistryRejectsDuplicateRole(t *testing.T) {
	_, err := ParseCreditFeatureRegistry([]byte(`{"version":1,"features":[{"scenario":"a","app_key":"a","feature":{"id":"a.ai","gateway_roles":["role.one"]}},{"scenario":"b","app_key":"b","feature":{"id":"b.ai","gateway_roles":["role.one"]}}]}`))
	if err == nil || !strings.Contains(err.Error(), "duplicate Gateway role") {
		t.Fatalf("duplicate role registry error = %v", err)
	}
}
