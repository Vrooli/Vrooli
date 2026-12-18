package mcpcatalog

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	modernProtocolVersion = "2026-07-28"
	legacyProtocolVersion = "2025-11-25"
	maxProbeLineBytes     = 1 << 20
	maxProbeMessages      = 10000
	maxProbePages         = 100
	maxProbeTools         = 10000
	maxToolNameBytes      = 256
	maxExpectedTools      = 10000
	probeRequestTimeout   = 3 * time.Second
	probeShutdownTimeout  = 250 * time.Millisecond
)

var supportedLegacyProtocolVersions = map[string]bool{
	"2024-11-05":          true,
	"2025-03-26":          true,
	"2025-06-18":          true,
	legacyProtocolVersion: true,
}

// ProbeResult is the intentionally small, safe summary of an MCP probe.
type ProbeResult struct {
	ProtocolVersion string
	ToolCount       int
	ToolNames       []string
}

var (
	errProbeStdioRequired = errors.New("MCP probe requires stdio transport")
	errProbeHTTPRequired  = errors.New("MCP probe requires HTTP transport")
	errProbeStart         = errors.New("MCP server could not be started")
	errProbeHTTPConnect   = errors.New("MCP HTTP endpoint could not be reached")
	errProbeHTTPAuth      = errors.New("MCP HTTP endpoint rejected authentication")
	errProbeHTTPRedirect  = errors.New("MCP HTTP redirects are refused to protect configured credentials")
	errProbeHTTPStatus    = errors.New("MCP HTTP endpoint returned an unsuccessful response")
	errProbeProtocol      = errors.New("MCP server returned an invalid protocol response")
	errProbeRPC           = errors.New("MCP server returned a JSON-RPC error")
	errProbeTimeout       = errors.New("MCP server probe timed out")
	errProbeOutput        = errors.New("MCP server produced invalid or excessive stdout")
	errProbeExit          = errors.New("MCP server exited before completing the probe")
	errProbeVersion       = errors.New("MCP server does not support a compatible protocol version")
)

type probeResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	} `json:"error"`
}

type probeProcess struct {
	initializeTimeout time.Duration
	cmd               *exec.Cmd
	stdin             io.WriteCloser
	lines             chan []byte
	readErr           chan error
	done              chan struct{}
	count             int
}

type probeRPC interface {
	request(context.Context, string, string, any, bool) (probeResponse, error)
	notify(context.Context, string) error
}

// Probe dispatches the protocol-only check to the server transport adapter.
// It negotiates MCP and lists tool metadata without calling a tool.
func Probe(ctx context.Context, server Server) (ProbeResult, error) {
	switch server.Transport {
	case "stdio":
		return ProbeStdio(ctx, server)
	case "http":
		return ProbeHTTP(ctx, server)
	default:
		return ProbeResult{}, errProbeProtocol
	}
}

// ProbeStdio starts a server directly (without a shell), negotiates one MCP
// protocol version, and counts tools without retaining tool names or schemas.
func ProbeStdio(ctx context.Context, server Server) (ProbeResult, error) {
	if server.ReviewedAccount() {
		session, closeSession, err := server.OpenAccountTools(ctx)
		if err != nil {
			return ProbeResult{}, err
		}
		defer closeSession()
		return session.Observation, nil
	}
	if server.Transport != "stdio" {
		return ProbeResult{}, errProbeStdioRequired
	}
	if strings.TrimSpace(server.Command) == "" {
		return ProbeResult{}, errProbeStart
	}

	process, err := startProbeProcess(ctx, server)
	if err != nil {
		return ProbeResult{}, err
	}
	version, modern, discoverErr := discoverProtocol(ctx, process)
	if ctx.Err() != nil {
		stopProbeProcess(process)
		return ProbeResult{}, errProbeTimeout
	}
	if modern {
		defer stopProbeProcess(process)
		if discoverErr != nil {
			return ProbeResult{}, discoverErr
		}
		return listTools(ctx, process, version)
	}
	stopProbeProcess(process)

	// The compatibility probe is deliberately performed in a fresh process.
	process, err = startProbeProcess(ctx, server)
	if err != nil {
		return ProbeResult{}, err
	}
	defer stopProbeProcess(process)
	version, err = initializeLegacy(ctx, process)
	if err != nil {
		return ProbeResult{}, err
	}
	return listTools(ctx, process, version)
}

// LoginStdio allows interactive authorization during initialize. Avoid the
// discovery restart which would invalidate a pending loopback callback.
func LoginStdio(ctx context.Context, server Server, loginLog io.Writer) (ProbeResult, error) {
	if server.Transport != "stdio" {
		return ProbeResult{}, errProbeStdioRequired
	}
	process, err := startWithDiagnostics(ctx, server, loginLog)
	if err != nil {
		return ProbeResult{}, err
	}
	defer stopProbeProcess(process)
	process.initializeTimeout = 11 * time.Minute
	version, err := initializeLegacy(ctx, process)
	if err != nil {
		return ProbeResult{}, err
	}
	return listTools(ctx, process, version)
}

func startProbeProcess(ctx context.Context, server Server) (*probeProcess, error) {
	return startWithDiagnostics(ctx, server, io.Discard)
}

func startWithDiagnostics(ctx context.Context, server Server, diagnostics io.Writer) (*probeProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, errProbeTimeout
	}
	env, err := probeEnvironment(server)
	if err != nil {
		return nil, errProbeStart
	}
	cmd := exec.Command(server.Command, server.Args...)
	configureProbeCommand(cmd)
	cmd.Env = env
	cmd.Stderr = diagnostics
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errProbeStart
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, errProbeStart
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, errProbeStart
	}
	p := &probeProcess{cmd: cmd, stdin: stdin, lines: make(chan []byte, 16), readErr: make(chan error, 1), done: make(chan struct{})}
	go p.readOutput(stdout)
	go func() { _ = cmd.Wait(); close(p.done) }()
	return p, nil
}

// Stdio probes launch independent packages. Inherit the runtime paths, locale
// and declared credential file locations, never all of the caller's secrets.
// Explicit references resolve only against the parent, independent of map order.
func probeEnvironment(server Server) ([]string, error) {
	values := map[string]string{}
	inherit := func(key string) {
		if value, ok := os.LookupEnv(key); ok && !strings.ContainsAny(value, "\x00\r\n") && !strings.HasPrefix(value, "()") {
			values[key] = value
		}
	}
	for _, key := range []string{
		"PATH", "HOME", "USER", "LOGNAME", "LANG", "LANGUAGE", "LC_ALL", "LC_CTYPE", "SHELL", "TERM", "TZ",
		"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "TMPDIR", "TMP", "TEMP",
		"USERPROFILE", "APPDATA", "LOCALAPPDATA", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "PROGRAMFILES",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "UV_CACHE_DIR",
	} {
		inherit(key)
	}
	for _, file := range server.Auth.CredentialFiles {
		if envName.MatchString(file.Environment) {
			inherit(file.Environment)
		}
	}
	for key, value := range server.Env {
		if strings.Contains(value, "${") {
			if !envReference.MatchString(value) {
				return nil, errProbeStart
			}
			name := value[2 : len(value)-1]
			resolved, ok := os.LookupEnv(name)
			if !ok {
				return nil, errProbeStart
			}
			value = resolved
		}
		if strings.ContainsAny(key+value, "\x00\r\n") || key == "" || strings.Contains(key, "=") {
			return nil, errProbeStart
		}
		values[key] = value
	}
	result := make([]string, 0, len(values))
	for key, value := range values {
		result = append(result, key+"="+value)
	}
	return result, nil
}

func (p *probeProcess) readOutput(stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := readBoundedLine(reader, maxProbeLineBytes)
		if len(line) != 0 {
			select {
			case p.lines <- line:
			case <-p.done:
				return
			}
		}
		if err != nil {
			p.readErr <- err
			return
		}
	}
}

func readBoundedLine(reader *bufio.Reader, limit int) ([]byte, error) {
	line := make([]byte, 0, 1024)
	for {
		part, err := reader.ReadSlice('\n')
		if len(line)+len(part) > limit+1 {
			return nil, errProbeOutput
		}
		line = append(line, part...)
		if err == nil {
			line = bytes.TrimSuffix(line, []byte{'\n'})
			line = bytes.TrimSuffix(line, []byte{'\r'})
			if len(line) == 0 {
				return nil, errProbeOutput
			}
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if len(line) > 0 {
				return nil, errProbeOutput
			}
			return nil, err
		}
	}
}

func discoverProtocol(ctx context.Context, p probeRPC) (string, bool, error) {
	params := map[string]any{"_meta": modernRequestMetadata()}
	response, err := p.request(ctx, "discover-1", "server/discover", params, true)
	if err != nil {
		if errors.Is(err, errProbeVersion) {
			var payload struct {
				Supported []string `json:"supported"`
			}
			// The error data is retained internally only long enough to select a version.
			_ = json.Unmarshal(response.Error.Data, &payload)
			if containsString(payload.Supported, modernProtocolVersion) {
				return modernProtocolVersion, true, nil
			}
			return "", false, errProbeVersion
		}
		return "", false, err
	}
	var result struct {
		ResultType        string   `json:"resultType"`
		SupportedVersions []string `json:"supportedVersions"`
	}
	if json.Unmarshal(response.Result, &result) != nil || result.ResultType != "complete" {
		return "", false, errProbeProtocol
	}
	if containsString(result.SupportedVersions, modernProtocolVersion) {
		return modernProtocolVersion, true, nil
	}
	return "", false, errProbeVersion
}

func modernRequestMetadata() map[string]any {
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion":    modernProtocolVersion,
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "Vrooli", "version": "1"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
}

func (p *probeProcess) request(ctx context.Context, id, method string, params any, discovery bool) (probeResponse, error) {
	message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	encoded, err := json.Marshal(message)
	if err != nil {
		return probeResponse{}, errProbeProtocol
	}
	if _, err := p.stdin.Write(append(encoded, '\n')); err != nil {
		return probeResponse{}, errProbeExit
	}
	timeout := probeRequestTimeout
	if method == "initialize" && p.initializeTimeout > 0 {
		timeout = p.initializeTimeout
	}
	if method == "tools/call" {
		timeout = time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	wantID, _ := json.Marshal(id)
	for {
		select {
		case <-ctx.Done():
			return probeResponse{}, errProbeTimeout
		case <-p.done:
			return probeResponse{}, errProbeExit
		case <-timer.C:
			if discovery {
				return probeResponse{}, errProbeTimeout
			}
			return probeResponse{}, errProbeTimeout
		case err := <-p.readErr:
			if errors.Is(err, io.EOF) {
				return probeResponse{}, errProbeExit
			}
			return probeResponse{}, errProbeOutput
		case line := <-p.lines:
			p.count++
			if p.count > maxProbeMessages {
				return probeResponse{}, errProbeOutput
			}
			var raw map[string]json.RawMessage
			if json.Unmarshal(line, &raw) != nil || raw == nil {
				return probeResponse{}, errProbeOutput
			}
			if _, hasMethod := raw["method"]; hasMethod {
				// Valid server notifications are harmless and do not answer our request.
				if _, hasID := raw["id"]; hasID {
					return probeResponse{}, errProbeProtocol
				}
				continue
			}
			var response probeResponse
			if json.Unmarshal(line, &response) != nil || response.JSONRPC != "2.0" || !bytes.Equal(response.ID, wantID) {
				return probeResponse{}, errProbeProtocol
			}
			if response.Error != nil {
				if discovery && response.Error.Code == -32022 {
					return response, errProbeVersion
				}
				return probeResponse{}, errProbeRPC
			}
			if len(response.Result) == 0 || bytes.Equal(response.Result, []byte("null")) {
				return probeResponse{}, errProbeProtocol
			}
			return response, nil
		}
	}
}

func initializeLegacy(ctx context.Context, p probeRPC) (string, error) {
	params := map[string]any{"protocolVersion": legacyProtocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "Vrooli", "version": "1"}}
	response, err := p.request(ctx, "initialize-1", "initialize", params, false)
	if err != nil {
		return "", err
	}
	var result struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(response.Result, &result) != nil || !supportedLegacyProtocolVersions[result.ProtocolVersion] {
		return "", errProbeVersion
	}
	if configurable, ok := p.(interface{ setProtocolVersion(string) }); ok {
		configurable.setProtocolVersion(result.ProtocolVersion)
	}
	if err := p.notify(ctx, "notifications/initialized"); err != nil {
		return "", err
	}
	return result.ProtocolVersion, nil
}

func (p *probeProcess) notify(_ context.Context, method string) error {
	message, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	if _, err := p.stdin.Write(append(message, '\n')); err != nil {
		return errProbeExit
	}
	return nil
}

func listTools(ctx context.Context, p probeRPC, version string) (ProbeResult, error) {
	return visitTools(ctx, p, version, nil)
}

// Only an explicit schema request retains more than the tool names.
func visitTools(ctx context.Context, p probeRPC, version string, visit func(json.RawMessage) error) (ProbeResult, error) {
	if p == nil {
		return ProbeResult{}, errProbeStart
	}
	cursor := ""
	names := make([]string, 0)
	seenNames := make(map[string]bool)
	for page := 0; page < maxProbePages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if version == modernProtocolVersion {
			params["_meta"] = modernRequestMetadata()
		}
		response, err := p.request(ctx, "tools-list-"+strconv.Itoa(page+1), "tools/list", params, false)
		if err != nil {
			return ProbeResult{}, err
		}
		var result struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if json.Unmarshal(response.Result, &result) != nil || result.Tools == nil {
			return ProbeResult{}, errProbeProtocol
		}
		for _, tool := range result.Tools {
			var object struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(tool, &object) != nil || object.Name == "" || len(object.Name) > maxToolNameBytes || strings.ContainsAny(object.Name, "\x00\r\n") {
				return ProbeResult{}, errProbeProtocol
			}
			if seenNames[object.Name] {
				return ProbeResult{}, errProbeProtocol
			}
			if visit != nil {
				if err := visit(tool); err != nil {
					return ProbeResult{}, err
				}
			}
			seenNames[object.Name] = true
			names = append(names, object.Name)
		}
		if len(names) > maxProbeTools {
			return ProbeResult{}, errProbeOutput
		}
		if result.NextCursor == "" {
			sort.Strings(names)
			return ProbeResult{ProtocolVersion: version, ToolCount: len(names), ToolNames: names}, nil
		}
		if result.NextCursor == cursor {
			return ProbeResult{}, errProbeProtocol
		}
		cursor = result.NextCursor
	}
	return ProbeResult{}, errProbeOutput
}

func stopProbeProcess(p *probeProcess) {
	if p == nil {
		return
	}
	_ = p.stdin.Close()
	select {
	case <-p.done:
		return
	case <-time.After(probeShutdownTimeout):
	}
	killProbeCommand(p.cmd)
	<-p.done
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
