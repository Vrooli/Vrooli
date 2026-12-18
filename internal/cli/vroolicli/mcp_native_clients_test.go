package vroolicli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestParseGrokMCPListRetainsOnlyInventoryMetadata(t *testing.T) {
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion, Servers: []mcpcatalog.Server{{
		ID: "gsc", Description: "fixture", Transport: "stdio", Command: "uvx",
		Args: []string{"open-gsc-mcp==1.4.0"}, Env: map[string]string{"GSC_ENABLE_WRITES": "0"},
		Enabled: true,
	}}}
	data := []byte(`[{"name":"gsc","scope":"user","enabled":true,"command":"uvx","args":["open-gsc-mcp==1.4.0"],"env":{"GSC_ENABLE_WRITES":"0","TOKEN":"secret-value"}}]`)
	entries, err := parseGrokMCPList(data, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Harness != "grok" || entries[0].ID != "gsc" || entries[0].Enabled == nil || !*entries[0].Enabled {
		t.Fatalf("unexpected native MCP entry: %#v", entries)
	}
	if entries[0].CatalogMatch == nil || !*entries[0].CatalogMatch || entries[0].Drift == nil || !*entries[0].Drift {
		t.Fatalf("expected catalog match with drift due to native extra token: %#v", entries[0])
	}
	serialized, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "secret-value") || strings.Contains(string(serialized), "uvx") {
		t.Fatalf("inventory retained native config values: %s", serialized)
	}
}

func TestParseGrokMCPListRejectsUnknownOrMalformedOutput(t *testing.T) {
	for _, data := range [][]byte{nil, []byte(`null`), []byte(`{}`), []byte(`[{"enabled":true}]`)} {
		if _, err := parseGrokMCPList(data, mcpcatalog.Catalog{}); err == nil {
			t.Fatalf("expected invalid Grok output error for %q", data)
		}
	}
	entries, err := parseGrokMCPList([]byte(`[]`), mcpcatalog.Catalog{})
	if err != nil || len(entries) != 0 {
		t.Fatalf("empty inventory = %#v, %v", entries, err)
	}
}

func TestParseAntigravityMCPList(t *testing.T) {
	output := "NAME              TYPE   STATUS    COMMAND/URL\nfixture           stdio  enabled   /bin/true\nremote            http   disabled  https://mcp.invalid\n"
	entries, err := parseAntigravityMCPList(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].ID != "fixture" || entries[0].Enabled == nil || !*entries[0].Enabled || entries[1].ID != "remote" || entries[1].Enabled == nil || *entries[1].Enabled {
		t.Fatalf("unexpected Antigravity entries: %#v", entries)
	}
	if entries, err := parseAntigravityMCPList("No MCP servers configured.\n"); err != nil || len(entries) != 0 {
		t.Fatalf("empty inventory = %#v, %v", entries, err)
	}
}

func TestParseAntigravityMCPListFailsClosedOnFormatDrift(t *testing.T) {
	for _, output := range []string{
		"",
		"NAME TYPE STATE COMMAND\nfixture stdio enabled /bin/true\n",
		"NAME              TYPE   STATUS    COMMAND/URL\nmalformed\n",
		"NAME              TYPE   STATUS    COMMAND/URL\nfixture stdio connected /bin/true\n",
	} {
		if _, err := parseAntigravityMCPList(output); err == nil {
			t.Fatalf("expected format error for %q", output)
		}
	}
}
