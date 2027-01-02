package agentaccess

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"device-control/cli/browser/internal/appctx"
	"github.com/vrooli/api-core/browserinteraction"
)

type harnessToolRequest struct {
	Method string          `json:"method"`
	Name   string          `json:"name,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
}

type harnessRPC struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// The CLI is the only MCP transport. A first-party signed request carries each
// operation. No child process, model client, port or session is created here.
func launchHarness(ctx *appctx.Context, sessionID, adapterID string, in io.Reader, out, diagnostics io.Writer) error {
	if !browserinteraction.ValidSessionID(sessionID) || !safePathSegment(adapterID) {
		return errors.New("browser harness requires an existing --session and explicit --adapter from browser harnesses")
	}
	registered, err := loadHarnesses(ctx)
	if err != nil {
		return err
	}
	var selected Harness
	for _, adapter := range registered {
		if adapter.ID == adapterID {
			selected = adapter
			break
		}
	}
	if selected.ID == "" {
		return errors.New("unknown browser harness. Run device-control browser harnesses")
	}
	if selected.Transport != "mcp-stdio" {
		return fmt.Errorf("%s cannot run over stdio. %s", selected.ID, strings.TrimSpace(strings.Join([]string{selected.Summary, selected.Runtime, selected.Cost}, " ")))
	}
	path := "/browser/sessions/" + sessionID + "/harnesses/" + adapterID + "/mcp"
	invoke := func(call harnessToolRequest) (json.RawMessage, error) {
		body, err := json.Marshal(call)
		if err != nil || len(body) > maxRequestBytes {
			return nil, errors.New("invalid MCP request")
		}
		status, raw, err := request(ctx, "POST", path, body)
		if err == nil && status != http.StatusOK {
			return nil, browserinteraction.ResponseError(status, raw)
		}
		if err != nil || len(raw) > 2<<20 || !json.Valid(raw) || bytes.TrimSpace(raw)[0] != '{' {
			return nil, errors.New(browserinteraction.Reject(http.StatusBadGateway, "OUTCOME_UNKNOWN").Message)
		}
		return raw, nil
	}
	// Ensure the actual installed integration and the session are available
	// before announcing capabilities. This reads no page data and spends no tokens.
	catalogue, err := invoke(harnessToolRequest{Method: "tools/list"})
	if err != nil {
		return errors.New("cannot start this harness. Check the installed runtime and the active managed session grant")
	}
	var advertised struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if json.Unmarshal(catalogue, &advertised) != nil || len(advertised.Tools) == 0 {
		return errors.New("browser harness returned no tools")
	}
	info := selected.ID + " " + selected.Version
	if selected.Upstream != "" {
		info += " (" + selected.Upstream + " " + selected.PinnedVersion + ")"
	}
	fmt.Fprintf(diagnostics, "%s. %s. MCP over stdio on this managed session only. %s\n", info, selected.Runtime, selected.Cost)
	return serveHarness(in, out, selected, catalogue, invoke)
}

func validRPCID(id json.RawMessage) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	if id[0] == '"' {
		return true
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}

func serveHarness(in io.Reader, out io.Writer, selected Harness, catalogue json.RawMessage, invoke func(harnessToolRequest) (json.RawMessage, error)) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), maxRequestBytes)
	encoder := json.NewEncoder(out)
	initialized := false
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var packet harnessRPC
		reply := map[string]any{"jsonrpc": "2.0", "id": nil}
		reject := func(code int, message string) { reply["error"] = map[string]any{"code": code, "message": message} }
		switch {
		case !json.Valid(line):
			reject(-32700, "Invalid JSON")
		case json.Unmarshal(line, &packet) != nil || packet.JSONRPC != "2.0" || packet.Method == "":
			reject(-32600, "Invalid MCP request")
		case len(packet.ID) == 0:
			continue // Notifications cannot execute tools.
		case !validRPCID(packet.ID):
			reject(-32600, "Invalid request ID")
		default:
			reply["id"] = packet.ID
			switch {
			case packet.Method == "ping":
				reply["result"] = struct{}{}
			case packet.Method == "initialize" && !initialized:
				var params struct {
					Version string `json:"protocolVersion"`
				}
				if json.Unmarshal(packet.Params, &params) != nil || params.Version == "" {
					reject(-32602, "A protocol version is required")
					break
				}
				switch params.Version {
				case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
				default:
					params.Version = "2025-06-18"
				}
				reply["result"] = map[string]any{
					"protocolVersion": params.Version, "capabilities": map[string]any{"tools": struct{}{}},
					"serverInfo":   map[string]string{"name": "device-control-" + selected.ID, "version": selected.Version},
					"instructions": selected.Summary + " Use the latest references. Return passwords, consent and private decisions to the user. " + selected.Cost,
				}
				initialized = true
			case !initialized:
				reject(-32002, "Initialize first")
			case packet.Method == "tools/list":
				reply["result"] = catalogue
			case packet.Method == "tools/call":
				var params struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
					Meta      json.RawMessage `json:"_meta"`
				}
				decoder := json.NewDecoder(bytes.NewReader(packet.Params))
				decoder.DisallowUnknownFields()
				if decoder.Decode(&params) != nil || params.Name == "" || len(params.Arguments) > 0 && params.Arguments[0] != '{' {
					reject(-32602, "Invalid tool arguments")
					break
				}
				result, err := invoke(harnessToolRequest{Method: packet.Method, Name: params.Name, Input: params.Arguments})
				if err != nil {
					reply["result"] = map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": err.Error()}}}
				} else {
					reply["result"] = result
				}
			default:
				reject(-32601, "Unsupported method")
			}
		}
		if err := encoder.Encode(reply); err != nil {
			return err
		}
	}
	if scanner.Err() != nil {
		return errors.New("MCP input failed or exceeded the 1 MiB message limit")
	}
	return nil
}
