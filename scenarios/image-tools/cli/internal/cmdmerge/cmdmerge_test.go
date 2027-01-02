package cmdmerge

import (
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestOverlayResolvesAliasesWithoutReordering(t *testing.T) {
	group := cliapp.SubcommandGroup{Name: "sample", Subcommands: []cliapp.Command{{Name: "first", Aliases: []string{"one"}}, {Name: "second"}}}
	if got := Overlay(group, nil); got.Subcommands[0].Name != "first" {
		t.Fatal("empty overlay changed ordering")
	}
	got := Overlay(group, []cliapp.Command{{Name: "one", Description: "custom"}, {Name: "third", Aliases: []string{"three"}}, {Name: "three", Description: "last"}})
	if len(got.Subcommands) != 3 || got.Subcommands[0].Description != "custom" || got.Subcommands[1].Name != "second" || got.Subcommands[2].Description != "last" {
		t.Fatalf("unexpected alias resolution: %#v", got.Subcommands)
	}
}
