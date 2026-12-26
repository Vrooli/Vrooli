package main

import (
	"testing"

	"github.com/gorilla/mux"

	"workspace-sandbox/internal/config"
)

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
