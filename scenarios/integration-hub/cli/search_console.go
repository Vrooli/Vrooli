package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

// Only the pinned local adapter may handle the Google desktop grant.
func searchConsoleServer(local mcpcatalog.Catalog) (mcpcatalog.Server, error) {
	builtin, err := mcpcatalog.Load("")
	if err != nil {
		return mcpcatalog.Server{}, err
	}
	s, ok := builtin.Lookup("gsc")
	current, found := local.Lookup("gsc")
	if !ok || !found || !reflect.DeepEqual(s, current) || !s.Enabled || !s.ReadOnly || s.Env["GSC_ENABLE_WRITES"] != "0" || s.Command != "uvx" || len(s.Args) != 1 || s.Args[0] != "open-gsc-mcp=="+s.Version {
		return mcpcatalog.Server{}, errors.New("Search Console setup requires the unchanged read-only built-in")
	}
	return s, nil
}

func connectSearchConsole(ctx context.Context, route mcpRoute, out io.Writer) error {
	path, c, err := localMCP()
	if err != nil {
		return errors.New("MCP catalog unavailable")
	}
	server, err := searchConsoleServer(c)
	if err != nil {
		return err
	}
	state := ""
	for i, e := range c.Status(exec.LookPath) {
		if c.Servers[i].ID == server.ID {
			state = e.AuthState
		}
	}
	switch state {
	case "credential_missing":
		if agentConnect() {
			body := "On swarminator, sign into Google Cloud in regular Chrome at " + route.ClientSetup + ". Enable the Search Console API. Download a Desktop app JSON outside the repo with permissions 600. Run integration-hub connect gsc in a desktop terminal, select the file and approve read-only access. Never send the file or tokens in chat."
			if host, _ := os.Hostname(); host == "swarminator" && ctx.Err() == nil {
				if err := notifyProvider(ctx, keycatalog.Connector{ID: route.Server, Name: "Google Search Console"}, body, io.Discard); err != nil {
					return errors.New(body + " Private notification failed.")
				}
				fmt.Fprintln(out, "Private setup notification requested.")
			}
			return errors.New(body)
		}
		if os.Getenv("GSC_SERVICE_ACCOUNT_FILE") != "" || os.Getenv("GSC_TOKEN_FILE") != "" {
			return errors.New("configured Google credential file is missing. Restore it or unset the override before desktop login")
		}
		if err := googleDesktopLogin(ctx, server, route.ClientSetup, out); err != nil {
			return err
		}
	case "credential_present_unverified":
	default:
		return errors.New("check Google credential file permissions before connecting")
	}
	check, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// The pinned login already calls list_sites after saving the token.
	if state != "credential_missing" && googleAuth(check, server, "status") != nil {
		return errors.New("Google property access could not be verified. Check connectivity, Search Console API enablement and existing authorization. No automatic replacement attempted")
	}
	result, failure := mcpcatalog.ProbeStdio(check, server)
	if err := mcpcatalog.SaveProbeOutcome(path, server, result, failure, time.Now()); err != nil {
		return errors.New("Google access verified but MCP receipt could not be saved")
	}
	if failure != nil {
		return errors.New("Google access verified but MCP discovery failed")
	}
	_, err = fmt.Fprintf(out, "Google Search Console access verified. Write tools disabled. %d MCP tools discovered.\n", result.ToolCount)
	return err
}

func googleAuth(ctx context.Context, s mcpcatalog.Server, args ...string) error {
	cmd := exec.CommandContext(ctx, s.Command, append([]string{s.Args[0], "auth"}, args...)...)
	cmd.Env = []string{"GSC_ENABLE_WRITES=0"}
	for _, key := range []string{"HOME", "PATH", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR", "DISPLAY", "WAYLAND_DISPLAY", "DBUS_SESSION_BUS_ADDRESS", "XAUTHORITY", "LANG", "GSC_SERVICE_ACCOUNT_FILE", "GSC_TOKEN_FILE"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	// Provider stdout includes consent URLs or property names.
	return cmd.Run()
}

func googleDesktopLogin(ctx context.Context, s mcpcatalog.Server, setup string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	file := os.Getenv("GSC_OAUTH_CLIENT_FILE")
	if file == "" {
		fmt.Fprintf(out, "Enable Search Console API and choose a Desktop app client from %s. Select its JSON outside the repository.\n", setup)
		raw, err := desktopCommand(ctx, "zenity", "--file-selection", "--title=Google Search Console — select Desktop OAuth JSON", "--file-filter=*.json").Output()
		if err != nil {
			return errors.New("selection cancelled or unavailable. Set GSC_OAUTH_CLIENT_FILE to an absolute private file and retry")
		}
		file = strings.TrimSuffix(string(raw), "\n")
	}
	data, err := desktopClient(file, cliutil.ResolveRepoRoot())
	if err != nil {
		return err
	}
	// Re-encode only reviewed fields. Never let a client file redirect the token exchange.
	tmp, err := os.CreateTemp("", "gsc-client-*.json")
	if err != nil {
		return errors.New("private client staging unavailable")
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		return errors.New("private client staging failed")
	}
	fmt.Fprintln(out, "Approve read-only access in your desktop browser within five minutes.")
	if googleAuth(ctx, s, "login", "--read-only", "--client-file", tmp.Name()) != nil {
		return errors.New("Google login or property check failed. A token may already be saved. Check consent and API enablement, then retry")
	}
	return nil
}

func desktopClient(file, root string) ([]byte, error) {
	invalid := errors.New("select a private (chmod 600) Google Desktop app JSON outside the repository")
	if !filepath.IsAbs(file) || root == "" {
		return nil, invalid
	}
	path, err := filepath.EvalSymlinks(file)
	if err != nil {
		return nil, invalid
	}
	repo, err := filepath.EvalSymlinks(root)
	if err != nil || path == repo || strings.HasPrefix(path, repo+string(os.PathSeparator)) {
		return nil, invalid
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return nil, invalid
	}
	raw, err := os.ReadFile(path)
	var client struct {
		Installed struct {
			ID       string   `json:"client_id"`
			Secret   string   `json:"client_secret"`
			Auth     string   `json:"auth_uri"`
			Token    string   `json:"token_uri"`
			Redirect []string `json:"redirect_uris"`
		} `json:"installed"`
	}
	if err != nil || json.Unmarshal(raw, &client) != nil {
		return nil, invalid
	}
	v := client.Installed
	if !strings.HasSuffix(v.ID, ".apps.googleusercontent.com") || v.Secret == "" || v.Auth != "https://accounts.google.com/o/oauth2/auth" || v.Token != "https://oauth2.googleapis.com/token" {
		return nil, invalid
	}
	client.Installed.Redirect = []string{"http://localhost"}
	return json.Marshal(client)
}
