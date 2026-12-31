package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
	"compute-manager/internal/provider/clouds"
	"compute-manager/internal/provider/localqemu"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	effectgate "github.com/vrooli/vrooli/packages/provider-effect-gate"
)

// effects decides for the sources that are not a person's account. Those
// decide by what the person allowed. A provider's own declaration says whether
// changes may reach it, so nothing here names one.
func effects() (*effectgate.Gate, error) {
	modes := map[string]effectgate.Mode{}
	for _, d := range catalog.All() {
		if d.Implemented() {
			modes[d.ID] = d.Effects
		}
	}
	// This computer is the one source that has run for real.
	modes[(&localqemu.Adapter{}).Name()] = effectgate.Live
	return effectgate.New(effectgate.Config{Default: effectgate.Stub, Modes: modes})
}

// providers fills the registry with everything that can be rented from: the
// accounts in the catalogue, and this computer.
func (a *App) providers() error {
	rents, err := clouds.New(clouds.Options{Token: a.Accounts.Token, BaseURLs: a.Host.Config.PretendProviders, Now: time.Now})
	if err != nil {
		return err
	}
	for _, one := range append(rents, a.thisComputer()) {
		if err := a.Registry.Register(one); err != nil {
			return fmt.Errorf("register provider %s: %w", one.Name(), err)
		}
	}
	return nil
}

// thisComputer runs small machines here. Without room it refuses every new
// one, and the rest of the app still works.
func (a *App) thisComputer() provider.Provider {
	adapter := &localqemu.Adapter{Roots: a.Host.Files, Now: time.Now, RequireCapacity: true}
	broker, err := sharedcapacity.NewBroker(context.Background(), "")
	if err != nil {
		slog.Error("this computer's capacity cannot be read, so it runs no new machines", "error", err)
	} else {
		adapter.Admission = localqemu.NewBrokerAdmission(broker)
	}
	if err := adapter.RecoverCapacity(context.Background()); err != nil {
		slog.Error("machines on this computer could not be read again", "error", err)
	}
	a.onClose(func() error {
		if broker == nil {
			return adapter.CloseCapacity()
		}
		return errors.Join(adapter.CloseCapacity(), broker.Close())
	})
	return adapter
}

// pricesHere says again that machines on this computer are free. An order needs
// a recorded price, and that one goes out of date like any other.
func (a *App) pricesHere(ctx context.Context) error {
	var failures []error
	for _, profile := range []string{"headless-linux", "desktop-linux"} {
		_, err := a.Accounts.Catalog().RecordLocalQEMUOffer(ctx, profile)
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}
