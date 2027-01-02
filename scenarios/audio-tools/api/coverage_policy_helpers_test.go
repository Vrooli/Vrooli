package main

import (
	"os"
	"os/exec"
	"regexp"
	"slices"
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
	// Keep the independent race build bounded while the scenario suite runs.
	// Serial linking and one post-exit sleep per package exhausted the suite's
	// time budget on a busy host before it could report any floor violations.
	slices.Sort(packages)
	args := []string{"test", "-p=3"}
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
	if _, configured := os.LookupEnv("GORACE"); !configured {
		cmd.Env = append(cmd.Env, "GORACE=atexit_sleep_ms=0")
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run package coverage: %v\n%s\n%s", err, output, coverageFailures(output))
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

// Test Genie keeps the tail of a failing test. Keep the first failing test
// and package visible even if many successful packages follow it.
func coverageFailures(output []byte) string {
	failures := regexp.MustCompile(`(?m)^(?:--- FAIL: |FAIL[ \t]+|panic: |WARNING: DATA RACE).*$`)
	return strings.Join(failures.FindAllString(string(output), 6), "\n")
}

func TestCoverageFailures(t *testing.T) {
	report := "--- FAIL: TestAudio (0.03s)\n    audio_test.go:1: failed\nFAIL\taudio-tools/handlers/stt\t0.2s\n" +
		strings.Repeat("ok  \taudio-tools/other\t1.0s\tcoverage: 95.0% of statements\n", 40) + "FAIL\n"
	if got := coverageFailures([]byte(report)); got != "--- FAIL: TestAudio (0.03s)\nFAIL\taudio-tools/handlers/stt\t0.2s" {
		t.Fatalf("missing coverage failure details: %q", got)
	}
}
