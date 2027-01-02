package mcpcatalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// AccountRemoteVersion pins the local OAuth client across login, health and calls.
const AccountRemoteVersion = "0.18.3"

func AccountRemoteDir(home string) string {
	return filepath.Join(home, ".local", "share", "vrooli", "mcp-remote-"+AccountRemoteVersion)
}

// AccountTransport derives all runtime inputs from the reviewed catalog and the
// current OS user. Never inherit browser, owner or agent credentials in Node.
func (s Server) AccountTransport() (Server, error) {
	if !s.ReviewedAccount() || len(s.Args) != 5 {
		return Server{}, errors.New("requires an enabled, unchanged account MCP")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Server{}, err
	}
	cache := filepath.Join(home, ".config", "vrooli", "mcp", "oauth", s.ID)
	if err := os.MkdirAll(cache, 0700); err != nil {
		return Server{}, err
	}
	if err := os.Chmod(cache, 0700); err != nil {
		return Server{}, err
	}
	proxy := filepath.Join(AccountRemoteDir(home), "node_modules", "mcp-remote", "dist", "proxy.js")
	return Server{Transport: "stdio", Command: "node", Args: []string{proxy, s.Args[3], "--transport", "http-only", "--auth-timeout", "600"}, Env: map[string]string{"MCP_REMOTE_CONFIG_DIR": cache}}, nil
}

// OpenAccountTools starts a one-call session. Compare the complete upstream
// inventory before projecting the reviewed subset. Always close after use.
func (s Server) OpenAccountTools(ctx context.Context) (*PublicSession, func(), error) {
	transport, err := s.AccountTransport()
	if err != nil {
		return nil, nil, err
	}
	if _, err := os.Stat(transport.Args[0]); err != nil {
		return nil, nil, errors.New(s.Auth.NextStep)
	}
	p, err := startProbeProcess(ctx, transport)
	if err != nil {
		return nil, nil, err
	}
	closeSession := func() { stopProbeProcess(p) }
	p.initializeTimeout = 12 * time.Second
	session, err := discoverPublic(ctx, p, s.ExpectedTools)
	if err != nil {
		closeSession()
		return nil, nil, errors.Join(err, errors.New("check connectivity or run "+s.Auth.NextStep))
	}
	session.restrictAccount(s)
	return session, closeSession, nil
}

func (session *PublicSession) restrictAccount(server Server) {
	tools := session.Tools[:0]
	for _, tool := range session.Tools {
		if _, ok := session.allowed[tool.Name]; ok && server.AllowsAccountTool(tool.Name) {
			tools = append(tools, tool)
		} else {
			delete(session.allowed, tool.Name)
		}
	}
	session.Tools = tools
}
