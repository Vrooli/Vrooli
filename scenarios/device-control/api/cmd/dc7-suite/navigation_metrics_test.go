package main

import (
	"strings"
	"testing"
)

func TestCSVEmitsNavigationMemoryMicroseconds(t *testing.T) {
	result := row{NavigationMemoryUS: 1234, NavigationMemoryHit: true, NavigationPathLength: 2}
	record := result.csvRecord(1)
	if len(record) != len(header) {
		t.Fatalf("CSV fields=%d header fields=%d", len(record), len(header))
	}
	for index, column := range header {
		if column == "navigation_memory_us" {
			if record[index] != "1234" {
				t.Fatalf("navigation_memory_us=%q, want 1234", record[index])
			}
			return
		}
	}
	t.Fatal("navigation_memory_us column is missing")
}

func TestScorecardReportsGraphLookupSeparateFromDecision(t *testing.T) {
	var output strings.Builder
	rows := []row{{
		Route: "direct_agent_baseline", Success: true, WallMS: 50, DecisionMS: 4,
		NavigationMemoryUS: 1234, NavigationMemoryHit: true, NavigationPathLength: 2,
		CostUSD: "0",
	}}
	if err := writeScorecardSummary(&output, "0.4.0", "api36-emulator", 1201, 1, []string{"direct_agent_baseline"}, rows); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	for _, expected := range []string{"Median graph lookup µs", "## Navigation-memory graph lookup", "| direct_agent_baseline | 1 | 1 | 0 | 50 | — | 4 | 1234 |", "| direct_agent_baseline | 1 | 1 | 1234 | 2 |"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("scorecard does not contain %q:\n%s", expected, text)
		}
	}
}
