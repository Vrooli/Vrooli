package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/vrooli/cli-core/keycatalog"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

func setupProvider(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 || len(args) == 2 && args[1] != "--open" && args[1] != "--notify" {
		return errors.New("usage: integration-hub setup PROVIDER [--open|--notify]")
	}
	c, ok := keycatalog.Lookup(args[0])
	if !ok || c.KeyPage == "" {
		return errors.New("no reviewed key page for this connector")
	}
	fmt.Fprintln(out, c.Name, c.KeyPage)
	if len(args) == 1 {
		return nil
	}
	host, err := os.Hostname()
	if err != nil || host != "swarminator" {
		return errors.New("open this link on swarminator")
	}
	if args[1] == "--open" {
		fmt.Fprintln(out, "Opening your regular Chrome Default profile.")
		fmt.Fprintln(out, "If your password manager icon is hidden, open the Extensions puzzle menu beside the address bar and pin it.")
		return desktopCommand(ctx, "systemd-run", "--user", "--quiet", "--collect", "--property=StandardOutput=null", "--property=StandardError=null", "/usr/bin/google-chrome", "--profile-directory=Default", "--new-window", c.KeyPage).Run()
	}
	body := fmt.Sprintf("On %s, regular Chrome uses your Default profile. If your password manager icon is hidden, open the Extensions puzzle menu beside the address bar and pin it. Sign in to %s at %s. Reply continue in Codex. Never send a password, code or key.", host, c.Name, c.KeyPage)
	return notifyProvider(ctx, c, body, out)
}

func notifyProvider(ctx context.Context, c keycatalog.Connector, body string, out io.Writer) error {
	cmd := desktopCommand(ctx, "notification-hub", "notifications", "send", "--title", c.Name+" setup on swarminator", "--body", body, "--sensitivity-label", "private", "--idempotency-key", fmt.Sprintf("hub-login-%s-%d", c.ID, time.Now().Unix()/600), "--json")
	cmd.Stdout = out
	return cmd.Run()
}

// Keep owner assertions out of the browser, dialog and notification clients.
func desktopCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "CF_ACCESS_JWT_ASSERTION=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd
}
