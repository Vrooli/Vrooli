package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"

	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
)

const remotePackage = "mcp-remote@" + mcpcatalog.AccountRemoteVersion

func accountMCP(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) < 2 {
		return errors.New(mcpHelp)
	}
	path, local, err := localMCP()
	if err != nil {
		return err
	}
	s, ok := local.Lookup(args[1])
	if ok && args[0] == "serve" && len(args) == 2 && s.ReviewedPublic() {
		return serveAccount(ctx, path, s, in, out)
	}
	if !ok || !s.ReviewedAccount() {
		return errors.New("select an enabled, reviewed OAuth MCP server")
	}
	transport, err := s.AccountTransport()
	if err != nil {
		return err
	}
	if (args[0] == "serve" && len(args) == 2) || (args[0] == "bridge" && slices.Equal(args, s.Args[1:])) {
		return serveAccount(ctx, path, s, in, out)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := mcpcatalog.AccountRemoteDir(home)
	proxy := transport.Args[0]
	if args[0] != "login" || len(args) != 2 {
		return errors.New(mcpHelp)
	}
	if _, err := os.Stat(proxy); os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		install := exec.CommandContext(ctx, "npm", "install", "--prefix", dir, "--ignore-scripts", "--no-fund", "--no-audit", remotePackage)
		install.Dir = dir
		if err := install.Run(); err != nil {
			return errors.New("failed to install " + remotePackage + " using npm")
		}
	}
	fmt.Fprintln(out, "Checking", s.ID, "on swarminator. If prompted, approve in regular Chrome within 10 minutes.")
	ctx, cancel := context.WithTimeout(ctx, 11*time.Minute)
	defer cancel()
	logs, sink := io.Pipe()
	defer sink.Close()
	go handoffLogin(ctx, s, logs)
	result, err := mcpcatalog.LoginStdio(ctx, transport, sink)
	if saveErr := mcpcatalog.SaveProbeReceipt(path, s, result, err == nil, time.Now()); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	if err != nil {
		return err
	}
	if extra, missing := s.CompareInventory(result.ToolNames); len(extra)+len(missing) > 0 {
		return errors.New("OAuth discovery changed, review inventory before using tools")
	}
	_, err = fmt.Fprintf(out, "%s connected. Discovered %d tools.\n", s.ID, result.ToolCount)
	return err
}

func reviewedAuthorization(raw, endpoint string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && u.Fragment == "" && u.Scheme == "https" && u.Query().Get("state") != "" && u.Query().Get("code_challenge") != "" && strings.SplitN(raw, "?", 2)[0] == endpoint
}

// Only the login operation consumes private OAuth diagnostics. No environment
// flag on a client session can turn it into an unrestricted proxy.
func handoffLogin(ctx context.Context, s mcpcatalog.Server, logs *io.PipeReader) {
	defer logs.Close()
	lines := bufio.NewScanner(logs)
	for lines.Scan() {
		raw := strings.TrimSpace(lines.Text())
		if !reviewedAuthorization(raw, s.Args[4]) {
			continue
		}
		c := keycatalog.Connector{ID: s.ID, Name: s.ID, KeyPage: raw}
		_ = desktopCommand(ctx, "systemd-run", "--user", "--quiet", "--description=Vrooli MCP sign-in", "--collect", "--property=StandardOutput=null", "--property=StandardError=null", "/usr/bin/google-chrome", "--profile-directory=Default", "--new-window", raw).Run()
		notifyCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		_ = notifyProvider(notifyCtx, c, "On swarminator, authorize "+s.ID+" in regular Chrome within 10 minutes. "+raw, io.Discard)
		cancel()
	}
}
