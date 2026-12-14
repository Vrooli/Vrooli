package mcpcatalog

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const maxProbeHTTPResponseBytes = 4 << 20

// ProbeHTTP performs an explicit Streamable HTTP MCP handshake and tools/list
// exchange. Redirects are refused so configured credentials cannot be sent to
// another host. It makes no tools/call request.
func ProbeHTTP(ctx context.Context, server Server) (ProbeResult, error) {
	if server.Transport != "http" {
		return ProbeResult{}, errProbeHTTPRequired
	}
	if strings.TrimSpace(server.URL) == "" {
		return ProbeResult{}, errProbeStart
	}
	transport, err := newHTTPProbeRPC(server)
	if err != nil {
		return ProbeResult{}, err
	}
	// Streamable HTTP follows the standard initialize handshake. The
	// server/discover extension is only used by the stdio adapter.
	version, err := initializeLegacy(ctx, transport)
	if err != nil {
		return ProbeResult{}, err
	}
	transport.protocolVersion = version
	return listTools(ctx, transport, version)
}

type httpProbeRPC struct {
	endpoint        string
	client          *http.Client
	headers         http.Header
	sessionID       string
	protocolVersion string
}

func newHTTPProbeRPC(server Server) (*httpProbeRPC, error) {
	headers := make(http.Header, len(server.Headers))
	for name, configured := range server.Headers {
		value, err := expandProbeHeader(configured)
		if err != nil || strings.TrimSpace(name) == "" || strings.ContainsAny(name+value, "\x00\r\n") {
			return nil, errProbeStart
		}
		headers.Set(name, value)
	}
	client := &http.Client{
		// Each exchange owns its deadline. Tool calls can take longer than discovery.
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	endpoint, err := resolveProbeURL(server.URL)
	if err != nil {
		return nil, errProbeStart
	}
	return &httpProbeRPC{endpoint: endpoint, client: client, headers: headers}, nil
}

var probeHeaderReference = regexp.MustCompile(`\$\{[A-Z_][A-Z0-9_]*\}`)

func expandProbeHeader(value string) (string, error) {
	var missing bool
	expanded := probeHeaderReference.ReplaceAllStringFunc(value, func(reference string) string {
		name := reference[2 : len(reference)-1]
		resolved, ok := os.LookupEnv(name)
		if !ok || strings.TrimSpace(resolved) == "" {
			missing = true
			return ""
		}
		return resolved
	})
	if missing {
		return "", errProbeStart
	}
	if strings.Contains(expanded, "${") || strings.ContainsAny(expanded, "\x00\r\n") {
		return "", errProbeStart
	}
	return expanded, nil
}

func resolveProbeURL(endpoint string) (string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", errProbeStart
	}
	query := parsed.Query()
	for name, values := range query {
		if !sensitiveName.MatchString(name) {
			continue
		}
		for i, value := range values {
			if !envReference.MatchString(value) {
				return "", errProbeStart
			}
			key := value[2 : len(value)-1]
			resolved, ok := os.LookupEnv(key)
			if !ok || strings.TrimSpace(resolved) == "" {
				return "", errProbeStart
			}
			values[i] = resolved
		}
		query[name] = values
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (p *httpProbeRPC) setProtocolVersion(version string) {
	p.protocolVersion = version
}

func (p *httpProbeRPC) request(ctx context.Context, id, method string, params any, _ bool) (probeResponse, error) {
	message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	encoded, err := json.Marshal(message)
	if err != nil {
		return probeResponse{}, errProbeProtocol
	}
	timeout := probeRequestTimeout
	if method == "tools/call" {
		timeout = 45 * time.Second
	}
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, p.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return probeResponse{}, errProbeStart
	}
	request.Header = p.headers.Clone()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if p.sessionID != "" {
		request.Header.Set("Mcp-Session-Id", p.sessionID)
	}
	if p.protocolVersion != "" {
		request.Header.Set("Mcp-Protocol-Version", p.protocolVersion)
	}
	response, err := p.client.Do(request)
	if err != nil {
		if requestCtx.Err() != nil || ctx.Err() != nil {
			return probeResponse{}, errProbeTimeout
		}
		return probeResponse{}, errProbeHTTPConnect
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return probeResponse{}, errProbeHTTPAuth
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return probeResponse{}, errProbeHTTPRedirect
	}
	if response.StatusCode != http.StatusOK {
		return probeResponse{}, errProbeHTTPStatus
	}
	if sessionID := response.Header.Get("Mcp-Session-Id"); sessionID != "" {
		if len(sessionID) > 512 || strings.ContainsAny(sessionID, "\x00\r\n") {
			return probeResponse{}, errProbeProtocol
		}
		p.sessionID = sessionID
	}
	return readHTTPResponse(response, id)
}

// ReadHTTPResult decodes one matching JSON-RPC result from a bounded JSON or
// SSE response. The caller owns transport, status validation and body closure.
func ReadHTTPResult(response *http.Response, id string) (json.RawMessage, error) {
	message, err := readHTTPResponse(response, id)
	return message.Result, err
}

func readHTTPResponse(response *http.Response, id string) (probeResponse, error) {
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	switch contentType {
	case "application/json":
		return readHTTPJSONResponse(response.Body, id)
	case "text/event-stream":
		return readHTTPSSEResponse(response.Body, id)
	default:
		return probeResponse{}, errProbeProtocol
	}
}

func (p *httpProbeRPC) notify(ctx context.Context, method string) error {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	encoded, err := json.Marshal(message)
	if err != nil {
		return errProbeProtocol
	}
	requestCtx, cancel := context.WithTimeout(ctx, probeRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, p.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return errProbeStart
	}
	request.Header = p.headers.Clone()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if p.sessionID != "" {
		request.Header.Set("Mcp-Session-Id", p.sessionID)
	}
	if p.protocolVersion != "" {
		request.Header.Set("Mcp-Protocol-Version", p.protocolVersion)
	}
	response, err := p.client.Do(request)
	if err != nil {
		if requestCtx.Err() != nil || ctx.Err() != nil {
			return errProbeTimeout
		}
		return errProbeHTTPConnect
	}
	defer response.Body.Close()
	if sessionID := response.Header.Get("Mcp-Session-Id"); sessionID != "" {
		if len(sessionID) > 512 || strings.ContainsAny(sessionID, "\x00\r\n") {
			return errProbeProtocol
		}
		p.sessionID = sessionID
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return errProbeHTTPRedirect
	}
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return errProbeHTTPAuth
	}
	if response.StatusCode != http.StatusAccepted && response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
		return errProbeHTTPStatus
	}
	return nil
}

func readHTTPJSONResponse(body io.Reader, id string) (probeResponse, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxProbeHTTPResponseBytes+1))
	if err != nil || len(data) > maxProbeHTTPResponseBytes {
		return probeResponse{}, errProbeOutput
	}
	return decodeHTTPProbeResponse(data, id)
}

func readHTTPSSEResponse(body io.Reader, id string) (probeResponse, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), maxProbeLineBytes)
	var eventData []string
	consumed := 0
	for scanner.Scan() {
		line := scanner.Text()
		consumed += len(line) + 1
		if consumed > maxProbeHTTPResponseBytes {
			return probeResponse{}, errProbeOutput
		}
		if line == "" {
			if len(eventData) > 0 {
				response, err := decodeHTTPProbeResponse([]byte(strings.Join(eventData, "\n")), id)
				if err == nil || errors.Is(err, errProbeRPC) {
					return response, err
				}
				eventData = eventData[:0]
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			eventData = append(eventData, strings.TrimLeft(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return probeResponse{}, errProbeOutput
		}
		return probeResponse{}, errProbeProtocol
	}
	if len(eventData) > 0 {
		return decodeHTTPProbeResponse([]byte(strings.Join(eventData, "\n")), id)
	}
	return probeResponse{}, errProbeProtocol
}

func decodeHTTPProbeResponse(data []byte, id string) (probeResponse, error) {
	var response probeResponse
	if json.Unmarshal(data, &response) != nil || response.JSONRPC != "2.0" {
		return probeResponse{}, errProbeProtocol
	}
	wantID, _ := json.Marshal(id)
	if !bytes.Equal(response.ID, wantID) {
		// Streamable servers may include notifications or other request IDs in
		// the same stream. They carry no authority for this probe.
		return probeResponse{}, errProbeProtocol
	}
	if response.Error != nil {
		if response.Error.Code == -32022 {
			return response, errProbeVersion
		}
		return probeResponse{}, errProbeRPC
	}
	if len(response.Result) == 0 || bytes.Equal(response.Result, []byte("null")) {
		return probeResponse{}, errProbeProtocol
	}
	return response, nil
}
