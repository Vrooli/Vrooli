package main

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestGeneratedGoClientIsParseableAndBounded(t *testing.T) {
	req := mux.SetURLVars(httptest.NewRequest("GET", "/api/v1/codegen/templates/go", nil), map[string]string{"language": "go"})
	response := httptest.NewRecorder()
	getCodeGenTemplatesHandler(response, req)
	if response.Code != 200 {
		t.Fatalf("template status = %d, body=%s", response.Code, response.Body)
	}
	var payload struct {
		Templates map[string]any `json:"templates"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	template, ok := payload.Templates["client_struct"].(string)
	if !ok {
		t.Fatal("client_struct template missing")
	}
	source := strings.NewReplacer("{package_name}", "sample", "{base_url}", "https://api.example.test/v1", "{auth_header}", `req.Header.Set("Authorization", "Bearer " + c.Credential)`).Replace(template)
	if _, err := parser.ParseFile(token.NewFileSet(), "client.go", source, parser.AllErrors); err != nil {
		t.Fatalf("generated client does not parse: %v", err)
	}
	for _, required := range []string{"io.LimitReader", "maxResponseBytes = 2 << 20", "15 * time.Second", "http.ErrUseLastResponse", "HTTPS API base URL is required"} {
		if !strings.Contains(source, required) {
			t.Errorf("generated client missing %q", required)
		}
	}
	if strings.Contains(source, "api-core/preflight") {
		t.Fatal("generated client contains unrelated runtime import")
	}
}

func TestGeneratedPythonAndJavaScriptClientsBoundRequests(t *testing.T) {
	cases := []struct {
		language, key string
		required      []string
	}{
		{"python", "client_class", []string{"timeout=(5, 15)", "allow_redirects=False", "stream=True", "MAX_RESPONSE_BYTES", "API endpoint escaped the configured host"}},
		{"javascript", "client_class", []string{"this.headers = { 'Authorization':", "AbortSignal.timeout(15000)", "redirect: 'error'", "arrayBuffer()", "MAX_RESPONSE_BYTES", "target.origin !== this.origin"}},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			req := mux.SetURLVars(httptest.NewRequest("GET", "/api/v1/codegen/templates/"+tc.language, nil), map[string]string{"language": tc.language})
			response := httptest.NewRecorder()
			getCodeGenTemplatesHandler(response, req)
			var payload struct {
				Templates map[string]any `json:"templates"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			template, ok := payload.Templates[tc.key].(string)
			if response.Code != 200 || !ok {
				t.Fatalf("template unavailable: status=%d", response.Code)
			}
			authHeader := `{"Authorization": f"Bearer {self.api_key}"}`
			if tc.language == "javascript" {
				authHeader = "'Authorization': `Bearer ${this.apiKey}`"
			}
			source := strings.NewReplacer("{api_name}", "Sample", "{base_url}", "https://api.example.test/v1", "{auth_header}", authHeader).Replace(template)
			for _, required := range tc.required {
				if !strings.Contains(source, required) {
					t.Errorf("generated client missing %q", required)
				}
			}
		})
	}
}
