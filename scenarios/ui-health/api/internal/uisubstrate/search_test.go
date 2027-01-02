package uisubstrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchFindsBoundedSharedUIAnatomyAndProvenance(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "scenarios", "sample-ui", "ui", "src")
	files := map[string]string{
		"App.tsx":                 `import { Button } from "./components/Button"; import { useEscapeKey } from "./hooks/useEscapeKey"; import { ThemeProvider } from "./theme/ThemeProvider"; import { client } from "./api/client"; export function App() { useEscapeKey(); return [Button, ThemeProvider, client]; }`,
		"components/Button.tsx":   `export function Button() { return null; }`,
		"hooks/useEscapeKey.ts":   `export function useEscapeKey() { return "escape dismissal"; }`,
		"theme/ThemeProvider.tsx": `import { createContext, useContext } from "react"; const ThemeContext = createContext(null); export function ThemeProvider() { return ThemeContext.Provider; } export function useTheme() { return useContext(ThemeContext); }`,
		"api/client.ts":           `import { createClient } from "@connectrpc/connect"; import { createScenarioConnectTransport, resolveApiBase } from "@vrooli/api-base"; export const transport = createScenarioConnectTransport({ baseUrl: resolveApiBase() }); export const client = createClient(transport);`,
	}
	for rel, body := range files {
		path := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct{ query, id, category string }{
		{"shared hook Escape keyboard useEscapeKey", "sample-ui:substrate:ui/src/hooks/useEscapeKey.ts", "hook"},
		{"theme context provider state ThemeProvider", "sample-ui:substrate:ui/src/theme/ThemeProvider.tsx", "context_provider"},
		{"API client Connect transport resolveApiBase", "sample-ui:substrate:ui/src/api/client.ts", "api_client"},
		{"shared component Button", "sample-ui:substrate:ui/src/components/Button.tsx", "shared_component"},
	}
	for _, tc := range cases {
		got := Search(root, "sample-ui", tc.query, 10)
		found := false
		for _, r := range got.Results {
			if r.ID == tc.id {
				found = true
				if r.Category != tc.category || len(r.Evidence) < 1 || r.Evidence[0].SHA256 == "" || r.Evidence[0].Role != "source" {
					t.Fatalf("incomplete anatomy evidence: %+v", r)
				}
				if tc.category != "composition_root" && r.Attestation != "DERIVED" {
					t.Fatalf("expected static-use derivation: %+v", r)
				}
				if tc.category != "composition_root" && (len(r.Evidence) < 2 || r.Evidence[1].Role != "static_import_reference" || r.Evidence[1].Path != "ui/src/App.tsx" || r.Evidence[1].Line != 1 || r.Evidence[1].SHA256 == "") {
					t.Fatalf("static import-reference claim lacks source provenance: %+v", r.Evidence)
				}
			}
		}
		if !found {
			t.Errorf("query %q missed %s: %+v", tc.query, tc.id, got)
		}
	}
	negative := Search(root, "sample-ui", "underwater invoice chlorophyll", 5)
	if len(negative.Results) != 0 || len(negative.Degradations) == 0 {
		t.Fatalf("negative query should return explicit degradation: %+v", negative)
	}
	if got := Search(root, "sample-ui", "Escape keyboard", 5); !strings.HasPrefix(got.Scope, "scenario:sample-ui ui/src;") {
		t.Fatalf("scope should identify the selected scenario: %q", got.Scope)
	}
}

func TestSearchBoundsScenarioAndReportsUnavailableCategories(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "scenarios", "sample-ui", "ui", "src")
	if err := os.MkdirAll(base, 0755); err != nil {
		t.Fatal(err)
	}
	got := Search(root, "../outside", "hook", 5)
	if len(got.Results) != 0 || len(got.Degradations) == 0 {
		t.Fatalf("invalid scope should degrade: %+v", got)
	}
	got = Search(root, "sample-ui", "hook", 5)
	if len(got.Results) != 0 || len(got.Degradations) < 2 {
		t.Fatalf("empty source should report absence/degradation: %+v", got)
	}
}
