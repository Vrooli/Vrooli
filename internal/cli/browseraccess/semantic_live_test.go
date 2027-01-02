package browseraccess

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpstdio"
)

// Exercise the real installed MCP tool, its signed lease and a disposable
// localhost page. No personal tab, project, external site or saved run.
func TestManagedSemanticBrowserLive(t *testing.T) {
	if os.Getenv("VROOLI_TEST_MANAGED_BROWSER") != "1" {
		t.Skip("requires an eligible local Agent Manager identity")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Pending</title>
<label>Project <input onkeydown="if(event.key==='Enter') document.title='Ready'"></label>
<button onmouseenter="this.dataset.hovered='yes'" onclick="if(this.dataset.hovered && document.title==='Ready' && document.querySelector('input').value==='Fixture') document.title='Confirmed'">Continue</button>
<input type="password" oninput="document.title='Unexpected input'">`)
	}))
	defer page.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "vrooli", "browser", "mcp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("MCP process: %v", err)
		}
	}()
	write, read := json.NewEncoder(stdin), json.NewDecoder(stdout)
	type block struct {
		Type, Text, MimeType string
		Data                 []byte
	}
	id := 0
	call := func(name string, args object, denied bool) []block {
		t.Helper()
		id++
		meta := object{"io.modelcontextprotocol/protocolVersion": mcpstdio.Modern,
			"io.modelcontextprotocol/clientInfo":         object{"name": "fixture", "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": object{}}
		if err := write.Encode(object{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": object{"_meta": meta, "name": "browser_" + name, "arguments": args}}); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			ID     int
			Error  json.RawMessage
			Result struct {
				IsError    bool
				ResultType string
				Content    []block
			}
		}
		if err := read.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if reply.ID != id || reply.Error != nil || reply.Result.ResultType != "complete" || reply.Result.IsError != denied || len(reply.Result.Content) == 0 {
			var detail string
			if reply.Result.IsError && len(reply.Result.Content) > 0 {
				detail = reply.Result.Content[0].Text
			}
			t.Fatalf("%s (#%d) unexpected response, protocol error %t, tool error %t %.240s", name, id, reply.Error != nil, reply.Result.IsError, detail)
		}
		return reply.Result.Content
	}
	shot := call("screenshot", object{"url": page.URL, "width": 390, "height": 844}, false)
	if len(shot) != 2 || shot[0].Type != "text" || shot[1].Type != "image" || shot[1].MimeType != "image/png" {
		t.Fatal("missing native PNG block")
	}
	dims, err := png.DecodeConfig(bytes.NewReader(shot[1].Data))
	if err != nil || (dims.Width != 390 && dims.Width != 780) {
		t.Fatal("incorrect mobile screenshot")
	}
	var opened struct {
		ID string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(call("open", object{"start_url": page.URL}, false)[0].Text), &opened); err != nil || opened.ID == "" {
		t.Fatal("no leased browser")
	}
	session := object{"session_id": opened.ID}
	defer call("close", session, false)
	type node struct {
		Role, Name, Ref string
		Children        []node
	}
	elements := func() map[string]string {
		t.Helper()
		var result struct{ Tree struct{ Root node } }
		msg := call("elements", session, false)[0].Text
		if err := json.Unmarshal([]byte(msg), &result); err != nil {
			t.Fatal(err)
		}
		refs := map[string]string{}
		var visit func(node)
		visit = func(item node) {
			if item.Name == "Fixture" {
				t.Fatal("field text leaked into observation")
			}
			if item.Ref != "" {
				refs[strings.TrimSpace(item.Name)] = item.Ref
			}
			for _, child := range item.Children {
				visit(child)
			}
		}
		visit(result.Tree.Root)
		if refs["Project"] == "" || refs["Continue"] == "" {
			t.Fatal("incomplete semantic targets")
		}
		return refs
	}
	act := func(task object, denied bool) {
		t.Helper()
		task["session_id"] = opened.ID
		blocks := call("act", task, denied)
		if denied {
			code := "PRIVATE_INPUT_REQUIRED"
			if task["operation"] == "click" {
				code = "ACCESSIBILITY_REFERENCE_STALE"
			}
			if !strings.Contains(blocks[0].Text, code) {
				t.Fatalf("expected recovery code %s", code)
			}
			return
		}
		var result struct{ Outcome struct{ Success bool } }
		if err := json.Unmarshal([]byte(blocks[0].Text), &result); err != nil || !result.Outcome.Success {
			t.Fatalf("%v failed", task["operation"])
		}
	}
	refs := elements()
	act(object{"operation": "fill", "ref": refs["Project"], "value": "Fixture"}, false)
	act(object{"operation": "keyboard", "key": "Enter"}, false)
	next := elements()
	act(object{"operation": "click", "ref": refs["Continue"]}, true)
	act(object{"operation": "hover", "ref": next["Continue"]}, false)
	act(object{"operation": "click", "ref": next["Continue"]}, false)
	act(object{"operation": "focus", "selector": "input[type=password]"}, false)
	act(object{"operation": "keyboard", "key": "x"}, true)
	act(object{"operation": "fill", "selector": "input[type=password]", "value": "private"}, true)
	var final struct{ Title string }
	if err := json.Unmarshal([]byte(call("observe", session, false)[0].Text), &final); err != nil || final.Title != "Confirmed" {
		t.Fatal("native interaction outcome not confirmed")
	}
	trace := call("trace", session, false)[0].Text
	for _, v := range []string{"Fixture", "private", "Enter"} {
		if bytes.Contains([]byte(trace), []byte(`"`+v+`"`)) {
			t.Fatalf("raw input survived trace redaction")
		}
	}
	if os.Getenv("VROOLI_TEST_MANAGED_PROGRAM") == "1" {
		testManagedProgram(t, func(name string, args object) string { return call(name, args, false)[0].Text })
	}
}
