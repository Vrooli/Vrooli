package keycatalog

import "testing"

func TestUnsupportedProviderChecksExplainTheirLimit(t *testing.T) {
	for id, want := range map[string]string{
		"brave-search":     "consume plan credits",
		"exa":              "requires a search request",
		"fred":             "query parameter",
		"jina":             "public model-list endpoint",
		"posthog":          "varies by region",
		"resend":           "sending-only keys",
		"semantic-scholar": "paper query",
		"serpapi":          "query-string key",
	} {
		connector, ok := Lookup(id)
		if !ok || connector.ProviderCheck != "" || connector.ProviderCheckNote == "" || !contains(connector.ProviderCheckNote, want) {
			t.Errorf("%s unsupported check explanation = %+v, found=%v", id, connector, ok)
		}
	}
	if connector, _ := Lookup("firecrawl"); connector.ProviderCheck == "" || connector.ProviderCheckNote != "" {
		t.Fatalf("supported provider check metadata is inconsistent: %+v", connector)
	}
	for _, connector := range All() {
		if _, supported := CheckFor(connector.ID); !supported && connector.ProviderCheckNote == "" {
			t.Errorf("%s has no provider check or operator-visible reason", connector.ID)
		}
	}
}

func contains(value, part string) bool {
	for i := 0; i+len(part) <= len(value); i++ {
		if value[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
