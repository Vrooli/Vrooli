package shops

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAgentObservationIsAnonymousAndBounded(t *testing.T) {
	const host = "shop.example"
	c := websiteClient(host)
	var paths []string
	c.Transport = websiteOrigin{host, websiteTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != host || r.URL.Scheme != "https" || r.Method != "GET" || len(r.Header) != 0 || r.URL.RawQuery != "" {
			t.Fatal(r)
		}
		paths = append(paths, r.URL.Path)
		body := `{"service":"landing-page-business-suite-ui","readiness":true,"extra":"private"}`
		code := 200
		if r.URL.Path == "/" {
			code = 302
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Location": []string{"https://other.example"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	got := agentObservation(context.Background(), c, host)
	if strings.Join(paths, ",") != "/,/health,/api/v1/health" || got.Domain != host || got.CheckedAt.IsZero() || got.Homepage != 302 || !got.UIReady || got.APIReady {
		t.Fatal(paths, got)
	}
}
