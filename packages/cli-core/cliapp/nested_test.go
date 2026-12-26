package cliapp

import (
	"bytes"
	"strings"
	"testing"
)

func TestNestedCommandsPreserveScopeAndCanonicalHelp(t *testing.T) {
	var name string
	var calls int
	group := SubcommandGroup{Name: "browser", NeedsAPI: true, Groups: []SubcommandGroup{{
		Name: "workflows", Aliases: []string{"flows"}, Subcommands: []Command{{
			Name: "list", Run: func([]string) error { calls++; return nil },
		}},
	}}}
	app := NewApp(AppOptions{Name: "control", SubcommandGroups: []SubcommandGroup{group}, Preflight: func(c Command, _ GlobalOptions) error { name = c.Name; return nil }})
	var stdout, stderr bytes.Buffer
	if err := app.RunWithWriters([]string{"browser", "flows", "help"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if name != "" || calls != 0 || !strings.Contains(stdout.String(), "control browser workflows") {
		t.Fatalf("help %q calls=%d preflight=%q", stdout.String(), calls, name)
	}
	for _, alias := range []string{"flows", "workflows"} {
		name = ""
		if err := app.Run([]string{"browser", alias, "list"}); err != nil {
			t.Fatal(err)
		}
		if name != "browser workflows list" {
			t.Fatalf("inherited preflight=%q", name)
		}
	}
	if calls != 2 || group.Groups[0].Name != "workflows" {
		t.Fatal("dispatch mutated the command tree")
	}
}

func TestNestedEvidenceIncludesFlatChildAndOrphan(t *testing.T) {
	raw := []byte(`{"name":"ctl","groups":[{"name":"browser","groups":[{"name":"workflow","commands":[{"name":"list","binding":{"kind":"connect-rpc","service":"Workflow","method":"List"}}]},{"name":"helpers","flat":true,"commands":[{"name":"status","binding":{"kind":"connect-rpc","service":"Health","method":"Read"}}]}]}]}`)
	group := SubcommandGroup{Name: "browser", Subcommands: []Command{{Name: "status"}}, Groups: []SubcommandGroup{{Name: "workflow", Subcommands: []Command{{Name: "list"}}, OrphanBindings: []string{"Unused"}}}}
	got, err := BuildPrimitiveEvidence(EvidenceExportInput{Scenario: "ctl", ManifestRaw: raw, Groups: []SubcommandGroup{group}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Commands) != 2 || got.Commands[0].Path != "browser status" || got.Commands[0].Binding != "Health.Read" || got.Commands[1].Path != "browser workflow list" || got.Commands[1].Binding != "Workflow.List" {
		t.Fatalf("unexpected evidence: %+v", got.Commands)
	}
	if len(got.OrphanBindings) != 1 || got.OrphanBindings[0] != "browser workflow Unused" {
		t.Fatalf("orphan paths: %v", got.OrphanBindings)
	}
}
