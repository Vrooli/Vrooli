package browseraccess

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArticleObserveRequestsOnlyExactURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/v1/browser/sessions/session/observe" || r.Method != "POST" || string(raw) != `{"article_url":"https://example.test/p/one"}` {
			t.Errorf("unexpected operation: %s %s %s", r.Method, r.URL, raw)
		}
		io.WriteString(w, `{"article":{"author":"writer","body":"One paragraph."}}`)
	}))
	defer server.Close()
	env := map[string]string{"VROOLI_AGENT_IDENTITY_TOKEN": "disposable", "VROOLI_BROWSER_GRANT_RECEIPT": "temporary", "DEVICE_CONTROL_API_BASE_URL": server.URL}
	var out strings.Builder
	run := Handler(Config{Stdout: &out, Client: server.Client(), LookupEnv: func(key string) (string, bool) { v, ok := env[key]; return v, ok }})
	if err := run(context.Background(), []string{"observe", "session", "--article-url", "https://example.test/p/one"}); err != nil || !strings.Contains(out.String(), "One paragraph.") {
		t.Fatalf("article was unavailable: %s %v", out.String(), err)
	}
}
