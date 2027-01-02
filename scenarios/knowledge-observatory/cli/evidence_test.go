package main

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"

	"knowledge-observatory/cli/domains"
	"knowledge-observatory/cli/domains/knowledgebase"
	"knowledge-observatory/cli/internal/support"
)

// TestPrimitiveEvidenceArtifactCurrent keeps the generated architecture proof
// aligned with the manifest and the command handlers that the CLI actually
// registers. Registration wires closures only; it never invokes a command.
func TestPrimitiveEvidenceArtifactCurrent(t *testing.T) {
	cliapptest.RequirePrimitiveEvidence(t, cliapp.EvidenceArtifactPath(".."), evidenceInput(t), os.Getenv("UPDATE_CLI_EVIDENCE") == "1")
}

func TestEveryDeclaredPrimitiveHasEvidence(t *testing.T) {
	input := evidenceInput(t)
	artifact, err := cliapp.BuildPrimitiveEvidence(input)
	if err != nil {
		t.Fatalf("build primitive evidence: %v", err)
	}
	observed := artifact.ObservedPrimitives()
	manifest, err := cliapp.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			declared := command.Architecture.CommandArchitecture().Primitive
			if declared == "" {
				continue
			}
			path := group.Name + " " + command.Name
			if group.Flat {
				path = command.Name
			}
			actual, ok := observed[path]
			if !ok || cliapp.ClassifyPrimitiveEvidence(declared, actual) != cliapp.EvidenceVerified {
				t.Errorf("command %q declares %q but observed primitive is %q", path, declared, actual)
			}
		}
	}
}

func evidenceInput(t *testing.T) cliapp.EvidenceExportInput {
	t.Helper()

	group, err := knowledgebase.Register(nil, manifestBytes)
	if err != nil {
		t.Fatalf("assemble knowledge-base commands: %v", err)
	}
	flat := domains.CommandGroups(support.Dependencies{})
	var topLevel []cliapp.Command
	for _, commandGroup := range flat {
		topLevel = append(topLevel, commandGroup.Commands...)
	}
	return cliapp.EvidenceExportInput{
		Scenario:    appName,
		ManifestRaw: manifestBytes,
		Groups:      []cliapp.SubcommandGroup{group},
		TopLevel:    topLevel,
	}
}
