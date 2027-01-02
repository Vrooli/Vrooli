package keycatalog

import (
	"net/url"
	"strings"
	"testing"
)

func TestExplicitSetupDestinations(t *testing.T) {
	for id, page := range keyPages {
		c, ok := Lookup(id)
		u, err := url.Parse(page)
		if !ok || c.KeyPage != page || err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(page, " \t\n") {
			t.Errorf("unsafe or unregistered destination %s", id)
		}
	}
	for _, id := range []string{"stripe", "huggingface", "vercel", "replicate", "anthropic", "firecrawl", "openrouter", "resend"} {
		if keyPages[id] == "" {
			t.Errorf("missing setup for %s", id)
		}
	}
	if keyPages["brave-search-admin"] != "" {
		t.Fatal("admin key must not inherit search login")
	}
}
