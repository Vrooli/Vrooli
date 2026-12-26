package targetpack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"structure-health/internal/rules"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/api-core/scopecatalog"
)

var concreteScopeLiteral = regexp.MustCompile("^[a-z0-9][a-z0-9-]*:(read|write|destructive)$")

// Inspect Go literals only. Provider permissions, onboarding descriptors and
// switch labels describe other vocabularies, even when they look like grants.
func concreteScopeLiterals(source string) []string {
	if !strings.Contains(source, ":read") && !strings.Contains(source, ":write") && !strings.Contains(source, ":destructive") {
		return nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", source, parser.SkipObjectResolution)
	if err != nil {
		// Snippets used by callers may be statement lists.
		file, _ = parser.ParseFile(fset, "", "package snippet\nfunc check(){\n"+source+"\n}", parser.SkipObjectResolution)
	}
	if file == nil {
		return nil
	}
	var out []string
	var inspect func(ast.Node) bool
	inspect = func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CaseClause:
			for _, stmt := range v.Body {
				ast.Inspect(stmt, inspect)
			}
			return false
		case *ast.KeyValueExpr:
			if key, ok := v.Key.(*ast.Ident); ok {
				switch key.Name {
				case "CredentialScopes", "Permission", "Permissions", "Tags":
					return false
				}
			}
		case *ast.AssignStmt:
			if len(v.Lhs) == 1 {
				if field, ok := v.Lhs[0].(*ast.SelectorExpr); ok && field.Sel.Name == "Scope" {
					if id, ok := field.X.(*ast.Ident); ok && id.Name == "descriptor" {
						return false
					}
				}
			}
		case *ast.ValueSpec:
			for _, value := range v.Values {
				if _, literal := value.(*ast.BasicLit); !literal {
					ast.Inspect(value, inspect)
				}
			}
			return false
		case *ast.CallExpr:
			switch fn := v.Fun.(type) {
			case *ast.SelectorExpr:
				if fn.Sel.Name == "TransportScope" {
					return false
				}
			case *ast.Ident:
				if fn.Name == "TransportScope" || fn.Name == "mustTransportScope" {
					return false
				}
			}
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				value, err := strconv.Unquote(v.Value)
				if err == nil && concreteScopeLiteral.MatchString(value) && !strings.HasPrefix(value, "effect:") {
					out = append(out, value)
				}
			}
		}
		return true
	}
	ast.Inspect(file, inspect)
	return out
}

func projectScopeVocabularyRules(root string) []rules.Finding {
	if _, err := os.Stat(filepath.Join(root, "cli", "manifest.json")); err != nil {
		return nil
	}
	catalog, err := scopecatalog.Build(root)
	if err != nil {
		return []rules.Finding{finding("PROJECT_SCOPE_VOCABULARY", "error", fmt.Sprintf("build scope catalog: %v", err), filepath.ToSlash(filepath.Join("cli", "manifest.json")), "Repair the CLI manifests so the repository scope vocabulary can be derived.")}
	}

	var out []rules.Finding
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			// Only authoritative source participates in the vocabulary. Retained
			// work snapshots under .vrooli, dependency trees, and generated output
			// carry copies of Go sources whose scopes are owned elsewhere; walking
			// them made this rule take tens of seconds on a mature checkout.
			if strings.HasPrefix(entry.Name(), "vrooli-build-") {
				if rel, err := filepath.Rel(root, path); err == nil && isBuildSnapshot(rel) {
					return filepath.SkipDir
				}
			}
			switch entry.Name() {
			case "node_modules", "vendor", "dist", "data", "coverage", "evidence", "testdata", "integrationfixture", "fixtures":
				return filepath.SkipDir
			}
			if strings.HasPrefix(entry.Name(), ".") && entry.Name() != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, scope := range concreteScopeLiterals(string(raw)) {
			if catalog.HasScope(scope) {
				continue
			}
			rel, _ := filepath.Rel(root, path)
			out = append(out, finding("PROJECT_SCOPE_VOCABULARY", "error", fmt.Sprintf("relying party enforces unknown concrete scope %q", scope), filepath.ToSlash(rel), "Declare command authority in CLI governance metadata or use an existing catalog scope."))
		}
		return nil
	})
	return out
}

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

func unknownConcreteScopes(catalog scopecatalog.Catalog, source string) []string {
	var unknown []string
	for _, scope := range concreteScopeLiterals(source) {
		if !catalog.HasScope(scope) {
			unknown = append(unknown, scope)
		}
	}
	return unknown
}
