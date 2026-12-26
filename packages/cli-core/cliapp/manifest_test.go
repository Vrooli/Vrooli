package cliapp

import (
	"errors"
	"strings"
	"testing"
)

const validManifest = `{
  "name": "demo",
  "groups": [
    {
      "name": "notes",
      "description": "Manage notes",
      "commands": [
        {
          "name": "list",
          "description": "List notes",
          "binding": {"kind": "connect-rpc", "service": "NotesService", "method": "ListNotes"},
          "governance": {"effect": "read", "run_eligible": true}
        },
        {
          "name": "create",
          "flags": [
            {"name": "title", "required": true},
            {"name": "body"}
          ],
          "binding": {"kind": "connect-rpc", "service": "NotesService", "method": "CreateNote"},
          "governance": {"effect": "write", "run_eligible": true}
        },
        {
          "name": "get",
          "positionals": [
            {"name": "id", "required": true}
          ],
          "binding": {"kind": "connect-rpc", "service": "NotesService", "method": "GetNote"},
          "governance": {"effect": "read", "run_eligible": true}
        }
      ]
    }
  ]
}`

func okHandler(RunContext) error { return nil }

func TestLoadFromManifestSuccess(t *testing.T) {
	bindings := map[string]func(RunContext) error{
		"NotesService.ListNotes":  okHandler,
		"NotesService.CreateNote": okHandler,
		"NotesService.GetNote":    okHandler,
	}
	group, err := LoadFromManifest([]byte(validManifest), "notes", bindings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if group.Name != "notes" || !group.NeedsAPI {
		t.Fatalf("unexpected group: %+v", group)
	}
	if len(group.Subcommands) != 3 {
		t.Fatalf("expected 3 subcommands; got %d", len(group.Subcommands))
	}
	create := findCommand(t, group, "create")
	if len(create.Args.Flags) != 2 || create.Args.Flags[0].Name != "title" || !create.Args.Flags[0].Required {
		t.Fatalf("create args malformed: %+v", create.Args)
	}
	get := findCommand(t, group, "get")
	if len(get.Args.Positionals) != 1 || !get.Args.Positionals[0].Required {
		t.Fatalf("get args malformed: %+v", get.Args)
	}
}

// A declared command with no handler must not take the whole CLI down: an
// installed binary that fails at startup cannot rebuild itself, so one verb in
// flight would break every caller. The verb registers as unavailable and fails
// only when used.
func TestLoadFromManifestRegistersCommandWithoutHandlerAsUnavailable(t *testing.T) {
	bindings := map[string]func(RunContext) error{
		"NotesService.ListNotes":  okHandler,
		"NotesService.CreateNote": okHandler,
	}
	group, err := LoadFromManifest([]byte(validManifest), "notes", bindings)
	if err != nil {
		t.Fatalf("a missing handler must not fail loading: %v", err)
	}
	if len(group.Subcommands) != 3 {
		t.Fatalf("the unavailable command stays listed; got %d subcommands", len(group.Subcommands))
	}
	if got := findCommand(t, group, "list").Unavailable(); got != "" {
		t.Fatalf("a command with a handler is available; Unavailable() = %q", got)
	}
	get := findCommand(t, group, "get")
	if got := get.Unavailable(); got != "NotesService.GetNote" {
		t.Fatalf("Unavailable() = %q, want the missing binding", got)
	}
	if len(get.Args.Positionals) != 1 || !get.Args.Positionals[0].Required {
		t.Fatalf("an unavailable command keeps its declared arguments: %+v", get.Args)
	}
	if get.NeedsAPIOverride == nil || *get.NeedsAPIOverride {
		t.Fatalf("an unavailable command has nothing to call and must not start the API")
	}
	err = get.RunCtx(NewTestRunContext(TestRunContextOptions{Schema: ArgSchema{}}))
	var unavailable *UnavailableCommandError
	if !errors.As(err, &unavailable) {
		t.Fatalf("using it returns UnavailableCommandError; got %v", err)
	}
	for _, want := range []string{`"notes get"`, "NotesService.GetNote", "rebuild the CLI"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %q", err, want)
		}
	}
}

func TestLoadFromManifestReportsHandlerWithNoCommandAsOrphan(t *testing.T) {
	bindings := map[string]func(RunContext) error{
		"NotesService.ListNotes":  okHandler,
		"NotesService.CreateNote": okHandler,
		"NotesService.GetNote":    okHandler,
		"NotesService.Phantom":    okHandler,
		"NotesService.Ghost":      okHandler,
	}
	group, err := LoadFromManifest([]byte(validManifest), "notes", bindings)
	if err != nil {
		t.Fatalf("an orphan handler must not fail loading: %v", err)
	}
	if got := strings.Join(group.OrphanBindings, ","); got != "NotesService.Ghost,NotesService.Phantom" {
		t.Fatalf("OrphanBindings = %q, want the unbound handlers sorted", got)
	}
}

func TestLoadFromManifestConsistentTreeHasNoUnavailableOrOrphan(t *testing.T) {
	group, err := LoadFromManifest([]byte(validManifest), "notes", map[string]func(RunContext) error{
		"NotesService.ListNotes": okHandler, "NotesService.CreateNote": okHandler, "NotesService.GetNote": okHandler,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(group.OrphanBindings) != 0 {
		t.Fatalf("OrphanBindings = %v", group.OrphanBindings)
	}
	for _, c := range group.Subcommands {
		if c.Unavailable() != "" {
			t.Fatalf("%s is unavailable", c.Name)
		}
	}
}

func TestLoadFromManifestUnknownGroup(t *testing.T) {
	_, err := LoadFromManifest([]byte(validManifest), "missing", map[string]func(RunContext) error{})
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected unknown-group error; got %v", err)
	}
}

func TestLoadFromManifestBuildsLocalBinding(t *testing.T) {
	manifest := []byte(`{"name":"demo","groups":[{"name":"status","flat":true,"commands":[{"name":"status","description":"Show status","binding":{"kind":"local","handler":"status"},"governance":{"effect":"read","run_eligible":true}}]}]}`)
	if _, err := ParseManifest(manifest); err != nil {
		t.Fatalf("ParseManifest() error = %v", err)
	}
	called := false
	group, err := LoadFromManifest(manifest, "status", map[string]func(RunContext) error{
		"status": func(RunContext) error { called = true; return nil },
	})
	if err != nil {
		t.Fatalf("LoadFromManifest() error = %v", err)
	}
	if group.NeedsAPI || len(group.Subcommands) != 1 || group.Subcommands[0].Name != "status" {
		t.Fatalf("local group = %#v, want one API-free status command", group)
	}
	if err := group.Subcommands[0].RunCtx(NewTestRunContext(TestRunContextOptions{Schema: ArgSchema{}})); err != nil {
		t.Fatalf("local command: %v", err)
	}
	if !called {
		t.Fatal("local handler was not invoked")
	}
}

func TestLoadFromManifestAllowsLocalCommandToBypassAPIInAPISubgroup(t *testing.T) {
	manifest := []byte(`{"name":"demo","groups":[{"name":"brief","commands":[{"name":"build","binding":{"kind":"connect-rpc","service":"BriefService","method":"Build"},"governance":{"effect":"read","run_eligible":true}},{"name":"hook","needs_api":false,"binding":{"kind":"local","handler":"hook"},"governance":{"effect":"read","run_eligible":true}}]}]}`)
	group, err := LoadFromManifest(manifest, "brief", map[string]func(RunContext) error{
		"BriefService.Build": func(RunContext) error { return nil },
		"hook":               func(RunContext) error { return nil },
	})
	if err != nil {
		t.Fatalf("LoadFromManifest() error = %v", err)
	}
	if !group.NeedsAPI {
		t.Fatal("mixed group lost its API requirement")
	}
	hook := findCommand(t, group, "hook")
	if hook.NeedsAPIOverride == nil || *hook.NeedsAPIOverride {
		t.Fatalf("hook API override = %v, want explicit false", hook.NeedsAPIOverride)
	}
}

func TestParseManifestAcceptsNestedGroupsAndFindsNestedGroup(t *testing.T) {
	manifest := []byte(`{"name":"demo","groups":[{"name":"runtime","groups":[{"name":"supervisor","commands":[{"name":"status","binding":{"kind":"connect-rpc","service":"RuntimeService","method":"Status"},"governance":{"effect":"read","run_eligible":true}}]}]}]}`)
	parsed, err := ParseManifest(manifest)
	if err != nil {
		t.Fatalf("ParseManifest() error = %v", err)
	}
	group := parsed.FindGroup("supervisor")
	if group == nil || len(group.Commands) != 1 || group.Commands[0].Name != "status" {
		t.Fatalf("nested group = %#v", group)
	}
}

func TestParseManifestRejectsInvalid(t *testing.T) {
	cases := []struct {
		name, manifest, want string
	}{
		{
			name:     "missing name",
			manifest: `{"groups": [{"name":"g","commands":[{"name":"c","binding":{"kind":"connect-rpc","service":"S","method":"M"},"governance":{"effect":"read","run_eligible":true}}]}]}`,
			want:     "name is required",
		},
		{
			name:     "unknown binding kind",
			manifest: `{"name":"d","groups":[{"name":"g","commands":[{"name":"c","binding":{"kind":"rest"},"governance":{"effect":"read","run_eligible":true}}]}]}`,
			want:     "binding.kind",
		},
		{
			name:     "invalid effect",
			manifest: `{"name":"d","groups":[{"name":"g","commands":[{"name":"c","binding":{"kind":"connect-rpc","service":"S","method":"M"},"governance":{"effect":"mutate","run_eligible":true}}]}]}`,
			want:     "governance.effect",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseManifest([]byte(tc.manifest))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q; got %v", tc.want, err)
			}
		})
	}
}

func findCommand(t *testing.T, g SubcommandGroup, name string) Command {
	t.Helper()
	for _, c := range g.Subcommands {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("command %q not found in group %q", name, g.Name)
	return Command{}
}

func TestLoadFromManifestCommandAliases(t *testing.T) {
	bindings := map[string]func(RunContext) error{
		"NotesService.ListNotes":  okHandler,
		"NotesService.CreateNote": okHandler,
		"NotesService.GetNote":    okHandler,
	}
	aliased := strings.Replace(validManifest, `"name": "get",`, `"name": "get", "aliases": ["show"],`, 1)
	group, err := LoadFromManifest([]byte(aliased), "notes", bindings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cmd := findSubcommand(&group, "show"); cmd == nil || cmd.Name != "get" {
		t.Fatalf("alias show resolved to %+v, want get", cmd)
	}

	shadowing := strings.Replace(validManifest, `"name": "get",`, `"name": "get", "aliases": ["list"],`, 1)
	if _, err := LoadFromManifest([]byte(shadowing), "notes", bindings); err == nil || !strings.Contains(err.Error(), `"list" names both list and get`) {
		t.Fatalf("expected alias collision error, got %v", err)
	}
}

func TestLoadFromManifestByNameBindsValidatedCommandsOnce(t *testing.T) {
	var resolved []string
	group, err := LoadFromManifestByName([]byte(validManifest), "notes", func(name string) func(RunContext) error {
		resolved = append(resolved, name)
		return okHandler
	})
	if err != nil || strings.Join(resolved, ",") != "list,create,get" {
		t.Fatalf("resolved = %v, %v", resolved, err)
	}
	create := findCommand(t, group, "create")
	if !create.NeedsAPI || len(create.Args.Flags) != 2 || !create.Args.Flags[0].Required {
		t.Fatalf("lost RPC or required argument: %+v", create)
	}
	if _, err := LoadFromManifestByName([]byte(validManifest), "notes", func(string) func(RunContext) error { return nil }); err == nil || !strings.Contains(err.Error(), "list") {
		t.Fatalf("missing handler error = %v", err)
	}
	if _, err := LoadFromManifestByName([]byte("{"), "notes", func(string) func(RunContext) error {
		t.Fatal("unvalidated manifest reached resolver")
		return okHandler
	}); err == nil {
		t.Fatal("invalid manifest accepted")
	}
}

func TestParsedManifestCanBindIndependentGroups(t *testing.T) {
	manifest, err := ParseManifest([]byte(`{"name":"demo","groups":[
  {"name":"reports","commands":[{"name":"list","binding":{"kind":"local"},"governance":{"effect":"read"}}]},
  {"name":"browser","groups":[{"name":"reports","commands":[{"name":"list","binding":{"kind":"local"},"governance":{"effect":"read"}}]}]}
 ]}`))
	if err != nil {
		t.Fatal(err)
	}
	var called []string
	bind := func(path, name string) Command {
		t.Helper()
		group, err := manifest.BindGroup(path, map[string]func(RunContext) error{
			"list": func(RunContext) error { called = append(called, name); return nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(group.Subcommands) != 1 || group.Subcommands[0].Name != "list" {
			t.Fatalf("unexpected binding for %s", path)
		}
		return group.Subcommands[0]
	}
	first := bind("reports", "local")
	second := bind("browser/reports", "browser")
	third := bind("reports", "other")
	if _, err = manifest.BindGroup("reports/browser", nil); err == nil {
		t.Fatal("accepted wrong path")
	}
	for _, command := range []Command{first, second, third, first} {
		if err := command.RunCtx(NewTestRunContext(TestRunContextOptions{})); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(called, ","); got != "local,browser,other,local" {
		t.Fatalf("bound handlers leaked between groups: %s", got)
	}
}
