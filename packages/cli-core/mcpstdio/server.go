// Package mcpstdio implements the newline-delimited, tools-only MCP server
// transport. Authority, argument validation and idempotency belong to the tool.
package mcpstdio

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"
)

type object = map[string]any

const (
	Modern = "2026-07-28"
	Legacy = "2025-11-25"
)

var versions = []string{Modern, Legacy, "2025-06-18", "2025-03-26", "2024-11-05"}

type Server struct {
	Name, Version   string
	Tools           []object
	Call            func(context.Context, Call) (object, error)
	MaxRequestBytes int
	CallTimeout     time.Duration
}

// Call keeps arguments and the request identifier lossless. Metadata is
// separate from model-supplied arguments and never implies an authorization.
type Call struct {
	ID        json.RawMessage            `json:"-"`
	Name      string                     `json:"name"`
	Arguments json.RawMessage            `json:"arguments"`
	Meta      map[string]json.RawMessage `json:"_meta"`
}

func (c Call) MetadataString(key string) (string, error) {
	var value string
	if raw, ok := c.Meta[key]; ok && (len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil) {
		return "", errors.New("expected string metadata")
	}
	return value, nil
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  struct {
		Call
		Version string `json:"protocolVersion"`
	} `json:"params"`
}

func validID(id json.RawMessage) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	if id[0] == '"' {
		return true
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}

func validClientMetadata(meta map[string]json.RawMessage) bool {
	var client struct{ Name, Version string }
	var capabilities object
	return json.Unmarshal(meta["io.modelcontextprotocol/clientInfo"], &client) == nil && client.Name != "" && client.Version != "" &&
		json.Unmarshal(meta["io.modelcontextprotocol/clientCapabilities"], &capabilities) == nil && capabilities != nil
}

// Serve serializes calls on this input stream. This preserves the order of
// browser actions and prevents concurrent mutation of a client's order state.
func (s Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	if s.MaxRequestBytes <= 0 || s.CallTimeout <= 0 || s.Call == nil || s.Name == "" || s.Version == "" {
		return errors.New("incomplete MCP server configuration")
	}
	tools := make(map[string]bool, len(s.Tools))
	for _, tool := range s.Tools {
		name, _ := tool["name"].(string)
		if name == "" || tools[name] {
			return errors.New("MCP tool names must be unique and non-empty")
		}
		tools[name] = true
	}
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, s.MaxRequestBytes)
	send := json.NewEncoder(out)
	info := object{"name": s.Name, "version": s.Version}
	capabilities := object{"tools": object{}}
	initialized := false
	for lines.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var req message
		err := json.Unmarshal(lines.Bytes(), &req)
		if err == nil && req.JSONRPC == "2.0" && req.Method != "" && len(req.ID) == 0 {
			continue
		}
		reply := object{"jsonrpc": "2.0", "id": req.ID}
		reject := func(code int, message string) { reply["error"] = object{"code": code, "message": message} }
		version, metaErr := req.Params.MetadataString("io.modelcontextprotocol/protocolVersion")
		modern := version == Modern
		var result object
		switch {
		case err != nil && !json.Valid(lines.Bytes()):
			reply["id"] = nil
			reject(-32700, "Parse error")
		case err != nil || req.JSONRPC != "2.0" || req.Method == "" || !validID(req.ID):
			reply["id"] = nil
			reject(-32600, "Invalid request")
		case metaErr != nil:
			reject(-32602, "Invalid protocol metadata")
		case version != "" && !modern:
			reply["error"] = object{"code": -32022, "message": "Unsupported protocol version", "data": object{"supported": versions, "requested": version}}
		case modern && !validClientMetadata(req.Params.Meta):
			reject(-32602, "Include clientInfo and clientCapabilities in _meta")
		case req.Method == "initialize" && !modern:
			negotiated := Legacy
			for _, v := range versions[1:] {
				if req.Params.Version == v {
					negotiated = v
					break
				}
			}
			initialized = true
			result = object{"protocolVersion": negotiated, "serverInfo": info, "capabilities": capabilities}
		case req.Method == "server/discover" && modern:
			result = object{"supportedVersions": versions, "serverInfo": info, "capabilities": capabilities}
		case req.Method == "ping":
			result = object{}
		case !modern && !initialized:
			reject(-32600, "Initialize first or supply per-request MCP metadata")
		case req.Method == "tools/list":
			result = object{"tools": s.Tools}
		case req.Method == "tools/call":
			call := req.Params.Call
			call.ID = req.ID
			if !tools[call.Name] {
				reject(-32602, "Unknown tool")
				break
			}
			if len(call.Arguments) == 0 {
				call.Arguments = json.RawMessage("{}")
			}
			if call.Arguments[0] != '{' {
				reject(-32602, "Tool arguments must be an object")
				break
			}
			job, stop := context.WithTimeout(ctx, s.CallTimeout)
			result, err = s.Call(job, call)
			stop()
			if err != nil {
				result = object{"isError": true, "content": []object{{"type": "text", "text": err.Error()}}}
			} else if result == nil {
				reject(-32603, "Missing tool result")
			}
		default:
			reject(-32601, "Method not found")
		}
		if result != nil {
			if modern {
				result["resultType"] = "complete"
			}
			reply["result"] = result
		}
		if err := send.Encode(reply); err != nil {
			return err
		}
	}
	return lines.Err()
}
