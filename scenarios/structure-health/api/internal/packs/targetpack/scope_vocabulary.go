package targetpack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"structure-health/internal/rules"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/scopecatalog"
)

// projectCLIManifestSchemaRules validates each CLI manifest at its owning
// project/scenario boundary. Catalog construction also validates manifests,
// but this rule preserves the individual owner and path in structure-health
// evidence instead of collapsing the first malformed manifest into a catalog
// error.
func projectCLIManifestSchemaRules(root string) []rules.Finding {
	paths := make([]string, 0)
	projectManifest := filepath.Join(root, "cli", "manifest.json")
	if _, err := os.Stat(projectManifest); err == nil {
		paths = append(paths, projectManifest)
	}
	// A scenario CLI manifest lives at one canonical direct-child path. Walking
	// every scenario descendant to discover it traversed build outputs and
	// dependency trees on large repositories, even though none can add a valid
	// scenario manifest. Enumerate the scenario owners first, then inspect only
	// their declared CLI boundary.
	scenariosRoot := filepath.Join(root, "scenarios")
	if scenarios, err := os.ReadDir(scenariosRoot); err == nil {
		for _, scenario := range scenarios {
			if !scenario.IsDir() {
				continue
			}
			manifest := filepath.Join(scenariosRoot, scenario.Name(), "cli", "manifest.json")
			if info, err := os.Stat(manifest); err == nil && !info.IsDir() {
				paths = append(paths, manifest)
			}
		}
	}
	if len(paths) == 0 {
		return nil
	}

	schemaPath := filepath.Join(root, ".vrooli", "schemas", "cli-manifest.schema.json")
	schemaRaw, err := os.ReadFile(schemaPath)
	if err != nil {
		return []rules.Finding{finding("PROJECT_CLI_MANIFEST_SCHEMA", "error", fmt.Sprintf("read CLI manifest schema: %v", err), ".vrooli/schemas/cli-manifest.schema.json", "Restore the canonical CLI manifest schema before validating project and scenario manifests.")}
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("cli-manifest.schema.json", bytes.NewReader(schemaRaw)); err != nil {
		return []rules.Finding{finding("PROJECT_CLI_MANIFEST_SCHEMA", "error", fmt.Sprintf("compile CLI manifest schema: %v", err), ".vrooli/schemas/cli-manifest.schema.json", "Repair the canonical CLI manifest schema.")}
	}
	schema, err := compiler.Compile("cli-manifest.schema.json")
	if err != nil {
		return []rules.Finding{finding("PROJECT_CLI_MANIFEST_SCHEMA", "error", fmt.Sprintf("compile CLI manifest schema: %v", err), ".vrooli/schemas/cli-manifest.schema.json", "Repair the canonical CLI manifest schema.")}
	}

	var out []rules.Finding
	for _, path := range paths {
		rel, _ := filepath.Rel(root, path)
		location := filepath.ToSlash(rel)
		owner := "project"
		if strings.HasPrefix(location, "scenarios/") {
			parts := strings.Split(location, "/")
			if len(parts) > 1 && parts[1] != "" {
				owner = "scenario/" + parts[1]
			}
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			out = append(out, finding("PROJECT_CLI_MANIFEST_SCHEMA", "error", fmt.Sprintf("%s CLI manifest is unreadable: %v", owner, err), location, "Restore a readable cli/manifest.json for the owning project or scenario."))
			continue
		}
		var document any
		if err := json.Unmarshal(raw, &document); err != nil {
			out = append(out, finding("PROJECT_CLI_MANIFEST_SCHEMA", "error", fmt.Sprintf("%s CLI manifest is invalid JSON: %v", owner, err), location, "Repair cli/manifest.json as valid JSON matching the canonical schema."))
			continue
		}
		if err := schema.Validate(document); err != nil {
			out = append(out, finding("PROJECT_CLI_MANIFEST_SCHEMA", "error", fmt.Sprintf("%s CLI manifest fails schema validation: %v", owner, err), location, "Repair cli/manifest.json against .vrooli/schemas/cli-manifest.schema.json."))
		}
	}
	return out
}

// unknownScopes returns the used scopes that neither a CLI manifest nor LPBS
// declares.
func unknownScopes(catalog scopecatalog.Catalog, used []string) []string {
	var unknown []string
	for _, scope := range used {
		if !catalog.HasScope(scope) && !slices.Contains(lpbsidentity.GrantScopes(), scope) {
			unknown = append(unknown, scope)
		}
	}
	return unknown
}

func projectScopeVocabularyRules(root string) []rules.Finding {
	if _, err := os.Stat(filepath.Join(root, "cli", "manifest.json")); err != nil {
		return nil
	}
	catalog, err := scopecatalog.Build(root)
	if err != nil {
		return []rules.Finding{finding("PROJECT_SCOPE_VOCABULARY", "error", fmt.Sprintf("build scope catalog: %v", err), filepath.ToSlash(filepath.Join("cli", "manifest.json")), "Repair the CLI manifests so the repository scope vocabulary can be derived.")}
	}

	uses := enforcedScopes(root)
	paths := make([]string, 0, len(uses))
	for path := range uses {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	var out []rules.Finding
	for _, path := range paths {
		for _, scope := range unknownScopes(catalog, uses[path]) {
			out = append(out, finding("PROJECT_SCOPE_VOCABULARY", "error", fmt.Sprintf("relying party enforces unknown concrete scope %q", scope), path, "Declare command authority in CLI governance metadata or use an existing catalog scope."))
		}
	}
	return out
}
