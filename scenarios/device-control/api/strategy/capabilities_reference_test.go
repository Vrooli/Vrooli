package strategy

import (
	"os"
	"strings"
	"testing"
)

// The hand-written "Expected strategy matrix" must name only real capabilities,
// so a rename cannot leave the reference claiming a capability the code does not
// declare.
func TestExpectedStrategyMatrixOnlyNamesKnownCapabilities(t *testing.T) {
	raw, err := os.ReadFile("../../docs/reference/capabilities.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(raw), "## Expected strategy matrix")
	if !ok {
		t.Fatal("missing expected strategy matrix heading")
	}
	section, _, ok = strings.Cut(section, "\n## ")
	if !ok {
		t.Fatal("missing end of expected strategy matrix section")
	}
	known := map[string]bool{}
	for _, name := range Capabilities() {
		known[name] = true
	}
	// Rows that are not capabilities: the mandatory header and two conceptual
	// rows the matrix documents on purpose.
	allow := map[string]bool{"ID + declaration": true, "push observation": true}

	rows := 0
	for _, line := range strings.Split(section, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(line, "|")
		if len(cells) < 2 {
			continue
		}
		name := strings.ReplaceAll(strings.TrimSpace(cells[1]), "`", "")
		if name == "" || name == "Capability" || strings.HasPrefix(name, "-") || strings.Contains(name, "Expected profile") {
			continue
		}
		if allow[name] {
			continue
		}
		rows++
		if !known[name] {
			t.Errorf("expected strategy matrix names %q, which is not a known capability", name)
		}
	}
	if rows == 0 {
		t.Fatal("expected strategy matrix parsed no capability rows")
	}
}
