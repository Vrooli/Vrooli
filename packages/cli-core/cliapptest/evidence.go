package cliapptest

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

// RequirePrimitiveEvidence keeps a scenario's committed static primitive-evidence
// artifact honest. It builds fresh evidence from the scenario's assembled command
// tree (which never executes a handler) and either (re)writes the artifact or
// asserts the committed file already matches:
//
//   - update=true  → (re)write path from freshly built evidence. Wire this to an
//     env toggle (e.g. UPDATE_CLI_EVIDENCE=1) so a maintainer can regenerate.
//   - update=false → fail if the committed artifact is missing or stale. This is
//     the CI guard that catches an artifact drifting from the manifest/handlers.
//
// Because the artifact is committed, CLI Health can read it statically to award
// verified L4 without ever running the scenario's commands (plan decision D1).
func RequirePrimitiveEvidence(tb testing.TB, path string, input cliapp.EvidenceExportInput, update bool) {
	tb.Helper()
	// Evidence is never regenerated over a command tree with a missing handler:
	// the runtime tolerates one in flight, the repository does not.
	RequireAllHandlers(tb, input.Groups)

	artifact, err := cliapp.BuildPrimitiveEvidence(input)
	if err != nil {
		tb.Fatalf("build primitive evidence for %q: %v", input.Scenario, err)
		return
	}
	want, err := cliapp.MarshalPrimitiveEvidence(artifact)
	if err != nil {
		tb.Fatalf("marshal primitive evidence for %q: %v", input.Scenario, err)
		return
	}

	if update {
		if err := cliapp.WritePrimitiveEvidence(path, artifact); err != nil {
			tb.Fatalf("write primitive evidence %q: %v", path, err)
		}
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("read committed primitive evidence %q: %v (regenerate by running this test with UPDATE_CLI_EVIDENCE=1)", path, err)
		return
	}
	if !bytes.Equal(got, want) {
		tb.Fatalf("committed primitive evidence %q is stale — regenerate by running this test with UPDATE_CLI_EVIDENCE=1", path)
	}
}

// RequireAllHandlers fails when an assembled command tree has a manifest
// command with no handler or a handler no manifest command binds. At runtime
// both are tolerated (cliapp registers the command as unavailable, so one verb
// in flight cannot take down the whole CLI); in a test they are a defect, so a
// scenario's evidence test calls this (RequirePrimitiveEvidence does) and the
// leniency never reaches a commit.
func RequireAllHandlers(tb testing.TB, groups []cliapp.SubcommandGroup) {
	tb.Helper()
	var problems []string
	for _, g := range groups {
		for _, c := range g.Subcommands {
			if binding := c.Unavailable(); binding != "" {
				problems = append(problems, fmt.Sprintf("command %q is declared in the manifest but no handler is registered for %s", strings.TrimSpace(g.Name+" "+c.Name), binding))
			}
		}
		for _, binding := range g.OrphanBindings {
			problems = append(problems, fmt.Sprintf("group %q registers a handler for %s that no manifest command binds", g.Name, binding))
		}
	}
	if len(problems) > 0 {
		tb.Fatalf("command tree is inconsistent:\n  %s", strings.Join(problems, "\n  "))
	}
}
