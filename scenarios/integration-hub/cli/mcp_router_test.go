package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSharedHubBoundary(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, account := range []bool{false, true} {
		args := []string{"hub"}
		if account {
			args = append(args, "--account", "firecrawl-oauth")
		}
		var buf bytes.Buffer
		input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"hub_find","arguments":{"query":""}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"hub_call","arguments":{"server":"firecrawl","tool":"firecrawl_search","arguments":{"query":"never-send"}}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"hub_prepare","arguments":{"server":"firecrawl-oauth","tool":"firecrawl_monitor_delete"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tools/call"}}
`)
		if err := publicCommand(t.Context(), args, input, &buf, time.Now); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(buf.String(), "never-send") {
			t.Fatal("leaked input")
		}
		dec := json.NewDecoder(&buf)
		for i := 1; i <= 6; i++ {
			var r struct {
				ID     int
				Error  json.RawMessage
				Result struct {
					Tools   []json.RawMessage
					IsError bool
					Content []struct{ Text string }
				}
			}
			if err := dec.Decode(&r); err != nil || r.ID != i {
				t.Fatal(i, err)
			}
			switch i {
			case 2:
				if len(r.Result.Tools) != 3 {
					t.Fatal("unexpected surface")
				}
			case 3:
				var routes []struct {
					Server, Tool string
					Account      bool `json:"uses_account"`
				}
				if len(r.Result.Content) != 1 || json.Unmarshal([]byte(r.Result.Content[0].Text), &routes) != nil {
					t.Fatal("no search results")
				}
				public, oauth := false, false
				for _, route := range routes {
					if route.Account && !account {
						t.Fatal("account leaked")
					}
					if route.Tool == "firecrawl_search" {
						if route.Server == "firecrawl" {
							public = true
						}
						if route.Server == "firecrawl-oauth" {
							oauth = true
						}
					}
				}
				if !public || oauth != account {
					t.Fatal(public, oauth, account)
				}
			case 4, 5:
				if !r.Result.IsError {
					t.Fatal("accepted unauthorised or unpinned tool")
				}
			case 6:
				if r.Error == nil {
					t.Fatal("method bypass")
				}
			}
		}
	}
}
