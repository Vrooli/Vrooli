package archtest

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-cloud/computemanager"
)

var computeLifecycleMethods = map[string]struct{}{
	"Plan": {}, "Create": {}, "Request": {}, "RequestInstance": {},
	"Start": {}, "Stop": {}, "WaitForSSH": {}, "Snapshot": {},
	"Reset": {}, "Destroy": {}, "Describe": {}, "List": {},
	"Acquire": {}, "AcquireInstance": {}, "RequestQEMU": {}, "DestroyInstance": {},
	"Provision": {}, "ProvisionTarget": {}, "CreateTarget": {}, "DeployTarget": {},
}

const legacyProviderType = "LocalQEMU" + "Provider"

// TestCD5NoScenarioOwnedComputeProvider keeps the Compute Manager migration
// boundary in Scenario-to-Cloud's normal Go test suite. S2C may consume the
// generated Compute Manager API, but it must not declare its own compute
// lifecycle provider or start local QEMU directly.
func TestCD5NoScenarioOwnedComputeProvider(t *testing.T) {
	root, sources := loadSources(t)
	assertNoScenarioOwnedComputeProvider(t, root, sources)
}

func assertNoScenarioOwnedComputeProvider(t *testing.T, root string, sources []sourceFile) {
	t.Helper()
	var violations []string
	for _, source := range sources {
		ast.Inspect(source.File, func(node ast.Node) bool {
			switch current := node.(type) {
			case *ast.TypeSpec:
				if current.Name.Name == legacyProviderType {
					violations = append(violations, source.Rel+": legacy local QEMU provider type")
				}
				if iface, ok := current.Type.(*ast.InterfaceType); ok {
					if forbiddenComputeProviderInterface(current.Name.Name, iface) {
						violations = append(violations, source.Rel+": scenario-owned compute/provider-target interface "+current.Name.Name)
					}
				}
				if forbiddenComputeProviderType(current.Name.Name) {
					violations = append(violations, source.Rel+": scenario-owned compute provider type "+current.Name.Name)
				}
			case *ast.CallExpr:
				sel, ok := current.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				if (sel.Sel.Name == "RequestInstance" && source.Pkg != "computemanager") ||
					(sel.Sel.Name == "RequestQEMU" && source.Pkg != "qemusvc") {
					violations = append(violations, source.position(current)+": local-QEMU acquisition call outside the existing Compute Manager consumer path")
				}
				if sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext" {
					for _, arg := range current.Args {
						switch value := arg.(type) {
						case *ast.BasicLit:
							if value.Kind == token.STRING {
								name := strings.Trim(value.Value, "\"`")
								if strings.Contains(name, "qemu-system-") || strings.Contains(name, "qemu-img") {
									violations = append(violations, source.Rel+": direct QEMU process invocation "+name)
								}
							}
						case *ast.Ident:
							if strings.HasPrefix(value.Name, "toolQEMU") {
								violations = append(violations, source.Rel+": direct QEMU process invocation via "+value.Name)
							}
						}
					}
				}
			}
			return true
		})
	}
	if len(violations) != 0 {
		t.Fatalf("CD5 no-second-provider gate failed:\n%s", strings.Join(violations, "\n"))
	}

	// Check the value used by the client. Alignment within the const block
	// changes whenever another provider is added or removed.
	if computemanager.QEMUProvider != "local-qemu" {
		t.Errorf("unexpected Compute Manager provider %q", computemanager.QEMUProvider)
	}
	clientPath := filepath.Join(root, "computemanager", "client.go")
	client, err := os.ReadFile(clientPath)
	if err != nil {
		t.Fatalf("read Compute Manager consumer %s: %v", clientPath, err)
	}
	for _, required := range []string{
		"compute-manager/v1/instance/instance_v1connect",
		"instancev1connect.NewInstanceServiceClient",
		"service.RequestInstance",
	} {
		if !strings.Contains(string(client), required) {
			t.Errorf("generated Compute Manager consumer %s is missing %q", clientPath, required)
		}
	}
}

func forbiddenComputeProviderInterface(name string, iface *ast.InterfaceType) bool {
	lower := strings.ToLower(name)
	providerNamed := strings.Contains(lower, "provider")
	targetNamed := strings.Contains(lower, "target")
	computeNamed := strings.Contains(lower, "compute") || strings.Contains(lower, "qemu") || strings.Contains(lower, "instance")
	hasLifecycle := false
	for _, field := range iface.Methods.List {
		for _, method := range field.Names {
			if _, ok := computeLifecycleMethods[method.Name]; ok {
				hasLifecycle = true
				break
			}
		}
	}
	return (providerNamed && (targetNamed || computeNamed || hasLifecycle)) || (targetNamed && hasLifecycle)
}

func forbiddenComputeProviderType(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "provider") &&
		(strings.Contains(lower, "qemu") || strings.Contains(lower, "compute") || strings.Contains(lower, "instance"))
}
