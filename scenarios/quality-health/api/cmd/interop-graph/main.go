// Command interop-graph refreshes the source-derived production boundary graph.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"quality-health/internal/contractscan"

	"github.com/vrooli/envkit-go"
)

func main() {
	root := flag.String("root", "", "repository root (defaults to current directory or an ancestor)")
	output := flag.String("output", "docs/internal/platform/interoperability/fleet-graph.json", "graph path relative to repository root")
	check := flag.Bool("check", false, "fail if the checked-in graph differs from current source")
	readiness := flag.Bool("readiness", false, "also fail when current boundary rows have unresolved readiness findings")
	flag.Parse()
	repo := *root
	if repo == "" {
		var err error
		repo, err = findRoot()
		if err != nil {
			fatal(err)
		}
	}
	if err := verifyProgramRuntimeExport(repo); err != nil {
		fatal(err)
	}
	graph, err := contractscan.BuildBoundaryGraph(repo)
	if err != nil {
		fatal(err)
	}
	data, err := json.MarshalIndent(graph, "", "  ")
	if err != nil {
		fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join(repo, filepath.FromSlash(*output))
	if *check || *readiness {
		current, err := os.ReadFile(path)
		if err != nil {
			fatal(err)
		}
		if string(current) != string(data) {
			fmt.Fprintln(os.Stderr, "inter-scenario fleet graph is stale; run `cd scenarios/quality-health/api && GOWORK=off go run ./cmd/interop-graph` and review the generated diff")
			os.Exit(1)
		}
		fmt.Printf("fleet graph current: %d boundary records\n", len(graph.Edges))
		if !*readiness {
			return
		}
		findings, err := contractscan.BoundaryReadinessFindings(repo, graph.Edges)
		if err != nil {
			fatal(err)
		}
		if len(findings) != 0 {
			counts := map[string]int{}
			for _, finding := range findings {
				counts[finding.Code]++
			}
			codes := make([]string, 0, len(counts))
			for code := range counts {
				codes = append(codes, code)
			}
			sort.Strings(codes)
			fmt.Fprintf(os.Stderr, "Quality Health interop readiness has %d findings and is not migration-ready:\n", len(findings))
			for _, code := range codes {
				fmt.Fprintf(os.Stderr, "  %s: %d\n", code, counts[code])
			}
			for _, finding := range findings {
				if finding.Code == "INTEROP_HARDCODED_SCENARIO_ADDRESS" {
					fmt.Fprintf(os.Stderr, "  %s: %s. %s\n", finding.Location, finding.Message, finding.Remediation)
				} else if strings.HasPrefix(finding.Code, "INTEROP_EDGE_CLASS_COVERAGE_") || strings.HasPrefix(finding.Code, "INTEROP_NOTIFICATION_") {
					fmt.Fprintf(os.Stderr, "  %s [%s]: %s. %s\n", finding.Location, contractscan.FindingWorkstreamOwner(finding.Code), finding.Message, finding.Remediation)
				}
			}
			fmt.Fprintln(os.Stderr, "Review fleet edges/cohorts and notification categories/manifests using each finding's remediation. Unknown and arbitrary policy labels cannot pass.")
			os.Exit(1)
		}
		return
	}
	if err := atomicWrite(path, data); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %d boundary records to %s\n", len(graph.Edges), path)
}

// verifyProgramRuntimeExport delegates row authority to Program Runtime's
// registry owner before Quality Health consumes the generated capability
// inventory. This keeps manifest admission rules in one module while making
// both local refresh/check commands enforce the same parity gate as CI.
func verifyProgramRuntimeExport(repo string) error {
	service := filepath.Join(repo, "scenarios", "program-runtime", ".vrooli", "service.json")
	if _, err := os.Stat(service); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	apiDir := filepath.Join(repo, "scenarios", "program-runtime", "api")
	cmd := exec.Command("go", "run", "./cmd/boundary-inventory", "--check")
	cmd.Dir = apiDir
	cmd.Env = withoutEnv(os.Environ(), "GOWORK")
	cmd.Env = append(cmd.Env, "GOWORK=off")
	cmd.Env = envkit.Toolchain(envkit.Env(cmd.Env), envkit.ToolchainOptions{})
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("Program Runtime admitted-boundary owner check failed: %w", err)
	}
	return nil
}

func withoutEnv(env []string, key string) []string {
	prefix := key + "="
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func findRoot() (string, error) {
	path, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(path, ".vrooli", "repo-contract.json")); err == nil {
			return path, nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", fmt.Errorf("repository root not found; pass --root")
		}
		path = parent
	}
}

func fatal(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(2) }

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
