package main

import "testing"

type testTreasuryEnvironment map[string]string

func (e testTreasuryEnvironment) LookupEnv(k string) (string, bool) { v, ok := e[k]; return v, ok }
func TestTreasuryIsolationRefusesMixedAuthority(t *testing.T) {
	safe := testTreasuryEnvironment{"VROOLI_ENVIRONMENT": "development", "TREASURY_ENVIRONMENT": "test", "TREASURY_BASE_USDC_MODE": "local-fork", "X402_RUNTIME_MODE": "local-fork", "TREASURY_BASE_RPC_URL": "http://127.0.0.1:8501", "X402_FACILITATOR_URL": "http://127.0.0.1:8502"}
	if err := validateTreasuryIsolation(safe, true); err != nil {
		t.Fatal(err)
	}
	for key, bad := range map[string]string{"VROOLI_ENVIRONMENT": "production", "TREASURY_ENVIRONMENT": "prod", "VROOLI_RUNTIME_RELEASE_ID": "deployed",
		"TREASURY_BASE_RPC_URL": "https://example.invalid", "X402_FACILITATOR_URL": "http://localhost:8000", "X402_RUNTIME_MODE": "production", "TREASURY_BASE_USDC_MODE": "production"} {
		t.Run(key, func(t *testing.T) {
			copy := testTreasuryEnvironment{}
			for k, v := range safe {
				copy[k] = v
			}
			copy[key] = bad
			if validateTreasuryIsolation(copy, true) == nil {
				t.Error("synthetic authority was accepted")
			}
		})
	}
	if validateTreasuryIsolation(testTreasuryEnvironment{"X402_RUNTIME_MODE": "local-fork", "VROOLI_ENVIRONMENT": "production", "X402_FACILITATOR_URL": "http://127.0.0.1:80"}, false) == nil {
		t.Fatal("fork accepted in production")
	}
	if err := validateTreasuryIsolation(testTreasuryEnvironment{"VROOLI_ENVIRONMENT": "production"}, false); err != nil {
		t.Fatal(err)
	}
}
