package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// Terminate MCP locally so clients cannot bypass reviewed tool selection by
// sending an unlisted method, a batch or a direct tools/call. Each operation
// gets one fresh upstream session and the same receipts as the CLI.
type accountRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  struct {
		Protocol  string          `json:"protocolVersion"`
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"params"`
}

func serveAccount(ctx context.Context, path string, s mcpcatalog.Server, in io.Reader, out io.Writer) error {
	return serveMCP(s.ID, in, out, func(name string) bool { return s.AllowsAccountTool(name) || s.AllowsPublicTool(name) }, func(r accountRequest) (any, error) { return accountOperation(ctx, path, s, r) })
}

func serveMCP(id string, in io.Reader, out io.Writer, allowed func(string) bool, operation func(accountRequest) (any, error)) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, mcpcatalog.MaxPublicInput+16384)
	enc := json.NewEncoder(out)
	initialized := false
	for scanner.Scan() {
		var r accountRequest
		if json.Unmarshal(scanner.Bytes(), &r) != nil || r.JSONRPC != "2.0" {
			return errors.New("invalid MCP request")
		}
		if len(r.ID) == 0 {
			continue
		}
		response := map[string]any{"jsonrpc": "2.0", "id": r.ID}
		reject := func(code int, message string) { response["error"] = map[string]any{"code": code, "message": message} }
		switch {
		case r.Method == "initialize" && !initialized:
			version := r.Params.Protocol
			switch version {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				version = "2025-11-25"
			}
			response["result"] = map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": id, "version": "1.0.0"}}
			initialized = true
		case r.Method == "ping":
			response["result"] = struct{}{}
		case !initialized:
			reject(-32600, "initialize first")
		case r.Method == "tools/list" || r.Method == "tools/call":
			if r.Method == "tools/call" && !allowed(r.Params.Name) {
				reject(-32602, "tool outside reviewed server policy")
				break
			}
			result, err := operation(r)
			if err != nil {
				reject(-32000, err.Error())
			} else {
				response["result"] = result
			}
		default:
			reject(-32601, "unsupported MCP method")
		}
		if err := enc.Encode(response); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func accountOperation(ctx context.Context, path string, s mcpcatalog.Server, r accountRequest) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var session *mcpcatalog.PublicSession
	var closeSession func()
	var err error
	if s.ReviewedPublic() {
		session, err = s.OpenReviewedPublic(ctx)
	} else {
		session, closeSession, err = s.OpenAccountTools(ctx)
	}
	if closeSession != nil {
		defer closeSession()
	}
	if !savePublicSession(path, s, session, time.Now) {
		return nil, errors.New("cannot save MCP discovery status")
	}
	if err != nil {
		return nil, err
	}
	if !session.MatchesExpected {
		return nil, errors.New("MCP inventory changed, review before calling")
	}
	if r.Method == "tools/list" {
		return map[string]any{"tools": session.Tools}, nil
	}
	args := r.Params.Arguments
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	result, err := session.Call(ctx, r.Params.Name, args)
	return accountCallResult(result, err, session.SaveCallReceipt(path, s, time.Now()), os.Stderr)
}

// A receipt write failure must not turn a completed upstream call into a
// retryable JSON-RPC error. Keep diagnostics off the protocol stdout stream.
func accountCallResult(result json.RawMessage, callErr, saveErr error, diagnostics io.Writer) (any, error) {
	if saveErr != nil {
		if callErr != nil {
			return nil, errors.New("tool outcome unknown, receipt unavailable")
		}
		fmt.Fprintln(diagnostics, "Tool returned a result but its local health receipt could not be saved. Avoid repeating the call.")
	}
	return result, callErr
}
