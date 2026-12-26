package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"deployment-manager/cli/cmdutil"
)

func TestHelpListsCommandGroups(t *testing.T) {
	for _, tc := range []struct{ args, want []string }{
		{[]string{"help"}, []string{"Health", "Profiles", "Deployments", "Configuration"}},
		{[]string{"listing", "get", "--help"}, []string{"--editor"}},
		{[]string{"shops", "walk", "--help"}, []string{"--pictures"}},
		{[]string{"people", "--help"}, []string{"list", "add", "save", "refusals", "pending", "planner"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			app, err := NewApp()
			if err != nil {
				t.Fatal(err)
			}
			out, err := os.CreateTemp(t.TempDir(), "help")
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			stdout := os.Stdout
			os.Stdout = out
			defer func() { os.Stdout = stdout }()
			if err := app.Run(tc.args); err != nil {
				t.Fatal(err)
			}
			if _, err := out.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(out)
			if err != nil {
				t.Fatal(err)
			}
			for _, section := range tc.want {
				if !strings.Contains(string(data), section) {
					t.Errorf("expected help output to include %q; got: %s", section, data)
				}
			}
		})
	}
}

func TestRunProfileRejectsUnknown(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	if err := app.Run([]string{"profile", "bogus"}); err == nil {
		t.Fatalf("expected error for unknown subcommand")
	}
}

func TestGlobalFormatFlagIsConsumed(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	cmdutil.SetGlobalFormat("json")
	if err := app.Run([]string{"--format", "table", "help"}); err != nil {
		t.Fatalf("help failed with global format: %v", err)
	}
	if got := cmdutil.GlobalFormat(); got != "table" {
		t.Fatalf("expected global format to be table, got %s", got)
	}
}

func TestManifestFormatBridge(t *testing.T) {
	before := cmdutil.GlobalFormat()
	t.Cleanup(func() { cmdutil.SetGlobalFormat(before) })
	for input, want := range map[string]string{
		"--json --api-base http://example.invalid releases qualification receipt": "--api-base http://example.invalid releases qualification receipt --json",
		"--json releases operations profile":                                      "releases operations profile --json",
		"--format text releases qualification receipt":                            "releases qualification receipt",
		"--json releases recover id --format text":                                "releases recover id",
		"--json releases recover id --format=json":                                "releases recover id --json",
		"--json releases dossier id":                                              "releases dossier id --json",
	} {
		if got := strings.Join(manifestFormat(applyGlobalFormat(strings.Fields(input))), " "); got != want {
			t.Errorf("%s got %s want %s", input, got, want)
		}
	}
}

func TestUnknownReleaseSubcommand(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"releases", "frobnicate"}); err == nil || !strings.Contains(err.Error(), "frobnicate") {
		t.Errorf("expected unknown release command, got %v", err)
	}
}
