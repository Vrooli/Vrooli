// Package catalogbuild owns the typed Go seam for the catalog generator.
// The JavaScript projections remain the implementation because they already
// own package export and TypeScript graph semantics; callers do not need to
// know that there are multiple internal projection steps.
package catalogbuild

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Options selects what Build derives. With no Assets it is the whole-library
// build. With Assets (asset directory names) it re-derives only what those
// assets own, which is what an authoring operation needs to leave the catalog
// current without touching anyone else's files.
//
// Releases (with Assets) also re-derives the assets' entries in the package
// export map. A publication sets it, because a release is what the map lists;
// a draft never changes it. A scoped Check always judges those entries.
type Options struct {
	Check    bool
	Assets   []string
	Releases bool
}

type Report struct {
	Generator string `json:"generator"`
	Check     bool   `json:"check"`
	Status    string `json:"status"`
	Output    string `json:"output,omitempty"`
}

// Available reports whether the repository at root carries the catalog
// generator. Isolated fixture libraries do not, and have nothing to derive.
func Available(root string) bool {
	_, err := os.Stat(generatorScript(root))
	return err == nil
}

func generatorScript(root string) string {
	return filepath.Join(root, "packages", "react-component-library", "tooling", "catalog-build.mjs")
}

// Build runs the single public catalog generator. It is deliberately rooted
// at an explicit repository path and never falls back to the process cwd.
func Build(root string, options Options) (Report, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "." || root == "" {
		return Report{}, errors.New("catalog build root is required")
	}
	script := generatorScript(root)
	if _, err := os.Stat(script); err != nil {
		return Report{}, fmt.Errorf("catalog generator: %w", err)
	}
	args := []string{script}
	if options.Check {
		args = append(args, "--check")
	}
	if options.Releases {
		args = append(args, "--releases")
	}
	for _, asset := range options.Assets {
		args = append(args, "--asset", asset)
	}
	cmd := exec.Command("node", args...)
	cmd.Dir = root
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	runErr := cmd.Run()
	report := Report{Check: options.Check, Output: output.String()}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		if err := json.Unmarshal([]byte(line), &report); err == nil {
			break
		}
	}
	if runErr != nil {
		return report, fmt.Errorf("catalog generator failed: %w\n%s", runErr, strings.TrimSpace(output.String()))
	}
	if report.Status == "" {
		return report, errors.New("catalog generator returned no status")
	}
	return report, nil
}
