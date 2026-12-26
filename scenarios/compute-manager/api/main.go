// Command compute-manager-api serves Compute Manager on this computer.
package main

import (
	"context"
	"errors"
	"log"

	"compute-manager/internal/app"
	appconfig "compute-manager/internal/config"

	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
)

func main() {
	// The binary may replace itself here, so nothing is opened before this.
	if preflight.Run(preflight.Config{ScenarioName: "compute-manager"}) {
		return
	}
	if err := run(context.Background()); err != nil {
		log.Fatalf("compute manager: %v", err)
	}
}

func run(ctx context.Context) error {
	cfg, err := appconfig.Load()
	if err != nil {
		return err
	}
	host, err := app.Open(ctx, cfg)
	if err != nil {
		return err
	}
	service, err := app.Build(ctx, host)
	if err != nil {
		return err
	}
	service.Start(ctx)
	err = apiserver.Run(apiserver.Config{Handler: service.Handler(), Cleanup: service.Close})
	if err != nil {
		return errors.Join(err, service.Close(ctx))
	}
	return nil
}
