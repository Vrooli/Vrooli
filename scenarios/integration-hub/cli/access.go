package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Keep the assertion in this process. In particular, don't export it to
// downstream desktop helpers or include cloudflared output in diagnostics.
func ownerLogin(ctx context.Context, app string) (string, error) {
	u, err := url.Parse(app)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("--access-app requires the HTTPS Web Console URL without credentials, query or fragment")
	}
	raw, err := exec.CommandContext(ctx, "cloudflared", "access", "login", "--no-verbose", "--app", app).Output()
	token := strings.TrimSpace(string(raw))
	if err != nil || !assertionFormat.MatchString(token) {
		return "", errors.New("Cloudflare Access login failed. Complete browser sign-in for the Web Console app and retry")
	}
	return token, nil
}

// Hub verifies the signature and claims. Reject diagnostic output locally.
var assertionFormat = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)

const statusLoginHint = "run integration-hub status --login in your own terminal on swarminator"

func statusLogin(ctx context.Context) (string, error) {
	host, err := os.Hostname()
	if agentConnect() || err != nil || host != "swarminator" {
		return "", errors.New(statusLoginHint)
	}
	app := discoverConsole(ctx)
	if app == "" {
		return "", errors.New("check the enabled Web Console route in tunnel-manager on swarminator")
	}
	return ownerLogin(ctx, app)
}
