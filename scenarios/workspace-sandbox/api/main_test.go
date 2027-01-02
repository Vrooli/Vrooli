package main

import (
	"os"
	"testing"

	"github.com/gorilla/mux"

	"workspace-sandbox/internal/config"
)

func TestStandalonePreflightConfiguration(t *testing.T) {
	cases := []struct {
		name  string
		value string
		unset bool
		want  bool
	}{
		{name: "unset defaults to managed lifecycle", unset: true, want: false},
		{name: "empty defaults to managed lifecycle", value: "", want: false},
		{name: "isolated source build disables staleness and lifecycle guard", value: "1", want: true},
		{name: "zero stays managed", value: "0", want: false},
		{name: "true spelling is not the standalone contract", value: "true", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WORKSPACE_SANDBOX_STANDALONE", tc.value)
			if tc.unset {
				if err := os.Unsetenv("WORKSPACE_SANDBOX_STANDALONE"); err != nil {
					t.Fatalf("unset WORKSPACE_SANDBOX_STANDALONE: %v", err)
				}
			}
			if got := standalonePreflight(); got != tc.want {
				t.Fatalf("standalonePreflight() = %v, want %v (WORKSPACE_SANDBOX_STANDALONE=%q)", got, tc.want, tc.value)
			}
		})
	}
}

func TestAPICoreServerConfigKeepsDomainLifecycleOwnerAuthoritative(t *testing.T) {
	srv := &Server{
		config: config.Config{Server: config.ServerConfig{Port: "15120"}},
		router: mux.NewRouter(),
	}
	serverConfig := apiCoreServerConfig(srv)
	if !serverConfig.LifecycleConfiguredExternally {
		t.Fatal("api-core server config must not mount a process-local provider over Workspace Sandbox's durable handler")
	}
	if serverConfig.Handler == nil {
		t.Fatal("api-core server config lost the router containing the durable lifecycle handler")
	}
}
