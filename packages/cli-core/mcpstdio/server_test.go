package mcpstdio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const metadata = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"probe","version":"1"},"io.vrooli/idempotencyKey":"test-1"}`

func TestStdioNegotiationAndToolBoundary(t *testing.T) {
	calls := 0
	server := Server{Name: "probe", Version: "1", MaxRequestBytes: 4096, CallTimeout: time.Second,
		Tools: []object{{"name": "check"}}, Call: func(ctx context.Context, c Call) (object, error) {
			calls++
			if _, ok := ctx.Deadline(); !ok {
				t.Error("unbounded tool")
			}
			if c.Name != "check" {
				t.Errorf("unlisted tool %q", c.Name)
			}
			key, err := c.MetadataString("io.vrooli/idempotencyKey")
			if string(c.ID) == `"one"` {
				if key != "test-1" || err != nil || string(c.Arguments) != `{"amount":9007199254740993}` {
					t.Error("lost idempotency or precision")
				}
				return object{"content": []object{{"type": "text", "text": "ok"}}}, nil
			}
			return nil, errors.New("unavailable")
		}}
	cases := []struct{ request, contains string }{
		{`{"jsonrpc":"2.0","method":"tools/call","id":"one","params":{` + metadata + `,"name":"check","arguments":{"amount":9007199254740993}}}`, `"resultType":"complete"`},
		{`{"jsonrpc":"2.0","method":"server/discover","id":2,"params":{` + metadata + `}}`, `"supportedVersions":["2026-07-28","2025-11-25"`},
		{`{"jsonrpc":"2.0","method":"tools/list","id":3}`, `"code":-32600`},
		{`{"jsonrpc":"2.0","method":"tools/call","id":4,"params":{"name":"check","_meta":{"io.modelcontextprotocol/protocolVersion":"2099-01-01"}}}`, `"code":-32022`},
		{`{"jsonrpc":"2.0","method":"tools/list","id":5,"params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`, `"code":-32602`},
		{`{"jsonrpc":"2.0","method":"initialize","id":6,"params":{"protocolVersion":"2024-11-05"}}`, `"protocolVersion":"2024-11-05"`},
		{`{"jsonrpc":"2.0","method":"tools/call","id":7,"params":{"name":"check"}}`, `"isError":true`},
		{`{"jsonrpc":"2.0","method":"tools/call","id":8,"params":{"name":"unknown"}}`, `"code":-32602`},
		{`{"jsonrpc":"2.0","method":"tools/call","id":9,"params":{"name":"check","arguments":null}}`, `"code":-32602`},
		{`{"jsonrpc":"2.0","method":"tools/call","id":null,"params":{"name":"check"}}`, `"code":-32600`},
		{`{}`, `"code":-32600`},
		{`{`, `"code":-32700`},
		{`{"jsonrpc":"2.0","method":"ping","id":12}`, `"result":{}`},
	}
	var in, out strings.Builder
	fmt.Fprintln(&in, `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"check"}}`)
	for _, test := range cases {
		fmt.Fprintln(&in, test.request)
	}
	if err := server.Serve(t.Context(), strings.NewReader(in.String()), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != len(cases) || calls != 2 {
		t.Fatalf("received %d replies, dispatched %d calls", len(lines), calls)
	}
	for i, line := range lines {
		if !json.Valid([]byte(line)) || !strings.Contains(line, cases[i].contains) {
			t.Errorf("%s => %s", cases[i].request, line)
		}
	}
}
