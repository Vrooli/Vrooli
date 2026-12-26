// Package main starts the Nashira API. The server package mounts generated
// Connect services and the remaining compatibility routes for build and release owners.
package main

import (
	"log"

	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"

	"github.com/vrooli/api-core/preflight"

	"deployment-manager/server"
)

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "deployment-manager",
	}) {
		return // Process was re-exec'd after rebuild
	}
	eventpublishing.Register()

	srv, err := server.New()
	if err != nil {
		log.Fatalf("failed to initialize server: %v", err)
	}

	if err := srv.Start(); err != nil {
		log.Fatalf("server stopped with error: %v", err)
	}
}
