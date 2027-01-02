package keycatalog

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestVerificationCatalogUsesFixedHTTPSMetadataReads(t *testing.T) {
	for _, connector := range All() {
		spec, ok := CheckFor(connector.ID)
		if !ok {
			continue
		}
		t.Run(connector.ID, func(t *testing.T) {
			endpoint, err := url.Parse(spec.URL)
			if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
				t.Fatalf("verification endpoint must be a fixed HTTPS URL without embedded credentials: %q", spec.URL)
			}
			docs, err := url.Parse(spec.DocsURL)
			if err != nil || docs.Scheme != "https" || docs.Hostname() == "" || docs.User != nil {
				t.Fatalf("verification documentation must use HTTPS: %q", spec.DocsURL)
			}
			if spec.Method != "" && spec.Method != "GET" && spec.Method != "POST" {
				t.Fatalf("unsupported verification method %q", spec.Method)
			}
			if spec.Header == "" || spec.Field == "" {
				t.Fatalf("verification must declare its auth header and response field: %+v", spec)
			}
			if spec.Method == "POST" && spec.Body != "" && !json.Valid([]byte(spec.Body)) {
				t.Fatalf("POST verification body must be fixed valid JSON: %q", spec.Body)
			}
			if spec.Method != "POST" && spec.Body != "" {
				t.Fatalf("non-POST verification must not carry a request body")
			}
			for name, value := range spec.Headers {
				if strings.TrimSpace(name) == "" || strings.ContainsAny(name+value, "\r\n") {
					t.Fatalf("verification has an invalid fixed header %q", name)
				}
			}
		})
	}
}
