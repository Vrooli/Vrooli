package main

import (
	"strings"
	"testing"

	"agent-manager/cli/domains"
)

// SKILL.md §10: `--help` on run create, run list and workflow start must list
// the flags their handlers parse.
func TestHelpListsTheFlagsHandlersParse(t *testing.T) {
	app := &App{}
	help := map[string]string{}
	for _, command := range app.runCommands() {
		help["run "+command.Name] = command.HelpText
	}
	for _, group := range domains.SubcommandGroups(app.dependencies()) {
		if group.Name != "workflow" && group.Name != "profile" {
			continue
		}
		for _, command := range group.Subcommands {
			help[group.Name+" "+command.Name] = command.HelpText
		}
	}
	for command, flags := range map[string][]string{
		"run list":       {"--limit", "--status", "--tag-prefix", "--origin"},
		"run create":     {"--task-id", "--profile-id", "--until", "--until-file", "--local-owner"},
		"workflow start": {"--owner", "--input-file", "--idempotency-key"},
		"profile create": {"--browser-local-origin", "--role-ref", "--max-turns", "--timeout"},
	} {
		for _, flag := range flags {
			if !strings.Contains(help[command], flag) {
				t.Errorf("%s help must list %s:\n%s", command, flag, help[command])
			}
		}
	}
}

// F2983: a run-list snapshot must direct callers to a blocking wait path so
// they do not keep polling the list as a progress signal.
func TestRunListHelpDirectsCallersToBlockingWait(t *testing.T) {
	app := &App{}
	var help string
	for _, command := range app.runCommands() {
		if command.Name == "list" {
			help = command.HelpText
			break
		}
	}
	for _, want := range []string{
		"Snapshot only",
		"do not repeat it as a heartbeat",
		"agent-manager run wait <run-id>",
		"agent-manager run wait --children <parent-run-id>",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("run list help must direct callers to blocking waits (%q missing):\n%s", want, help)
		}
	}
}

// F3043: the event JSON already contains tool output; make that supported
// read path explicit so agents stop opening Agent Manager's runtime files.
func TestRunEventsHelpDirectsToolOutputReadsThroughCLI(t *testing.T) {
	app := &App{}
	var help string
	for _, command := range app.runCommands() {
		if command.Name == "events" {
			help = command.HelpText
			break
		}
	}
	for _, want := range []string{
		"without reading Agent Manager state files",
		"agent-manager run events <id> --json",
		".events[].tool_result.output",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("run events help must direct tool output reads through the CLI (%q missing):\n%s", want, help)
		}
	}
}

// F3044: a run get is a one-time snapshot; callers need a blocking wait path
// so they do not repeat it as a progress check.
func TestRunGetHelpDirectsCallersToBlockingWait(t *testing.T) {
	app := &App{}
	var help string
	for _, command := range app.runCommands() {
		if command.Name == "get" {
			help = command.HelpText
			break
		}
	}
	for _, want := range []string{
		"Snapshot only",
		"do not repeat it as a heartbeat",
		"agent-manager run wait <run-id>",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("run get help must direct callers to a blocking wait (%q missing):\n%s", want, help)
		}
	}
}
