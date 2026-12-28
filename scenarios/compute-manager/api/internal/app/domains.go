package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	activityH "compute-manager/handlers/activity"
	"compute-manager/internal/accounts"
	"compute-manager/internal/activity"
	"compute-manager/internal/computers"
	"compute-manager/internal/integration"
	"compute-manager/internal/limit"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/rental"
	"compute-manager/internal/watch"
	"compute-manager/internal/watch/keeper"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/folders/carrier"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/nodereach"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	effectgate "github.com/vrooli/vrooli/packages/provider-effect-gate"
)

func (a *App) accounts(others *effectgate.Gate) {
	*a.Accounts = accounts.Service{
		Repo: accounts.NewRepository(a.Host.DB.Primary()), Keys: keys{a.Host, accounts.CredentialID}, Providers: a.Registry,
		Reconcile: a.Reconcile, Rentals: a.Engine, Costs: a.Costs, Publisher: a.Host.Publisher, Others: others,
		KeyPages: integration.Onboarding{Resolve: a.Host.Resolve}.HasKeyPages, Changed: a.Engine.AskAgain,
	}
}

func (a *App) reconcile() {
	*a.Reconcile = reconcile.Service{DB: a.Host.DB.Primary(), Providers: a.Registry, Rentals: a.Engine, Outside: a.Engine.EndedOutside}
}

// elsewhere is everything in the connected accounts that was not rented here.
// The limit is for the whole bill, so it counts these too. After a disconnect
// nobody can see them, and they count until then.
func elsewhere(ctx context.Context, q limit.Querier) ([]limit.Commitment, []limit.Unpriced, error) {
	found, err := reconcile.FoundIn(ctx, q, "")
	if err != nil {
		return nil, nil, err
	}
	since, err := accounts.DisconnectedIn(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	var out []limit.Commitment
	var unpriced []limit.Unpriced
	for _, f := range found {
		cut := since[f.Provider]
		counts, ok := f.Commitment()
		if !ok {
			if cut.IsZero() && f.GoneAt.IsZero() {
				unpriced = append(unpriced, limit.Unpriced{ID: f.PublicID(), Name: cmp.Or(f.Name, f.ID)})
			}
			continue
		}
		if !cut.IsZero() && (counts.Until.IsZero() || cut.Before(counts.Until)) {
			counts.Until = cut
		}
		out = append(out, counts)
	}
	return out, unpriced, nil
}

func (a *App) rental() {
	h := a.Host
	e := a.Engine
	e.DB, e.Providers, e.Limit = h.DB.Primary(), a.Registry, a.Limit
	e.Accounts, e.Effects, e.Prices, e.Ready = a.Accounts, a.Accounts, a.Accounts.Catalog(), a.Accounts.Ready
	e.Tasks = &integration.SystemMonitor{Resolve: h.Resolve}
	e.Allowance = a.treasury()
	e.Copier = a.files()
	e.Bridge = h.joins()
	e.Credits = a.credits()
	e.OrderCap = rental.Cap{Currency: "USD", MonthlyMinor: h.Config.MonthlySpendCapMinor, TaxBasis: "pre-tax"}
	e.CreditCeiling = h.Config.TenantCeilingMinutes
}

// treasury is where what agents may spend is kept.
func (a *App) treasury() *integration.Treasury {
	return &integration.Treasury{Resolve: a.Host.Resolve, Convert: a.Limit.Convert}
}

// joins asks Bridge to join rented computers.
func (h *Host) joins() *integration.BridgeClient {
	return &integration.BridgeClient{Address: h.bridge, Authorization: h.Owner}
}

// nodes reaches other computers through Bridge, as the person this one belongs
// to.
func (h *Host) nodes() *nodereach.Client {
	return nodereach.New(nodereach.Config{ResolveBridgeURL: h.bridge, TokenProvider: h.Owner})
}

// files brings a rental's files here, keeps them, and gives them to the next
// one.
func (a *App) files() *integration.Files {
	h := a.Host
	bridge := h.nodes()
	return &integration.Files{
		DB: h.DB.Primary(), Dir: filepath.Join(h.Paths.DataDir, "files"),
		Carrier: &carrier.Carrier{Bridge: bridge, Backups: func(ctx context.Context) (string, error) { return h.Resolve(ctx, "data-backup-manager") }},
		Node: func(ctx context.Context, rentalID string) (string, error) {
			r, err := a.Engine.Rental(ctx, rental.Actor{Everything: true}, rentalID)
			if err != nil {
				return "", err
			}
			return integration.MachineNode(ctx, bridge, r.MachineID)
		},
		// The watcher is on when this computer is off, so files can wait there.
		Standby: func(ctx context.Context) (string, error) {
			keeps, err := a.Watch.Watcher(ctx)
			return strings.TrimPrefix(keeps.GetComputerId(), watch.ComputerID("")), err
		},
	}
}

// credits is Vrooli's own credit. Only rentals that person pays with it need
// it, so the app works without the business suite.
func (a *App) credits() rental.Credits {
	base := a.Host.Config.LPBSBaseURL
	if base == "" {
		base, _ = a.Host.Resolve(context.Background(), "landing-page-business-suite")
	}
	return integration.NewLPBSCredits(base, a.Host.Auth.OwnerBindings, a.Host.Credentials)
}

func (h *Host) bridge(ctx context.Context) (string, error) {
	if h.Config.BridgeBaseURL != "" {
		return h.Config.BridgeBaseURL, nil
	}
	return h.Resolve(ctx, "vrooli-bridge")
}

func (a *App) watch() {
	h := a.Host
	builder := &watch.Builder{App: h.Source, Source: h.Source, Cache: h.Paths.CacheDir}
	a.Watch = watch.New(watch.Options{
		DB: h.DB.Primary(), Rentals: watch.From(a.Engine), Programs: builder,
		Reach: watch.Bridge{Client: h.nodes()},
		Key: func(ctx context.Context, field string) (string, error) {
			if there, err := h.configured(ctx, accounts.CredentialID, field); err != nil {
				return "", err
			} else if !there {
				return "", keeper.ErrNoKey
			}
			return h.Credentials.Resolve(ctx, accounts.CredentialID, field)
		},
		Connected: a.rentableAccounts,
		Places:    a.places,
		Pretend:   h.Config.PretendProviders,
		Changed:   a.watcherChanged,
	})
	a.Engine.Watch = a.Watch
}

// rentableAccounts lists where a rental can be, so where a watcher needs a key.
func (a *App) rentableAccounts(ctx context.Context) ([]string, error) {
	connected, err := a.Accounts.Connected(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range a.Registry.Names() {
		if connected[name] && a.Accounts.AllowsMutation(name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// places says which joined computers are rented, because one that ends, or
// that runs tasks, must not hold a provider's key.
func (a *App) places(ctx context.Context) (map[string]watch.Place, error) {
	rentals, err := a.Engine.Rentals(ctx, rental.Actor{Everything: true}, false)
	if err != nil {
		return nil, err
	}
	view, err := a.Computers.List(ctx, computers.Viewer{})
	if err != nil {
		return nil, err
	}
	out := map[string]watch.Place{}
	for _, r := range rentals {
		if c := view.Find(r.ComputerID()); c.GetNodeId() != "" {
			out[c.GetNodeId()] = watch.Place{Rented: true, Ends: !r.Kept, Website: r.Purpose == rental.ForDeployment, RunsTasksForRent: len(r.TaskIDs) > 0}
		}
	}
	return out, nil
}

// watcherChanged writes down that another computer keeps watch now. Falling
// silent for a while is something that needs a person, not a change.
func (a *App) watcherChanged(ctx context.Context, w *watchv1.Watcher) {
	past, err := a.Activity.Since(ctx, watcherChanged, time.Time{})
	last := ""
	if len(past) > 0 {
		last = past[len(past)-1].SubjectID
	}
	if err == nil && last != w.GetComputerId() {
		err = a.Activity.Record(ctx, activity.Entry{Kind: watcherChanged, SubjectID: w.GetComputerId(), SubjectName: w.GetComputerName(), By: "person"})
	}
	if err != nil {
		slog.Warn("a change of the watcher was not written down", "error", err)
	}
}

const watcherChanged = "watcher_changed"

func (a *App) computers() {
	h := a.Host
	remote := &computers.Remote{Resolve: h.Resolve, Owner: h.Owner}
	a.remote = remote
	a.Computers = computers.New(computers.Config{
		DB: h.DB.Primary(), Fleet: remote, Readings: remote, Tasks: remote, Screens: remote, Forgetter: remote, Installer: remote, Monitored: remote, Apps: remote, Courier: computers.Sent{Installer: remote, OS: runtime.GOOS, Arch: runtime.GOARCH, Sends: h.joins().SendsApps}, Costs: a.Costs,
		Rentals: computers.Rented{From: a.Engine}, Found: computers.Reconciled{From: a.Reconcile}, Watcher: a.Watch, Names: a.Engine,
		Links: &computers.BrowserLinks{Port: func(ctx context.Context, app string) (int, error) {
			return discovery.ResolveScenarioPort(ctx, app, discovery.UIPortKey)
		}},
		Record: func(ctx context.Context, kind, computerID, name string) error {
			return a.Activity.Record(ctx, activity.Entry{Kind: kind, SubjectID: computerID, SubjectName: name, By: "person"})
		},
	})
	a.Engine.Programs = a.Computers
}

func (a *App) costs() {
	c := a.Costs
	c.DB, c.Providers, c.Rentals, c.Reconcile = a.Host.DB.Primary(), a.Registry, a.Engine, a.Reconcile
	c.Accounts, c.Prices, c.Rates, c.Limit = a.Accounts, a.Engine, a.Rates, a.Limit
	c.Usage, c.Preferences = a.Computers, a.Computers
}

func (a *App) notices() {
	tokens := hubsender.NewTokens(scenario, func(ctx context.Context) (string, error) {
		return a.Host.Credentials.Resolve(ctx, hubsender.CredentialIdentity(scenario), hubsender.CredentialField)
	})
	a.notifier = &activity.Notifier{
		Store:  a.Activity,
		Sender: activity.HubSender{Auth: tokens.Authorization, Resolve: func(ctx context.Context) (string, error) { return a.Host.Resolve(ctx, "notification-hub") }, Client: http.DefaultClient},
		Sources: []activity.Source{
			a.Computers.NeedsYou(), activityH.Asks(a.Engine), activityH.Rounds(a.Engine), activityH.Files(a.Engine), activityH.FilesAtRisk(a.Engine), activityH.Limit(a.Limit, a.Engine),
			activityH.Keys(a.Accounts), activityH.Leftovers(a.Reconcile), activityH.Savings(a.Costs),
		},
	}
}

// storyFrom reaches further back than any round can take, so that nothing is
// missed. What is already written down is left alone.
const storyFrom = 48 * time.Hour

// tick is one round of renting. The watcher speaks first: it may have ended
// things while this computer was off.
func (a *App) tick(ctx context.Context) error {
	a.Watch.CatchUp(ctx)
	return errors.Join(a.Engine.Tick(ctx), a.tell(ctx))
}

// tell writes down what happened to rentals.
func (a *App) tell(ctx context.Context) error {
	story, err := a.Engine.Story(ctx, time.Now().Add(-storyFrom))
	if err != nil {
		return fmt.Errorf("read what happened: %w", err)
	}
	var failures []error
	for _, h := range story {
		failures = append(failures, a.Activity.Record(ctx, activity.Entry{
			ID: h.ID, Kind: h.Kind, SubjectID: rental.ComputerID(h.RentalID), SubjectName: h.Name, ProviderName: accounts.Name(h.Provider),
			Amount: h.Amount, At: h.At, Detail: why[h.Reason], By: h.By, OperationID: h.OperationID,
		}))
	}
	return errors.Join(failures...)
}

// why an end came when no person asked for it at that moment.
var why = map[string]string{
	rental.ByEndTime: "Its end time came.", rental.ByTasksDone: "Its tasks were done.",
	rental.ByNoTasks: "It could not take tasks, so it ended again.",
	rental.ByWatcher: "The watcher ended it.", rental.ByOutside: "It was ended at the provider.",
}
