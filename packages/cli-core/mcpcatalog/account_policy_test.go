package mcpcatalog

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestFirecrawlAccountPolicy(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.Lookup("firecrawl-oauth")
	if !ok || !s.ReviewedAccount() || len(s.ExpectedTools) != 41 {
		t.Fatal("expected full reviewed inventory")
	}
	data, err := RenderCodexConfig([]Server{s})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Servers map[string]struct {
			Tools []string `json:"enabled_tools"`
		} `json:"mcp_servers"`
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	enabled := cfg.Servers["vrooli_firecrawl-oauth"].Tools
	want := []string{"firecrawl_search", "firecrawl_scrape", "firecrawl_parse", "firecrawl_map", "firecrawl_gov_search", "firecrawl_developer_search", "firecrawl_research_search_papers", "firecrawl_research_read_paper", "firecrawl_research_inspect_paper", "firecrawl_research_related_papers", "jobs_search"}
	slices.Sort(enabled)
	slices.Sort(want)
	if !slices.Equal(enabled, want) {
		t.Fatalf("Codex allows %v", enabled)
	}
	for _, name := range append(slices.Clone(s.ExpectedTools), "firecrawl_search_extra", "Firecrawl_search") {
		if s.AllowsAccountTool(name) != slices.Contains(want, name) {
			t.Errorf("unexpected access for %s", name)
		}
	}
	for _, name := range want {
		if !s.AllowsAccountTool(name) {
			t.Errorf("missing %s", name)
		}
	}
	disabled, modified, expanded := s, s, s
	disabled.Enabled = false
	modified.Args = append(slices.Clone(s.Args), "--extra")
	expanded.ExpectedTools = append(slices.Clone(s.ExpectedTools), "unreviewed")
	widened := s
	widened.AgentTools = append(slices.Clone(s.AgentTools), "firecrawl_monitor_delete")
	for _, other := range []Server{disabled, modified, expanded, widened} {
		if other.ReviewedAccount() || other.AllowsAccountTool("firecrawl_search") {
			t.Fatal("altered bridge accepted")
		}
		if _, err := RenderCodexConfig([]Server{other}); err == nil {
			t.Fatal("altered bridge rendered")
		}
	}
}

func TestAgentToolsMustBeDistinctExpectedTools(t *testing.T) {
	for _, name := range []string{"firecrawl_search", "unknown"} {
		c, err := Load("")
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range c.Servers {
			if len(s.AgentTools) > 0 {
				c.Servers[i].AgentTools = append(s.AgentTools, name)
				break
			}
		}
		if c.Validate() == nil {
			t.Errorf("accepted extra agent tool %q", name)
		}
	}
}
