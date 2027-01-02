package pipeline

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	reh "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/rehearsal"
)

// A single user-configured stdio executable without local resources is a
// service client. Its binary, install instructions and skill form the entire
// distribution. Never carry the server's programs or start a local API.
type serviceClient struct {
	name, binary, install string
	args                  []string
}

func (m serviceManifest) serviceClient() *serviceClient {
	p := m.Plugin
	if p == nil || p.MCP == nil || p.MCP.Authentication != "user_config" || len(p.Standalone.Resources) != 0 || len(p.Standalone.RuntimeBinaries) != 1 {
		return nil
	}
	return &serviceClient{p.MCP.Name, p.Standalone.RuntimeBinaries[0], p.Standalone.InstallScript, p.MCP.Args}
}

func (c *serviceClient) instructions() string {
	return filepath.Join(filepath.Dir(c.install), "INSTALL.md")
}

func localAsset(root, path string) bool {
	if !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, "\\\r\n") {
		return false
	}
	full := filepath.Join(root, filepath.FromSlash(path))
	real, err := filepath.EvalSymlinks(full)
	if err != nil || real != full {
		return false
	}
	info, err := os.Stat(real)
	return err == nil && info.Mode().IsRegular()
}

func (c *serviceClient) ready(root string, m serviceManifest) bool {
	if !validPluginName(c.name) || m.Plugin.MCP.Command != "./"+c.binary || !strings.HasSuffix(c.install, ".sh") || len(m.Plugin.Skills) == 0 {
		return false
	}
	if filepath.Dir(c.binary) != filepath.Join(filepath.Dir(c.install), "bin") {
		return false
	}
	for _, path := range []string{c.install, c.binary, c.instructions()} {
		if !localAsset(root, path) {
			return false
		}
	}
	for _, skill := range m.Plugin.Skills {
		if !validSkillName(skill.Name) || skill.Source != "skills/"+skill.Name+"/SKILL.md" || !localAsset(root, skill.Source) {
			return false
		}
	}
	return true
}

func (c *serviceClient) compose(scenario, root string) error {
	doc, err := os.ReadFile(filepath.Join(scenario, c.instructions()))
	if err != nil || len(doc) == 0 || len(doc) > 128<<10 {
		return errors.New("client needs standalone INSTALL.md beside its installer")
	}
	if err := os.WriteFile(filepath.Join(root, c.instructions()), doc, 0o644); err != nil {
		return err
	}
	checksum, err := c.checksum(root)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, filepath.Dir(c.install), "SHA256SUMS"), checksum, 0o644)
}

func (c *serviceClient) checksum(root string) ([]byte, error) {
	body, err := os.ReadFile(filepath.Join(root, c.binary))
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "%x  bin/%s\n", sha256.Sum256(body), filepath.Base(c.binary)), nil
}

func (c *serviceClient) checksumMatches(root string) bool {
	sum, err := c.checksum(root)
	if err != nil {
		return false
	}
	record, err := os.ReadFile(filepath.Join(root, filepath.Dir(c.install), "SHA256SUMS"))
	return err == nil && bytes.Equal(sum, record)
}

func (h *handler) packagedClient(p packageRecord) (*serviceClient, error) {
	if p.Package.McpAuthentication != "user_config" {
		return nil, nil
	}
	m, _, err := h.read(p.Package.Scenario)
	if err != nil {
		return nil, err
	}
	client := m.serviceClient()
	if client == nil {
		// User configuration is also valid for a full application. Never
		// downgrade a service client to a host-side installer on drift.
		if !localAsset(p.Root, "cli/install.sh") || localAsset(p.Root, "cli/SHA256SUMS") {
			return nil, errors.New("client declaration no longer describes this package")
		}
		return nil, nil
	}
	if !client.ready(p.Root, m) {
		return nil, errors.New("client artifacts do not match their declaration")
	}
	raw, err := os.ReadFile(filepath.Join(p.Root, "mcp.json"))
	var cfg struct {
		Servers map[string]struct {
			Type, Command string
			Args          []string
		} `json:"mcpServers"`
	}
	if err != nil || json.Unmarshal(raw, &cfg) != nil || len(cfg.Servers) != 1 {
		return nil, errors.New("missing MCP server")
	}
	server := cfg.Servers[client.name]
	if server.Type != "stdio" || server.Command != "./"+client.binary || !slices.Equal(server.Args, client.args) {
		return nil, errors.New("MCP command drifted from the package")
	}
	return client, nil
}

func clientFailure(code, message string) *connect.Response[reh.RunResponse] {
	return connect.NewResponse(&reh.RunResponse{Findings: []*reh.Finding{{Code: code, Message: message}}})
}

func (p packageRecord) artifactIntact() bool {
	archive, digest, err := packageArchive(p.Root)
	if err != nil || digest != p.Package.Digest || !localAsset(p.Root, ".agent-plugin.tar.gz") {
		return false
	}
	onDisk, err := os.ReadFile(filepath.Join(p.Root, ".agent-plugin.tar.gz"))
	return err == nil && bytes.Equal(archive, onDisk)
}

// Install twice in a private tmpfs. Network, workspace, home and owner
// IPC are all absent. Discovery must work without credentials.
func (h *handler) rehearseClient(ctx context.Context, p packageRecord, c *serviceClient) *connect.Response[reh.RunResponse] {
	if !p.artifactIntact() || !h.conformance(p).Passed {
		return clientFailure("PLG-REHEARSE-CLEAN", "client package changed or failed conformance")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{
		"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session",
		"--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", "/usr/bin/dash", "/bin/sh", "--ro-bind", p.Root, "/package", "--proc", "/proc", "--dev", "/dev",
		"--size", "67108864", "--tmpfs", "/home", "--chdir", "/home", "--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "HOME", "/home",
	}
	for _, cmd := range []string{"dirname", "mkdir", "cp", "ln", "rm", "cmp", "mktemp", "chmod", "sha256sum", "prlimit"} {
		args = append(args, "--ro-bind", "/usr/bin/"+cmd, "/usr/bin/"+cmd)
	}
	const install = `set -eu
/bin/sh "$1" </dev/null >&2
/bin/sh "$1" </dev/null >&2
bin="$HOME/.local/bin/${2##*/}"
cmp -s "$2" "$bin"
shift 2
exec "$bin" "$@"`
	args = append(args, "/usr/bin/prlimit", "--cpu=12", "--nofile=256", "--fsize=33554432", "--", "/bin/sh", "-c", install, "client", "/package/"+c.install, "/package/"+c.binary)
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", append(args, c.args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"scenario-to-plugin","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return clientFailure("PLG-REHEARSE-ISOLATE", "client rehearsal requires Linux Bubblewrap")
	}
	raw, err := io.ReadAll(io.LimitReader(stdout, 256<<10))
	if err != nil || len(raw) == 256<<10 {
		cancel()
	}
	wait := cmd.Wait()
	tools, ok := discover(raw, c.name)
	if err != nil || len(raw) == 256<<10 || wait != nil || !ok {
		return clientFailure("PLG-REHEARSE-COMMANDS", "offline install, repeat install or MCP discovery failed")
	}
	journey := "capture-store://rehearsal/" + p.Package.Id + "?profile=protocol&redacted=true"
	// A local install is useful without signing or changing any release.
	// The managed qualification step reports this only after attestation.
	return connect.NewResponse(&reh.RunResponse{Passed: true, JourneyManifest: journey, Commands: []*reh.CommandResult{
		{Command: "install twice", RedactedOutput: "installed bytes match archive"},
		{Command: "initialize + tools/list", RedactedOutput: fmt.Sprintf("%d tools, declared service available", tools)},
	}})
}

func discover(raw []byte, name string) (int, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	var reply struct {
		ID      int
		JSONRPC string
		Error   json.RawMessage
		Result  struct {
			ProtocolVersion string
			Tools           []struct {
				Name        string
				InputSchema struct{ Type string }
			}
		}
	}
	if d.Decode(&reply) != nil || reply.ID != 1 || reply.JSONRPC != "2.0" || reply.Error != nil || reply.Result.ProtocolVersion == "" {
		return 0, false
	}
	reply.ID, reply.JSONRPC, reply.Result.Tools = 0, "", nil
	if d.Decode(&reply) != nil || reply.ID != 2 || reply.JSONRPC != "2.0" || reply.Error != nil || d.Decode(new(any)) != io.EOF {
		return 0, false
	}
	seen := map[string]bool{}
	for _, t := range reply.Result.Tools {
		if t.Name == "" || seen[t.Name] || t.InputSchema.Type != "object" {
			return 0, false
		}
		seen[t.Name] = true
	}
	return len(seen), seen[name]
}
