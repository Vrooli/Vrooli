package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPublicCommandOffline(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-004]
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var buf bytes.Buffer
	if err := run(t.Context(), []string{"mcp", "list"}, "private-assertion", strings.NewReader(""), &buf); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Server string
		Tools  []string `json:"expected_tools"`
	}
	if json.Unmarshal(buf.Bytes(), &rows) != nil || len(rows) != 14 || strings.Contains(buf.String(), "private-assertion") {
		t.Fatal("unexpected list")
	}
	for _, row := range rows {
		if row.Server == "gsc" || len(row.Tools) == 0 {
			t.Fatal("unexpected server")
		}
	}
	for _, args := range []string{"mcp tools gsc", "mcp tools unknown", "mcp call firecrawl unlisted", "mcp call firecrawl firecrawl_search", "mcp call firecrawl firecrawl_search extra"} {
		buf.Reset()
		err := run(t.Context(), strings.Fields(args), "private-assertion", strings.NewReader("private-input"), &buf)
		if err == nil || buf.Len() != 0 || strings.Contains(err.Error(), "private") {
			t.Fatal("invalid input accepted or exposed")
		}
	}
}

func TestFindToolsOffline(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	find := func(q string) []toolMatch {
		t.Helper()
		var buf bytes.Buffer
		err := run(t.Context(), append([]string{"mcp", "find"}, strings.Fields(q)...), "private-assertion", strings.NewReader("private-input"), &buf)
		var rows []toolMatch
		if err != nil || json.Unmarshal(buf.Bytes(), &rows) != nil || rows == nil || strings.Contains(buf.String(), "private-") {
			t.Fatal("unexpected result", err)
		}
		return rows
	}
	if rows := find("markdown"); len(rows) != 3 || rows[0].Name != "firecrawl_scrape" || rows[0].LastCall != "not_called" || rows[0].Protocol != "not_probed" {
		t.Fatal(rows)
	}
	if rows := find("sitemaps"); len(rows) != 1 || rows[0].Server != "gsc" || rows[0].LastCall != "" {
		t.Fatal(rows)
	}
	if len(find("scrape pdf")) != 0 || len(find("")) != 99 {
		t.Fatal("incorrect coverage")
	}
}

func TestPrepareRejectsBeforeNetwork(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{{"prepare", "firecrawl"}, {"prepare", "firecrawl", "unknown"}, {"prepare", "firecrawl-oauth", "firecrawl_search_feedback"}, {"prepare", "github", "search"}} {
		var b bytes.Buffer
		if err := publicCommand(t.Context(), args, nil, &b, time.Now); err == nil || b.Len() != 0 {
			t.Fatal(args)
		}
	}
}
