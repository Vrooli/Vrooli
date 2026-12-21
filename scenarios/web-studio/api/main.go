package main

import (
	"context"
	"github.com/vrooli/api-core/discovery"
	"log"
	"os"
	"time"
	"web-studio/internal/studio"

	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	_ "modernc.org/sqlite"
)

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "web-studio"}) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc, err := studio.New(ctx)
	if err != nil {
		log.Fatalf("web-studio init failed: %v", err)
	}
	defer svc.Close()
	stopLab := svc.StartLab(ctx)
	defer stopLab()
	if summary, err := svc.SeedIfEmpty(ctx); err != nil {
		log.Printf("web-studio auto-seed failed: %v", err)
	} else if summary != nil {
		log.Printf("web-studio seed: %v", summary)
	}
	lookup, finish := context.WithTimeout(ctx, 3*time.Second)
	base, err := discovery.ResolveExternalURLForNotice(lookup, "web-studio")
	finish()
	if err != nil {
		log.Printf("web-studio review URL: %v", err)
	} else {
		svc.StartReviews(ctx, base+"/#/reviews/pending")
	}
	if err := apiserver.Run(apiserver.Config{
		Handler: svc.Handler(),
		Cleanup: func(context.Context) error { cancel(); return svc.Close() },
	}); err != nil {
		log.Printf("server error: %v", err)
		os.Exit(1)
	}
}
