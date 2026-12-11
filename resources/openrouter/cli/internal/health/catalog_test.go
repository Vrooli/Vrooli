package health

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/auth"
	resourceenv "github.com/vrooli/vrooli/resources/openrouter/cli/internal/env"
)

type catalogResponseClient struct {
	status  int
	body    string
	request *http.Request
}

func (c *catalogResponseClient) Do(req *http.Request) (*http.Response, error) {
	c.request = req
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(c.body))}, nil
}

func TestFetchModelEndpointDataSharesTransportAndPreservesProviderPayload(t *testing.T) {
	client := &catalogResponseClient{body: `{"data":{"architecture":{"output_modalities":["image","text"]},"endpoints":[{"pricing":{"prompt":"0.00001","image_output":"0.00012","currency":"USD"}}]}}`}
	data, err := fetchModelEndpointData(context.Background(), client, resourceenv.Runtime{APIBaseURL: "https://openrouter.example/api/v1/"}, auth.Credentials{APIKey: "synthetic-key"}, "vendor", "model name")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"image_output":"0.00012"`) || !strings.Contains(string(data), `"currency":"USD"`) {
		t.Fatalf("provider payload was not preserved: data=%s", data)
	}
	if client.request.Method != http.MethodGet || client.request.URL.EscapedPath() != "/api/v1/models/vendor/model%20name/endpoints" || client.request.Header.Get("Authorization") != "Bearer synthetic-key" {
		t.Fatalf("request = %s %s auth=%q", client.request.Method, client.request.URL.EscapedPath(), client.request.Header.Get("Authorization"))
	}
}

func TestFetchModelEndpointDataRejectsNonCompleteStatus(t *testing.T) {
	for _, status := range []int{http.StatusPartialContent, http.StatusNoContent, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			client := &catalogResponseClient{status: status, body: `{"data":{}}`}
			if _, err := fetchModelEndpointData(context.Background(), client, resourceenv.Runtime{APIBaseURL: "https://openrouter.example/api/v1"}, auth.Credentials{APIKey: "key"}, "vendor", "model"); err == nil || !strings.Contains(err.Error(), "HTTP "+strconv.Itoa(status)) {
				t.Fatalf("status %d error = %v", status, err)
			}
		})
	}
}

func TestFetchModelEndpointDataKeepsMissingAndNullDataDistinct(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		present    bool
	}{
		{name: "missing", body: `{}`},
		{name: "null", body: `{"data":null}`, present: true},
		{name: "empty object", body: `{"data":{}}`, present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := fetchModelEndpointData(context.Background(), &catalogResponseClient{body: tc.body}, resourceenv.Runtime{APIBaseURL: "https://openrouter.example/api/v1"}, auth.Credentials{APIKey: "key"}, "vendor", "model")
			if err != nil || (len(data) > 0) != tc.present {
				t.Fatalf("data=%s error=%v", data, err)
			}
		})
	}
}
