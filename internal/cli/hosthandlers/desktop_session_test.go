package hosthandlers

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	climanifest "github.com/vrooli/vrooli/cli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

func TestDesktopSessionManifestDispatchValidatesSelectors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing selector", args: []string{"--session-id", "2"}, want: "exactly one of --peer-pid or --display"},
		{name: "both selectors", args: []string{"--session-id", "2", "--peer-pid", "42", "--display", "0"}, want: "exactly one of --peer-pid or --display"},
		{name: "discovery and explicit peer conflict", args: []string{"--session-id", "2", "--peer-pid", "42", "--wayland-user-peer"}, want: "exactly one of --peer-pid or --display"},
		{name: "discovery validates session", args: []string{"--session-id", "../2", "--wayland-user-peer"}, want: "invalid desktop session identity"},
		{name: "missing session", args: []string{"--display", "0"}, want: "--session-id is required"},
		{name: "active user rejects explicit peer", args: []string{"--session-id", "active-user", "--peer-pid", "42"}, want: "active-user requires --wayland-user-peer"},
		{name: "zero peer pid rejected", args: []string{"--session-id", "2", "--peer-pid", "0"}, want: "--peer-pid must be a positive integer"},
		{name: "negative peer pid rejected", args: []string{"--session-id", "2", "--peer-pid", "-1"}, want: "--peer-pid must be a positive integer"},
		{name: "display overflow", args: []string{"--session-id", "2", "--display", "65536"}, want: "--display must be an integer"},
		{name: "display malformed", args: []string{"--session-id", "2", "--display", "local"}, want: "--display must be an integer"},
		{name: "remote display rejected", args: []string{"--session-id", "2", "--display", "localhost:0"}, want: "--display must be an integer"},
		{name: "display zero reaches session validation before socket", args: []string{"--session-id", "../2", "--display", "0"}, want: "invalid desktop session identity"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			ctx := &rootcli.CommandContext{Stdout: &output, Stderr: &output}
			group, err := cliapp.LoadFromManifest(climanifest.Bytes(), "host", hostBindings(ctx))
			if err != nil {
				t.Fatal(err)
			}
			core := cliapp.NewApp(cliapp.AppOptions{Name: "vrooli host", Commands: []cliapp.CommandGroup{{Commands: group.Subcommands}}})
			args := append([]string{"desktop-session"}, tc.args...)
			err = core.RunWithWriters(args, &output, &output)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q; output=%s", err, tc.want, output.String())
			}
		})
	}
}

func TestDesktopSessionStdioChecksFreshEvidenceAndRejectsOtherInput(t *testing.T) {
	var output bytes.Buffer
	checks := 0
	err := serveDesktopSessionChecks(context.Background(), strings.NewReader("check\ncheck\ninvalid\n"), &output, func(context.Context) (hostinventory.DesktopSessionFacts, error) {
		checks++
		return hostinventory.DesktopSessionFacts{SessionID: "2", PeerPID: checks, Type: "wayland", Matched: true, ObservedAt: time.Now()}, nil
	})
	if err == nil || checks != 2 {
		t.Fatalf("checks=%d error=%v", checks, err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"peerPid":"1"`) || !strings.Contains(lines[1], `"peerPid":"2"`) {
		t.Fatalf("unexpected response %q", output.String())
	}
}
