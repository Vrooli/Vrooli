package main

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func assertCoverageFloors(t *testing.T, floors map[string]int, extraArgs []string) {
	t.Helper()
	packages := make([]string, 0, len(floors))
	for pkg := range floors {
		packages = append(packages, "./"+strings.TrimPrefix(pkg, "audio-tools/"))
	}
	// Serial package execution keeps this nested race+coverage sweep stable while
	// the outer scenario suite is testing packages in parallel. The floor is
	// about coverage, not maximum test-runner fan-out.
	args := []string{"test", "-p=1"}
	args = append(args, extraArgs...)
	args = append(args, "-race", "-cover", "-timeout", "300s")
	args = append(args, packages...)
	cmd := exec.Command("go", args...)
	// The outer Test Genie command can run this floor check alongside the same
	// package tests under -coverpkg. Give the nested test processes their own
	// temp root so identical t.TempDir names cannot collide across processes.
	tempRoot := t.TempDir()
	cmd.Env = make([]string, 0, len(os.Environ())+3)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, "TMPDIR") || strings.EqualFold(key, "TMP") || strings.EqualFold(key, "TEMP") {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "TMPDIR="+tempRoot, "TMP="+tempRoot, "TEMP="+tempRoot)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run package coverage: %v\n%s", err, output)
	}

	coverageLine := regexp.MustCompile(`(?m)^ok\s+(audio-tools/\S+).*coverage:\s+([0-9]+(?:\.[0-9]+)?)%`)
	seen := make(map[string]float64, len(floors))
	for _, match := range coverageLine.FindAllStringSubmatch(string(output), -1) {
		coverage, parseErr := strconv.ParseFloat(match[2], 64)
		if parseErr == nil {
			seen[match[1]] = coverage
		}
	}
	for pkg, floor := range floors {
		coverage, found := seen[pkg]
		if !found {
			t.Errorf("%s: coverage result missing", pkg)
			continue
		}
		if coverage < float64(floor) {
			t.Errorf("%s: %.1f%% coverage is below the %d%% floor", pkg, coverage, floor)
		}
	}
}
