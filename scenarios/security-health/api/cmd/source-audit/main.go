// Command source-audit runs advisory checks on explicit local source trees.
// These heuristics are intentionally separate from the R1 gate.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"security-health/internal/validation"
)

type rule struct {
	VulnerabilityPattern
	re *regexp.Regexp
}

var rules = func() []rule {
	var out []rule
	for _, p := range append(vulnerabilityPatterns, piiVulnerabilityPatterns...) {
		out = append(out, rule{p, regexp.MustCompile(p.Pattern)})
	}
	return out
}()

func audit(root string, out io.Writer) error {
	enc := json.NewEncoder(out)
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if path == root {
				return fmt.Errorf("expected a regular file or directory")
			}
			return nil
		}
		if d.IsDir() {
			if path != root {
				switch d.Name() {
				case ".git", "node_modules", "vendor", "dist", "build", "target", ".vrooli", "coverage", "data":
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if path != root {
			switch strings.ToLower(filepath.Ext(path)) {
			case ".go", ".sh", ".py", ".js", ".jsx", ".ts", ".tsx", ".rs", ".java", ".yaml", ".yml", ".json", ".toml", ".env", ".sql", ".php", ".rb", ".html", ".vue", ".svelte", ".conf":
			default:
				if d.Name() != "Dockerfile" && d.Name() != "Makefile" {
					return nil
				}
			}
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if path == root {
			name = d.Name()
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		const limit = 4 << 20
		b, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return err
		}
		if len(b) > limit {
			return fmt.Errorf("%s exceeds the 4 MiB scan limit", name)
		}
		if bytes.Contains(b, []byte{0}) {
			return nil
		}
		lines := strings.Split(string(b), "\n")
		ctx := newFileScanContext(name, lines)
		for _, r := range rules {
			if !r.re.Match(b) {
				continue
			}
			for i, line := range lines {
				if contextAwareFilter(ctx, i+1, r.Type) || !r.re.MatchString(line) {
					continue
				}
				class := validation.FindingSAST
				if r.Type == "hardcoded_secret" || r.Type == "pii_aws_key" || r.Type == "database_url_hardcoded" {
					class = validation.FindingSecret
				}
				finding := validation.Finding{
					RuleID: "source-audit." + r.Type, Severity: validation.NormalizeSeverity(r.Severity), Title: r.Title,
					Description: r.Description, Remediation: r.Recommendation, FilePath: fmt.Sprintf("%s:%d", name, i+1),
					Scanner: "source-audit", Owner: "security-health", Class: class, FixClass: validation.FixManual, PolicyImpact: "advisory",
				}
				if err := enc.Encode(finding); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: source-audit <source-directory-or-file>")
		os.Exit(2)
	}
	if err := audit(os.Args[1], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
