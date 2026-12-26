package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func benchmarkServer() *APIServer {
	if logger == nil {
		logger = NewLogger("test")
	}
	return newAPIServer(nil, logger)
}

// BenchmarkHealthHandler benchmarks the health check endpoint
func BenchmarkHealthHandler(b *testing.B) {
	router := benchmarkServer().routes()
	req, _ := http.NewRequest("GET", "/health", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
	}
}

// BenchmarkCredentialCoverageStatusHandler benchmarks the vault status endpoint
func BenchmarkCredentialCoverageStatusHandler(b *testing.B) {
	router := benchmarkServer().routes()
	req, _ := http.NewRequest("GET", "/api/v1/credentials/secrets/status", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
	}
}

// BenchmarkValidateHandler benchmarks the validation endpoint
func BenchmarkValidateHandler(b *testing.B) {
	router := benchmarkServer().routes()
	req, _ := http.NewRequest("GET", "/api/v1/credentials/secrets/validate", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
	}
}

func BenchmarkProvisionHandler(b *testing.B) {
	router := benchmarkServer().routes()
	provReq := ProvisionRequest{
		Secrets: map[string]string{"TEST_KEY": "test-value"},
	}
	body, _ := json.Marshal(provReq)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, _ := http.NewRequest("POST", "/api/v1/credentials/secrets/provision", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
	}
}

// BenchmarkIsLikelySecret benchmarks secret detection
func BenchmarkIsLikelySecret(b *testing.B) {
	testVars := []string{
		"API_KEY",
		"DATABASE_URL",
		"SECRET_TOKEN",
		"PORT",
		"DEBUG",
		"PASSWORD",
		"TIMEOUT",
		"MAX_CONNECTIONS",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, varName := range testVars {
			_ = IsLikelySecret(varName)
		}
	}
}

// BenchmarkClassifySecretType benchmarks secret type classification
func BenchmarkClassifySecretType(b *testing.B) {
	testVars := []string{
		"API_KEY",
		"DATABASE_PASSWORD",
		"AUTH_TOKEN",
		"API_ENDPOINT",
		"SSL_CERTIFICATE",
		"QUOTA_LIMIT",
		"CONFIG_VALUE",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, varName := range testVars {
			_ = ClassifySecretType(varName)
		}
	}
}

// BenchmarkIsLikelyRequired benchmarks required secret detection
func BenchmarkIsLikelyRequired(b *testing.B) {
	testVars := []string{
		"API_KEY",
		"PASSWORD",
		"SECRET",
		"DEBUG",
		"TIMEOUT",
		"LOG_LEVEL",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, varName := range testVars {
			_ = IsLikelyRequired(varName)
		}
	}
}

func BenchmarkJSONEncoding(b *testing.B) {
	response := CredentialCoverageStatus{
		TotalResources:      10,
		ConfiguredResources: 7,
		MissingSecrets: []MissingCredential{
			{
				ResourceName: "openai",
				SecretName:   "OPENAI_API_KEY",
				SecretPath:   "vault/openai/api_key",
				Required:     true,
				Description:  "OpenAI API key for AI features",
			},
		},
		ResourceStatuses: []CredentialResourceStatus{
			{
				ResourceName:    "postgres",
				SecretsTotal:    5,
				SecretsFound:    5,
				SecretsMissing:  0,
				SecretsOptional: 0,
				HealthStatus:    "healthy",
			},
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = json.Marshal(response)
	}
}

// BenchmarkConcurrentHealthChecks benchmarks concurrent health check requests
func BenchmarkConcurrentHealthChecks(b *testing.B) {
	router := benchmarkServer().routes()

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req, _ := http.NewRequest("GET", "/health", nil)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
		}
	})
}

// BenchmarkConcurrentValidation benchmarks concurrent validation requests
func BenchmarkConcurrentValidation(b *testing.B) {
	router := benchmarkServer().routes()

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req, _ := http.NewRequest("GET", "/api/v1/credentials/secrets/validate", nil)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
		}
	})
}

func TestPerformanceMetrics(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping performance test in short mode")
	}

	cleanup := setupTestLogger()
	defer cleanup()
	server := benchmarkServer()
	router := server.routes()

	t.Run("HealthCheckResponseTime", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/health", nil)

		// Warmup
		for i := 0; i < 10; i++ {
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
		}

		// Measure
		iterations := 1000
		for i := 0; i < iterations; i++ {
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Errorf("Expected status 200, got %d", rr.Code)
			}
		}

		t.Logf("Completed %d health check requests", iterations)
	})

	t.Run("ValidationResponseTime", func(t *testing.T) {
		// Skip this test as it requires database/validator initialization
		t.Skip("Requires database/validator initialization - integration test only")
	})

	t.Run("SecretDetectionPerformance", func(t *testing.T) {
		testVars := []string{
			"API_KEY", "SECRET_TOKEN", "PASSWORD", "DATABASE_URL",
			"PORT", "DEBUG", "TIMEOUT", "MAX_CONNECTIONS",
		}

		iterations := 10000
		for i := 0; i < iterations; i++ {
			for _, varName := range testVars {
				_ = IsLikelySecret(varName)
				_ = ClassifySecretType(varName)
				_ = IsLikelyRequired(varName)
			}
		}

		t.Logf("Completed %d secret detection operations", iterations*len(testVars)*3)
	})
}
