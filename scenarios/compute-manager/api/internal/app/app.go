package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"

	accountsH "compute-manager/handlers/accounts"
	activityH "compute-manager/handlers/activity"
	capsH "compute-manager/handlers/capabilities"
	computersH "compute-manager/handlers/computers"
	costsH "compute-manager/handlers/costs"
	healthH "compute-manager/handlers/health"
	instanceH "compute-manager/handlers/instance"
	meterH "compute-manager/handlers/meter"
	rentalH "compute-manager/handlers/rental"
	watchH "compute-manager/handlers/watch"
	"compute-manager/internal/accounts"
	"compute-manager/internal/activity"
	"compute-manager/internal/capabilities"
	"compute-manager/internal/computers"
	"compute-manager/internal/costs"
	"compute-manager/internal/limit"
	"compute-manager/internal/module"
	"compute-manager/internal/modules"
	"compute-manager/internal/ownership"
	"compute-manager/internal/provider"
	"compute-manager/internal/rates"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/rental"
	"compute-manager/internal/server"
	"compute-manager/internal/store"
	"compute-manager/internal/watch"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
)

// App is Compute Manager. Its domains know each other only through the small
// interfaces each one declares.
type App struct {
	Host      *Host
	Registry  *provider.Registry
	Limit     *limit.Gate
	Rates     *rates.Store
	Engine    *rental.Engine
	Reconcile *reconcile.Service
	Accounts  *accounts.Service
	Costs     *costs.Service
	Watch     *watch.Service
	Computers *computers.Service
	Activity  *activity.Store

	handler  http.Handler
	site     *site
	workers  workers
	closing  []func() error
	notifier *activity.Notifier
	remote   *computers.Remote
}

// Build puts the app together on a host and brings its records up to date. It
// calls no provider and starts nothing. Close ends what it opened.
func Build(ctx context.Context, h *Host) (*App, error) {
	a := &App{Host: h}
	if err := a.build(ctx); err != nil {
		return nil, errors.Join(err, a.close())
	}
	return a, nil
}

func (a *App) build(ctx context.Context) error {
	db := a.Host.DB.Primary()
	if err := database.EnsureSchemas(ctx, db, modules.AllSchemas()...); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	if err := errors.Join(store.MigrateCompatibility(ctx, db), accounts.MigrateCompatibility(ctx, db)); err != nil {
		return fmt.Errorf("carry older records over: %w", err)
	}
	others, err := effects()
	if err != nil {
		return fmt.Errorf("provider effects: %w", err)
	}

	// The domains point at each other, so all of them exist before any is
	// filled in.
	a.Registry = provider.NewRegistry()
	a.Rates = &rates.Store{DB: db, URL: rates.DefaultURL}
	a.Limit = &limit.Gate{DB: db, Rates: a.Rates, Elsewhere: elsewhere}
	a.Engine, a.Reconcile, a.Accounts, a.Costs = &rental.Engine{}, &reconcile.Service{}, &accounts.Service{}, &costs.Service{}
	a.Activity = &activity.Store{DB: db}

	a.accounts(others)
	if err := a.providers(); err != nil {
		return err
	}
	a.reconcile()
	a.rental()
	a.watch()
	a.computers()
	a.costs()
	a.notices()
	if err := a.Engine.Migrate(ctx); err != nil {
		return fmt.Errorf("carry older rentals over: %w", err)
	}
	if err := a.serve(); err != nil {
		return err
	}
	a.work()
	return nil
}

// Handler answers everything the app serves.
func (a *App) Handler() http.Handler { return a.handler }

// Start begins the background jobs.
func (a *App) Start(ctx context.Context) { a.workers.Start(ctx) }

// Close ends the background jobs first and the database last.
func (a *App) Close(ctx context.Context) error {
	return errors.Join(a.workers.Stop(ctx), a.close())
}

func (a *App) onClose(f func() error) { a.closing = append(a.closing, f) }

func (a *App) close() error {
	var failures []error
	for _, f := range slices.Backward(a.closing) {
		failures = append(failures, f())
	}
	a.closing = nil
	return errors.Join(append(failures, a.Host.DB.Close())...)
}

// work lists every background job. A rental's end comes from the first one.
func (a *App) work() {
	a.workers.add("rentals", every("rentals", a.Host.Config.ExpiryInterval, a.Engine.Woken(), a.tick))
	a.workers.add("watcher", a.Watch.Run)
	a.workers.add("accounts", func(ctx context.Context) { a.Accounts.Run(ctx, a.Host.Config.ReconcileInterval) })
	a.workers.add("costs", func(ctx context.Context) { a.Costs.Run(ctx, time.Hour) })
	a.workers.add("computers", a.Computers.Run)
	a.workers.add("notices", a.notifier.Run)
	a.workers.add("prices here", every("prices here", 24*time.Hour, nil, a.pricesHere))
}

// site is everything the app answers. It remembers what is mounted beside the
// domains, so that nothing can be reached that nobody checked.
type site struct {
	*http.ServeMux
	domains *server.Server
	beside  []string
}

func (s *site) Handle(pattern string, handler http.Handler) {
	s.beside = append(s.beside, pattern)
	s.ServeMux.Handle(pattern, handler)
}

// mounter is the part of a mux that what is beside the domains needs.
type mounter interface {
	Handle(pattern string, handler http.Handler)
}

// serve mounts every domain.
func (a *App) serve() error {
	lifecycle := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: instanceH.LifecycleAudience, ExclusiveAudience: true, Kind: identity.ActorService})
	instances, err := instanceH.NewModule(a.Engine, lifecycle)
	if err != nil {
		return fmt.Errorf("instances: %w", err)
	}
	invoices, err := a.invoices()
	if err != nil {
		return fmt.Errorf("provider invoices: %w", err)
	}
	served := []module.Module{
		healthH.Module(a.Host.DB, scenario+"-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		accountsH.NewModule(a.Accounts, a.Limit, a.treasury()),
		activityH.Module(a.Activity, a.notifier.Sources...),
		computersH.Module(a.Computers),
		costsH.NewModule(a.Costs),
		instances,
		invoices,
		meterH.NewModule(a.Host.DB.Primary(), a.Engine),
		rentalH.NewModule(a.Engine),
		watchH.NewModule(a.Watch),
	}
	a.site = &site{ServeMux: http.NewServeMux(), domains: server.New(server.Deps{Clock: schedule.System(), Logger: log.Default(), Auth: a.Host.Auth}, served...)}
	devrouting.RegisterWithFileRoots(a.site, a.Host.DB, a.Host.Files)
	a.answers(a.site)
	a.signIn(a.site)
	a.site.ServeMux.Handle("/", a.site.domains.Handler())
	a.handler = front(apihttp.TestModeMiddleware(a.site))
	return nil
}

// front is what every request meets first, once for the whole app: a page of
// somebody else goes no further, and requests from this computer and the home
// network are marked, so that every page can be looked at without signing in.
func front(next http.Handler) http.Handler { return ownership.OurPages(ownership.AtHome(next)) }
