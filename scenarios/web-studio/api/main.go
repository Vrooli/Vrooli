package main

import (
	"context"
	"log"
	"os"

	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	_ "modernc.org/sqlite"

	"web-studio/internal/studio"
)

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "web-studio"}) {
		return
	}
	ctx := context.Background()
	svc, err := studio.New(ctx)
	if err != nil {
		log.Fatalf("web-studio init failed: %v", err)
	}
	defer svc.Close()
	if summary, err := svc.SeedIfEmpty(ctx); err != nil {
		log.Printf("web-studio auto-seed failed: %v", err)
	} else if summary != nil {
		log.Printf("web-studio seed: %v", summary)
	}
	if err := apiserver.Run(apiserver.Config{
		Handler: svc.Handler(),
		Cleanup: func(context.Context) error { return svc.Close() },
	}); err != nil {
		log.Printf("server error: %v", err)
		os.Exit(1)
	}
}
