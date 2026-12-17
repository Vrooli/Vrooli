package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
)

func writeVersionScript(t *testing.T, output string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opencode")
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo '" + output + "'; else printf '%s' '[{\"info\":{\"default_agent\":\"local\"}}]'; fi\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func environmentValue(environment []string, key string) string {
	for _, entry := range environment {
		name, value, ok := strings.Cut(entry, "=")
		if ok && name == key {
			return value
		}
	}
	return ""
}

func TestAdaptOpenCodeInteractive(t *testing.T) {
	v2 := writeVersionScript(t, "opencode v2.3.2")
	v1 := writeVersionScript(t, "opencode v1.19.5")
	cases := []struct {
		name        string
		path        string
		args        []string
		env         []string
		wantArgs    []string
		wantContent string
	}{
		{
			name: "v2 interactive model moves to config content",
			path: v2, args: []string{"-m", "opencode-go/mimo-v2.5"},
			wantArgs: []string{"--standalone"}, wantContent: `{"agent":{"local":{"model":"opencode-go/mimo-v2.5"}},"model":"opencode-go/mimo-v2.5"}`,
		},
		{
			name: "v2 long model equals form and existing provider block",
			path: v2, args: []string{"--model=opencode-go/mimo-v2.5"},
			env:         []string{`OPENCODE_CONFIG_CONTENT={"provider":{"vrooli-source":{"name":"x"}}}`},
			wantArgs:    []string{"--standalone"},
			wantContent: `{"agent":{"local":{"model":"opencode-go/mimo-v2.5"}},"model":"opencode-go/mimo-v2.5","provider":{"vrooli-source":{"name":"x"}}}`,
		},
		{
			name: "malformed provider content leaves the launch intact",
			path: v2, args: []string{"-m", "fixture/local"},
			env:      []string{"OPENCODE_CONFIG_CONTENT={invalid"},
			wantArgs: []string{"-m", "fixture/local"}, wantContent: "{invalid",
		},
		{
			name: "v2 explicit server is respected",
			path: v2, args: []string{"--server", "http://127.0.0.1:1", "-m", "opencode-go/mimo-v2.5"},
			wantArgs: []string{"--server", "http://127.0.0.1:1"}, wantContent: `{"agent":{"local":{"model":"opencode-go/mimo-v2.5"}},"model":"opencode-go/mimo-v2.5"}`,
		},
		{
			name: "v2 run is non-interactive",
			path: v2, args: []string{"run", "hi", "-m", "opencode-go/mimo-v2.5"},
			wantArgs: []string{"run", "hi", "-m", "opencode-go/mimo-v2.5"},
		},
		{
			name: "v2 informational invocation is unchanged",
			path: v2, args: []string{"--version"},
			wantArgs: []string{"--version"},
		},
		{
			name: "v1 keeps the native model flag",
			path: v1, args: []string{"-m", "opencode-go/mimo-v2.5"},
			wantArgs: []string{"-m", "opencode-go/mimo-v2.5"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotArgs, gotEnv := adaptOpenCodeInteractive("opencode", tc.path, "", tc.args, tc.env)
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Fatalf("args = %q, want %q", gotArgs, tc.wantArgs)
			}
			content := environmentValue(gotEnv, "OPENCODE_CONFIG_CONTENT")
			if content != tc.wantContent {
				t.Fatalf("OPENCODE_CONFIG_CONTENT = %q, want %q", content, tc.wantContent)
			}
		})
	}
}

func TestAdaptOpenCodeInteractiveIgnoresOtherAgents(t *testing.T) {
	v2 := writeVersionScript(t, "opencode v2.3.2")
	args, env := adaptOpenCodeInteractive("codex", v2, "", []string{"-m", "x"}, nil)
	if len(args) != 2 || args[0] != "-m" || len(env) != 0 {
		t.Fatalf("non-opencode launch was changed: args=%q env=%q", args, env)
	}
}

// A Web Console pane must launch OpenCode 2 on a session id it has recorded,
// so the capture side can bind the pane by identity. Before this, every pane in
// the operator's repository root was bound by directory and time, and one
// subagent session made all later panes permanently ambiguous.
func TestAdaptOpenCodeInteractiveBindsWebConsolePaneSession(t *testing.T) {
	v2 := writeVersionScript(t, "opencode v2.3.2")
	root := t.TempDir()
	pane := []string{"WC_WEB_CONSOLE_SESSION_ID=pane-1", "WC_SESSION_STATE_ROOT=" + root}

	args, _ := adaptOpenCodeInteractive("opencode", v2, "", []string{"-m", "opencode-go/deepseek-v4.1-flash"}, pane)
	if len(args) != 3 || args[0] != "--standalone" || args[1] != "--session" {
		t.Fatalf("args = %q, want --standalone --session <minted>", args)
	}
	binding, ok, err := opencodeversion.ReadPaneBinding(root, "pane-1")
	if err != nil || !ok {
		t.Fatalf("binding not recorded: ok=%v err=%v", ok, err)
	}
	if binding.NativeSessionID != args[2] || binding.ProviderMajor != 2 || binding.Source != opencodeversion.PaneBindingSourceLauncher {
		t.Fatalf("binding = %+v, want launcher binding for %s", binding, args[2])
	}

	// Starting OpenCode again in the same pane records the newer session.
	again, _ := adaptOpenCodeInteractive("opencode", v2, "", nil, pane)
	rebound, _, _ := opencodeversion.ReadPaneBinding(root, "pane-1")
	if again[2] == args[2] || rebound.NativeSessionID != again[2] {
		t.Fatalf("relaunch binding = %+v for args %q, want the new session", rebound, again)
	}
}

func TestAdaptOpenCodeInteractiveRecordsOperatorChosenSession(t *testing.T) {
	v2 := writeVersionScript(t, "opencode v2.3.2")
	for _, args := range [][]string{
		{"--session", "ses_de7c2ce8bffe14y7sm41YMzdDt"},
		{"-s", "ses_de7c2ce8bffe14y7sm41YMzdDt"},
		{"--session=ses_de7c2ce8bffe14y7sm41YMzdDt"},
	} {
		root := t.TempDir()
		got, _ := adaptOpenCodeInteractive("opencode", v2, "", args, []string{"WC_WEB_CONSOLE_SESSION_ID=pane-1", "WC_SESSION_STATE_ROOT=" + root})
		want := append(append([]string(nil), args...), "--standalone")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("args = %q, want %q (no second --session)", got, want)
		}
		binding, ok, _ := opencodeversion.ReadPaneBinding(root, "pane-1")
		if !ok || binding.NativeSessionID != "ses_de7c2ce8bffe14y7sm41YMzdDt" || binding.Source != opencodeversion.PaneBindingSourceExplicit {
			t.Fatalf("explicit session %q not recorded: %+v", args, binding)
		}
	}
}

func TestAdaptOpenCodeInteractiveLeavesUnbindableLaunchesAlone(t *testing.T) {
	v2 := writeVersionScript(t, "opencode v2.3.2")
	v1 := writeVersionScript(t, "opencode v1.19.5")
	root := t.TempDir()
	pane := []string{"WC_WEB_CONSOLE_SESSION_ID=pane-1", "WC_SESSION_STATE_ROOT=" + root}
	cases := []struct {
		name string
		path string
		args []string
		env  []string
		want []string
	}{
		{name: "outside web console", path: v2, args: nil, env: nil, want: []string{"--standalone"}},
		{name: "continue names no id", path: v2, args: []string{"--continue"}, env: pane, want: []string{"--continue", "--standalone"}},
		{name: "opencode 1 cannot preselect", path: v1, args: nil, env: pane, want: nil},
		{name: "non-interactive run", path: v2, args: []string{"run", "hi"}, env: pane, want: []string{"run", "hi"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := adaptOpenCodeInteractive("opencode", tc.path, "", tc.args, tc.env)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("args = %q, want %q", got, tc.want)
			}
			if _, ok, _ := opencodeversion.ReadPaneBinding(root, "pane-1"); ok {
				t.Fatal("binding recorded for a launch with no knowable session")
			}
		})
	}
}

func TestAdaptOpenCodeInteractiveFailsOpenWhenBindingCannotBeWritten(t *testing.T) {
	v2 := writeVersionScript(t, "opencode v2.3.2")
	blocked := filepath.Join(t.TempDir(), "state-root-is-a-file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := adaptOpenCodeInteractive("opencode", v2, "", nil, []string{"WC_WEB_CONSOLE_SESSION_ID=pane-1", "WC_SESSION_STATE_ROOT=" + blocked})
	if !reflect.DeepEqual(got, []string{"--standalone"}) {
		t.Fatalf("args = %q, want the unbound launch", got)
	}
}
