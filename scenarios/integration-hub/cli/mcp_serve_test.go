package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestAccountBridgeAndCLISharePolicyAndEvidence(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("requires node")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("VROOLI_MCP_LOGIN", "1")
	t.Setenv("CF_ACCESS_JWT_ASSERTION", "test-assertion")
	path, c, err := localMCP()
	if err != nil {
		t.Fatal(err)
	}
	s, _ := c.Lookup("firecrawl-oauth")
	transport, err := s.AccountTransport()
	if err != nil {
		t.Fatal(err)
	}
	file := transport.Args[0]
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	names, _ := json.Marshal(s.ExpectedTools)
	fake := `
if(process.env.CF_ACCESS_JWT_ASSERTION || process.env.VROOLI_MCP_LOGIN)process.exit(1)
const tools=` + string(names) + `.map(name=>({name,inputSchema:{type:"object",required:["query"]},annotations:{destructiveHint:name==="firecrawl_parse"}}))
require('readline').createInterface({input:process.stdin}).on('line',line=>{
 const r=JSON.parse(line)
 if(!r.id)return
 let result
 if(r.method==="initialize")result={protocolVersion:"2025-06-18",capabilities:{tools:{}},serverInfo:{name:"fixture",version:"1"}}
 else if(r.method==="tools/list") result={tools}
 else if(r.method==="tools/call" && r.params.name==="firecrawl_search")result={content:[{type:"text",text:"private-result"}]}
 else process.exit(2)
 console.log(JSON.stringify({jsonrpc:"2.0",id:r.id,result}))
})
`
	if err := os.WriteFile(file, []byte(fake), 0600); err != nil {
		t.Fatal(err)
	}
	input := strings.NewReader(`{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"firecrawl_monitor_delete","arguments":{}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"firecrawl_search","arguments":{"query":"private-query"}}}
`)
	var out bytes.Buffer
	if err := accountMCP(t.Context(), s.Args[1:], input, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[1], "firecrawl_search") || strings.Contains(lines[1], "firecrawl_parse") || strings.Contains(lines[1], "firecrawl_monitor_delete") || !strings.Contains(lines[2], "-32602") || !strings.Contains(lines[3], "private-result") {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := publicCommand(t.Context(), []string{"call", s.ID, "firecrawl_monitor_delete"}, strings.NewReader("{}"), &out, time.Now); err == nil || !strings.Contains(err.Error(), "allowlist") {
		t.Fatal(err)
	}
	if err := publicCommand(t.Context(), []string{"validate", s.ID, "firecrawl_search"}, strings.NewReader(`{"query":"private-query"}`), &out, time.Now); err != nil || !strings.Contains(out.String(), `"valid":true`) || strings.Contains(out.String(), "private-") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := publicCommand(t.Context(), []string{"call", s.ID, "firecrawl_search", "--schema", strings.Repeat("0", 64)}, strings.NewReader(`{"query":"private-query"}`), &out, time.Now); err == nil || !strings.Contains(err.Error(), "schema changed") || out.Len() != 0 {
		t.Fatal(err)
	}
	status, err := mcpcatalog.LoadProbeStatus(path, s, time.Now())
	if err != nil || status.ToolCount != 44 || status.ToolSurface != "matches_expected" {
		t.Fatal(status, err)
	}
	calls, err := c.ToolHealth(path, s.ID, time.Now())
	if err != nil || len(calls) != 10 {
		t.Fatal(calls, err)
	}
	found := false
	for _, call := range calls {
		if call.Name == "firecrawl_search" && call.State == "succeeded" {
			found = true
		}
	}
	if !found {
		t.Fatal(calls)
	}
	err = filepath.WalkDir(filepath.Dir(path), func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if bytes.Contains(b, []byte("private-")) {
			t.Fatal("receipt contains private input or output")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(fake, "result={tools}", "result={tools:tools.slice(1)}", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publicCommand(t.Context(), []string{"call", s.ID, "firecrawl_search"}, strings.NewReader(`{"query":"x"}`), &out, time.Now); err == nil || !strings.Contains(err.Error(), "tool list changed") {
		t.Fatal(err)
	}
}

func TestBridgeReceiptFailurePreservesResponse(t *testing.T) {
	var log bytes.Buffer
	data := json.RawMessage(`{"content":[]}`)
	result, err := accountCallResult(data, nil, os.ErrPermission, &log)
	if err != nil || !bytes.Equal(result.(json.RawMessage), data) || !strings.Contains(log.String(), "receipt") || strings.Contains(log.String(), os.ErrPermission.Error()) {
		t.Fatal(result, err, log.String())
	}
	if result, err := accountCallResult(nil, os.ErrInvalid, os.ErrPermission, &log); result != nil || err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatal(result, err)
	}
}

func TestPublicBridgeDeniesUnselectedCallsOffline(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit_feedback","arguments":{}}}
`)
	if err := publicCommand(t.Context(), []string{"serve", "firecrawl-docs"}, in, &out, time.Now); err != nil || !strings.Contains(out.String(), "-32602") {
		t.Fatal(err, out.String())
	}
}
