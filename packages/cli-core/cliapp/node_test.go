package cliapp

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

// nodeTestApp has a plain command, a subcommand and a default subcommand, the
// three ways a command is reached.
func nodeTestApp(routes bool, ran *[]string) *App {
	record := func(name string) func([]string) error {
		return func([]string) error { *ran = append(*ran, name); return nil }
	}
	return NewApp(AppOptions{
		Name:       "fixture",
		RoutesNode: routes,
		Commands:   []CommandGroup{{Title: "All", Commands: []Command{{Name: "status", Run: record("status")}}}},
		SubcommandGroups: []SubcommandGroup{{
			Name: "tasks", DefaultSubcommand: "find",
			Subcommands: []Command{{Name: "list", Run: record("tasks list")}, {Name: "find", Run: record("tasks find")}},
		}},
	})
}

func TestNodeIsRefusedHoweverTheCommandIsReached(t *testing.T) {
	for _, args := range [][]string{
		{"--node", "zz-made-up", "status"},
		{"--no-color", "--node", "zz-made-up", "tasks", "list"},
		{"--node", "zz-made-up", "tasks", "free text for the default command"},
		{"--node", "zz-made-up", "status", "--help"},
		{"--node", "zz-made-up", "no-such-command"},
		{"--node", "zz-made-up"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var ran []string
			var out bytes.Buffer
			err := nodeTestApp(false, &ran).RunWithWriters(args, &out, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "only answers for this computer") || !strings.Contains(err.Error(), "zz-made-up") {
				t.Fatalf("error = %v, want a refusal that names the computer", err)
			}
			if len(ran) > 0 || out.Len() > 0 {
				t.Fatalf("ran %v and printed %q, want this computer to stay silent", ran, out.String())
			}
		})
	}
}

func TestNodeRefusalDoesNotStickToTheNextCommand(t *testing.T) {
	var ran []string
	app := nodeTestApp(false, &ran)
	if err := app.RunWithWriters([]string{"--node", "elsewhere", "status"}, io.Discard, io.Discard); err == nil {
		t.Fatal("want a refusal")
	}
	if err := app.RunWithWriters([]string{"status"}, io.Discard, io.Discard); err != nil || len(ran) != 1 {
		t.Fatalf("local command after a refusal: ran %v, error %v", ran, err)
	}
}

func TestNodeAfterTheCommandBelongsToTheCommand(t *testing.T) {
	var ran []string
	if err := nodeTestApp(false, &ran).RunWithWriters([]string{"tasks", "list", "--node", "n1"}, io.Discard, io.Discard); err != nil || len(ran) != 1 {
		t.Fatalf("a command's own --node option: ran %v, error %v", ran, err)
	}
}

func TestBlankNodeIsAMistakeNotThisComputer(t *testing.T) {
	for _, value := range []string{"", "  "} {
		if _, err := ParseGlobalFlags([]string{"--node", value, "status"}, &GlobalOptions{}, nil); err == nil {
			t.Fatalf("--node %q was read as this computer", value)
		}
	}
}

func TestAppThatRoutesReceivesTheNode(t *testing.T) {
	var got string
	app := NewApp(AppOptions{
		Name: "fixture", RoutesNode: true,
		Preflight: func(_ Command, global GlobalOptions) error { got = global.Node; return nil },
		Commands:  []CommandGroup{{Commands: []Command{{Name: "status", Run: func([]string) error { return nil }}}}},
	})
	if err := app.RunWithWriters([]string{"--node", "minimouse", "status"}, io.Discard, io.Discard); err != nil || got != "minimouse" {
		t.Fatalf("node = %q, error %v", got, err)
	}
}

func TestHelpOffersNodeOnlyWhereItWorks(t *testing.T) {
	for _, routes := range []bool{false, true} {
		var ran []string
		var out bytes.Buffer
		if err := nodeTestApp(routes, &ran).RunWithWriters([]string{"--help"}, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "--node"); got != routes {
			t.Fatalf("routes=%t: help mentions --node = %t", routes, got)
		}
	}
}

func TestScenarioAppPassesTheRefusalAndTheSeamThrough(t *testing.T) {
	for _, routes := range []bool{false, true} {
		t.Setenv("HOME", t.TempDir())
		app, err := NewStandardScenarioApp(StandardScenarioOptions{Name: "fixture", RoutesNode: routes, AllowAnonymous: true,
			CommandGroups: func(*ScenarioApp) []CommandGroup {
				return []CommandGroup{{Commands: []Command{{Name: "local", Run: func([]string) error { return nil }}}}}
			}})
		if err != nil {
			t.Fatal(err)
		}
		err = app.CLI.RunWithWriters([]string{"--node", "elsewhere", "local"}, io.Discard, io.Discard)
		if routes && err != nil {
			t.Fatalf("an app that routes was refused: %v", err)
		}
		if !routes && (err == nil || !strings.Contains(err.Error(), "vrooli scenario status elsewhere/fixture")) {
			t.Fatalf("error = %v, want what does work across computers", err)
		}
	}
}
