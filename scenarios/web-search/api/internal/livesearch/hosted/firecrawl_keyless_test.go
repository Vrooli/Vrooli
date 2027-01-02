package hosted_test

import (
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttptest"
	"github.com/vrooli/api-core/hostedsearch"
	"io"
	"testing"
)

func TestKeylessFirecrawl(t *testing.T) {
	const success = `{"jsonrpc":"2.0","id":"web-search","result":{"content":[{"type":"text","text":"{\"success\":true,\"data\":{\"web\":[{\"url\":\"https://example.org\",\"title\":\"Example\"}]}}"}]}}`
	for _, tc := range []struct {
		name, body, mime string
		ok               bool
	}{
		{"json", success, "application/json", true},
		{"stream", "event: message\ndata: " + success + "\n\n", "text/event-stream", true},
		{"tool error", `{"jsonrpc":"2.0","id":"web-search","result":{"isError":true,"content":[{"type":"text","text":"private"}]}}`, "application/json", false},
		{"wrong id", `{"jsonrpc":"2.0","id":"other","result":{}}`, "application/json", false},
		{"malformed", "no", "application/json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FIRECRAWL_API_KEY", "fixture")
			d := &apihttptest.FakeDoer{}
			d.AddResponse(200, []byte(tc.body))
			d.Responses[0].Header.Set("Content-Type", tc.mime)
			p, err := hostedsearch.NewFirecrawlKeyless(d)
			require.NoError(t, err)
			page, err := p.Search(t.Context(), "public", 1)
			require.Len(t, d.Requests, 1)
			req := d.Requests[0]
			require.Equal(t, "https://mcp.firecrawl.dev/v2/mcp", req.URL.String())
			require.Empty(t, req.Header.Get("Authorization"))
			body, readErr := io.ReadAll(req.Body)
			require.NoError(t, readErr)
			require.JSONEq(t, `{"id":"web-search","method":"tools/call","jsonrpc":"2.0","params":{"name":"firecrawl_search","arguments":{"query":"public","objective":"Find relevant public web sources for this query","limit":1}}}`, string(body))
			if !tc.ok {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "private")
				return
			}
			require.NoError(t, err)
			require.Len(t, page.Results, 1)
			require.Equal(t, "firecrawl-keyless", page.Results[0].Engine)
		})
	}
}
