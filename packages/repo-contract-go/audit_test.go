package repocontract

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

// TestNoManifestPathLiteralJoins enforces the Phase 1 drift-impossibility
// property: the literal strings "docs/manifest.json" and "cli/manifest.json"
// must not appear in non-test source code under the contract's code roots
// outside the packages/repo-contract-go/ helpers and the contract invariant
// checker.
// Consumers must resolve manifest paths through the Scenario*Manifest* helpers
// instead of carrying their own path authority.
func TestNoManifestPathLiteralJoins(t *testing.T) {
	repoRoot := testkitgo.ProjectRoot(t)

	needles := []string{`"docs/manifest.json"`, `"cli/manifest.json"`}

	// Directories pruned during walk (entire subtree skipped).
	prunedDirs := map[string]bool{
		"data":     true,
		"coverage": true,
		"dist":     true,
		"build":    true,
		".next":    true,
		".cache":   true,
		".turbo":   true,
		"gen":      true, // generated proto trees
	}

	// Specific paths (repo-root-relative, slash) excluded from the literal check.
	allowlist := map[string]bool{
		"internal/repocontractcheck/checks.go":    true,
		"packages/repo-contract-go/audit_test.go": true,
		"packages/repo-contract-go/manifests.go":  true,
		// This function asserts the canonical contract values themselves; the
		// literals are the subject of the assertion, not a runtime path join.
		"scenarios/structure-health/api/internal/packs/targetpack/project.go": true,
	}

	// Allowlist directory prefixes (repo-root-relative, slash). The helpers
	// package legitimately mentions the fallback literals.
	allowlistPrefixes := []string{
		"packages/repo-contract-go/",
	}

	// Code extensions only — the audit enforces against code-level path joins.
	// Documentation (markdown) and declarative config (JSON/YAML schemas with
	// `default` values referencing the path) are out of scope; they cannot
	// import the helpers and their literal mentions are content, not drift.
	scanExt := map[string]bool{
		".go":   true,
		".ts":   true,
		".tsx":  true,
		".js":   true,
		".jsx":  true,
		".py":   true,
		".rs":   true,
		".java": true,
		".kt":   true,
		".sh":   true,
		".bash": true,
		".rb":   true,
	}

	type hit struct {
		path string
		line int
		text string
	}
	var hits []hit

	// Only source is audited; see Contract.WalkSource for why documentation
	// evidence trees are excluded.
	contract, err := LoadDefault(repoRoot)
	if err != nil {
		t.Fatalf("load repo contract: %v", err)
	}
	walk := func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if prunedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if allowlist[rel] {
			return nil
		}
		for _, prefix := range allowlistPrefixes {
			if strings.HasPrefix(rel, prefix) {
				return nil
			}
		}
		if !scanExt[strings.ToLower(filepath.Ext(rel))] {
			return nil
		}
		// Test fixtures, specs and generated source are not production path
		// authorities. Scanning their contract vocabulary creates false positives.
		if !isManifestAuditProductionSource(path, rel) {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 4*1024*1024)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			for _, needle := range needles {
				if strings.Contains(line, needle) {
					hits = append(hits, hit{path: rel, line: lineNo, text: strings.TrimSpace(line)})
				}
			}
		}
		return nil
	}
	if err := contract.WalkSource(repoRoot, walk); err != nil {
		t.Fatalf("walk source: %v", err)
	}

	if len(hits) == 0 {
		return
	}
	t.Errorf("found %d literal manifest-path references; use repo-contract Scenario*Manifest* helpers, or add a narrow audit exception only for contract assertions:", len(hits))
	for _, h := range hits {
		t.Errorf("  %s:%d: %s", h.path, h.line, h.text)
	}
}

func isManifestAuditProductionSource(path, rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	if strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for lines := 0; lines < 10 && scanner.Scan(); lines++ {
		line := strings.TrimSpace(scanner.Text())
		if (strings.Contains(line, "Code generated") && strings.Contains(line, "DO NOT EDIT")) || strings.Contains(line, "@generated") {
			return false
		}
	}
	return true
}

func TestManifestAuditSkipsTestAndGeneratedSources(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		body string
		want bool
	}{
		{name: "test source", file: "CLIProcessDeclarations.test.tsx", body: `const path = "cli/manifest.json"`, want: false},
		{name: "generated source", file: "validation.pb.go", body: "// Code generated by protoc-gen-go. DO NOT EDIT.\nconst path = \"cli/manifest.json\"", want: false},
		{name: "production source", file: "resolver.go", body: `const path = "cli/manifest.json"`, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.file)
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := isManifestAuditProductionSource(path, filepath.ToSlash(tc.file)); got != tc.want {
				t.Fatalf("isManifestAuditProductionSource() = %t, want %t", got, tc.want)
			}
		})
	}
}
