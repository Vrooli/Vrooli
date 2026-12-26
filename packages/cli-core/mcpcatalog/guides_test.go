package mcpcatalog

import (
	"strings"
	"testing"
)

func TestToolGuideCoverage(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	all, err := c.ToolGuides()
	if err != nil || len(all) != len(c.Servers) || len(purposes) != len(c.Servers) {
		t.Fatal("catalog and guides disagree", err)
	}
	for _, s := range c.Servers {
		if len(s.ExpectedTools) == 0 {
			if len(all[s.ID]) != 0 || len(purposes[s.ID]) != 0 {
				t.Fatalf("server %s without reviewed expected tools must not have search guides", s.ID)
			}
			continue
		}
		guides := all[s.ID]
		if len(guides) != len(s.ExpectedTools) || len(purposes[s.ID]) != len(guides) {
			t.Fatalf("check guides for %s", s.ID)
		}
		for i, g := range guides {
			if g.Name != s.ExpectedTools[i] || strings.TrimSpace(g.Purpose) == "" {
				t.Fatal("missing tool", s.ID, g)
			}
		}
	}
	for i := range c.Servers {
		if c.Servers[i].ID == "firecrawl" {
			c.Servers[i].URL = "https://example.invalid/mcp"
		}
	}
	filtered, err := c.ToolGuides()
	if err != nil || len(filtered["firecrawl"]) != 0 {
		t.Fatal("custom endpoint inherited tool guides")
	}
	if len(MatchTools("firecrawl", all["firecrawl"], []string{"scrape", "pdf"})) != 0 {
		t.Fatal("cross-tool false positive")
	}
}
